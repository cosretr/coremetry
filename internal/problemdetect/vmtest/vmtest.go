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
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/cilcenk/coremetry/internal/vmetrics"
)

// Minute — bir servisin bir dakikası.
type Minute struct {
	Load, Failed float64
	Ms           float64 // gecikme ölçeği; dağılım bunun etrafındadır
	Absent       bool    // seri yok (0 değil)
}

// Service — bir servisin tek ailedeki serisi.
type Service struct {
	Name string
	// Family — "http" (saniye birimli, http_response_status_code) ya da
	// "grpc" (rpc_server_duration_milliseconds, rpc_grpc_status_code).
	Family string
	At     func(minute time.Time) Minute
}

// VM — sahte sunucu. Alanlar istekler arasında değiştirilebilir (Set ile).
type VM struct {
	mu       sync.Mutex
	services []Service
	// fail — istek gövdesine göre cevap: "" normal, "422", "partial", "hang".
	fail  func(q string) string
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

// Fail — arıza benzetimi; nil = sağlıklı.
func (v *VM) Fail(f func(q string) string) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.fail = f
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
		v.labels(w, r.URL.Query().Get("match[]"), services)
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
	default:
		http.Error(w, "tanınmayan yol "+r.URL.Path, http.StatusNotFound)
	}
}

func uses(sel, family string) bool { return strings.Contains(sel, fams[family].base) }

func (v *VM) labels(w http.ResponseWriter, match string, services []Service) {
	names := []string{}
	for _, s := range services {
		if uses(match, s.Family) {
			names = []string{"__name__", "le", "service_name", fams[s.Family].status}
			break
		}
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"status": "success", "data": names})
}

func (v *VM) query(w http.ResponseWriter, q string, at int64, services []Service, partial bool) {
	parts := partRe.FindAllStringSubmatch(q, -1)
	if len(parts) == 0 || len(parts) != strings.Count(q, "label_set(") {
		http.Error(w, "sahte VM sorguyu tanımadı: "+q, http.StatusUnprocessableEntity)
		return
	}
	var out []string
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
		v.mu.Unlock()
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
						buckets[i] += m.Load * k * share(le/m.Ms)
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
	_, _ = fmt.Fprintf(w, `{"status":"success","isPartial":%t,"data":{"resultType":"vector","result":[%s]}}`, partial, strings.Join(out, ","))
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

func inGroup(sel, name string) bool {
	for _, m := range groupRe.FindAllStringSubmatch(sel, -1) {
		re, err := strconv.Unquote(`"` + m[1] + `"`)
		if err != nil || !regexp.MustCompile("^(?:"+re+")$").MatchString(name) {
			return false
		}
	}
	return true
}
