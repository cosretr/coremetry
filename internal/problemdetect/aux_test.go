package problemdetect

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/entity"
	"github.com/cilcenk/coremetry/internal/ml"
	pc "github.com/cilcenk/coremetry/internal/problemcore"
	"github.com/cilcenk/coremetry/internal/problemcore/detect"
	"github.com/cilcenk/coremetry/internal/problemdetect/vmtest"
)

func auxSetup(t *testing.T, o Options, x vmtest.Extra, services ...vmtest.Service) (*vmtest.VM, *Detector) {
	t.Helper()
	vm, d := setup(t, o, services...)
	vm.Add(x)
	return vm, d
}

func db(caller, target string, f func(time.Time) vmtest.Minute) vmtest.Dep {
	return vmtest.Dep{Caller: caller, Target: target, Family: "db", At: f}
}

func dep(r Result, svc, measure, target string) *pc.Event {
	for i := range r.Events {
		if e := &r.Events[i]; e.Service == svc && e.Measure == measure && e.TargetRaw == target {
			return e
		}
	}
	return nil
}

func ofMeasure(r Result, measure string) *pc.Event {
	for i := range r.Events {
		if r.Events[i].Measure == measure {
			return &r.Events[i]
		}
	}
	return nil
}

// Bütün ölçüler açıkken de dakikada en çok 8 istek; sakin filoda olay yok.
func TestAuxBudgetAndQuietFleet(t *testing.T) {
	flat := func(v float64) func(time.Time) (float64, bool) {
		return func(time.Time) (float64, bool) { return v, true }
	}
	vm, d := auxSetup(t, Options{Thanos: &fakeThanos{}, Live: &fakeThanos{}}, vmtest.Extra{
		Deps: []vmtest.Dep{db("orders", "ordersdb", steady(500, 0.002, 7)),
			{Caller: "orders", Target: "pay.example", Family: "http", At: steady(200, 0.002, 8)},
			{Caller: "cart", Target: "order-events", Family: "messaging", At: steady(100, 0, 9)}},
		Lag: []vmtest.Gauge{{Service: "cart", Name: "order-events", At: flat(400)}}, Pool: []vmtest.Gauge{{Service: "orders", Name: "main", At: flat(0.4)}}},
		routed(http("orders", steady(600, 0.002, 1)), rota("/a", steady(600, 0.002, 1))), http("cart", steady(90, 0.01, 2)),
		routed(vmtest.Service{Name: "ledger", Family: "grpc", At: steady(400, 0.001, 4)}, rota("Ledger/Post", steady(400, 0.001, 4))))
	prev, learned := 0, 0
	var r Result
	for m := range 300 {
		r = tick(t, d, m)
		if n := vm.Requests() - prev; n > maxPerMinute || n > r.Coverage.Queries {
			t.Fatalf("dk %d: %d istek, rapor %d", m, n, r.Coverage.Queries)
		}
		prev = vm.Requests()
		if len(r.Events) > 0 || len(r.Coverage.Errors) > 0 || len(r.Coverage.Skipped) > 0 && m > 10 {
			t.Fatalf("dk %d: %+v %+v", m, r.Events, r.Coverage)
		}
		if c := r.Coverage; learned == 0 && m > 5 && c.PairsMeasured == 3 && c.PairsLearning == 0 && c.Learning == 0 {
			learned = m
		}
	}
	if learned == 0 {
		t.Errorf("çiftlerin öğrenmesi bitmedi: %+v", r.Coverage)
	}
	if c := r.Coverage; c.Pairs != 3 || c.Topics != 1 || c.TopicsLearning != 0 || c.Pools != 1 || len(c.Unmeasured) != 0 || c.ClustersMeasured != 2 {
		t.Errorf("%+v", c)
	}
	if rep := vm.Repeated(); len(rep) > 0 {
		t.Errorf("%d pencere yinelendi, ör. %s", len(rep), rep[0])
	}
	t.Logf("üç bağımlılık ailesi, lag, havuz: öğrenme %d. dakikada bitti", learned)
}

// warmPairs — çiftlerin tabanı ve oynaklığı tamamlanana dek.
func warmPairs(t *testing.T, d *Detector, limit int) {
	t.Helper()
	for m := range limit {
		r := tick(t, d, m)
		if len(r.Events) > 0 {
			t.Fatalf("dk %d: ısınırken olay %+v", m, r.Events[0])
		}
		if c := r.Coverage; m > 5 && c.PairsMeasured > 0 && c.PairsLearning == 0 {
			for m++; m < limit; m++ {
				tick(t, d, m)
			}
			return
		}
	}
	t.Fatalf("%d dakikada öğrenme bitmedi", limit)
}

func TestDependencyErrorAndSlowdown(t *testing.T) {
	const from, to = 100, 115
	fail := func(m *vmtest.Minute) { m.Failed = m.Load * 0.1 }
	slow := func(m *vmtest.Minute) { m.Ms *= 5 }
	_, d := auxSetup(t, Options{}, vmtest.Extra{Deps: []vmtest.Dep{
		db("orders", "ordersdb", fault(steady(500, 0.002, 7), from, to, fail)),
		db("orders", "stockdb", steady(500, 0.002, 8)),
		db("cart", "cartdb", fault(steady(300, 0.002, 9), from, to, slow)),
		{Caller: "cart", Target: "pay.example", Family: "http", At: fault(steady(300, 0.002, 10), from, to, slow)}}},
		http("orders", steady(600, 0.002, 1)))
	warmPairs(t, d, from-2)
	opened, closed := map[string]pc.Event{}, map[string]bool{}
	for m := from - 2; m < to+20; m++ {
		for _, e := range tick(t, d, m).Events {
			k := e.Service + "|" + e.Measure + "|" + e.TargetRaw
			switch e.State {
			case pc.StOpen:
				if _, ok := opened[k]; !ok {
					opened[k] = e
				}
			case pc.StClean:
				closed[k] = true
			default:
				t.Errorf("dk %d: %s %v", m, k, e.State)
			}
		}
	}
	want := []string{"orders|" + pc.MDepErr + "|ordersdb", "cart|" + pc.MDepLat + "|cartdb", "cart|" + pc.MDepLat + "|pay.example"}
	if len(opened) != len(want) {
		t.Fatalf("açılan %v", opened)
	}
	for _, k := range want {
		e, ok := opened[k]
		if !ok || !closed[k] || !e.Opens || e.Kind != "service" || e.Target != "" || e.Base <= 0 || e.Affected <= 0 {
			t.Errorf("%s: %+v, kapanış %v", k, e, closed[k])
		}
		if got := minuteOf(time.Unix(0, e.StartNs).UTC()); got != from {
			t.Errorf("%s: başlangıç %d", k, got)
		}
	}
}

// Operatör, 2027-01-01: bir HTTP hedefinde 5 dakikalık çağrı patlaması ve %60
// hata. Çağıranın girişi temiz olsa da hedefin adıyla olay açılır.
func TestHTTPTargetErrorBurst(t *testing.T) {
	const from, to = 100, 105
	burst := func(m *vmtest.Minute) { m.Load, m.Failed, m.Ms = 12_000, 7_200, m.Ms*20 }
	_, d := auxSetup(t, Options{}, vmtest.Extra{RareErrorType: true, Deps: []vmtest.Dep{
		{Caller: "orders", Target: "cards.example", Family: "http", At: fault(steady(180, 0, 7), from, to, burst)},
		{Caller: "orders", Target: "pay.example", Family: "http", At: steady(300, 0, 8)}}},
		http("orders", steady(600, 0.002, 1)))
	warmPairs(t, d, from)
	opened, closed := 0, 0
	for m := from; m < to+20; m++ {
		for _, e := range tick(t, d, m).Events {
			if e.TargetRaw != "cards.example" {
				t.Fatalf("dk %d: %+v", m, e)
			}
			if e.Measure != pc.MDepErr {
				continue
			}
			if e.State == pc.StOpen && opened == 0 {
				opened = m
				if !e.Opens || e.Service != "orders" {
					t.Errorf("%+v", e)
				}
			}
			if e.State == pc.StClean && closed == 0 {
				closed = m
			}
		}
	}
	if opened == 0 || opened > to || closed == 0 {
		t.Errorf("açılış %d, kapanış %d", opened, closed)
	}
	t.Logf("hata %d. dakikada başladı, olay %d açıldı, %d kapandı", from, opened, closed)
}

// Ölçülmüş ve temiz; biri eksikse bilinmiyor.
func TestMeasuredPairs(t *testing.T) {
	const end = 100
	base := steady(500, 0.002, 7)
	gap := func(m time.Time) vmtest.Minute { // son 5 dakikada yalnız 2 ölçüm
		x := base(m)
		i := minuteOf(m)
		x.Absent = i >= end-8 && i%3 != 0
		return x
	}
	x := vmtest.Extra{Deps: []vmtest.Dep{db("orders", "clean", base), db("orders", "small", steady(6, 0.002, 8)), db("orders", "gappy", gap),
		db("orders", "failing", fault(base, end-6, 500, func(m *vmtest.Minute) { m.Failed = m.Load * 0.1 })),
		db("orders", "slow", fault(base, end-6, 500, func(m *vmtest.Minute) { m.Ms *= 5 }))}}
	last := func(x vmtest.Extra) Result {
		_, d := auxSetup(t, Options{}, x, http("orders", steady(600, 0.002, 1)))
		var r Result
		for m := range end {
			r = tick(t, d, m)
		}
		return r
	}
	check := func(r Result, target string, err, slow bool) {
		t.Helper()
		e, ok := r.Measured[MeasuredKey{"orders", target, pc.ClsError}]
		s := r.Measured[MeasuredKey{"orders", target, pc.ClsSlow}]
		if !ok || e != err || s != slow {
			t.Errorf("%s: hata %v yavaşlık %v (%v)", target, e, s, ok)
		}
	}
	r := last(x)
	check(r, "clean", true, true)
	check(r, "small", false, false)
	check(r, "gappy", false, false)
	check(r, "failing", false, true)
	check(r, "slow", true, false)
	if r.Measured[MeasuredKey{"orders", "clean", pc.ClsUnavail}] || r.Measured[MeasuredKey{"orders", "yok", pc.ClsError}] {
		t.Error("ölçülmeyen sınıf ya da hedef temiz")
	}
	// error_type yoksa hata ölçülemez: 0 değil, olay da yok.
	x.NoErrorType = true
	r = last(x)
	check(r, "clean", false, true)
	check(r, "failing", false, true)
	if ofMeasure(r, pc.MDepErr) != nil || !strings.Contains(strings.Join(r.Coverage.Unmeasured, "; "), "bağımlılık hata oranı (db): error_type") {
		t.Errorf("%+v %v", r.Events, r.Coverage.Unmeasured)
	}
}

// Düşen bağımlılık sorgusu açık olayı ölçülemedi yapar, temiz de dedirtmez.
func TestDependencyFailureIsBlind(t *testing.T) {
	const from = 100
	vm, d := auxSetup(t, Options{}, vmtest.Extra{Deps: []vmtest.Dep{
		db("orders", "ordersdb", fault(steady(500, 0.002, 7), from, 500, func(m *vmtest.Minute) { m.Failed = m.Load * 0.1 })),
		db("orders", "stockdb", steady(500, 0.002, 8))}}, http("orders", steady(600, 0.002, 1)))
	warmPairs(t, d, from)
	for m := from; m < from+8; m++ {
		tick(t, d, m)
	}
	vm.Fail(func(q string) string {
		if strings.Contains(q, "db_client_operation") {
			return "422"
		}
		return ""
	})
	for m := from + 8; m < from+20; m++ {
		r := tick(t, d, m)
		if e := dep(r, "orders", pc.MDepErr, "ordersdb"); e == nil || e.State != pc.StBlind {
			t.Fatalf("dk %d: %+v", m, e)
		}
		if m > from+11 && r.Measured[MeasuredKey{"orders", "stockdb", pc.ClsError}] {
			t.Fatalf("dk %d: okunamayan çift temiz", m)
		}
		if r.Coverage.Measured != 1 {
			t.Fatalf("dk %d: servis ölçümü de durdu: %+v", m, r.Coverage)
		}
	}
}

// Servis başına 20 hedef; fazlası sayılır.
func TestTargetsAreCapped(t *testing.T) {
	var deps []vmtest.Dep
	for i := range 15 {
		f := steady(float64(100+i), 0, i)
		deps = append(deps, db("orders", fmt.Sprintf("db%02d", i), f), vmtest.Dep{Caller: "orders", Target: fmt.Sprintf("host%02d", i), Family: "http", At: f})
	}
	_, d := auxSetup(t, Options{}, vmtest.Extra{Deps: deps}, http("orders", steady(600, 0.002, 1)))
	var r Result
	for m := range 12 {
		r = tick(t, d, m)
	}
	if c := r.Coverage; c.Pairs != maxTargets || c.PairsDropped != 10 {
		t.Errorf("%+v", c)
	}
}

func TestLag(t *testing.T) {
	const from = 60
	// ramp — from'dan sonra dakikada step artar, top'ta durur.
	ramp := func(base, step, top float64) func(time.Time) (float64, bool) {
		return func(m time.Time) (float64, bool) {
			return min(top, base+step*max(0, float64(minuteOf(m)-from))), true
		}
	}
	_, d := auxSetup(t, Options{}, vmtest.Extra{Lag: []vmtest.Gauge{
		{Service: "cart", Name: "small", At: ramp(100, 100, 999)}, {Service: "cart", Name: "orders/v1", At: ramp(100, 400, 1e9)},
		{Service: "cart", Name: "high", At: ramp(5000, 0, 5000)}}}, http("cart", steady(600, 0.002, 1)))
	var open *pc.Event
	for m := range from + 30 {
		for _, e := range tick(t, d, m).Events {
			if e.Entity != "queue:cart/orders/v1" || e.Measure != pc.MLag || e.Kind != "queue" || e.Service != "cart" || !e.Opens || m < from+3 {
				t.Fatalf("dk %d: %+v", m, e)
			}
			open = &e
		}
	}
	if open == nil || open.State != pc.StOpen || open.Threshold != 1000 {
		t.Fatalf("%+v", open)
	}
	// Devralınan kimlik aynı olayda sürer.
	d.Reset()
	d.Adopt([]string{open.ID}, at(from+30))
	if r := tick(t, d, from+30); len(r.Events) != 1 || r.Events[0].ID != open.ID || r.Events[0].State != pc.StBlind {
		t.Errorf("%+v", r.Events)
	}
}

// Karar 10: lag serisi 10 dakika kesilir ve son lag > 0 ise açar; toplu iş
// tüketicisinde ve birikmesi olmayan konuda açmaz.
func TestLagCut(t *testing.T) {
	const from = 40
	cut := func(v float64) func(time.Time) (float64, bool) {
		return func(m time.Time) (float64, bool) { i := minuteOf(m); return v, i < from || i >= from+30 }
	}
	always := func(time.Time) (float64, bool) { return 10, true }
	x := vmtest.Extra{Lag: []vmtest.Gauge{{Service: "cart", Name: "a", At: cut(50)}, {Service: "cart", Name: "idle", At: cut(0)},
		{Service: "cart", Name: "b", At: always}, {Service: "invoice-batch", Name: "a", At: cut(50)}}}
	batch := func(s string) bool { return strings.HasSuffix(s, "-batch") }
	_, d := auxSetup(t, Options{IsBatch: batch}, x, http("cart", steady(600, 0.002, 1)))
	first, closed := 0, false
	for m := range from + 45 {
		r := tick(t, d, m)
		for _, e := range r.Events {
			if e.Measure != pc.MLagCut || e.Entity != "queue:cart/a" || !e.Opens || e.Peak != 50 {
				t.Fatalf("dk %d: %+v", m, e)
			}
			if first == 0 {
				first = m
			}
			closed = e.State == pc.StClean
		}
	}
	if first < from+10 || !closed {
		t.Errorf("açılış %d, kapanış %v", first, closed)
	}
	// Sorgu düşerse yokluk sayılmaz.
	vm, d := auxSetup(t, Options{}, vmtest.Extra{Lag: x.Lag[2:3]}, http("cart", steady(600, 0.002, 1)))
	for m := range 60 {
		if m == 10 {
			vm.Fail(func(q string) string {
				if strings.Contains(q, ml.KafkaLagMetric) {
					return "422"
				}
				return ""
			})
		}
		if r := tick(t, d, m); len(r.Events) != 0 {
			t.Fatalf("dk %d: %+v", m, r.Events)
		}
	}
}

func TestPool(t *testing.T) {
	const from = 20
	full := func(m time.Time) (float64, bool) {
		if i := minuteOf(m); i >= from && i < from+10 {
			return 0.95, true
		}
		return 0.5, true
	}
	_, d := auxSetup(t, Options{}, vmtest.Extra{Pool: []vmtest.Gauge{{Service: "orders", Name: "main", At: full}, {Service: "orders", Name: "aux", At: func(time.Time) (float64, bool) { return 0.6, true }}}},
		http("orders", steady(600, 0.002, 1)))
	open, clean := 0, 0
	for m := range from + 25 {
		if e := ofMeasure(tick(t, d, m), pc.MPool); e != nil {
			if e.Opens || e.Class != pc.ClsResource || e.Entity != "svc:orders" {
				t.Fatalf("%+v", e)
			}
			if open == 0 {
				open = m
			}
			if e.State == pc.StClean {
				clean = m
			}
		}
	}
	if open == 0 || clean == 0 {
		t.Errorf("açılış %d, kapanış %d", open, clean)
	}
	_, d = auxSetup(t, Options{}, vmtest.Extra{}, http("orders", steady(600, 0.002, 1)))
	var r Result
	for m := range 10 {
		r = tick(t, d, m)
	}
	if r.Coverage.Pools != 0 || ofMeasure(r, pc.MPool) != nil || !strings.Contains(strings.Join(r.Coverage.Unmeasured, "; "), "havuz doluluğu") {
		t.Errorf("%+v", r.Coverage)
	}
}

// ── Thanos ──

// fakeThanos — iki cluster (c1, c2) ve canlı dizin. Olgular dakikaya bağlıdır.
type fakeThanos struct {
	down  func(cluster string, m int) bool // web Deployment'ı hazır pod'suz
	kills func(cluster string, m int) []string
	crash func(cluster string, m int) int // o dakikadaki çökme (api-0)
	fail  func(cluster string, m int) bool
	empty bool // kube-state-metrics yok
	never bool // duran iş yükü son bir günde hiç hazır görülmedi
	ns    string
	mute  bool // dizindeki hiçbir "web" pod'u telemetri göndermiyor
	alone bool // namespace'te telemetri gönderen başka iş yükü yok

	calls chan string
}

func (f *fakeThanos) Clusters() []ml.ThanosCluster {
	return []ml.ThanosCluster{{ID: "c1", Name: "bir"}, {ID: "c2", Name: "iki", NamespaceFilter: "shop.*"}}
}

func (f *fakeThanos) ClusterViews(context.Context) ([]*entity.LiveView, bool) {
	var out []*entity.LiveView
	for _, c := range f.Clusters() {
		v := &entity.LiveView{ClusterID: c.ID}
		for _, app := range []string{"web", "api"} {
			for i := range 4 {
				p := entity.LivePod{Namespace: "shop", Name: fmt.Sprintf("%s-%d", app, i), Workload: entity.WorkloadID(c.ID, "shop", "Deployment", app)}
				if !f.alone && (app != "web" || !f.mute) {
					p.Services = []entity.LiveService{{Name: app + "-svc", Spans: 10}}
				}
				v.Pods = append(v.Pods, p)
			}
		}
		out = append(out, v)
	}
	return out, true
}

func (f *fakeThanos) Instant(_ context.Context, c, expr string, when time.Time) ([]ml.ThanosSample, error) {
	if f.calls != nil {
		f.calls <- c
	}
	if strings.Count(expr, "(") != strings.Count(expr, ")") || strings.Contains(expr, "{,") {
		return nil, errors.New("bozuk ifade: " + expr)
	}
	m := minuteOf(when) - 1 // pencerenin son dakikası
	if f.fail != nil && f.fail(c, m) {
		return nil, errors.New("bağlantı kesildi")
	}
	if f.empty {
		return nil, nil
	}
	row := func(w, label, name string, v float64) ml.ThanosSample {
		return ml.ThanosSample{Value: v, Labels: map[string]string{"w": w, "namespace": "shop", label: name, "container": "app"}}
	}
	killed := func(win int) map[string]float64 {
		out := map[string]float64{}
		for i := m - win + 1; i <= m && f.kills != nil; i++ {
			for _, p := range f.kills(c, i) {
				out[p]++
			}
		}
		return out
	}
	var out []ml.ThanosSample
	if strings.Contains(expr, `"w", "30"`) {
		for p, n := range killed(30) {
			out = append(out, row("30", "pod", p, n))
		}
		return out, nil
	}
	out = append(out, ml.ThanosSample{Value: 9, Labels: map[string]string{"w": armAny}})
	if f.down != nil && f.down(c, m) {
		rows := []ml.ThanosSample{row(armDep, "deployment", "web", 3)}
		if !f.never {
			rows = append(rows, row(armWas, "deployment", "web", 3))
		}
		for _, s := range rows {
			if f.ns != "" {
				s.Labels["namespace"] = f.ns
			}
			out = append(out, s)
		}
	}
	for p, n := range killed(2) {
		out = append(out, row(armOOM, "pod", p, n))
	}
	for w, win := range map[string]int{armCrash: 2, armCr15: 15} {
		n := 0
		for i := m - win + 1; i <= m && f.crash != nil; i++ {
			n += f.crash(c, i)
		}
		if n > 0 {
			out = append(out, row(w, "pod", "api-0", float64(n)))
		}
	}
	return out, nil
}

// runThanos — VM'siz tikler; dakika → olaylar.
func runThanos(t *testing.T, f *fakeThanos, to int, each func(m int, r Result)) {
	t.Helper()
	f.calls = make(chan string, 100)
	_, d := setup(t, Options{Thanos: f, Live: f}, http("orders", steady(600, 0.002, 1)))
	for m := range to {
		r := tick(t, d, m)
		tick(t, d, m) // aynı dakikada ikinci tik sormaz
		n := map[string]int{}
		for len(f.calls) > 0 {
			n[<-f.calls]++
		}
		if n["c1"] > 2 || n["c2"] > 2 {
			t.Fatalf("dk %d: cluster başına sorgu %v", m, n)
		}
		each(m, r)
	}
}

func in(m, from, to int) bool { return m >= from && m < to }

func TestWorkloadDown(t *testing.T) {
	const from, to = 20, 50
	f := &fakeThanos{down: func(c string, m int) bool { return c == "c1" && in(m, from, to) || c == "c2" && in(m, 20, 25) }}
	open, closed := 0, 0
	runThanos(t, f, 80, func(m int, r Result) {
		for _, e := range r.Events {
			if e.Entity != "wl:c1/shop/Deployment/web" || e.Measure != pc.MWorkloadDown || e.Class != pc.ClsUnavail || !e.Opens ||
				e.Kind != "workload" || e.Service != "web-svc" || e.Cluster != "c1" || e.Namespace != "shop" || e.Source != srcThanos {
				t.Fatalf("dk %d: %+v", m, e)
			}
			if open == 0 {
				open = m
				if got := minuteOf(time.Unix(0, e.StartNs)); got != from {
					t.Errorf("başlangıç %d", got)
				}
			}
			if e.State == pc.StClean {
				closed = m
			}
		}
	})
	// Tik m, m−3 dakikasını okur (2 dk veri payı).
	if !in(open, from+10, from+15) || !in(closed, to+10, to+15) {
		t.Errorf("açılış %d, kapanış %d", open, closed)
	}
}

// Motor ilk baktığında zaten duran iş yükü ve platform bileşeni açılmaz.
func TestWorkloadDownNotOpened(t *testing.T) {
	down := func(c string, _ int) bool { return c == "c1" }
	for name, f := range map[string]*fakeThanos{
		"hiç hazır görülmedi": {down: down, never: true},
		"platform":            {down: down, ns: "openshift-storage"},
	} {
		t.Run(name, func(t *testing.T) {
			runThanos(t, f, 40, func(m int, r Result) {
				if len(r.Events) > 0 {
					t.Fatalf("dk %d: %+v", m, r.Events)
				}
			})
		})
	}
}

// Telemetri göndermeyen namespace platformdur: olay yalnız kanıttır, tek başına
// Problem açmaz. Uygulama namespace'inde telemetrisiz iş yükü açar ama servisi yoktur.
func TestWorkloadReach(t *testing.T) {
	down := func(c string, m int) bool { return c == "c1" && m >= 5 }
	crash := func(c string, m int) int { return map[bool]int{true: 1}[c == "c1" && in(m, 20, 30)] }
	for name, c := range map[string]struct {
		f       *fakeThanos
		measure string
		opens   bool
		prio    string
	}{
		"platform, hazır pod yok": {&fakeThanos{down: down, alone: true}, pc.MWorkloadDown, false, ""},
		"platform, çökme":         {&fakeThanos{crash: crash, alone: true}, pc.MCrash, false, ""},
		"telemetrisiz uygulama":   {&fakeThanos{down: down, mute: true}, pc.MWorkloadDown, true, "P3"},
		"servis, yükü ölçülmüyor": {&fakeThanos{down: down}, pc.MWorkloadDown, true, "P2"},
	} {
		t.Run(name, func(t *testing.T) {
			seen := false
			runThanos(t, c.f, 45, func(m int, r Result) {
				for _, e := range r.Events {
					seen = true
					if e.Measure != c.measure || e.Opens != c.opens || (e.Service == "") != (c.f.mute || c.f.alone) {
						t.Fatalf("dk %d: %+v", m, e)
					}
					if prio, why := pc.Priority(nil, []*pc.Event{&e}); c.opens && prio != c.prio {
						t.Fatalf("dk %d: %s (%s)", m, prio, why)
					}
				}
			})
			if !seen {
				t.Error("olay kanıt olarak da görülmedi")
			}
		})
	}
}

func TestOOMAndCrash(t *testing.T) {
	f := &fakeThanos{
		kills: func(c string, m int) []string {
			switch {
			case c == "c1" && m == 20: // tek ölüm, 4 pod
				return []string{"web-0"}
			case c == "c2" && m == 20: // pod'ların yarısı
				return []string{"api-0", "api-1"}
			case c == "c2" && m == 30: // canlı dizinde olmayan pod: bağ uydurulmaz
				return []string{"web-9"}
			}
			return nil
		},
		crash: func(c string, m int) int {
			if c == "c1" && in(m, 20, 23) || c == "c2" && in(m, 20, 22) {
				return 1
			}
			return 0
		},
	}
	class, closed, lost := map[string]pc.Class{}, map[string]int{}, 0
	runThanos(t, f, 70, func(m int, r Result) {
		lost = max(lost, r.Coverage.PodsUnresolved)
		for _, e := range r.Events {
			k := e.Entity + "|" + e.Measure
			if _, again := closed[k]; again || !e.Opens {
				t.Fatalf("dk %d: %+v", m, e)
			}
			if class[k] = e.Class; e.State == pc.StClean {
				closed[k] = m
			}
		}
	})
	want := map[string]pc.Class{"wl:c1/shop/Deployment/web|" + pc.MOOM: pc.ClsResource, "wl:c2/shop/Deployment/api|" + pc.MOOM: pc.ClsError,
		"wl:c1/shop/Deployment/api|" + pc.MCrash: pc.ClsError}
	if fmt.Sprint(class) != fmt.Sprint(want) || lost != 1 {
		t.Fatalf("%v, bağlanamayan %d", class, lost)
	}
	for k, m := range closed {
		quiet := detect.OOMRule.Quiet
		if strings.HasSuffix(k, pc.MCrash) {
			quiet = detect.CrashRule.Quiet
		}
		if !in(m, 20+quiet, 20+quiet+8) {
			t.Errorf("%s: kapanış %d", k, m)
		}
	}
	if len(closed) != len(want) {
		t.Errorf("kapanan %v", closed)
	}
}

// Düşen cluster yalnız kendini ölçülemedi yapar.
func TestClusterFailureIsIsolated(t *testing.T) {
	const cutAt = 40
	f := &fakeThanos{down: func(_ string, m int) bool { return m >= 10 }, fail: func(c string, m int) bool { return c == "c2" && m >= cutAt }}
	runThanos(t, f, 70, func(m int, r Result) {
		if m < cutAt+5 {
			return
		}
		state := map[string]pc.EvState{}
		for _, e := range r.Events {
			state[e.Cluster] = e.State
		}
		if state["c1"] != pc.StOpen || state["c2"] != pc.StBlind || len(state) != 2 {
			t.Fatalf("dk %d: %v", m, state)
		}
		if len(r.Blind) != 1 || r.Blind[0] != (pc.Scope{Source: srcThanos, Cluster: "c2"}) || r.Coverage.ClustersMeasured != 1 || len(r.Coverage.BlindClusters) != 1 {
			t.Fatalf("dk %d: %+v %+v", m, r.Blind, r.Coverage)
		}
	})
	runThanos(t, &fakeThanos{empty: true}, 5, func(m int, r Result) {
		if r.Coverage.ClustersMeasured != 0 || len(r.Blind) != 2 {
			t.Fatalf("verisi olmayan cluster ölçülmüş sayıldı: %+v", r.Coverage)
		}
	})
}
