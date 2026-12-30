package problemdetect

// long_test.go — saatler ve günler süren arıza, tek seferlik VM hatası ve büyük
// filo: dedektörün kendi belleğinin kararı bozmadığı.

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	pc "github.com/cilcenk/coremetry/internal/problemcore"
	"github.com/cilcenk/coremetry/internal/problemdetect/vmtest"
)

func broke(rate float64) during { return func(m *vmtest.Minute) { m.Failed = m.Load * rate } }

// Süren arızanın kendi dakikaları oynaklık havuzuna girmez: olay saat
// dönümlerinde kapanıp yeni kimlikle açılmaz.
func TestOngoingFaultKeepsOneEvent(t *testing.T) {
	const from = 100
	_, d := auxSetup(t, Options{}, vmtest.Extra{Deps: []vmtest.Dep{db("cart", "cartdb", fault(steady(1500, 0.01, 6), from+40, 9999, broke(0.05)))}},
		http("busy", fault(steady(3000, 0.01, 1), from, 9999, broke(0.05))),
		http("mid", fault(steady(150, 0.01, 2), from, 9999, broke(0.06))),
		http("small", fault(steady(60, 0.03, 3), from, 9999, broke(0.09))))
	ids := map[string]string{}
	for m := range from + 400 {
		for _, e := range tick(t, d, m).Events {
			if e.Measure != pc.MErr && e.Measure != pc.MDepErr {
				t.Fatalf("dk %d: %+v", m, e)
			}
			k := e.Service + "|" + e.Measure
			if old := ids[k]; e.State != pc.StOpen || old != "" && old != e.ID {
				t.Fatalf("dk %d: %s arıza sürerken %v, %s → %s (gözlenen %.3f, eşik %.3f)", m, k, e.State, old, e.ID, e.Observed, e.Threshold)
			}
			ids[k] = e.ID
		}
	}
	if len(ids) != 4 {
		t.Errorf("açılan %v", ids)
	}
}

// Günlerce süren arıza kendi tabanı olmaz; bitince kapanır.
func TestFaultForDaysStaysOpen(t *testing.T) {
	const from, to = 100, 100 + 6*1440
	_, d := setup(t, Options{}, http("orders", fault(steady(600, 0.002, 1), from, to, func(m *vmtest.Minute) { m.Failed, m.Ms = m.Load*0.3, m.Ms*6 })))
	ids, closed := map[string]string{}, map[string]int{}
	for m := range to + 30 {
		r := tick(t, d, m)
		for _, e := range r.Events {
			if !e.Opens {
				continue
			}
			if old := ids[e.Measure]; old != "" && old != e.ID || m < to && e.State != pc.StOpen {
				t.Fatalf("dk %d (%.1f. gün): %s %v, taban %.4f gözlenen %.4f", m, float64(m-from)/1440, e.Measure, e.State, e.Base, e.Observed)
			}
			if ids[e.Measure] = e.ID; e.State == pc.StClean {
				closed[e.Measure] = m
			}
		}
		if m > from+20 && m < to && len(r.Events) < 2 {
			t.Fatalf("dk %d: süren olay düştü: %+v", m, r.Events)
		}
	}
	for _, k := range []string{pc.MErr, pc.MMedian} {
		if closed[k] == 0 || closed[k] > to+15 {
			t.Errorf("%s: kapanış %d", k, closed[k])
		}
	}
}

// error_type yalnız hatayla birlikte görünen etiket: arıza bir sonraki keşfi
// beklemeden ölçülür, öteki tabanlar silinmez.
func TestErrorLabelAppearsWithTheFault(t *testing.T) {
	const from = 200
	none := func(m *vmtest.Minute) { m.Failed = 0 }
	calls := func(salt int) func(time.Time) vmtest.Minute {
		return fault(fault(steady(500, 0, salt), -99999, from, none), from, 9999, broke(0.3))
	}
	_, d := auxSetup(t, Options{}, vmtest.Extra{RareErrorType: true, Deps: []vmtest.Dep{db("orders", "ordersdb", calls(7))},
		Lag: []vmtest.Gauge{{Service: "cart", Name: "x", At: func(time.Time) (float64, bool) { return 400, true }}}}, http("orders", steady(600, 0.002, 1)))
	open := 0
	for m := range from + 60 {
		r := tick(t, d, m)
		if e := ofMeasure(r, pc.MDepErr); e != nil && open == 0 {
			open = m
		}
		if m > 90 && m < from && (r.Measured[MeasuredKey{"orders", "ordersdb", pc.ClsError}] || !strings.Contains(strings.Join(r.Coverage.Unmeasured, "; "), "error_type")) {
			t.Fatalf("dk %d: etiketi görülmeyen ailede hata temiz sayıldı: %+v", m, r.Coverage)
		}
		if m > from && r.Coverage.TopicsLearning != 0 {
			t.Fatalf("dk %d: lag tabanı silindi", m)
		}
	}
	if open == 0 || open > from+10 {
		t.Errorf("arıza %d, açılış %d", from, open)
	}
	t.Logf("arıza %d, açılış %d", from, open)
}

// Eksik etiket cevabı bilinen etiketi yok saydırmaz.
func TestPartialLabelsKeepWhatIsKnown(t *testing.T) {
	vm, d := auxSetup(t, Options{}, vmtest.Extra{Deps: []vmtest.Dep{db("orders", "ordersdb", steady(500, 0.002, 7))}},
		routed(http("orders", steady(600, 0.002, 1)), rota("/a", steady(600, 0.002, 2))))
	for m := range 10 {
		tick(t, d, m)
	}
	vm.Fail(func(q string) string {
		if strings.HasPrefix(q, "/api/v1/labels") {
			return "partial"
		}
		return ""
	})
	for _, f := range d.fams {
		f.next = time.Time{}
	}
	for _, s := range d.sources() {
		s.next = time.Time{}
	}
	hours := len(d.hours)
	for m := 10; m < 40; m++ {
		tick(t, d, m)
	}
	f, dep := d.fams[0], d.deps[1]
	if f.next.IsZero() || dep.next.IsZero() || f.status == "" || f.route == "" || !dep.hasErr || dep.state != famPresent || hours == 0 {
		t.Errorf("%+v %+v", f, dep.source)
	}
}

// Yükü 0'a inen servis ölçülüyordur: VM 0 döndürdükçe olay açık kalır, istek
// geri gelince kapanır.
func TestZeroLoadIsMeasured(t *testing.T) {
	const from, to = 100, 400
	_, d := setup(t, Options{}, http("orders", fault(steady(600, 0.002, 1), from, to, func(m *vmtest.Minute) { m.Load, m.Failed = 0, 0 })))
	closed := 0
	for m := range to + 30 {
		e := find(tick(t, d, m), "orders", pc.MLoad)
		if m >= from+15 && m < to && (e == nil || e.State != pc.StOpen || e.Observed != 0 || e.Base < 400) {
			t.Fatalf("dk %d: %+v", m, e)
		}
		if e != nil && e.State == pc.StClean {
			closed = m
		}
	}
	if closed < to || closed > to+15 {
		t.Errorf("kapanış %d", closed)
	}
}

// Uzun süre ölçülemeyen olay sessizce düşmez, nedeniyle kapanır.
func TestLongBlindEventIsClosed(t *testing.T) {
	const from = 60
	_, d := setup(t, Options{}, http("orders", fault(fault(steady(600, 0.002, 1), from, 9999, broke(0.3)), from+20, 9999, func(m *vmtest.Minute) { m.Absent = true })))
	var last pc.Event
	for m := range from + 260 {
		if e := find(tick(t, d, m), "orders", pc.MErr); e != nil {
			last = *e
		}
	}
	if last.State != pc.StClosed || last.EndReason != pc.ReasonBlind || last.EndNs != last.LastNs {
		t.Errorf("%+v", last)
	}
}

// Günlerdir açık duran tek kayıt servisi tabansız bırakmaz.
func TestStandingRecordKeepsBaseline(t *testing.T) {
	const from = 100
	old := func(_ context.Context, _, to time.Time) ([]Incident, error) {
		return []Incident{{"orders", to.Add(-6 * 24 * time.Hour), to}}, nil
	}
	_, d := setup(t, Options{Incidents: old}, http("orders", fault(steady(600, 0.002, 1), from, 9999, func(m *vmtest.Minute) { m.Failed, m.Ms = m.Load*0.1, m.Ms*6 })))
	open := map[string]bool{}
	for m := range from + 20 {
		r := tick(t, d, m)
		for _, e := range r.Events {
			open[e.Measure] = open[e.Measure] || e.State == pc.StOpen && e.Opens
		}
		if r.Coverage.NoBaseline != 0 {
			t.Fatalf("dk %d: %+v", m, r.Coverage)
		}
	}
	if !open[pc.MErr] || !open[pc.MMedian] {
		t.Errorf("açılan %v", open)
	}
}

// Tek 422 ya da birkaç dakikalık VM kesintisi motoru kalıcı olarak yavaşlatmaz:
// öğrenme biter, rotalar okunur, sorgular yeniden birleşir.
func TestOneHeavyAnswerDoesNotLatch(t *testing.T) {
	flat := func(v float64) func(time.Time) (float64, bool) {
		return func(time.Time) (float64, bool) { return v, true }
	}
	lat := func(q string) bool { return strings.Contains(q, "histogram_quantile(") }
	any := func(q string) bool { return strings.Contains(q, "/query ") }
	for _, c := range []struct {
		name     string
		from, to int
		mode     string
		hit      func(q string) bool
	}{
		{"açılışta süre sorgusu", 5, 7, "422", lat},
		{"öğrendikten sonra süre sorgusu", 400, 401, "422", lat},
		{"dört dakika bütün sorgular", 30, 34, "422", any},
	} {
		t.Run(c.name, func(t *testing.T) {
			vm, d := auxSetup(t, Options{}, vmtest.Extra{
				Deps: []vmtest.Dep{db("orders", "ordersdb", steady(500, 0.002, 7)),
					{Caller: "orders", Target: "pay.example", Family: "http", At: steady(200, 0.002, 8)},
					{Caller: "cart", Target: "order-events", Family: "messaging", At: steady(100, 0.002, 9)}},
				Lag: []vmtest.Gauge{{Service: "cart", Name: "order-events", At: flat(400)}}, Pool: []vmtest.Gauge{{Service: "orders", Name: "main", At: flat(0.4)}}},
				routed(http("orders", steady(600, 0.002, 1)), rota("/a", steady(400, 0.002, 11))), http("cart", steady(90, 0.01, 2)),
				routed(vmtest.Service{Name: "ledger", Family: "grpc", At: steady(400, 0.001, 4)}, rota("Ledger/Post", steady(400, 0.001, 14))))
			prev, done := 0, 0
			var r Result
			for m := range 700 {
				vm.Fail(nil)
				if m >= c.from && m < c.to {
					vm.Fail(func(q string) string {
						if c.hit(q) {
							return c.mode
						}
						return ""
					})
				}
				r = tick(t, d, m)
				if n := vm.Requests() - prev; n > maxPerMinute {
					t.Fatalf("dk %d: %d istek", m, n)
				}
				prev = vm.Requests()
				if x := r.Coverage; m > c.to && done == 0 && m > 15 && x.Learning+x.PairsLearning+x.RoutesLearning == 0 && x.RoutesMeasured == 2 && x.PairsMeasured == 3 {
					done = m
				}
				if m > c.to+90 && (r.Coverage.RoutesMeasured != 2 || r.Coverage.Measured != 3) {
					t.Fatalf("dk %d: %+v", m, r.Coverage)
				}
			}
			if done == 0 || len(d.cuts) != 0 || d.splits.on(latKey, at(700)) || len(r.Coverage.Skipped) > 0 {
				t.Errorf("öğrenme %d, %v, %+v", done, d.cuts, r.Coverage)
			}
			t.Logf("öğrenme %d. dakikada tam", done)
		})
	}
}

// Bütün aileler sürekli ağırken de geçmişe ve rotalara her zaman yer kalır.
func TestSplitQueriesLeaveRoom(t *testing.T) {
	vm, d := auxSetup(t, Options{}, vmtest.Extra{
		Deps: []vmtest.Dep{db("orders", "ordersdb", steady(500, 0.002, 7)),
			{Caller: "orders", Target: "pay.example", Family: "http", At: fault(steady(200, 0.002, 8), 500, 9999, func(m *vmtest.Minute) { m.Ms *= 6 })},
			{Caller: "cart", Target: "order-events", Family: "messaging", At: steady(100, 0.002, 9)}}},
		routed(http("orders", steady(600, 0.002, 1)), rota("/a", steady(400, 0.002, 11))),
		routed(vmtest.Service{Name: "ledger", Family: "grpc", At: steady(400, 0.001, 4)}, rota("Ledger/Post", steady(400, 0.001, 14))))
	joint := func(q string) bool { // birden çok aile tek sorguda
		n := 0
		for _, m := range []string{"http_server_request", "rpc_server_duration", "http_client_request", "db_client_operation", "messaging_client"} {
			if strings.Contains(q, m) {
				n++
			}
		}
		return n > 1
	}
	vm.Fail(func(q string) string {
		if joint(q) {
			return "422"
		}
		return ""
	})
	var r Result
	open := ""
	services, pairs, routes := 0, 0, 0
	first := func(at *int, m int, ok bool) {
		if ok && *at == 0 && m > 60 {
			*at = m
		}
	}
	for m := range 1500 {
		r = tick(t, d, m)
		c := r.Coverage
		first(&services, m, c.Learning == 0)
		first(&pairs, m, c.PairsLearning == 0 && c.Pairs == 3)
		first(&routes, m, c.RoutesLearning == 0 && c.Routes == 2)
		if e := ofMeasure(r, pc.MDepLat); e != nil {
			if open != "" && open != e.ID || e.State == pc.StClean || e.State == pc.StClosed {
				t.Fatalf("dk %d: %+v", m, e)
			}
			open = e.ID
		}
		if m > 60 && c.RouteScanAgeSec > 1200 {
			t.Fatalf("dk %d: rotalar %d sn okunmadı", m, c.RouteScanAgeSec)
		}
	}
	t.Logf("servisler %d., çiftler %d., rotalar %d. dakikada öğrenildi; süre olayı %q", services, pairs, routes, open)
	if services == 0 || pairs == 0 || routes == 0 || open == "" {
		t.Errorf("öğrenme bitmedi: %+v", r.Coverage)
	}
}

func fleet(n int) []vmtest.Service {
	out := make([]vmtest.Service, n)
	for i := range out {
		out[i] = http(fmt.Sprintf("team%02d-svc%04d", i%40, i), func(time.Time) vmtest.Minute { return vmtest.Minute{Load: 100, Ms: 80} })
	}
	return out
}

func constant(load float64) func(time.Time) vmtest.Minute {
	return func(time.Time) vmtest.Minute { return vmtest.Minute{Load: load, Failed: load / 100, Ms: 80} }
}

// 1.300 servis × 9 hedef: süre servis gruplarına bölünür, hepsi okunur ve
// tavandan düşen çift tam sayılır.
func TestLargeFleetLatencyIsGrouped(t *testing.T) {
	services := fleet(1300)
	var deps []vmtest.Dep
	for i, s := range services {
		for j := range 9 {
			deps = append(deps, vmtest.Dep{Caller: s.Name, Target: fmt.Sprintf("host%d", j), Family: "http", At: constant(float64(20 + (i+j)%7))})
		}
	}
	vm, d := auxSetup(t, Options{}, vmtest.Extra{Deps: deps}, services...)
	vm.Fail(func(q string) string {
		if strings.Contains(q, "histogram_quantile(") && !strings.Contains(q, `service_name=~`) {
			t.Error("bütün filonun bağımlılık süresi tek sorguda istendi")
		}
		return ""
	})
	prev := 0
	var r Result
	for m := range 25 {
		r = tick(t, d, m)
		if n := vm.Requests() - prev; n > maxPerMinute {
			t.Fatalf("dk %d: %d istek", m, n)
		}
		prev = vm.Requests()
		if len(r.Coverage.Errors) > 0 {
			t.Fatalf("dk %d: %v", m, r.Coverage.Errors)
		}
	}
	read := map[string]bool{}
	for _, fr := range d.frames {
		for k := range fr.lat[0].m {
			read[k] = true
		}
	}
	missing := 0
	for k := range d.pairs {
		if !read[k] {
			missing++
		}
	}
	if missing > 0 || r.Coverage.Pairs != maxPairs || r.Coverage.PairsDropped != 1300*9-maxPairs {
		t.Errorf("süresi okunmayan %d, %+v", missing, r.Coverage)
	}
	t.Logf("%d grup", d.latCycle)
}

// Havuz tavanı yoğun çifti dışarıda bırakmaz: HTTP aileleri önce gelse de
// izlenen DB çiftlerinin oynaklığı tutulur.
func TestBusyPairsGetPools(t *testing.T) {
	services := fleet(1300)
	var deps []vmtest.Dep
	for i, s := range services {
		for j := range 4 {
			deps = append(deps, vmtest.Dep{Caller: s.Name, Target: fmt.Sprintf("host%d", j), Family: "http", At: constant(float64(20 + j))})
		}
		deps = append(deps, db(s.Name, fmt.Sprintf("db%d", i%9), constant(500)))
	}
	_, d := auxSetup(t, Options{}, vmtest.Extra{Deps: deps}, services...)
	var r Result
	for m := range 30 {
		r = tick(t, d, m)
	}
	if c := r.Coverage; c.Pairs != maxPairs || c.PairsDropped != 1300*5-maxPairs {
		t.Errorf("izlenen %d, düşen %d", c.Pairs, c.PairsDropped)
	}
	tracked, pooled := 0, 0
	for k, f := range d.pairs {
		if f.f.ID == "db" {
			tracked++
			if len(d.pools[seriesKey{f.id, k}]) > 0 {
				pooled++
			}
		}
	}
	if tracked != 1300 || pooled != tracked || d.depSeries > 2*maxPairs {
		t.Errorf("izlenen %d, havuzlu %d, seri %d", tracked, pooled, d.depSeries)
	}
}

// Saatlik bucket sorgusu ağır gelirse servis gruplarına bölünür: taban oluşur.
func TestHeavyHourIsSplit(t *testing.T) {
	services := []vmtest.Service{}
	for i := range 40 {
		services = append(services, http(fmt.Sprintf("svc-%c%c", 'a'+i%20, 'a'+i/20), steady(600, 0.002, i)))
	}
	vm, d := setup(t, Options{}, services...)
	vm.Fail(func(q string) string {
		if strings.Contains(q, "_bucket") && strings.Contains(q, "[3600s]") && strings.Count(q, "service_name=~") < 2 {
			return "422"
		}
		return ""
	})
	var r Result
	for m := range 200 {
		r = tick(t, d, m)
		if m > 5 && r.Coverage.Measured != 40 {
			t.Fatalf("dk %d: dakikalık ölçüm de düştü: %+v", m, r.Coverage)
		}
	}
	if b := d.baseline(seriesKey{0, "svc-aa"}, d.hour*hourSec); !b.respOK || r.Coverage.Learning != 0 {
		t.Errorf("%+v %+v", b, r.Coverage)
	}
	if len(d.cuts["süre:http"]) != 0 {
		t.Error("saatlik ağırlık dakikalık sorguyu da böldü")
	}
}

// Devralınan rota olayı, rota öğrenmesi 180 dakikadan uzun sürse de düşmez.
func TestAdoptedRouteWaitsForLearning(t *testing.T) {
	services := []vmtest.Service{
		routed(http("orders", steady(600, 0.002, 1)), rota("/a", fault(steady(400, 0.002, 11), -30, 9999, broke(0.2)))),
		routed(vmtest.Service{Name: "ledger", Family: "grpc", At: steady(400, 0.001, 4)}, rota("Ledger/Post", steady(400, 0.001, 14)))}
	vm, d := auxSetup(t, Options{}, vmtest.Extra{Deps: []vmtest.Dep{db("orders", "ordersdb", steady(500, 0.002, 7)),
		{Caller: "orders", Target: "pay.example", Family: "http", At: steady(200, 0.002, 8)}}}, services...)
	vm.Fail(func(q string) string { // rota geçmişi geç okunur
		if strings.Contains(q, "http_route") && strings.Contains(q, "[300s] offset") && d.first > 0 && len(d.slots[d.epID(0)]) < 60 && d.hour*hourSec < t0.Unix()+3*hourSec {
			return "422"
		}
		return ""
	})
	id := fmt.Sprintf("endpoint:orders/a|%s|%d", pc.MErr, t0.Add(-30*time.Minute).Unix()/60)
	d.Adopt([]string{id}, at(0))
	learned, open := 0, false
	for m := range 700 {
		r := tick(t, d, m)
		l := onEndpoint(r)
		if len(l) != 1 || l[0].ID != id || l[0].State == pc.StClean || l[0].State == pc.StClosed {
			t.Fatalf("dk %d: %+v %+v", m, l, r.Coverage)
		}
		if open = l[0].State == pc.StOpen; open && learned == 0 {
			learned = m
		}
	}
	if learned < blindMax || !open {
		t.Errorf("yeniden ölçüm %d, açık %v", learned, open)
	}
	t.Logf("yeniden ölçüm %d", learned)
}
