package problemengine

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/entity"
	pc "github.com/cilcenk/coremetry/internal/problemcore"
	"github.com/cilcenk/coremetry/internal/problemdetect"
	"github.com/cilcenk/coremetry/internal/problemdetect/vmtest"
)

var _ Detector = (*problemdetect.Detector)(nil)
var _ adopter = (*problemdetect.Detector)(nil)

type fakeDet struct {
	ticks, resets int
	res           problemdetect.Result
	err           error
	boom          bool
	adopted       []string
}

func (f *fakeDet) Tick(context.Context, time.Time) (problemdetect.Result, error) {
	f.ticks++
	if f.boom {
		panic("boom")
	}
	return f.res, f.err
}
func (f *fakeDet) Reset()                          { f.resets++ }
func (f *fakeDet) Adopt(ids []string, _ time.Time) { f.adopted = ids }

func detectLegacy(t *testing.T) {
	t.Helper()
	t.Cleanup(chstore.SetProblemEngineForTest(chstore.ProblemEngineSetting{Mode: "shadow", Detect: "legacy"}))
}

func detectOwn(t *testing.T) {
	t.Helper()
	t.Cleanup(chstore.SetProblemEngineForTest(chstore.ProblemEngineSetting{Mode: "shadow", Detect: "own"}))
}

func ownErr(svc string, state pc.EvState, start, last time.Time) pc.Event {
	return pc.Event{ID: "svc:" + svc + "|error_rate|1", Entity: "svc:" + svc, Kind: "service", Service: svc, Measure: pc.MErr, Source: srcVM,
		Class: pc.ClsError, Opens: true, State: state, StartNs: start.UnixNano(), LastNs: last.UnixNano(), Base: 0.002, Observed: 0.2, Threshold: 0.012, Affected: 200, Failed: 200, Load: 200}
}

// Açıkça legacy seçilmişse, kapalıyken ve lider değilken dedektör hiç koşmaz.
func TestDetectorIdleUnlessOwn(t *testing.T) {
	for _, c := range []struct {
		set  chstore.ProblemEngineSetting
		lead bool
	}{
		{chstore.ProblemEngineSetting{Mode: "shadow", Detect: "legacy"}, true},
		{chstore.ProblemEngineSetting{Mode: "off", Detect: "own"}, true},
		{chstore.ProblemEngineSetting{Mode: "shadow", Detect: "own"}, false},
	} {
		restore := chstore.SetProblemEngineForTest(c.set)
		vm, client, stop := vmtest.New(vmtest.Service{Name: "orders", Family: "http", At: model(100, 0, 80, 0, 0, nil), Routes: []vmtest.Route{{Name: "/pay", At: model(100, 0, 80, 0, 0, nil)}}})
		f := &fake{}
		l := leader(c.lead)
		e := New(f, nil, f, &l)
		th := &countThanos{}
		e.SetDetector(problemdetect.New(problemdetect.Options{VM: client, Thanos: th}))
		for m := range 10 {
			if err := e.Tick(context.Background(), at(m)); err != nil {
				t.Fatal(err)
			}
		}
		if n := vm.Requests(); n != 0 {
			t.Errorf("%+v: %d VM isteği", c, n)
		}
		if n := th.n.Load(); n != 0 {
			t.Errorf("%+v: %d Thanos isteği", c, n)
		}
		if len(f.reports) > 0 && (f.reports[0].Detect != "legacy" || f.reports[0].Coverage != nil) {
			t.Errorf("%+v: rapor %q %+v", c, f.reports[0].Detect, f.reports[0].Coverage)
		}
		stop()
		restore()
	}
}

// own iken eski motorun yalnız iki ailesi okunmaz.
func TestOwnReplacesOnlyOwnedFamilies(t *testing.T) {
	detectOwn(t)
	rt := errRate("rt", "cart", at(-5), at(0))
	rt.Detector = "svc_response_time"
	other := errRate("op", "search", at(-5), at(0))
	other.Detector = "op_error_rate"
	f := &fake{ml: []chstore.MLEvent{errRate("old", "orders", at(-5), at(0)), rt, other}}
	e := New(f, nil, f, lead())
	det := &fakeDet{res: problemdetect.Result{Events: []pc.Event{ownErr("ledger", pc.StOpen, at(-5), at(0))},
		Coverage: chstore.ProblemEngineCoverage{Services: 1, Measured: 1, Queries: 4}}}
	e.SetDetector(det)
	run(t, e, f, 0, 0)
	got := map[string]bool{}
	for _, r := range e.term.st.Evs {
		got[r.Entity] = true
	}
	if got["svc:orders"] || got["svc:cart"] || !got["svc:ledger"] {
		t.Errorf("olaylar %v", got)
	}
	last := f.reports[len(f.reports)-1]
	if last.Detect != "own" || last.Coverage == nil || last.Coverage.Queries != 4 || last.Unmapped["ml:svc_error_rate"] != 0 {
		t.Errorf("rapor %q %+v %v", last.Detect, last.Coverage, last.Unmapped)
	}
	// Yalnız sorgu sayısı ve süre değişince rapor yeniden yazılmaz.
	n := len(f.reports)
	a := last
	b := last
	c := *last.Coverage
	c.Queries, c.DurationMs = 7, 99
	b.Coverage = &c
	x, _ := reportSum(a)
	y, _ := reportSum(b)
	if x != y || b.Coverage.Queries != 7 || n == 0 {
		t.Error("sorgu sayısı içerik sayıldı")
	}
}

// Anahtar iki yönde de döner: dedektör sıfırlanır, önceki kaynağın Problemi
// asılı kalmaz.
func TestSourceSwitchClosesOldEvents(t *testing.T) {
	detectLegacy(t)
	f := &fake{ml: []chstore.MLEvent{errRate("old", "orders", at(-5), at(0))}}
	e := New(f, nil, f, lead())
	det := &fakeDet{}
	e.SetDetector(det)
	run(t, e, f, 0, 5)
	if ps := actives(e); len(ps) != 1 || ps[0].Root.Entity != "svc:orders" {
		t.Fatalf("eski kaynak: %+v", ps)
	}
	back := chstore.SetProblemEngineForTest(chstore.ProblemEngineSetting{Mode: "shadow", Detect: "own"})
	run(t, e, f, 6, 20)
	if det.resets != 1 || det.ticks != 15 {
		t.Errorf("sıfırlama %d, tik %d", det.resets, det.ticks)
	}
	if ps := actives(e); len(ps) != 0 {
		t.Fatalf("eski kaynağın Problemi asılı: %+v", ps[0])
	}
	found := false
	for _, r := range e.term.st.Evs {
		found = found || r.EndReason == reasonSwitched
	}
	if !found {
		t.Error("kapanış nedeni yok")
	}
	det.res.Events = []pc.Event{ownErr("cart", pc.StOpen, at(20), at(21))}
	run(t, e, f, 21, 25)
	if ps := actives(e); len(ps) != 1 || ps[0].Root.Entity != "svc:cart" {
		t.Fatalf("own: %+v", ps)
	}
	back() // own → legacy
	f.ml = nil
	run(t, e, f, 26, 40)
	if ps := actives(e); len(ps) != 0 || det.resets != 2 {
		t.Errorf("own kaynağın Problemi asılı: %d, sıfırlama %d", len(ps), det.resets)
	}
	// Kip kapanınca bellek atılır.
	defer chstore.SetProblemEngineModeForTest(chstore.ProblemEngineOff)()
	if err := e.Tick(context.Background(), at(41)); err != nil || e.term != nil || det.resets != 3 {
		t.Errorf("kapalı: %v, sıfırlama %d", err, det.resets)
	}
}

// İki kaynak da aynı arızayı görüyorsa Problem kapanıp yeniden açılmaz.
func TestSourceSwitchKeepsSeenFault(t *testing.T) {
	detectLegacy(t)
	f := &fake{ml: []chstore.MLEvent{errRate("old", "orders", at(-5), at(0))}}
	e := New(f, nil, f, lead())
	det := &fakeDet{res: problemdetect.Result{Events: []pc.Event{ownErr("orders", pc.StOpen, at(-4), at(6))}}}
	e.SetDetector(det)
	run(t, e, f, 0, 5)
	id := actives(e)[0].ID
	detectOwn(t)
	run(t, e, f, 6, 25)
	if ps := actives(e); len(ps) != 1 || ps[0].ID != id {
		t.Errorf("%+v", ps)
	}
}

// Dedektörün hatası ya da paniği tiki düşürmez, açık Problem kapanmaz.
func TestDetectorFailureKeepsTick(t *testing.T) {
	detectOwn(t)
	f := &fake{}
	e := New(f, nil, f, lead())
	det := &fakeDet{res: problemdetect.Result{Events: []pc.Event{ownErr("orders", pc.StOpen, at(-5), at(0))}}}
	e.SetDetector(det)
	run(t, e, f, 0, 5)
	det.res, det.err = problemdetect.Result{}, errors.New("düştü")
	run(t, e, f, 6, 20)
	det.boom = true
	run(t, e, f, 21, 30)
	if ps := actives(e); len(ps) != 1 {
		t.Fatalf("%d Problem", len(ps))
	}
	if det.resets == 0 || len(det.adopted) == 0 {
		t.Errorf("panikten sonra bellek atılmadı (%d) ya da olaylar geri alınmadı (%v)", det.resets, det.adopted)
	}
	last := f.reports[len(f.reports)-1]
	if last.Coverage == nil || len(last.Coverage.Errors) == 0 {
		t.Errorf("hata raporda yok: %+v", last.Coverage)
	}
}

func TestOwnedDetector(t *testing.T) {
	for name, want := range map[string]bool{"svc_error_rate": true, "svc_response_time": true, "op_error_rate": false, "metric_kafka_lag": false, "svc_breadth": false,
		"dependency_error_rate": true, "dependency_latency": true, "svc_downstream_error": true, "metric_kafka": true, "pod_oom": true,
		"endpoint_impact": true, "endpoint_tail": false, "op_latency": false, "pod_cpu_throttle": false, "pod_mem_leak": false, "metric_pool": false} {
		if ownedDetector(name) != want {
			t.Error(name)
		}
	}
}

// ── gerçek istemci, gerçek dedektör, gerçek çekirdek ──

func model(load, rate, ms float64, from, to int, broken func(*vmtest.Minute)) func(time.Time) vmtest.Minute {
	return func(m time.Time) vmtest.Minute {
		// Dakikaya bağlı küçük oynama.
		k := 1 + 0.04*float64(m.Unix()/60%7-3)/3
		x := vmtest.Minute{Load: load * k, Failed: load * rate, Ms: ms * k}
		if i := int(m.Sub(t0).Minutes()); broken != nil && i >= from && i < to {
			broken(&x)
		}
		return x
	}
}

func fleet(from, to int) []vmtest.Service {
	slow := func(m *vmtest.Minute) { m.Ms *= 8 }
	fail := func(m *vmtest.Minute) { m.Failed = m.Load * 0.15 }
	svc := func(name string, at func(time.Time) vmtest.Minute) vmtest.Service {
		return vmtest.Service{Name: name, Family: "http", At: at}
	}
	return []vmtest.Service{
		svc("web", model(900, 0.002, 60, from, to, fail)),
		svc("orders", model(600, 0.002, 80, from, to, fail)),
		svc("ledger", model(500, 0.002, 40, from, to, func(m *vmtest.Minute) { fail(m); slow(m) })),
		svc("search", model(3000, 0.002, 30, 0, 0, nil)),
		svc("nightly-batch", model(200, 0.002, 50, from, to, func(m *vmtest.Minute) { m.Load *= 6; m.Failed *= 6 })),
	}
}

func ownEngine(t *testing.T, services []vmtest.Service) (*Engine, *fake, *vmtest.VM, *problemdetect.Detector) {
	t.Helper()
	detectOwn(t)
	vm, client, stop := vmtest.New(services...)
	t.Cleanup(stop)
	f := &fake{rels: []entity.Relation{calls("svc:web", "svc:orders"), calls("svc:orders", "svc:ledger"), calls("svc:web", "svc:search")}}
	e := New(f, nil, f, lead())
	d := problemdetect.New(problemdetect.Options{VM: client, IsBatch: func(s string) bool { return strings.HasSuffix(s, "-batch") }})
	e.SetDetector(d)
	return e, f, vm, d
}

func TestOwnEndToEnd(t *testing.T) {
	const from, to = 60, 85
	e, f, vm, _ := ownEngine(t, fleet(from, to))
	ids := map[string]string{}
	prev := 0
	for m := range 130 {
		run(t, e, f, m, m)
		if n := vm.Requests() - prev; n > 8 {
			t.Fatalf("dk %d: %d VM isteği", m, n)
		}
		prev = vm.Requests()
		for _, p := range actives(e) {
			if p.Status == "open" {
				ids[p.ID] = p.Root.Entity
			}
		}
		if m < from && len(ids) > 0 {
			t.Fatalf("dk %d: sakin filoda Problem %v", m, ids)
		}
		if m == to {
			if ps := actives(e); len(ps) != 1 || ps[0].Root.Entity != "svc:ledger" || ps[0].Status != "open" {
				t.Fatalf("dk %d: %+v", m, ps)
			}
		}
	}
	if len(ids) != 1 {
		t.Errorf("tek arıza %d Problem açtı: %v", len(ids), ids)
	}
	if ps := actives(e); len(ps) != 0 {
		t.Errorf("düzelen arıza açık kaldı: %+v", ps[0])
	}
	last := f.reports[len(f.reports)-1]
	if last.Detect != "own" || last.Coverage == nil || last.Coverage.Measured != 5 {
		t.Errorf("rapor %+v", last.Coverage)
	}
	if raw, err := json.Marshal(last); err != nil || len(raw) > chstore.ProblemEngineBlobMax {
		t.Errorf("rapor %d bayt, %v", len(raw), err)
	}
}

// Sorgular düşünce açık Problem ne kapanır ne düzelir.
func TestOwnQueryFailureKeepsProblem(t *testing.T) {
	e, f, vm, _ := ownEngine(t, fleet(60, 75))
	run(t, e, f, 0, 73)
	if len(actives(e)) != 1 {
		t.Fatalf("%d Problem", len(actives(e)))
	}
	id := actives(e)[0].ID
	vm.Fail(func(string) string { return "422" })
	run(t, e, f, 74, 140) // arıza bu arada düzeldi ama ölçülemiyor
	if ps := actives(e); len(ps) != 1 || ps[0].ID != id {
		t.Fatalf("ölçülemezken kapandı: %+v", ps)
	}
	if c := f.reports[len(f.reports)-1].Coverage; c.Measured != 0 || len(c.Backoff) == 0 {
		t.Errorf("%+v", c)
	}
}

// Yeni lider aynı Problemi sürdürür; öğrenirken kapatmaz, sonra ölçüp kapatır.
func TestOwnLeaderHandover(t *testing.T) {
	services := fleet(60, 100)
	e, f, _, _ := ownEngine(t, services)
	run(t, e, f, 0, 80)
	if len(actives(e)) != 1 {
		t.Fatalf("%d Problem", len(actives(e)))
	}
	id := actives(e)[0].ID

	vm2, client, stop := vmtest.New(services...)
	defer stop()
	e2 := New(f, nil, f, lead())
	e2.SetDetector(problemdetect.New(problemdetect.Options{VM: client, IsBatch: func(s string) bool { return strings.HasSuffix(s, "-batch") }}))
	for m := 81; m < 99; m++ {
		run(t, e2, f, m, m)
		ps := actives(e2)
		if len(ps) != 1 || ps[0].ID != id {
			t.Fatalf("dk %d: %+v", m, ps)
		}
		if strings.Contains(ps[0].Title, "%0'") || strings.Contains(ps[0].Title, "0 ms") {
			t.Fatalf("dk %d: ölçülmemiş değer başlıkta: %s", m, ps[0].Title)
		}
	}
	run(t, e2, f, 99, 160)
	if ps := actives(e2); len(ps) != 0 {
		t.Errorf("düzelen arıza açık kaldı: %+v", ps[0])
	}
	if vm2.Requests() == 0 {
		t.Error("yeni lider okumadı")
	}
}

type resolvedDays struct {
	*fake
	full int // bu çağrıda satır tavanı dolar; 0 = hiç
	n    int
	from []time.Time
}

func (r *resolvedDays) ResolvedProblemsBetween(_ context.Context, from, to time.Time) ([]chstore.Problem, error) {
	r.n++
	r.from = append(r.from, from)
	if r.n == r.full {
		return make([]chstore.Problem, resolvedLimit), nil
	}
	end := to.UnixNano() - 1
	mk := func(svc, sev string, v float64) chstore.Problem {
		return chstore.Problem{ID: svc, Service: svc, Severity: sev, RuleID: "r", Metric: "error_rate", Status: "resolved", Value: v, Threshold: 1, StartedAt: from.UnixNano(), ResolvedAt: &end}
	}
	other := mk("ledger", "critical", 9)
	other.Metric = "exception.fatal_infrastructure" // istek ölçüsü değil: tabanı bozmaz
	return []chstore.Problem{mk("orders", "critical", 9), mk("search", "info", 1), mk("", "critical", 9), other}, nil
}

func TestPastIncidents(t *testing.T) {
	f := &fake{open: []chstore.Problem{{ID: "o", Service: "cart", Severity: "critical", RuleID: "r", Metric: "p90_ms", Status: "open", Value: 9, Threshold: 1, StartedAt: at(-300).UnixNano()}}}
	r := &resolvedDays{fake: f}
	got, err := PastIncidents(r)(context.Background(), at(0).Add(-3*day), at(0))
	if err != nil || len(got) != 4 || r.n != 3 {
		t.Fatalf("%d arıza, %d okuma, %v", len(got), r.n, err)
	}
	if got[0].Service != "orders" || !got[0].From.Equal(r.from[0]) || got[3].Service != "cart" || !got[3].To.Equal(at(0)) {
		t.Errorf("%+v", got)
	}
	if got, err := PastIncidents(&resolvedDays{fake: f, full: 2})(context.Background(), at(0).Add(-3*day), at(0)); err == nil || got != nil {
		t.Errorf("kesik liste kullanıldı: %d, %v", len(got), err)
	}
}

func TestSpoilsBaseline(t *testing.T) {
	for _, c := range []struct {
		rule, metric string
		want         bool
	}{
		{"r", "error_rate", true}, {"r", "http_p99_ms", false}, {"r", "p99_ms", true}, {"r", "p90_ms", true},
		{chstore.MLGroupRulePrefix + "x", "ml_group_signals", true}, {chstore.MLGroupRulePrefix + "x", chstore.MLGroupLagPatternMetric, false},
		{"exception-storm", "exception_storm", false}, {"r", "exception.shared_dependency", false}, {"r", "log_query", false}, {"r", "watcher", false},
		{"db-capacity", "db.capacity", false}, {"self-ingest-stall", "x", false}, {"monitor:1", "uptime", false}, {"r", "kafka_lag_max", false},
	} {
		if got := spoilsBaseline(chstore.Problem{RuleID: c.rule, Metric: c.metric}); got != c.want {
			t.Errorf("%s %s: %v", c.rule, c.metric, got)
		}
	}
}

// Kaynak anahtarı dönünce rapor 5 dakikalık kapıyı beklemez.
func TestSourceSwitchIsReportedAtOnce(t *testing.T) {
	detectLegacy(t)
	f := &fake{}
	e := New(f, nil, f, lead())
	e.SetDetector(quietDetector{})
	run(t, e, f, 0, 1)
	back := chstore.SetProblemEngineForTest(chstore.ProblemEngineSetting{Mode: "shadow", Detect: "own"})
	defer back()
	run(t, e, f, 2, 2)
	if r := f.reports[len(f.reports)-1]; len(f.reports) != 2 || r.Detect != chstore.ProblemEngineDetectOwn {
		t.Fatalf("%d rapor, son kaynak %q", len(f.reports), r.Detect)
	}
}

type quietDetector struct{}

func (quietDetector) Tick(context.Context, time.Time) (problemdetect.Result, error) {
	return problemdetect.Result{}, nil
}
func (quietDetector) Reset() {}
