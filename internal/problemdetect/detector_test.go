package problemdetect

import (
	"cmp"
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/ml"
	pc "github.com/cilcenk/coremetry/internal/problemcore"
	"github.com/cilcenk/coremetry/internal/problemdetect/vmtest"
	"github.com/cilcenk/coremetry/internal/vmetrics"
)

var _ VM = (*vmetrics.Service)(nil)

// t0 — çarşamba 10:05: son 7 günde beş hafta içi gün var.
var t0 = time.Date(2026, 1, 14, 10, 5, 20, 0, time.UTC)

func at(min int) time.Time { return t0.Add(time.Duration(min) * time.Minute) }

// minuteOf — tikin okuduğu dakikaya göre: t0'dan bu yana dakika.
func minuteOf(m time.Time) int { return int(m.Sub(t0.Truncate(time.Minute)).Minutes()) }

// wobble — tekrarlanabilir küçük oynama, −1..1.
func wobble(m time.Time, salt int) float64 {
	x := uint64(m.Unix()/60)*2654435761 + uint64(salt)*40503
	x ^= x >> 13
	x *= 0x9E3779B97F4A7C15
	return float64(x>>40)/float64(1<<23) - 1
}

// steady — dakikada load istek, rate hata, 80 ms medyan.
func steady(load, rate float64, salt int) func(time.Time) vmtest.Minute {
	return func(m time.Time) vmtest.Minute {
		l := load * (1 + 0.05*wobble(m, salt))
		return vmtest.Minute{Load: l, Failed: l * rate * (1 + 0.3*wobble(m, salt+1)), Ms: 80 * (1 + 0.03*wobble(m, salt+2))}
	}
}

type during func(m *vmtest.Minute)

// fault — [from, to) dakikalarında base'i bozar.
func fault(base func(time.Time) vmtest.Minute, from, to int, f during) func(time.Time) vmtest.Minute {
	return func(m time.Time) vmtest.Minute {
		x := base(m)
		if i := minuteOf(m); i >= from && i < to {
			f(&x)
		}
		return x
	}
}

func http(name string, f func(time.Time) vmtest.Minute) vmtest.Service {
	return vmtest.Service{Name: name, Family: "http", At: f}
}

func setup(t *testing.T, o Options, services ...vmtest.Service) (*vmtest.VM, *Detector) {
	t.Helper()
	vm, client, stop := vmtest.New(services...)
	t.Cleanup(stop)
	o.VM = client
	return vm, New(o)
}

func tick(t *testing.T, d *Detector, min int) Result {
	t.Helper()
	r, err := d.Tick(context.Background(), at(min))
	if err != nil {
		t.Fatalf("dk %d: %v", min, err)
	}
	return r
}

// warm — taban ve oynaklık tamamlanana dek; dönen: sonraki dakika.
func warm(t *testing.T, d *Detector, limit int) int {
	t.Helper()
	for m := range limit {
		r := tick(t, d, m)
		c := r.Coverage
		if len(c.Errors) > 0 {
			t.Fatalf("dk %d: %v", m, c.Errors)
		}
		if m > 5 && c.Measured > 0 && c.Learning == 0 {
			return m + 1
		}
	}
	t.Fatalf("%d dakikada öğrenme bitmedi", limit)
	return 0
}

func find(r Result, svc, measure string) *pc.Event {
	for i := range r.Events {
		if r.Events[i].Service == svc && r.Events[i].Measure == measure {
			return &r.Events[i]
		}
	}
	return nil
}

// Dakikada en çok 8 HTTP isteği (soğuk açılış dahil), aynı pencere iki kez
// sorulmaz, sakin filoda olay yok.
func TestBudgetAndQuietFleet(t *testing.T) {
	vm, d := setup(t, Options{},
		http("orders", steady(600, 0.002, 1)), http("cart", steady(90, 0.01, 2)), http("search", steady(3000, 0, 3)),
		vmtest.Service{Name: "ledger", Family: "grpc", At: steady(400, 0.001, 4)})
	prev, learned := 0, 0
	for m := range 120 {
		r := tick(t, d, m)
		n := vm.Requests() - prev
		prev = vm.Requests()
		if n > maxPerMinute || r.Coverage.Queries > maxPerMinute || n > r.Coverage.Queries {
			t.Fatalf("dk %d: %d istek, rapor %d", m, n, r.Coverage.Queries)
		}
		for _, e := range r.Events {
			t.Errorf("dk %d: sakin filoda olay %s %s", m, e.ID, e.Measure)
		}
		if len(r.Coverage.Errors) > 0 || len(r.Coverage.Skipped) > 0 && m > 3 {
			t.Fatalf("dk %d: %+v", m, r.Coverage)
		}
		if learned == 0 && m > 5 && r.Coverage.Learning == 0 {
			learned = m
		}
		if m > 5 && (r.Coverage.Measured != 4 || r.Coverage.Services != 4) {
			t.Fatalf("dk %d: %+v", m, r.Coverage)
		}
		if again := tick(t, d, m); len(again.Events) > 0 { // aynı dakikada ikinci tik
			t.Errorf("dk %d: ikinci tikte olay", m)
		}
		if vm.Requests()-prev+n > maxPerMinute {
			t.Fatalf("dk %d: ikinci tikle birlikte %d istek", m, vm.Requests()-prev+n)
		}
		prev = vm.Requests()
	}
	if learned == 0 || learned > 45 {
		t.Errorf("öğrenme %d. dakikada bitti", learned)
	}
	t.Logf("öğrenme %d. dakikada bitti, toplam %d istek", learned, vm.Requests())
	if rep := vm.Repeated(); len(rep) > 0 {
		t.Errorf("%d pencere yinelendi, ör. %s", len(rep), rep[0])
	}
}

func TestErrorAndSlowdownOpenAndClose(t *testing.T) {
	from := 60
	_, d := setup(t, Options{},
		http("orders", fault(steady(600, 0.002, 1), from, from+15, func(m *vmtest.Minute) { m.Failed = m.Load * 0.08 })),
		http("cart", fault(steady(300, 0.002, 2), from, from+15, func(m *vmtest.Minute) { m.Ms *= 6 })),
		http("search", steady(3000, 0.002, 3)))
	if m := warm(t, d, from); m > from-5 {
		t.Fatalf("öğrenme geç bitti: %d", m)
	}
	first, closed := map[string]int{}, map[string]int{}
	d2 := map[string]pc.Event{}
	for m := from - 2; m < from+45; m++ {
		for _, e := range tick(t, d, m).Events {
			k := e.Service + "|" + e.Measure
			switch e.State {
			case pc.StOpen:
				if _, ok := first[k]; !ok {
					first[k], d2[k] = m, e
				}
			case pc.StClean:
				closed[k] = m
			default:
				t.Errorf("dk %d: %s %v", m, k, e.State)
			}
		}
	}
	for k := range first {
		if strings.HasPrefix(k, "search") || k == "orders|"+pc.MMedian || k == "cart|"+pc.MErr {
			t.Errorf("yanlış olay %s", k)
		}
	}
	start := t0.Truncate(time.Minute).Add(time.Duration(from) * time.Minute).UnixNano()
	for k, base := range map[string]float64{"orders|" + pc.MErr: 0.002, "cart|" + pc.MMedian: 80} {
		e, ok := d2[k]
		if !ok || closed[k] == 0 {
			t.Fatalf("%s: açılış %v, kapanış %d", k, ok, closed[k])
		}
		if e.StartNs != start || e.Source != srcVM || e.Entity != "svc:"+e.Service || !e.Opens || e.Affected <= 0 {
			t.Errorf("%s: %+v", k, e)
		}
		if e.Base < base*0.8 || e.Base > base*1.2 || e.Observed < 1.5*base {
			t.Errorf("%s: taban %v gözlenen %v", k, e.Base, e.Observed)
		}
		if first[k] > from+7 || closed[k] > from+15+12 {
			t.Errorf("%s: açılış %d kapanış %d", k, first[k], closed[k])
		}
		if e.ID != fmt.Sprintf("svc:%s|%d", k, start/minuteNs) {
			t.Errorf("kimlik %s", e.ID)
		}
	}
}

// 422 ve zaman aşımı: açık olay ölçülemedi olur, yalnız o iş bekler, üstteki
// aile düşünce alttaki aileye geçilmez.
func TestQueryFailureIsBlind(t *testing.T) {
	from := 60
	vm, d := setup(t, Options{},
		http("orders", fault(steady(600, 0.002, 1), from, 200, func(m *vmtest.Minute) { m.Ms *= 6 })),
		// Aynı servisin gRPC serisi de var: HTTP düşünce onunla yargılanmamalı.
		vmtest.Service{Name: "orders", Family: "grpc", At: steady(600, 0.002, 5)})
	warm(t, d, from)
	open := ""
	for m := from - 2; m < from+8; m++ {
		if e := find(tick(t, d, m), "orders", pc.MMedian); e != nil && e.State == pc.StOpen {
			open = e.ID
		}
	}
	if open == "" {
		t.Fatal("olay açılmadı")
	}
	vm.Fail(func(q string) string {
		if strings.Contains(q, "http_server_request_duration_seconds_bucket") {
			return "422"
		}
		return ""
	})
	for m := from + 8; m < from+40; m++ {
		r := tick(t, d, m)
		e := find(r, "orders", pc.MMedian)
		if e == nil || e.State != pc.StBlind || e.ID != open {
			t.Fatalf("dk %d: %+v", m, e)
		}
		if r.Coverage.Measured != 0 {
			t.Fatalf("dk %d: üst aile düşmüşken ölçüldü: %+v", m, r.Coverage)
		}
		for _, b := range r.Coverage.Backoff {
			if !strings.Contains(b, "http") || strings.Contains(b, "hata") {
				t.Errorf("dk %d: bekleyen %q", m, b)
			}
		}
	}
	vm.Fail(nil)
	seen := false
	for m := from + 40; m < from+110 && !seen; m++ {
		e := find(tick(t, d, m), "orders", pc.MMedian)
		if e == nil || e.State == pc.StClean || e.ID != open {
			t.Fatalf("dk %d: %+v", m, e)
		}
		seen = e.State == pc.StOpen
	}
	if !seen {
		t.Error("bekleme bitince ölçüm dönmedi")
	}
}

func TestPartialAnswerIsNotMeasured(t *testing.T) {
	vm, d := setup(t, Options{}, http("orders", steady(600, 0.002, 1)))
	vm.Fail(func(q string) string {
		if strings.Contains(q, "/query ") {
			return "partial"
		}
		return ""
	})
	for m := range 10 {
		r := tick(t, d, m)
		if r.Coverage.Measured != 0 || len(r.Events) != 0 {
			t.Fatalf("dk %d: %+v", m, r.Coverage)
		}
		if m > 2 && len(r.Coverage.Errors) == 0 {
			t.Errorf("dk %d: hata raporda yok", m)
		}
	}
}

// Arızalı geçmiş gün tabanı yükseltmez; 3 sağlam gün kalmazsa göreli kural
// çalışmaz.
func TestIncidentDaysLeaveBaseline(t *testing.T) {
	broken := func(days ...int) func(time.Time) vmtest.Minute {
		base := steady(600, 0.002, 1)
		return func(m time.Time) vmtest.Minute {
			x := base(m)
			for _, n := range days {
				if m.Before(t0.Truncate(time.Minute)) && m.YearDay() == t0.AddDate(0, 0, -n).YearDay() {
					x.Failed, x.Ms = x.Load*0.3, 900
				}
			}
			if minuteOf(m) >= 60 {
				x.Failed = x.Load * 0.08
				x.Ms *= 6
			}
			return x
		}
	}
	past := func(days ...int) func(context.Context, time.Time, time.Time) ([]Incident, error) {
		return func(context.Context, time.Time, time.Time) ([]Incident, error) {
			var out []Incident
			for _, n := range days {
				day := t0.AddDate(0, 0, -n).Truncate(24 * time.Hour)
				out = append(out, Incident{"orders", day, day.Add(24 * time.Hour)})
			}
			return out, nil
		}
	}
	runTo := func(o Options, f func(time.Time) vmtest.Minute) (Result, map[string]pc.Event) {
		_, d := setup(t, o, http("orders", f))
		var r Result
		opened := map[string]pc.Event{}
		for m := range 70 {
			r = tick(t, d, m)
			for _, e := range r.Events {
				if e.State == pc.StOpen && e.Opens {
					opened[e.Measure] = e
				}
			}
		}
		return r, opened
	}
	// Hafta içi taban günleri: 1, 2, 5, 6, 7 gün önce. Üçü arızalıysa medyan
	// arızalı olurdu; ayıklama iki sağlam gün bırakır.
	if _, got := runTo(Options{Incidents: past(1, 2)}, broken(1, 2)); got[pc.MErr].Base > 0.003 || got[pc.MErr].Base == 0 || got[pc.MMedian].Base > 100 || got[pc.MMedian].Base == 0 {
		t.Errorf("iki arızalı gün: %+v", got)
	}
	r, got := runTo(Options{Incidents: past(1, 2, 5)}, broken(1, 2, 5))
	if len(got) != 0 || r.Coverage.NoBaseline != 1 {
		t.Errorf("iki sağlam günle göreli karar verildi: %+v %+v", got, r.Coverage)
	}
	fail := func(context.Context, time.Time, time.Time) ([]Incident, error) { return nil, fmt.Errorf("kesildi") }
	if r, _ := runTo(Options{Incidents: fail}, broken(1)); !r.Coverage.IncidentsUnknown {
		t.Errorf("okunamayan geçmiş raporda yok: %+v", r.Coverage)
	}
}

// Tabanı olmayan (dün doğmuş) serviste göreli olay yok; mutlak kural açar
// (karar 4c): hata ≥ %20 ve 5 dakikada ≥ 30 başarısız istek.
func TestNoBaselineUsesAbsoluteRule(t *testing.T) {
	young := func(rate float64) func(time.Time) vmtest.Minute { // dün doğmuş servis
		base := steady(600, 0.002, 1)
		return func(m time.Time) vmtest.Minute {
			x := base(m)
			x.Absent = m.Before(t0.Add(-20 * time.Hour))
			if minuteOf(m) >= 70 {
				x.Failed = x.Load * rate
			}
			return x
		}
	}
	_, d := setup(t, Options{}, http("orders", young(0.08)), http("cart", young(0.5)))
	first := 0
	for m := range 90 {
		r := tick(t, d, m)
		for _, e := range r.Events {
			if !e.Opens || e.Service != "cart" || r.Coverage.Pending != 0 {
				t.Fatalf("dk %d: %+v %+v", m, e, r.Coverage)
			}
			first = cmp.Or(first, m)
		}
	}
	if first < 71 || first > 75 {
		t.Errorf("mutlak kural dk %d'de açtı", first)
	}
	// Arıza açılıştan hemen sonra: taban okunmadan olay yok.
	_, d = setup(t, Options{}, http("orders", fault(steady(600, 0.002, 1), 0, 500, func(m *vmtest.Minute) { m.Failed = m.Load * 0.08 })))
	for m := range 6 {
		if r := tick(t, d, m); len(r.Events) != 0 || m > 3 && r.Coverage.Learning != 1 {
			t.Fatalf("dk %d: %+v %+v", m, r.Events, r.Coverage)
		}
	}
}

// Öğrenirken (her lider değişiminde) mutlak kural Problem açmaz: olağanı %30
// hata olan servis yalnız kanıt üretir ve olağanı okununca kapanır; arızalı
// servis okuma bitince açar.
func TestAbsoluteRuleWaitsForHistory(t *testing.T) {
	broken := func(m *vmtest.Minute) { m.Failed = m.Load * 0.3 }
	_, d := setup(t, Options{}, http("usual", steady(600, 0.3, 1)), http("orders", fault(steady(600, 0.002, 2), -30, 500, broken)))
	pending, opened := 0, map[string]int{}
	for m := range 90 {
		r := tick(t, d, m)
		pending = max(pending, r.Coverage.Pending)
		if r.Coverage.Pending > 0 && r.Coverage.Learning == 0 {
			t.Fatalf("dk %d: öğrenme bitti, %d bulgu bekliyor", m, r.Coverage.Pending)
		}
		for _, e := range r.Events {
			if e.Measure == pc.MErr && e.Opens {
				opened[e.Service]++
			}
		}
	}
	if pending != 2 || opened["usual"] != 0 || opened["orders"] < 30 {
		t.Errorf("bekleyen %d, açan %v", pending, opened)
	}
}

func TestLoadIsEvidenceAndBatchIsExempt(t *testing.T) {
	surge := func(salt int) func(time.Time) vmtest.Minute {
		return fault(steady(600, 0.002, salt), 60, 200, func(m *vmtest.Minute) { m.Load *= 5; m.Failed *= 5 })
	}
	_, d := setup(t, Options{IsBatch: func(s string) bool { return strings.Contains(s, "-batch") }},
		http("orders", surge(1)), http("invoice-batch", surge(2)))
	seen := false
	for m := range 75 {
		for _, e := range tick(t, d, m).Events {
			if e.Service == "invoice-batch" || e.Measure != pc.MLoad || e.Opens || e.Class != pc.ClsInfo {
				t.Fatalf("dk %d: %+v", m, e)
			}
			seen = true
		}
	}
	if !seen {
		t.Error("yük kanıtı üretilmedi")
	}
}

// Satırı gelmeyen servis ölçülmemiştir; 0 istek ölçümdür.
func TestMissingRowIsNotZero(t *testing.T) {
	base := steady(600, 0.002, 1)
	gone := fault(base, 60, 200, func(m *vmtest.Minute) { m.Absent = true })
	zero := fault(base, 60, 200, func(m *vmtest.Minute) { m.Load, m.Failed = 0, 0 })
	_, d := setup(t, Options{}, http("orders", gone), http("cart", zero))
	var r Result
	for m := range 72 {
		r = tick(t, d, m)
	}
	if find(r, "orders", pc.MLoad) != nil {
		t.Error("satırı gelmeyen serviste yük düşüşü üretildi")
	}
	if e := find(r, "cart", pc.MLoad); e == nil || e.Observed != 0 {
		t.Errorf("0 istek yük düşüşü değil: %+v", e)
	}
	if r.Coverage.Measured != 1 || r.Coverage.Services != 2 {
		t.Errorf("%+v", r.Coverage)
	}
}

// Devralınan olay öğrenme bitene dek ölçülemedi, sonra temizse kapanır.
func TestAdoptedEventIsCarried(t *testing.T) {
	_, d := setup(t, Options{}, http("orders", steady(600, 0.002, 1)), http("cart", fault(steady(600, 0.002, 2), -30, 500, func(m *vmtest.Minute) { m.Ms *= 6 })))
	start := t0.Add(-30 * time.Minute).Truncate(time.Minute).UnixNano()
	id := func(svc, m string) string { return fmt.Sprintf("svc:%s|%s|%d", svc, m, start/minuteNs) }
	d.Adopt([]string{id("orders", pc.MErr), id("cart", pc.MMedian), "anomaly-auto:svc:x", "svc:orders|bilinmeyen|5", "svc:|error_rate|5"}, at(0))
	clean, open := 0, 0
	for m := range 60 {
		r := tick(t, d, m)
		if e := find(r, "orders", pc.MErr); e != nil {
			if e.ID != id("orders", pc.MErr) || e.StartNs != start || (m < 5 && e.State != pc.StBlind) || e.State == pc.StOpen {
				t.Fatalf("dk %d: %+v", m, e)
			}
			if e.State == pc.StClean {
				clean = m
			}
		} else if clean == 0 {
			t.Fatalf("dk %d: devralınan olay düştü", m)
		}
		if e := find(r, "cart", pc.MMedian); e == nil || e.ID != id("cart", pc.MMedian) || e.State == pc.StClean {
			t.Fatalf("dk %d: %+v", m, e)
		} else if e.State == pc.StOpen && open == 0 {
			open = m
		}
	}
	if clean == 0 || open == 0 {
		t.Errorf("kapanış %d, yeniden ölçüm %d", clean, open)
	}
	d.Reset()
	if r := tick(t, d, 61); len(r.Events) != 0 {
		t.Errorf("sıfırlamadan sonra olay %+v", r.Events)
	}
}

func TestUnconfiguredVM(t *testing.T) {
	d := New(Options{VM: vmetrics.New(), Calendar: func() (chstore.AnomalyCalendarConfig, *time.Location) { return chstore.AnomalyCalendarConfig{}, nil }})
	if r := tick(t, d, 0); r.Coverage.Queries != 0 || len(r.Coverage.Errors) != 1 {
		t.Errorf("%+v", r.Coverage)
	}
}

// Bölme her adı tam bir gruba koyar, listede olmayanı da.
func TestCutsPartitionNames(t *testing.T) {
	var names []string
	for i := range 1300 {
		names = append(names, fmt.Sprintf("team-%c%c-svc-%03d-prod", 'a'+i%26, 'a'+i/26%26, i))
	}
	c1, ok := ml.BestSvcCut(names, nil)
	if !ok {
		t.Fatal("bölünemedi")
	}
	c2, ok := ml.BestSvcCut(names, []cut{c1})
	if !ok {
		t.Fatal("ikinci bölme yok")
	}
	n := [4]int{}
	for _, s := range append(names, "x", "", "ödeme-servisi", "A.b_c/d") {
		hits := 0
		for part := range 4 {
			in := true
			for i, c := range []cut{c1, c2} {
				in = in && regexp.MustCompile("^(?:"+c.Regex(part&(1<<i) == 0)+")$").MatchString(s)
			}
			if in {
				hits++
				n[part]++
			}
		}
		if hits != 1 {
			t.Errorf("%q %d grupta", s, hits)
		}
	}
	for _, x := range n {
		if x < 200 || x > 460 {
			t.Errorf("dengesiz: %v", n)
		}
	}
	if _, ok := ml.BestSvcCut([]string{"aynı", "aynı"}, nil); ok {
		t.Error("özdeş adlar bölündü")
	}
}

// 40.000 seriyi aşan filo servis gruplarına bölünerek tam okunur; hiçbir servis
// sessizce düşmez ve dakikalık tavan korunur.
func TestLargeFleetIsSplit(t *testing.T) {
	const n = 3500
	var svcs []vmtest.Service
	for i := range n {
		svcs = append(svcs, http(fmt.Sprintf("team%02d-svc%04d", i%40, i), func(time.Time) vmtest.Minute { return vmtest.Minute{Load: 100, Ms: 80} }))
	}
	vm, d := setup(t, Options{}, svcs...)
	prev := 0
	for m := range 8 {
		r := tick(t, d, m)
		if got := vm.Requests() - prev; got > maxPerMinute {
			t.Fatalf("dk %d: %d istek", m, got)
		}
		prev = vm.Requests()
		if c := r.Coverage; c.Measured != 0 && c.Measured != n {
			t.Fatalf("dk %d: filo yarım okundu: %+v", m, c)
		} else if c.Measured == n {
			return
		}
	}
	t.Fatal("büyük filo okunamadı")
}

// Birleşik hata sorgusu düşerse aileye bölünür: ağır aile bekler, öteki ölçülür.
func TestHeavyErrorFamilyWaitsAlone(t *testing.T) {
	vm, d := setup(t, Options{}, http("orders", steady(600, 0.002, 1)), vmtest.Service{Name: "ledger", Family: "grpc",
		At: fault(steady(600, 0.002, 4), 60, 200, func(m *vmtest.Minute) { m.Failed = m.Load * 0.08 })})
	warm(t, d, 50)
	vm.Fail(func(q string) string {
		if strings.Contains(q, "[60s]") && strings.Contains(q, `http_response_status_code=~`) {
			return "422"
		}
		return ""
	})
	opened := false
	for m := 50; m < 75; m++ {
		r := tick(t, d, m)
		if e := find(r, "ledger", pc.MErr); e != nil && e.State == pc.StOpen {
			opened = true
		}
		for _, b := range r.Coverage.Backoff {
			if b != "hata:http" {
				t.Errorf("dk %d: bekleyen %q", m, b)
			}
		}
	}
	if !opened {
		t.Error("http ailesi düşünce gRPC servisinin arızası görülmedi")
	}
}

// Asılı kalan sorgu süresinde kesilir, aile beklemeye alınır; örnek ölçülmemiştir.
func TestQueryTimeoutBacksOff(t *testing.T) {
	defer func(o time.Duration) { queryTimeout = o }(queryTimeout)
	vm, d := setup(t, Options{}, http("orders", steady(600, 0.002, 1)))
	for m := range 5 {
		tick(t, d, m)
	}
	queryTimeout = 50 * time.Millisecond
	vm.Fail(func(q string) string {
		if strings.Contains(q, "_bucket") {
			return "hang"
		}
		return ""
	})
	if r := tick(t, d, 5); r.Coverage.Measured != 0 || !slices.Contains(r.Coverage.Backoff, "süre:http") {
		t.Errorf("%+v", r.Coverage)
	}
	before := vm.Requests()
	vm.Fail(func(q string) string {
		if strings.Contains(q, "_bucket") && strings.Contains(q, "[60s]") {
			t.Error("beklemedeki aile sorgulandı")
		}
		return ""
	})
	if tick(t, d, 6); vm.Requests() == before {
		t.Error("öteki işler de durdu")
	}
}
