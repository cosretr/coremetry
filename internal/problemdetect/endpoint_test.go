package problemdetect

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	pc "github.com/cilcenk/coremetry/internal/problemcore"
	"github.com/cilcenk/coremetry/internal/problemdetect/vmtest"
)

func routed(s vmtest.Service, routes ...vmtest.Route) vmtest.Service {
	s.Routes = routes
	return s
}

func rota(name string, f func(time.Time) vmtest.Minute) vmtest.Route {
	return vmtest.Route{Name: name, At: f}
}

func failing(m *vmtest.Minute) { m.Failed = m.Load * 0.2 }

func onEndpoint(r Result) (out []pc.Event) {
	for _, e := range r.Events {
		if e.Kind == "endpoint" {
			out = append(out, e)
		}
	}
	return out
}

// Kabul (b): bütün işler açıkken dakikada en çok 8 VM isteği; tam tarama 5
// dakikada bir; servis işleri rota yüzünden atlanmaz; sakin filoda olay yok.
func TestEndpointBudgetAndCadence(t *testing.T) {
	flat := func(v float64) func(time.Time) (float64, bool) {
		return func(time.Time) (float64, bool) { return v, true }
	}
	vm, d := auxSetup(t, Options{}, vmtest.Extra{
		Deps: []vmtest.Dep{db("orders", "ordersdb", steady(500, 0.002, 7)),
			{Caller: "orders", Target: "pay.example", Family: "http", At: steady(200, 0.002, 8)},
			{Caller: "cart", Target: "order-events", Family: "messaging", At: steady(100, 0, 9)}},
		Lag: []vmtest.Gauge{{Service: "cart", Name: "order-events", At: flat(400)}}, Pool: []vmtest.Gauge{{Service: "orders", Name: "main", At: flat(0.4)}}},
		routed(http("orders", steady(600, 0.002, 1)), rota("/a", steady(400, 0.002, 11)), rota("/b", steady(200, 0.002, 12))),
		routed(http("cart", steady(90, 0.01, 2)), rota("/c", steady(90, 0.01, 13))),
		routed(vmtest.Service{Name: "ledger", Family: "grpc", At: steady(400, 0.001, 4)}, rota("Ledger/Post", steady(400, 0.001, 14))))
	prev, learned, serviceLearned := 0, 0, 0
	var r Result
	for m := range 480 {
		r = tick(t, d, m)
		c := r.Coverage
		if n := vm.Requests() - prev; n > maxPerMinute || n > c.Queries {
			t.Fatalf("dk %d: %d istek, rapor %d", m, n, c.Queries)
		}
		prev = vm.Requests()
		if len(r.Events) > 0 || len(c.Errors) > 0 || len(c.Skipped) > 0 && m > 10 {
			t.Fatalf("dk %d: %+v %+v", m, r.Events, c)
		}
		if m > 5 && c.Measured != 3 {
			t.Fatalf("dk %d: servis işi atlandı: %+v", m, c)
		}
		if m > 15 && (c.RouteScanAgeSec == 0 || c.RouteScanAgeSec > 8*minuteSec || c.RoutesMeasured != 4 || c.Routes != 4) {
			t.Fatalf("dk %d: %+v", m, c)
		}
		if serviceLearned == 0 && m > 5 && c.Learning == 0 {
			serviceLearned = m
		}
		if learned == 0 && m > 15 && c.RoutesLearning == 0 {
			learned = m
		}
		// İlk saat dönümünden sonra gelecek saatin tabanı hep hazırdır.
		if learned > 0 && m > learned+60 && c.RoutesLearning > 0 {
			t.Fatalf("dk %d: öğrenilen rota unutuldu: %+v", m, c)
		}
	}
	if learned == 0 || serviceLearned == 0 || len(r.Coverage.Unmeasured) != 0 {
		t.Errorf("rota öğrenmesi %d, servis öğrenmesi %d, %+v", learned, serviceLearned, r.Coverage)
	}
	if rep := vm.Repeated(); len(rep) > 0 {
		t.Errorf("%d pencere yinelendi, ör. %s", len(rep), rep[0])
	}
	t.Logf("servisler %d., rotalar %d. dakikada öğrenildi", serviceLearned, learned)
}

// warmRoutes — rotaların tabanı ve oynaklığı to'ya dek tamamlanır.
func warmRoutes(t *testing.T, d *Detector, to int) {
	t.Helper()
	var r Result
	for m := range to {
		if r = tick(t, d, m); len(r.Events) > 0 {
			t.Fatalf("dk %d: ısınırken olay %+v", m, r.Events[0])
		}
	}
	if c := r.Coverage; c.RoutesLearning != 0 || c.RoutesMeasured == 0 {
		t.Fatalf("öğrenme bitmedi: %+v", c)
	}
}

// Kabul (c): yalnız bir rotası bozulan serviste rota olayı doğar ve kapanır;
// payı küçük rota açmaz.
func TestEndpointOpensAndCloses(t *testing.T) {
	const from, to = 90, 115
	slow := func(m *vmtest.Minute) { m.Ms *= 8 }
	_, d := setup(t, Options{},
		routed(http("orders", steady(3000, 0.002, 1)),
			rota("/pay", fault(steady(300, 0.002, 11), from, to, failing)),
			rota("/slow", fault(steady(300, 0.002, 12), from, to, slow)),
			rota("/rare", fault(steady(20, 0.002, 13), from, to, failing)), // yükün %1'inden az
			rota("/ok", steady(2000, 0.002, 14))))
	warmRoutes(t, d, from)
	opened, closed := map[string]int{}, map[string]int{}
	for m := from; m < to+30; m++ {
		for _, e := range tick(t, d, m).Events {
			k := e.Entity + "|" + e.Measure
			if e.Kind != "endpoint" || e.Service != "orders" || !e.Opens || e.Base <= 0 || e.State == pc.StBlind {
				t.Fatalf("dk %d: %+v", m, e)
			}
			if _, ok := opened[k]; !ok {
				opened[k] = m
			}
			if e.State == pc.StClean {
				closed[k] = m
			}
		}
	}
	for _, k := range []string{"endpoint:orders/pay|" + pc.MErr, "endpoint:orders/slow|" + pc.MMedian, "endpoint:orders/slow|" + pc.MP90} {
		if m, ok := opened[k]; !ok || m > from+12 || closed[k] == 0 {
			t.Errorf("%s: açılış %d (%v), kapanış %d", k, m, ok, closed[k])
		}
	}
	if len(opened) != 3 {
		t.Errorf("açılan %v", opened)
	}
	t.Logf("arıza %d; açılış %v, kapanış %v", from, opened, closed)
}

// Kabul (d): dar okumaya girmeyen rota o dakika örnek değildir; açık olayı
// okunamayan rota ölçülemedi olur, kapanmaz.
func TestEndpointUnreadIsNotClean(t *testing.T) {
	const from = 90
	vm, d := setup(t, Options{},
		routed(http("orders", steady(3000, 0.002, 1)), rota("/pay", fault(steady(300, 0.002, 11), from, 500, failing)), rota("/ok", steady(2000, 0.002, 14))))
	warmRoutes(t, d, from)
	for m := from; m < from+20; m++ {
		tick(t, d, m)
	}
	unread := 0
	for _, fr := range d.frames {
		cell := fr.rt[d.epID(0)]
		if _, ok := cell.m[pairKey("orders", "/pay")]; !ok {
			t.Error("olayı açık rota okunmadı")
		}
		if _, ok := cell.m[pairKey("orders", "/ok")]; !ok {
			unread++
		}
	}
	if unread == 0 {
		t.Error("sakin rota her dakika okunuyor")
	}
	vm.Fail(func(q string) string {
		if strings.Contains(q, "http_route") {
			return "422"
		}
		return ""
	})
	for m := from + 20; m < from+40; m++ {
		r := tick(t, d, m)
		l := onEndpoint(r)
		if len(l) != 1 || l[0].State != pc.StBlind || l[0].Entity != "endpoint:orders/pay" {
			t.Fatalf("dk %d: %+v", m, l)
		}
		if r.Coverage.Measured != 1 {
			t.Fatalf("dk %d: servis ölçümü de durdu: %+v", m, r.Coverage)
		}
		if m > from+27 && r.Coverage.RoutesMeasured != 0 {
			t.Fatalf("dk %d: okunmayan rota ölçülmüş sayıldı", m)
		}
	}
	vm.Fail(nil)
	open := false
	for m := from + 40; m < from+75; m++ {
		for _, e := range onEndpoint(tick(t, d, m)) {
			open = e.State == pc.StOpen
		}
	}
	if !open {
		t.Error("sorgu düzelince olay sürmedi")
	}
}

// Kabul (e): servis başına 10, toplam 2.000 rota; fazlası sayılır.
func TestEndpointCaps(t *testing.T) {
	var services []vmtest.Service
	for i := range 210 {
		s := http(fmt.Sprintf("svc-%03d", i), steady(600, 0, i))
		for j := range 12 {
			s.Routes = append(s.Routes, rota(fmt.Sprintf("/r%02d", j), steady(float64(20+j), 0, i+j)))
		}
		services = append(services, s)
	}
	_, d := setup(t, Options{}, services...)
	var r Result
	for m := range 12 {
		r = tick(t, d, m)
	}
	if c := r.Coverage; c.Routes != 210*12 || len(d.ep.routes) != maxRoutes || c.RoutesDropped != 210*12-maxRoutes {
		t.Errorf("izlenen %d, %+v", len(d.ep.routes), c)
	}
	if _, ok := d.ep.routes["endpoint:svc-000/r00"]; ok {
		t.Error("en seyrek rota tavana takılmadı")
	}
}

// Kabul (e): özel karakterli rota dar okumada kaçışlıdır, sorgu sınırı aşmaz.
func TestEndpointNarrowEscapes(t *testing.T) {
	const from = 90
	odd := []string{`/a.b/{id}`, `/x|y`, `/q"uote`, `/back\slash`, `GET /v(1)+`}
	routes := []vmtest.Route{rota("/aXb/{id}", steady(100, 0.002, 30))}
	for i, name := range odd {
		routes = append(routes, rota(name, fault(steady(300, 0.002, 11+i), from, 500, failing)))
	}
	_, d := setup(t, Options{}, routed(http("orders", steady(3000, 0.002, 1)), routes...))
	warmRoutes(t, d, from)
	got := map[string]bool{}
	narrow := 0
	for m := from; m < from+16; m++ {
		r := tick(t, d, m)
		narrow = max(narrow, r.Coverage.RoutesNarrow)
		if len(r.Coverage.Errors) > 0 {
			t.Fatalf("dk %d: %v", m, r.Coverage.Errors)
		}
		for _, e := range onEndpoint(r) {
			got[e.Entity] = e.State == pc.StOpen
		}
	}
	for _, name := range odd {
		if !got[EndpointID("orders", name)] {
			t.Errorf("%s açılmadı: %v", name, got)
		}
	}
	if narrow != len(odd) {
		t.Errorf("dar kümede en çok %d rota", narrow)
	}
	f := d.fams[0]
	var many []route
	for i := range 500 {
		many = append(many, route{"orders", fmt.Sprintf("/r.%d", i), 0})
	}
	if q := strings.Join(f.narrowArms(many), " or "); len(q) < maxQueryLen {
		t.Fatal("sınama sorgusu kısa")
	}
	for _, x := range many {
		d.ep.routes[EndpointID(x.svc, x.name)] = x
	}
	r := &run{d: d, now: at(from + 16), end: d.ep.scanned + minuteSec}
	d.eps[svcKey("orders", pc.MErr)] = &episode{open: true}
	if r.narrowJob(d.newFrame()); d.ep.narrow == 0 || d.ep.narrowLeft == 0 {
		t.Errorf("sığan %d, sığmayan %d", d.ep.narrow, d.ep.narrowLeft)
	}
}

// Lider devri: rota adında "|" olsa da olay aynı kimlikle sürer.
func TestEndpointAdopt(t *testing.T) {
	const from = 90
	_, d := setup(t, Options{},
		routed(http("orders", steady(3000, 0.002, 1)), rota("/x|y@z", fault(steady(300, 0.002, 11), from, 500, failing)), rota("/ok", steady(2000, 0.002, 14))))
	warmRoutes(t, d, from)
	var l []pc.Event
	for m := from; m < from+15; m++ {
		l = onEndpoint(tick(t, d, m))
	}
	if len(l) != 1 {
		t.Fatalf("%+v", l)
	}
	id := l[0].ID
	d.Reset()
	d.Adopt([]string{id}, at(from+15))
	states := map[pc.EvState]bool{}
	for m := from + 15; m < from+15+90; m++ {
		l = onEndpoint(tick(t, d, m))
		if len(l) != 1 || l[0].ID != id || l[0].Service != "orders" {
			t.Fatalf("dk %d: %+v", m, l)
		}
		states[l[0].State] = true
	}
	if !states[pc.StBlind] || l[0].State != pc.StOpen || states[pc.StClean] {
		t.Errorf("durumlar %v", states)
	}
}

// Rota etiketi olmayan aile ölçülemez; rota sorgusu da atılmaz.
func TestEndpointWithoutLabel(t *testing.T) {
	_, d := setup(t, Options{}, http("orders", steady(600, 0.002, 1)))
	var r Result
	for m := range 12 {
		r = tick(t, d, m)
	}
	if c := r.Coverage; !slices.Contains(c.Unmeasured, "endpoint (http): rota etiketi yok") || c.Routes != 0 || c.RouteScanAgeSec != 0 {
		t.Errorf("%+v", c)
	}
}

func TestEndpointID(t *testing.T) {
	for _, c := range [][3]string{{"orders", "/pay", "endpoint:orders/pay"}, {"orders", "GET /pay", "endpoint:orders GET /pay"}, {"ledger", "Ledger/Post", "endpoint:ledger Ledger/Post"}} {
		id := EndpointID(c[0], c[1])
		svc, name, ok := splitEndpoint(id)
		if id != c[2] || svc != c[0] || name != c[1] || !ok {
			t.Errorf("%v: %q %q %q %v", c, id, svc, name, ok)
		}
	}
	for _, id := range []string{"svc:orders", "endpoint:", "endpoint:/pay", "endpoint:orders"} {
		if _, _, ok := splitEndpoint(id); ok {
			t.Error(id)
		}
	}
}
