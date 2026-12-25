package api

// Sunucunun kendi servisi (operatör 2026-12-25): servis → sunucu eşlemesi,
// /services satırları ve ad araması.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/vmetrics"
)

func TestFoldServerServices(t *testing.T) {
	one := []float64{1}
	for _, tc := range []struct {
		name string
		sets [][]chstore.SpanMetricSeries
		want []ServerService
	}{
		{"service_name sunucu adından farklı; aynı sunucu iki ailede bir kez", [][]chstore.SpanMetricSeries{
			{minuteSer(one, "branch-web", "win-02", "prep"), minuteSer(one, "branch-web", "win-01", "prep")},
			{minuteSer(one, "branch-web", "win-01", "prep")},
		}, []ServerService{{Service: "branch-web", Hosts: []string{"win-01", "win-02"}, Envs: []string{"prep"}}}},
		{"ad gönderilmemiş ya da yer tutucu → servis değil", [][]chstore.SpanMetricSeries{
			{minuteSer(one, "", "win-01"), minuteSer(one, "unknown", "win-02"), minuteSer(one, "unknown_service:otelcol", "win-03")},
		}, []ServerService{}},
		{"sunucu etiketi yok ya da örnek yok → çift yok", [][]chstore.SpanMetricSeries{
			{minuteSer(one, "svc", ""), minuteSer(nil, "svc", "win-01")},
		}, []ServerService{}},
		{"ortam ilk dolu etiketten", [][]chstore.SpanMetricSeries{
			{minuteSer(one, "b", "win-01", "", "prod"), minuteSer(one, "a", "win-01")},
		}, []ServerService{{Service: "a", Hosts: []string{"win-01"}, Envs: []string{}}, {Service: "b", Hosts: []string{"win-01"}, Envs: []string{"prod"}}}},
	} {
		if got := foldServerServices(tc.sets...); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s:\n got %+v\nwant %+v", tc.name, got, tc.want)
		}
	}
}

func TestServiceServersOf(t *testing.T) {
	many := make([]string, serviceServersCap+5)
	for i := range many {
		many[i] = fmt.Sprintf("win-%03d", i)
	}
	all := []ServerService{{Service: "farm", Hosts: many}, {Service: "win-01", Hosts: []string{"win-01"}}}
	if got := serviceServersOf(serverFleet{Services: all}, "farm"); len(got.Hosts) != serviceServersCap || got.Total != len(many) || got.More {
		t.Errorf("farm %d / %d %v", len(got.Hosts), got.Total, got.More)
	}
	if got := serviceServersOf(serverFleet{Services: all, Cut: true}, "win-01"); !got.More {
		t.Error("kesik okuma: toplam alt sınır diye işaretlenmeli")
	}
	if got := serviceServersOf(serverFleet{Services: all}, "orders-api"); got.Total != 0 || got.Hosts == nil {
		t.Errorf("sıradan servis %+v", got)
	}
}

// Uygulama kitaplıklarının da bastığı adlar karara giremez: giren her ad
// sıradan bir servise "Sunucu" sekmesi açar.
func TestServerMetricsExcludeApplicationMetrics(t *testing.T) {
	for _, m := range serverMetrics {
		for _, n := range m.names {
			for _, app := range []string{"process", "http", "system.cpu", "system.memory", "system.network", "system.disk", "k8s", "container"} {
				if strings.HasPrefix(n, app) {
					t.Errorf("%s uygulamadan da gelir", n)
				}
			}
		}
	}
}

func TestBuildServerServicesClickHouseKeys(t *testing.T) {
	src := &fakeSysSource{fakeHostSource: &fakeHostSource{name: metricSourceCH, exists: map[string]bool{"system.filesystem.usage": true}}}
	src.queryFn = func(chstore.MetricQueryFilter) ([]chstore.SpanMetricSeries, error) {
		return []chstore.SpanMetricSeries{minuteSer([]float64{1}, "branch-web", "win-01", "prep")}, nil
	}
	got, err := buildServerServices(context.Background(), lockedSource{src, make(chan struct{}, 1)}, "branch-web", stackT0)
	if err != nil || len(got.Services) != 1 || got.Services[0].Hosts[0] != "win-01" || got.Cut {
		t.Fatalf("%+v %v", got, err)
	}
	if len(src.filters) != 1 {
		t.Fatalf("olmayan metrik sorgulandı: %v", src.calls)
	}
	f := src.filters[0]
	if want := []string{"service.name", "resource.host.name", "deployment.environment.name"}; !reflect.DeepEqual(f.GroupBy, want) {
		t.Errorf("groupBy %v", f.GroupBy)
	}
	if len(f.Filters) != 2 || f.Filters[1].Key != "service.name" || f.Filters[1].Values[0] != "branch-web" {
		t.Errorf("filters %+v", f.Filters)
	}
	if len(serverMetrics[2].filter) != 1 {
		t.Error("ortak süzgeç listesi değişti")
	}
}

// Uç, gerçek MetricsQL yolundan: eşlenen servis etiketi, filo okuması iki
// servis sayfasında bir kez, uygulama servisi boş döner.
func TestGetServiceServersVM(t *testing.T) {
	resetHostSysPlans()
	defer resetHostSysPlans()
	now := time.Now().Unix()
	vm := newFakeVM(t, func(path string, v url.Values) (int, string) {
		switch {
		case strings.HasSuffix(path, "/query_range") && strings.Contains(v.Get("query"), "windows_system_processor_queue_length"):
			return 200, fmt.Sprintf(`{"status":"success","data":{"resultType":"matrix","result":[{"metric":{"svc":"branch-web","host_name":"win-01"},"values":[[%d,"2"]]},{"metric":{"svc":"branch-web","host_name":"win-02"},"values":[[%d,"2"]]}]}}`, now-60, now-60)
		case strings.HasSuffix(path, "/query_range"):
			return 200, `{"status":"success","data":{"resultType":"matrix","result":[]}}`
		case strings.Contains(path, "__name__"):
			if strings.Contains(fmt.Sprint(v), "windows") {
				return 200, `{"status":"success","data":["windows_system_processor_queue_length"]}`
			}
			return 200, `{"status":"success","data":[]}`
		}
		return 200, `{"status":"success","data":[]}`
	})
	s := vm.server()
	s.vmetrics.Configure(vmetrics.Settings{Enabled: true, BaseURL: vm.srv.URL, LabelMap: vmetrics.LabelMap{Service: "svc"}})
	mux := http.NewServeMux()
	s.registerServerServiceRoutes(mux)
	get := func(name string) ServiceServers {
		t.Helper()
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/services/"+name+"/servers", nil))
		var out ServiceServers
		if err := json.Unmarshal(w.Body.Bytes(), &out); w.Code != 200 || err != nil {
			t.Fatalf("%d %s", w.Code, w.Body.String())
		}
		return out
	}
	if got := get("branch-web"); got.Total != 2 || !reflect.DeepEqual(got.Hosts, []string{"win-01", "win-02"}) {
		t.Errorf("branch-web %+v", got)
	}
	if got := get("orders-api"); got.Total != 0 || len(got.Hosts) != 0 {
		t.Errorf("orders-api %+v", got)
	}
	qs := vm.requestsTo("/api/v1/query_range")
	if len(qs) != 1 {
		t.Fatalf("%d aralık sorgusu, beklenen 1 (filo önbelleği ortak)", len(qs))
	}
	if q := qs[0].Values.Get("query"); !strings.Contains(q, "svc") || !strings.Contains(q, "host_name") {
		t.Errorf("sorgu %s", q)
	}
}

func TestServerServicesKeyInputs(t *testing.T) {
	src := &fakeHostSource{name: metricSourceCH}
	base := serverServicesKey(src, "", stackT0)
	for name, k := range map[string]string{
		"servis": serverServicesKey(src, "a", stackT0),
		"bitiş":  serverServicesKey(src, "", stackT0.Add(time.Hour)),
		"kaynak": serverServicesKey(&fakeHostSource{name: "vm"}, "", stackT0),
	} {
		if k == base {
			t.Errorf("%s anahtarda yok", name)
		}
	}
}

func TestLatestServiceAndSingleSeries(t *testing.T) {
	old, cur := minuteSer([]float64{1, 2}, "win-01"), minuteSer([]float64{1, 2, 3}, "branch-web")
	if got := latestService([]chstore.SpanMetricSeries{old, cur, minuteSer([]float64{1, 2, 3, 4}, "unknown")}); got != "branch-web" {
		t.Errorf("son ad %q", got)
	}
	one := singleSeries([]chstore.SpanMetricSeries{old, cur})
	if len(one) != 1 || len(one[0].Points) != 3 || one[0].Points[2].Value != 3 {
		t.Errorf("tek seri %+v", one)
	}
	if got := singleSeries(nil); got == nil || len(got) != 0 {
		t.Errorf("boş %+v", got)
	}
}

func names(rows []chstore.ServiceSummary) string { return metricOnlyNames(rows) }

func TestServerRows(t *testing.T) {
	all := []ServerService{{Service: "Branch-Web", Hosts: []string{"win-01"}, Envs: []string{"prep"}}, {Service: "win-02", Hosts: []string{"win-02"}}}
	for _, tc := range []struct {
		name string
		q    serverRowsQuery
		want string
	}{
		{"süzgeç yok", serverRowsQuery{}, "Branch-Web*,win-02*"},
		{"ad araması harf duyarsız", serverRowsQuery{Name: "branch"}, "Branch-Web*"},
		{"joker", serverRowsQuery{Name: "win*"}, "win-02*"},
		{"takım izin listesi", serverRowsQuery{ServiceIn: []string{"win-02"}, Filtered: true}, "win-02*"},
		{"ortam: bildirmeyen kalır", serverRowsQuery{Env: "prod"}, "win-02*"},
		{"cluster süzgeci", serverRowsQuery{Cluster: "c1"}, ""},
		{"span süzgeci", serverRowsQuery{Display: chstore.ServiceDisplayFilters{ErrorsOnly: true}}, ""},
		{"kıyas sırası", serverRowsQuery{NoServers: true}, ""},
	} {
		got := serverRows(all, tc.q)
		if names(got) != tc.want {
			t.Errorf("%s: %s, beklenen %s", tc.name, names(got), tc.want)
		}
		for _, r := range got {
			if !r.ServerOnly {
				t.Errorf("%s: %s serverOnly değil", tc.name, r.Name)
			}
		}
	}
}

// Bütün sayfalar gezilince her servis bir kez, sunucular sonda; toplam tutar.
func TestServerTailPagesCoverEveryRowOnce(t *testing.T) {
	mk := func(p string, n int) (out []chstore.ServiceSummary) {
		for i := range n {
			out = append(out, chstore.ServiceSummary{Name: fmt.Sprintf("%s%02d", p, i)})
		}
		return
	}
	for _, tc := range []struct{ spans, tail int }{{0, 3}, {4, 0}, {3, 1}, {5, 7}, {10, 12}, {10, 5}, {0, 0}} {
		spans, tail := mk("s", tc.spans), mk("w", tc.tail)
		const limit = 5
		var seen []chstore.ServiceSummary
		for off, more := 0, true; more; off += limit {
			if off > 100 {
				t.Fatalf("%+v: sayfalama bitmiyor", tc)
			}
			page := spans[min(off, len(spans)):min(off+limit, len(spans))]
			page, more = serverTailPage(page, off+limit < len(spans), len(spans), tail, off, limit)
			if len(page) > limit {
				t.Errorf("%+v: sayfa %d satır", tc, len(page))
			}
			seen = append(seen, page...)
		}
		if want := names(append(append([]chstore.ServiceSummary{}, spans...), tail...)); names(seen) != want {
			t.Errorf("%+v: %s, beklenen %s", tc, names(seen), want)
		}
	}
	// Ham yol (toplam bilinmiyor): kuyruk son sayfada bütün, sonrası boş.
	page, more := serverTailPage(mk("s", 2), false, -1, mk("w", 9), 5, 5)
	if len(page) != 11 || more {
		t.Errorf("ham yol %d %v", len(page), more)
	}
	if page, more = serverTailPage(nil, false, -1, mk("w", 9), 10, 5); len(page) != 0 || more {
		t.Errorf("ham yol sonrası %d %v", len(page), more)
	}
}

func TestRowsOutside(t *testing.T) {
	have := []chstore.ServiceSummary{{Name: "a"}}
	if got := rowsOutside(have, []chstore.ServiceSummary{{Name: "a"}, {Name: "b"}}); names(got) != "b" {
		t.Errorf("%s", names(got))
	}
}

func TestWithServerNames(t *testing.T) {
	servers := []string{"branch-web", "win-01"}
	for _, tc := range []struct {
		name, q string
		limit   int
		in      []string
		want    string
		total   int
	}{
		{"arama bulur", "WIN", 10, nil, "win-01", 1},
		{"span'li adla iki kez yok", "web", 10, []string{"branch-web"}, "branch-web", 1},
		{"boş sorgu: sonda", "", 10, []string{"orders-api"}, "orders-api,branch-web,win-01", 3},
		{"dolu sayfa: sığmayan toplama girer", "", 1, []string{"orders-api"}, "orders-api", 3},
		{"yer kadar, toplam tam", "", 2, []string{"orders-api"}, "orders-api,branch-web", 3},
	} {
		got, total := withServerNames(servers, tc.q, tc.limit, tc.in, len(tc.in), nil)
		if strings.Join(got, ",") != tc.want || total != tc.total {
			t.Errorf("%s: %v (%d)", tc.name, got, total)
		}
	}
}

// Span'li adlar sayfayı doldurunca da tam adı yazılan sunucu servisi bulunur;
// sayfa kesikken span'li tarafta zaten sayılmış ad iki kez sayılmaz.
func TestWithServerNamesFullPage(t *testing.T) {
	servers := []string{"branch", "branch-core", "branch-web"}
	page := []string{"branch-api", "branch-ui"}
	all := func() []string { return []string{"branch-api", "branch-ui", "branch-web", "branch-x"} }
	for _, tc := range []struct {
		name, q, want string
		total         int
	}{
		{"tam ad başta", "branch", "branch,branch-api", 6},
		{"harf duyarsız tam ad", "BRANCH", "branch,branch-api", 6},
		{"tam ad değil: sayfa aynen, toplam sayar", "branc", "branch-api,branch-ui", 6},
		{"span'li tarafta sayılmış tam ad", "branch-web", "branch-web,branch-api", 4},
	} {
		got, total := withServerNames(servers, tc.q, 2, page, 4, all)
		if strings.Join(got, ",") != tc.want || total != tc.total {
			t.Errorf("%s: %v (%d)", tc.name, got, total)
		}
	}
	if strings.Join(page, ",") != "branch-api,branch-ui" {
		t.Errorf("girdi değişti: %v", page)
	}
}

func TestServerReadCut(t *testing.T) {
	full := chstore.SpanMetricSeries{Points: make([]chstore.SpanMetricPoint, chstore.SpanMetricRowCap)}
	for _, tc := range []struct {
		name string
		recs []vmetrics.ResultRecord
		sets [][]chstore.SpanMetricSeries
		want bool
	}{
		{"tam", []vmetrics.ResultRecord{{Total: 1000}}, [][]chstore.SpanMetricSeries{{minuteSer([]float64{1}, "a", "b")}}, false},
		{"VM seri tavanı", []vmetrics.ResultRecord{{}, {Total: 1200, Truncated: true}}, nil, true},
		{"CH satır tavanı", nil, [][]chstore.SpanMetricSeries{{full}}, true},
	} {
		if got := serverReadCut(tc.recs, tc.sets); got != tc.want {
			t.Errorf("%s: %v", tc.name, got)
		}
	}
}

func TestUnmeasuredServers(t *testing.T) {
	rows := serverRows([]ServerService{{Service: "branch-web"}, {Service: "win-01"}, {Service: "win-02"}}, serverRowsQuery{})
	rank := map[string]serviceMetricRankEntry{"branch-web": {Requests: 12}, "win-01": {}}
	kept := unmeasuredServers(rows, rank)
	if names(kept) != "win-01*,win-02*" {
		t.Fatalf("kalan %s", names(kept))
	}
	// Ölçüsü olan ad istek sayan metrik-yalnız satır olur, sunucu işareti taşımaz.
	extra := servicesMetricOnlyRows(kept, rank, servicesMetricOnlyFilter{})
	if names(extra) != "branch-web*" || extra[0].ServerOnly {
		t.Errorf("ek %+v", extra)
	}
}

// slowServerVM — sunucu metriği olan, aralık sorgusu `gate` açılana kadar
// bekleyen sahte VM. rows: (servis, sunucu) çiftlerini döndürür.
func slowServerVM(t *testing.T, gate <-chan struct{}, rows func(q string) [][2]string) (*fakeVM, *Server) {
	t.Helper()
	resetHostSysPlans()
	vm := newFakeVM(t, func(path string, v url.Values) (int, string) {
		if strings.Contains(path, "__name__") {
			if strings.Contains(fmt.Sprint(v), "windows") {
				return 200, `{"status":"success","data":["windows_system_processor_queue_length"]}`
			}
			return 200, `{"status":"success","data":[]}`
		}
		if !strings.HasSuffix(path, "/query_range") || !strings.Contains(v.Get("query"), "windows_system_processor_queue_length") {
			return fakeVMDefault(path, v)
		}
		if gate != nil {
			<-gate
		}
		end, _ := strconv.ParseFloat(v.Get("end"), 64)
		var b strings.Builder
		for i, p := range rows(v.Get("query")) {
			if i > 0 {
				b.WriteByte(',')
			}
			fmt.Fprintf(&b, `{"metric":{"service_name":%q,"host_name":%q},"values":[[%d,"2"]]}`, p[0], p[1], int64(end)-60)
		}
		return 200, `{"status":"success","data":{"resultType":"matrix","result":[` + b.String() + `]}}`
	})
	return vm, vm.server()
}

func waitServers(t *testing.T, s *Server) []ServerService {
	t.Helper()
	for i := 0; i < 200; i++ {
		if got := s.serverServicesLive(); len(got) > 0 {
			return got
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("eşleme gelmedi")
	return nil
}

// Metrik deposu yavaşken ad araması ve liste beklemez; aynı okumayı paylaşan
// sekme isteği kısa sınırla düşmez.
func TestServerServicesLiveNeverWaits(t *testing.T) {
	defer resetHostSysPlans()
	gate := make(chan struct{})
	_, s := slowServerVM(t, gate, func(string) [][2]string { return [][2]string{{"branch-web", "win-01"}} })
	start := time.Now()
	for range 5 {
		if got := s.serverServicesLive(); got != nil {
			t.Fatalf("okuma bitmeden satır: %+v", got)
		}
	}
	if d := time.Since(start); d > time.Second {
		t.Fatalf("çağıran %s bekledi", d)
	}
	mux := http.NewServeMux()
	s.registerServerServiceRoutes(mux)
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/services/branch-web/servers", nil))
		done <- w
	}()
	time.Sleep(50 * time.Millisecond)
	close(gate)
	if w := <-done; w.Code != 200 || !strings.Contains(w.Body.String(), "win-01") {
		t.Errorf("sekme %d %s", w.Code, w.Body.String())
	}
	if got := waitServers(t, s); got[0].Service != "branch-web" {
		t.Errorf("%+v", got)
	}
}

// Geçmiş aralık o aralığın bitişiyle sorulur ve listeyi en çok serverPastWait tutar.
func TestServerServicesUntil(t *testing.T) {
	defer resetHostSysPlans()
	past := time.Now().Add(-48 * time.Hour)
	vm, s := slowServerVM(t, nil, func(string) [][2]string { return [][2]string{{"old-server", "win-09"}} })
	if got := s.serverServicesUntil(context.Background(), past); len(got) != 1 || got[0].Service != "old-server" {
		t.Fatalf("%+v", got)
	}
	qs := vm.requestsTo("/api/v1/query_range")
	end, _ := strconv.ParseFloat(qs[0].Values.Get("end"), 64)
	if d := past.Unix() - int64(end); d < -60 || d > 60 {
		t.Errorf("sorgunun bitişi aralığın bitişi değil: %d sn fark", d)
	}

	old := serverPastWait
	serverPastWait = 30 * time.Millisecond
	defer func() { serverPastWait = old }()
	gate := make(chan struct{})
	defer close(gate)
	_, s = slowServerVM(t, gate, func(string) [][2]string { return nil })
	start := time.Now()
	if got := s.serverServicesUntil(context.Background(), past); got != nil || time.Since(start) > time.Second {
		t.Errorf("%+v, %s", got, time.Since(start))
	}
}

// Filo okuması seri tavanında kesilince servisin listesi eksik olabilir: servise
// ayrıca sorulur, kesikliğin izi yanıtta kalmaz.
func TestGetServiceServersReadsCutFleetPerService(t *testing.T) {
	defer resetHostSysPlans()
	var fleet, own [][2]string
	for i := range hostsSeriesCap + 200 {
		svc := "other"
		if i%3 == 0 {
			svc = "branch-web"
			own = append(own, [2]string{svc, fmt.Sprintf("win-%04d", i)})
		}
		fleet = append(fleet, [2]string{svc, fmt.Sprintf("win-%04d", i)})
	}
	vm, s := slowServerVM(t, nil, func(q string) [][2]string {
		if strings.Contains(q, `"branch-web"`) {
			return own
		}
		return fleet
	})
	mux := http.NewServeMux()
	s.registerServerServiceRoutes(mux)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/services/branch-web/servers", nil))
	var out ServiceServers
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.Total != len(own) || len(out.Hosts) != serviceServersCap || out.More {
		t.Errorf("toplam %d, liste %d, more %v", out.Total, len(out.Hosts), out.More)
	}
	if n := len(vm.requestsTo("/api/v1/query_range")); n != 2 {
		t.Errorf("%d aralık sorgusu, beklenen 2", n)
	}
}
