// Package vmtest — problemdetect ve problemengine testlerinin sahte
// VictoriaMetrics'i: gerçek istemcinin HTTP isteklerini yanıtlar. Dedektörün
// ürettiği sorgu biçimini (tek label_set başına bir pencere) okur; genel bir
// PromQL yorumlayıcısı değildir ve tanımadığı sorguda 422 döner.
package vmtest

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/cilcenk/coremetry/internal/vmetrics"
)

// Minute — bir servisin bir dakikası.
type Minute struct {
	Load, Failed float64
	Ms           float64 // gecikme ölçeği: medyan; dağılım bunun etrafındadır
	Ms90         float64 // p90; 0 = medyanın iki katı
	Absent       bool    // seri yok (0 değil)
}

// Service — bir servisin tek ailedeki serisi.
type Service struct {
	Name string
	// Family — "http" (saniye birimli, http_response_status_code) ya da
	// "grpc" (rpc_server_duration_milliseconds, rpc_grpc_status_code).
	Family string
	At     func(minute time.Time) Minute
	// Routes — boşsa ve ailede başka rotalı servis yoksa rota etiketi yoktur.
	Routes []Route
}

// Dep — çağıranın bir hedefe istemci serisi. Family: "http", "db", "messaging".
type Dep struct {
	Caller, Target, Family string
	At                     func(minute time.Time) Minute
}

// Gauge — anlık ölçü serisi; ok false: seri yok.
type Gauge struct {
	Service, Name string // Name: topic ya da havuz
	At            func(minute time.Time) (v float64, ok bool)
}

// Extra — servis düzeyi dışındaki seriler.
type Extra struct {
	Deps []Dep
	// NoErrorType — istemci ailelerinde error_type etiketi yok.
	NoErrorType bool
	// RareErrorType — error_type yalnız son 15 dakikada başarısız çağrı varsa
	// etiket listesindedir (gerçek istemcilerdeki gibi).
	RareErrorType bool
	Lag           []Gauge
	// Pool — doluluk oranı; bekleyen bağlantı oran 0,9 ve üstündeyken 3'tür.
	Pool []Gauge
}

// VM — sahte sunucu. Alanlar istekler arasında değiştirilebilir (Set ile).
type VM struct {
	mu       sync.Mutex
	services []Service
	extra    Extra
	// fail — istek gövdesine göre cevap: "" normal, "422", "partial", "hang";
	// etiket isteğinde "partial" hata, durum ve rota etiketi olmayan eksik kümedir.
	fail  func(q string) string
	late  func(end int64) bool // dakikası (sonu) henüz gelmemiş pencere
	total int
	seen  map[string]int // "zaman|sorgu" → kez; yalnız /api/v1/query
	srv   *httptest.Server
}

// New — sunucuyu açar; stop çağırana aittir.
func New(services ...Service) (vm *VM, client *vmetrics.Service, stop func()) {
	vm = &VM{services: services, seen: map[string]int{}}
	vm.srv = httptest.NewServer(http.HandlerFunc(vm.serve))
	client = vmetrics.New()
	client.Configure(vmetrics.Settings{Enabled: true, BaseURL: vm.srv.URL})
	return vm, client, vm.srv.Close
}

// Add — servis dışı serileri ekler; ilk istekten önce çağrılır.
func (v *VM) Add(x Extra) { v.extra = x }

// Fail — arıza benzetimi; nil = sağlıklı.
func (v *VM) Fail(f func(q string) string) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.fail = f
}

// Late — true dönen dakika sonlarının servis satırları boş gelir.
func (v *VM) Late(f func(end int64) bool) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.late = f
}

// Requests — şimdiye kadarki HTTP isteği (etiket keşfi dahil).
func (v *VM) Requests() int {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.total
}

// Repeated — aynı pencere için birden çok kez sorulan sorgular.
func (v *VM) Repeated() []string {
	v.mu.Lock()
	defer v.mu.Unlock()
	var out []string
	for q, n := range v.seen {
		if n > 1 {
			out = append(out, fmt.Sprintf("%d× %s", n, q))
		}
	}
	return out
}

type fam struct{ base, status, bad string }

var fams = map[string]fam{
	"http": {"http_server_request_duration_seconds", "http_response_status_code", "5.."},
	"grpc": {"rpc_server_duration_milliseconds", "rpc_grpc_status_code", "2|4|8|12|13|14|15"},
}

var les = map[string][]float64{ // ailenin biriminde
	"http": {0.005, 0.01, 0.025, 0.05, 0.075, 0.1, 0.25, 0.5, 0.75, 1, 2.5, 5, 7.5, 10},
	"grpc": {5, 10, 25, 50, 75, 100, 250, 500, 750, 1000, 2500, 5000, 7500, 10000},
}

var (
	partRe  = regexp.MustCompile(`label_set\(sum by \(([a-z_]+)(, le)?\) \(increase\(((?:[^()"]|"(?:[^"\\]|\\.)*")*)\[(\d+)s\](?: offset (\d+)s)?\)\), "cm_q", "([a-z0-9]+)"\)`)
	groupRe = regexp.MustCompile(`service_name=~"((?:[^"\\]|\\.)*)"`)
)

func (v *VM) serve(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query().Get("query")
	v.mu.Lock()
	v.total++
	fail := v.fail
	services := v.services
	v.mu.Unlock()
	mode := ""
	if fail != nil {
		mode = fail(r.URL.Path + " " + q + r.URL.Query().Get("match[]"))
	}
	switch mode {
	case "422":
		http.Error(w, "cannot execute query: maxSamplesPerQuery", http.StatusUnprocessableEntity)
		return
	case "hang":
		<-r.Context().Done()
		return
	}
	switch {
	case r.URL.Path == "/api/v1/labels":
		v.labels(w, r.URL.Query().Get("match[]"), r.URL.Query().Get("end"), services, mode == "partial")
	case r.URL.Path == "/api/v1/label/service_name/values":
		limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
		names := []string{}
		for _, s := range services {
			if uses(r.URL.Query().Get("match[]"), s.Family) && len(names) < limit {
				names = append(names, s.Name)
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"status": "success", "data": names})
	case r.URL.Path == "/api/v1/query":
		ts, err := strconv.ParseFloat(r.URL.Query().Get("time"), 64)
		if err != nil {
			http.Error(w, "time", http.StatusBadRequest)
			return
		}
		v.query(w, q, int64(ts), services, mode == "partial")
	case r.URL.Path == "/api/v1/query_range":
		v.queryRange(w, r, services)
	default:
		http.Error(w, "tanınmayan yol "+r.URL.Path, http.StatusNotFound)
	}
}

// client — istemci aileleri: metrik ve hedef etiketi.
var client = map[string]struct{ metric, label string }{
	"http":      {"http_client_request_duration_seconds", "server_address"},
	"db":        {"db_client_operation_duration_seconds", "db_namespace"},
	"messaging": {"messaging_client_operation_duration_seconds", "messaging_destination_name"},
}

const (
	incPat = `\(increase\(((?:[^()"\[]|"(?:[^"\\]|\\.)*")*)\[(\d+)s\](?: offset (\d+)s)?\)\)`
	tagPat = `, "cm_q", "([a-z0-9]+)"\)`
)

var (
	depRe = regexp.MustCompile(`label_set\((topk by \(service_name\) \(20, )?sum by \(service_name, [a-z]+_[a-z_]+\) ` + incPat + `\)?` + tagPat)
	latRe = regexp.MustCompile(`label_set\(histogram_quantile\(([\d.]+), sum by \(service_name, [a-z_]+, le\) ` + incPat + `\)` + tagPat)
	lagRe = regexp.MustCompile(`label_set\(topk by \(service_name\) \(20, max by \(service_name, topic\) \((?:median_over_time\()?kafka_consumer_records_lag_max\{topic!=""\}(?:\[(\d+)s\])?(?: offset (\d+)s)?\)?\)\)` + tagPat)
	topRe = regexp.MustCompile(`label_set\(max by \(service_name, [a-z_]+\) \(label_value\(increase\(((?:[^()"\[]|"(?:[^"\\]|\\.)*")*)\[(\d+)s\](?: offset (\d+)s)?\), "le"\)\)` + tagPat)
	hikRe = regexp.MustCompile(`label_set\(max by \(service_name, pool\) \(hikaricp_connections_(active|pending)(?: offset (\d+)s)?(?: / hikaricp_connections_max(?: offset \d+s)?)?\)` + tagPat)
)

// clientTop — istemci ve rota histogramlarının en büyük sonlu sınırı (ms).
const clientTop = 10_000.0

// clientRows — bağımlılık, lag ve havuz parçaları; dönen: tanınan parça sayısı.
func (v *VM) clientRows(q string, at int64) (n int, rows []string) {
	num := func(s string) int64 { x, _ := strconv.ParseInt(s, 10, 64); return x }
	row := func(svc, label, name, tag string, val float64) {
		rows = append(rows, fmt.Sprintf(`{"metric":{"service_name":%q,%q:%q,"cm_q":%q},"value":[%d,"%g"]}`, svc, label, name, tag, at, val))
	}
	sum := func(d Dep, end, win int64) (m Minute, any bool) {
		step := max(60, win/12)
		for t := end - win; t < end; t += step {
			if x := d.At(time.Unix(t, 0).UTC()); !x.Absent {
				k := float64(step) / 60
				m.Load, m.Failed, m.Ms, any = m.Load+x.Load*k, m.Failed+x.Failed*k, max(m.Ms, x.Ms), true
			}
		}
		return m, any
	}
	for _, p := range depRe.FindAllStringSubmatch(q, -1) {
		n++
		failed := strings.Contains(p[2], "error_type")
		type hit struct {
			d Dep
			v float64
		}
		by := map[string][]hit{}
		for _, d := range v.extra.Deps {
			if !strings.Contains(p[2], client[d.Family].metric) {
				continue
			}
			if m, ok := sum(d, at-num(p[4]), num(p[3])); ok && !failed {
				by[d.Caller] = append(by[d.Caller], hit{d, m.Load})
			} else if ok && m.Failed > 0 && !v.extra.NoErrorType {
				by[d.Caller] = append(by[d.Caller], hit{d, m.Failed})
			}
		}
		for _, l := range by {
			sort.SliceStable(l, func(i, j int) bool { return l[i].v > l[j].v })
			if p[1] != "" {
				l = l[:min(20, len(l))]
			}
			for _, h := range l {
				row(h.d.Caller, client[h.d.Family].label, h.d.Target, p[5], h.v)
			}
		}
	}
	for _, p := range topRe.FindAllStringSubmatch(q, -1) {
		n++
		for _, d := range v.extra.Deps {
			if strings.Contains(p[1], client[d.Family].metric) && inGroup(p[1], d.Caller) {
				if _, ok := sum(d, at-num(p[3]), num(p[2])); ok {
					row(d.Caller, client[d.Family].label, d.Target, p[4], clientTop/1000)
				}
			}
		}
	}
	for _, p := range latRe.FindAllStringSubmatch(q, -1) {
		n++
		scale := map[string]float64{"0.5": 1, "0.9": 2, "0.95": 3}[p[1]] / 1000
		for _, d := range v.extra.Deps {
			if strings.Contains(p[2], client[d.Family].metric) && inGroup(p[2], d.Caller) {
				if m, ok := sum(d, at-num(p[4]), num(p[3])); ok && m.Load > 0 {
					row(d.Caller, client[d.Family].label, d.Target, p[5], min(m.Ms*scale, clientTop/1000))
				}
			}
		}
	}
	for _, p := range lagRe.FindAllStringSubmatch(q, -1) {
		n++
		for _, g := range v.extra.Lag {
			if x, ok := g.At(time.Unix(at-num(p[2])-60, 0).UTC()); ok {
				row(g.Service, "topic", g.Name, p[3], x)
			}
		}
	}
	for _, p := range hikRe.FindAllStringSubmatch(q, -1) {
		n++
		for _, g := range v.extra.Pool {
			x, ok := g.At(time.Unix(at-num(p[2])-60, 0).UTC())
			if p[1] == "pending" {
				if x >= 0.9 {
					x = 3
				} else {
					x = 0
				}
			}
			if ok {
				row(g.Service, "pool", g.Name, p[3], x)
			}
		}
	}
	return n, rows
}

// clientLabels — istemci metriğinin etiket adları; ok false: bu metrik değil.
func (v *VM) clientLabels(match string, end time.Time) (names []string, ok bool) {
	for fam, c := range client {
		if !strings.Contains(match, c.metric) {
			continue
		}
		for _, d := range v.extra.Deps {
			if d.Family == fam {
				names = []string{"__name__", "le", "service_name", c.label}
				break
			}
		}
		if names != nil && !v.extra.NoErrorType && (!v.extra.RareErrorType || v.failedLately(fam, end)) {
			names = append(names, "error_type")
		}
		return names, true
	}
	for metric, g := range map[string]struct {
		l     []Gauge
		label string
	}{"kafka_consumer_records_lag_max": {v.extra.Lag, "topic"}, "hikaricp_connections_active": {v.extra.Pool, "pool"}} {
		if strings.Contains(match, metric) {
			if len(g.l) > 0 {
				names = []string{"__name__", "service_name", g.label}
			}
			return names, true
		}
	}
	return nil, false
}

func (v *VM) failedLately(fam string, end time.Time) bool {
	for _, d := range v.extra.Deps {
		for i := 1; i <= 15 && d.Family == fam; i++ {
			if d.At(end.Add(-time.Duration(i)*time.Minute).UTC().Truncate(time.Minute)).Failed > 0 {
				return true
			}
		}
	}
	return false
}

func uses(sel, family string) bool { return strings.Contains(sel, fams[family].base) }

func (v *VM) labels(w http.ResponseWriter, match, end string, services []Service, partial bool) {
	to, _ := strconv.ParseFloat(end, 64)
	names := []string{}
	if l, ok := v.clientLabels(match, time.Unix(int64(to), 0)); ok {
		names, services = append(names, l...), nil
	}
	for _, s := range services {
		if uses(match, s.Family) {
			if len(names) == 0 {
				names = []string{"__name__", "le", "service_name", fams[s.Family].status}
			}
			if len(s.Routes) > 0 {
				names = append(names, routeLabel)
				break
			}
		}
	}
	if partial {
		names = slices.DeleteFunc(names, func(n string) bool {
			return n == "error_type" || n == routeLabel || strings.HasSuffix(n, "status_code")
		})
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"status": "success", "isPartial": partial, "data": names})
}

func (v *VM) query(w http.ResponseWriter, q string, at int64, services []Service, partial bool) {
	out, ok := v.rows(q, at, services)
	if !ok {
		http.Error(w, "sahte VM sorguyu tanımadı: "+q, http.StatusUnprocessableEntity)
		return
	}
	_, _ = fmt.Fprintf(w, `{"status":"success","isPartial":%t,"data":{"resultType":"vector","result":[%s]}}`, partial, strings.Join(out, ","))
}

// queryRange — dışa aktarmanın dakika okuması: her adım ayrı değerlendirilir.
func (v *VM) queryRange(w http.ResponseWriter, r *http.Request, services []Service) {
	num := func(k string) int64 {
		x, _ := strconv.ParseFloat(strings.TrimSuffix(r.URL.Query().Get(k), "s"), 64)
		return int64(x)
	}
	type row struct {
		Metric map[string]string `json:"metric"`
		Value  []any             `json:"value,omitempty"`
		Values [][]any           `json:"values"`
	}
	by, order := map[string]*row{}, []string{}
	q := r.URL.Query().Get("query")
	for at := num("start"); at <= num("end"); at += max(1, num("step")) {
		rows, ok := v.rows(q, at, services)
		if !ok {
			http.Error(w, "sahte VM sorguyu tanımadı: "+q, http.StatusUnprocessableEntity)
			return
		}
		for _, raw := range rows {
			var x row
			_ = json.Unmarshal([]byte(raw), &x)
			key := fmt.Sprint(x.Metric)
			if by[key] == nil {
				by[key], order = &row{Metric: x.Metric}, append(order, key)
			}
			by[key].Values = append(by[key].Values, x.Value)
		}
	}
	out := make([]*row, len(order))
	for i, k := range order {
		out[i] = by[k]
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"status": "success", "data": map[string]any{"resultType": "matrix", "result": out}})
}

// quantRe — servisin ms'ye çevrilmiş yüzdeliği (problemdetect.Recorder).
var quantRe = regexp.MustCompile(`label_set\([\d.e+]+ \* histogram_quantile\(([\d.]+), sum by \(service_name, le\) ` + incPat + `\)` + tagPat)

// rows — sorgunun at anındaki satırları; ok false: tanınmayan parça var.
func (v *VM) rows(q string, at int64, services []Service) (out []string, ok bool) {
	rest, routes, rows, ok := v.routeRows(q, at, services)
	parts := partRe.FindAllStringSubmatch(rest, -1)
	known, out := v.clientRows(rest, at)
	out = append(out, rows...)
	for _, p := range quantRe.FindAllStringSubmatch(rest, -1) {
		known++
		for _, s := range services {
			if m := s.At(time.Unix(at-60, 0).UTC()); uses(p[2], s.Family) && inGroup(p[2], s.Name) && !m.Absent && m.Load > 0 {
				val := m.Ms
				if p[1] == "0.9" {
					val = max(m.Ms90, 2*m.Ms)
				}
				out = append(out, fmt.Sprintf(`{"metric":{"service_name":%q,"cm_q":%q},"value":[%d,"%g"]}`, s.Name, p[5], at, val))
			}
		}
	}
	if known += len(parts); !ok || known+routes == 0 || known != strings.Count(rest, "label_set(") {
		return nil, false
	}
	row := func(svc, le, tag string, val float64) {
		if le != "" {
			le = fmt.Sprintf(`,"le":%q`, le)
		}
		out = append(out, fmt.Sprintf(`{"metric":{"service_name":%q%s,"cm_q":%q},"value":[%d,"%g"]}`, svc, le, tag, at, val))
	}
	for _, p := range parts {
		sel, tag := p[3], p[6]
		win, _ := strconv.ParseInt(p[4], 10, 64)
		off, _ := strconv.ParseInt(p[5], 10, 64)
		end := at - off
		v.mu.Lock()
		v.seen[fmt.Sprintf("%d|%d|%s", end, win, sel)]++
		late := v.late
		v.mu.Unlock()
		if win == 60 && late != nil && late(end) {
			continue
		}
		for _, s := range services {
			if !uses(sel, s.Family) || !inGroup(sel, s.Name) {
				continue
			}
			f := fams[s.Family]
			sum, any := Minute{}, false
			buckets := make([]float64, len(les[s.Family]))
			step := max(60, win/12) // uzun pencere seyrek örneklenir
			for t := end - win; t < end; t += step {
				m := s.At(time.Unix(t, 0).UTC())
				if m.Absent {
					continue
				}
				any = true
				k := float64(step) / 60
				sum.Load, sum.Failed = sum.Load+m.Load*k, sum.Failed+m.Failed*k
				if p[2] != "" {
					for i, le := range les[s.Family] {
						if s.Family == "http" {
							le *= 1000
						}
						buckets[i] += m.Load * k * share(m.scaled(le))
					}
				}
			}
			switch {
			case !any:
			case p[2] != "":
				for i, le := range les[s.Family] {
					row(s.Name, strconv.FormatFloat(le, 'g', -1, 64), tag, buckets[i])
				}
				row(s.Name, "+Inf", tag, sum.Load)
			case strings.Contains(sel, f.status):
				if sum.Failed > 0 { // hatasız servisin hata serisi yoktur
					row(s.Name, "", tag, sum.Failed)
				}
			default:
				row(s.Name, "", tag, sum.Load)
			}
		}
	}
	return out, true
}

// scaled — SAF: sınırın dağılım ölçeğindeki yeri; p90 verilmişse medyanın üstü
// ona göre gerilir.
func (m Minute) scaled(le float64) float64 {
	x := le / m.Ms
	if x > 1 && m.Ms90 > m.Ms {
		return 1 + (x-1)/(m.Ms90/m.Ms-1)
	}
	return x
}

// share — süresi x × ölçek altında kalan istek payı: medyan ölçeğin kendisi,
// p90 iki katı.
func share(x float64) float64 {
	switch {
	case x <= 0.5:
		return 0.2 * x
	case x <= 1:
		return 0.1 + 0.8*(x-0.5)
	case x <= 2:
		return 0.5 + 0.4*(x-1)
	case x <= 4:
		return 0.9 + 0.05*(x-2)
	}
	return 1
}

func inGroup(sel, name string) bool { return matches(groupRe, sel, name) }

var compiled sync.Map // regex metni → *regexp.Regexp

// matches — seçicideki regex eşleyicilerinin hepsi değeri kapsıyor mu.
func matches(matcher *regexp.Regexp, sel, name string) bool {
	for _, m := range matcher.FindAllStringSubmatch(sel, -1) {
		re, ok := compiled.Load(m[1])
		if !ok {
			s, err := strconv.Unquote(`"` + m[1] + `"`)
			if err != nil {
				return false
			}
			re, _ = compiled.LoadOrStore(m[1], regexp.MustCompile("^(?:"+s+")$"))
		}
		if !re.(*regexp.Regexp).MatchString(name) {
			return false
		}
	}
	return true
}
