package problemdetect

// level_test.go — "yeni olağan": 3 gün kararlı seviye olayı kapatır ve taban
// olur; kötüleşen, dalgalanan ve boşluklu seviye kapatmaz.

import (
	"encoding/json"
	"math"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	pc "github.com/cilcenk/coremetry/internal/problemcore"
	"github.com/cilcenk/coremetry/internal/problemdetect/vmtest"
)

const dayMin = 1440

func slower(k float64) during { return func(m *vmtest.Minute) { m.Ms *= k } }
func busier(k float64) during {
	return func(m *vmtest.Minute) { m.Load, m.Failed = m.Load*k, m.Failed*k }
}

// levelLog — tür ve ölçü → olayın görüldüğü dakikalar ve kimlikleri.
type levelLog struct {
	opened, normal map[string]int // ilk açık, "yeni olağan" kapanışı
	ids            map[string]map[string]bool
}

func watchLevels(t *testing.T, vm *vmtest.VM, d *Detector, from, to int) *levelLog {
	t.Helper()
	l := &levelLog{map[string]int{}, map[string]int{}, map[string]map[string]bool{}}
	prev := vm.Requests()
	for m := from; m < to; m++ {
		for _, e := range tick(t, d, m).Events {
			k := e.Kind + "|" + e.Measure
			if l.ids[k] == nil {
				l.ids[k], l.opened[k] = map[string]bool{}, m
			}
			l.ids[k][e.ID] = true
			if e.EndReason == pc.ReasonNewNormal {
				if e.State != pc.StClosed || e.EndNs <= e.StartNs || l.normal[k] != 0 {
					t.Fatalf("dk %d: %+v", m, e)
				}
				l.normal[k] = m
			} else if l.normal[k] != 0 {
				t.Fatalf("dk %d: kapanıştan sonra yeniden %+v", m, e)
			}
		}
		if n := vm.Requests() - prev; n > maxPerMinute {
			t.Fatalf("dk %d: %d istek", m, n)
		}
		prev = vm.Requests()
	}
	return l
}

func none(t *testing.T, l *levelLog, why string) {
	t.Helper()
	if len(l.normal) > 0 {
		t.Errorf("%s: yeni olağan sayıldı %v", why, l.normal)
	}
	if len(l.opened) == 0 {
		t.Errorf("%s: olay hiç açılmadı", why)
	}
}

// Servis, rota ve çift: kararlı yavaşlama 3 günde kapanır, yeniden açılmaz;
// yeni seviyenin üstüne gelen yavaşlama yine olaydır; eskiye dönüş değildir.
func TestStableLevelBecomesUsual(t *testing.T) {
	const from = 100
	back, worse := from+9*dayMin, from+5*dayMin
	f := func(load float64, salt int) func(time.Time) vmtest.Minute {
		x := fault(steady(load, 0.002, salt), from, back, slower(5))
		return fault(x, worse, worse+200, slower(4))
	}
	vm, d := auxSetup(t, Options{}, vmtest.Extra{Deps: []vmtest.Dep{db("orders", "ordersdb", f(500, 7))}},
		routed(http("orders", f(600, 1)), rota("/a", f(400, 11))))
	l := watchLevels(t, vm, d, 0, worse-1)
	keys := []string{"service|" + pc.MMedian, "endpoint|" + pc.MMedian, "service|" + pc.MDepLat}
	for _, k := range keys {
		if at := l.normal[k]; at < from+3*dayMin || at > from+3*dayMin+180 || len(l.ids[k]) != 1 {
			t.Errorf("%s: kapanış %d (%.2f. gün), kimlik %d", k, at, float64(at-from)/dayMin, len(l.ids[k]))
		}
	}
	t.Logf("kapanış %v", l.normal)
	l = watchLevels(t, vm, d, worse-1, back)
	for _, k := range keys {
		if l.opened[k] < worse || l.opened[k] > worse+20 || len(l.ids[k]) != 1 || l.normal[k] != 0 {
			t.Errorf("%s: yeni seviyenin üstündeki yavaşlama %d, %v", k, l.opened[k], l.ids[k])
		}
	}
	if l = watchLevels(t, vm, d, back, back+3*dayMin); len(l.opened) > 0 {
		t.Errorf("eski seviyeye dönüş olay üretti: %v", l.opened)
	}
}

// Kararlı olmayan seviyeler ve hata oranı 5 günde de kapanmaz.
func TestUnstableLevelStaysOpen(t *testing.T) {
	const from, end = 100, 100 + 5*dayMin
	since := func(m time.Time) int { return minuteOf(m) - from }
	office := func(k func(day float64) float64) func(time.Time) vmtest.Minute {
		return func(m time.Time) vmtest.Minute {
			x := steady(600, 0.002, 1)(m)
			if i := since(m); i >= 0 {
				if x.Ms *= 4; m.Hour() >= 8 && m.Hour() < 18 {
					x.Ms *= k(float64(i) / dayMin)
				}
			}
			return x
		}
	}
	for name, f := range map[string]func(time.Time) vmtest.Minute{
		"kötüleşen": func(m time.Time) vmtest.Minute {
			x := steady(600, 0.002, 1)(m)
			if i := since(m); i >= 0 {
				x.Ms *= 4 * (1 + 0.15*float64(i)/dayMin)
			}
			return x
		},
		"saatlerce dalgalanan": func(m time.Time) vmtest.Minute {
			x := steady(600, 0.002, 1)(m)
			if i := since(m); i >= 0 {
				x.Ms *= []float64{4, 12}[i/200%2]
			}
			return x
		},
		"saat içinde dalgalanan": func(m time.Time) vmtest.Minute {
			x := steady(600, 0.002, 1)(m)
			if i := since(m); i >= 0 {
				x.Ms *= []float64{4, 12}[i/30%2]
			}
			return x
		},
		"yalnız mesaide kötüleşen":               office(func(day float64) float64 { return 1.5 * math.Pow(1.2, day) }),
		"düz seviyede, yalnız mesaide kötüleşen": office(func(day float64) float64 { return math.Pow(1.2, day) }),
		"hata oranı": fault(steady(600, 0.002, 1), from, 1<<30, broke(0.1)),
		"hatalı ve yavaş": fault(steady(600, 0.002, 1), from, 1<<30, func(m *vmtest.Minute) {
			m.Failed, m.Ms = m.Load*0.1, m.Ms*5
		}),
	} {
		t.Run(name, func(t *testing.T) {
			vm, d := setup(t, Options{}, http("orders", f))
			l := watchLevels(t, vm, d, 0, end)
			none(t, l, name)
			for k, ids := range l.ids {
				if k == "service|"+pc.MMedian && len(ids) != 1 { // p90 kendi eşiğinin çevresinde açılıp kapanabilir
					t.Errorf("%s: %d kimlik", k, len(ids))
				}
			}
		})
	}
}

// Ölçülmeyen saat 3 güne sayılmaz: 150 dakikalık günlük boşluk kapanışı o kadar
// geciktirir.
func TestGapDoesNotCount(t *testing.T) {
	const from = 100
	f := fault(steady(600, 0.002, 1), from, 1<<30, slower(5))
	gaps := 0
	for day := range 3 {
		at := from + 300 + day*dayMin
		f = fault(f, at, at+150, func(m *vmtest.Minute) { m.Absent = true })
		gaps += 150
	}
	vm, d := setup(t, Options{}, http("orders", f))
	l := watchLevels(t, vm, d, 0, from+4*dayMin)
	k := "service|" + pc.MMedian
	if at := l.normal[k]; at < from+3*dayMin+gaps-3*60 || at < from+3*dayMin+180 || len(l.ids[k]) != 1 {
		t.Errorf("kapanış %d, dolu 3 gün %d, kimlik %d", at, from+3*dayMin, len(l.ids[k]))
	}
	t.Logf("kapanış 3 günden %d dk sonra", l.normal[k]-from-3*dayMin)
}

// Yük olayı: devirden sonra 3 gün baştan sayılmaz, kabul edilen seviye devredilir
// ve eski yüke dönüş yeni sapma değildir.
func TestLevelSurvivesLeaderChange(t *testing.T) {
	const from = 100
	back := from + 4*dayMin
	f := fault(fault(steady(600, 0.002, 1), from, back, busier(3)), from, back, slower(5))
	services := []vmtest.Service{http("orders", f)}
	vm, d := setup(t, Options{}, services...)
	watchLevels(t, vm, d, 0, from+2*dayMin)
	load, median := "service|"+pc.MLoad, "service|"+pc.MMedian
	id := d.eps[svcKey("orders", pc.MMedian)].id

	handover := func(old *Detector, m int, ids ...string) (*vmtest.VM, *Detector) {
		raw, err := json.Marshal(old.Carry())
		if err != nil {
			t.Fatal(err)
		}
		var c Carry
		if err := json.Unmarshal(raw, &c); err != nil {
			t.Fatal(err)
		}
		vm, d := setup(t, Options{}, services...)
		d.Adopt(ids, at(m))
		d.Resume(c, at(m))
		return vm, d
	}
	second := from + 2*dayMin
	vm2, d2 := handover(d, second, id)
	l := watchLevels(t, vm2, d2, second, from+3*dayMin+300)
	for _, k := range []string{load, median} {
		if at := l.normal[k]; at < from+3*dayMin || at > from+3*dayMin+180 || len(l.ids[k]) != 1 {
			t.Errorf("%s: kapanış %d, beklenen ~%d, kimlik %v", k, at, from+3*dayMin, l.ids[k])
		}
	}
	if !l.ids[median][id] {
		t.Errorf("kimlik değişti: %v", l.ids[median])
	}
	third := from + 3*dayMin + 300
	vm3, d3 := handover(d2, third)
	if l := watchLevels(t, vm3, d3, third, back+4*dayMin); len(l.opened) > 0 {
		t.Errorf("devirden ya da eskiye dönüşten sonra olay: %v", l.opened)
	}
}

// Asılı servisin yük düşüşü ve isteği hiç kalmayan servis olağan sayılmaz.
func TestHeldLoadIsNotUsual(t *testing.T) {
	const from, end = 100, 100 + 4*dayMin
	for name, k := range map[string]float64{"asılı": 0.2, "sıfır": 0} {
		t.Run(name, func(t *testing.T) {
			vm, d := setup(t, Options{}, http("orders", fault(steady(900, 0.002, 1), from, 1<<30, busier(k))))
			if k > 0 {
				d.HoldLoad([]string{"svc:orders"})
			}
			none(t, watchLevels(t, vm, d, 0, end), name)
		})
	}
}

// Yüzdelik en büyük sonlu bucket sınırında düz görünür: 25 saniyeden günde 25
// saniye kötüleşen seviye kararlı değildir. Eşiği tavanı aşan sabit seviye de
// kabul edilmez: sonraki yavaşlama ölçülemezdi.
func TestCeilingIsNotALevel(t *testing.T) {
	const from, end = 100, 100 + 4*dayMin
	const svc, route, pair = "service|" + pc.MMedian, "endpoint|" + pc.MMedian, "service|" + pc.MDepLat
	for name, c := range map[string]struct {
		ms   func(day float64) float64 // p90 iki, çiftin p95'i üç katıdır; tavan 10 sn
		open []string
	}{
		"tavanın üstünde kötüleşen": {func(day float64) float64 { return 25_000 * (1 + day) }, []string{svc, route, pair}},
		"p90 tavanda":               {func(float64) float64 { return 5_000 }, []string{svc, route, pair}},
		"yalnız p95 tavana yakın":   {func(float64) float64 { return 3_000 }, []string{pair}},
		"p95 yalnız mesaide yakın": {func(day float64) float64 { // saat başlarına oturan 10 saat (t0 10:05)
			i := int(day*dayMin+0.5)%dayMin + from
			return map[bool]float64{true: 2_700, false: 300}[i >= 115 && i < 715]
		}, []string{pair}},
	} {
		t.Run(name, func(t *testing.T) {
			f := func(m time.Time) vmtest.Minute {
				x := steady(600, 0.002, 1)(m)
				if i := minuteOf(m) - from; i >= 0 {
					x.Ms = c.ms(float64(i) / dayMin)
				}
				return x
			}
			vm, d := auxSetup(t, Options{}, vmtest.Extra{Deps: []vmtest.Dep{db("orders", "ordersdb", f)}}, routed(http("orders", f), rota("/a", f)))
			l := watchLevels(t, vm, d, 0, end)
			for _, k := range []string{svc, route, pair} {
				if open := l.normal[k] == 0; open != slices.Contains(c.open, k) || len(l.ids[k]) != 1 {
					t.Errorf("%s: açık kaldı %v, kimlik %v", k, open, l.ids[k])
				}
			}
		})
	}
}

// Ağır gelen kararlılık sorgusu küçülür; hiç cevap alamayan aile ötekileri
// bekletmez.
func TestHeavyLevelQuery(t *testing.T) {
	const from, end = 100, 100 + 3*dayMin + 600
	slow := fault(steady(600, 0.002, 1), from, 1<<30, slower(5))
	ledger := vmtest.Service{Name: "ledger", Family: "grpc", At: slow}
	hours := func(q string) int { return strings.Count(q, "[900s]") }
	for name, c := range map[string]struct {
		services []vmtest.Service
		mode     string
		heavy    func(q string) bool
		normal   map[string]bool
	}{
		"bir aile hep ağır": {[]vmtest.Service{http("orders", slow), ledger}, "422",
			func(q string) bool { return hours(q) > 0 && strings.Contains(q, "http_server") }, map[string]bool{"ledger": true}},
		"bir aile hep eksik cevaplı": {[]vmtest.Service{ledger, http("orders", slow)}, "partial",
			func(q string) bool { return hours(q) > 0 && strings.Contains(q, "http_server") }, map[string]bool{"ledger": true}},
		"12 saatten çoğu ağır": {[]vmtest.Service{http("orders", slow)}, "422",
			func(q string) bool { return hours(q) > 12 }, map[string]bool{"orders": true}},
		"tek seri tek saat sığar": {[]vmtest.Service{http("orders", slow), http("cart", slow), http("pay", slow)}, "422",
			func(q string) bool {
				return hours(q) > 1 || hours(q) == 1 && (strings.Contains(q, "cart|") || strings.Contains(q, "orders|"))
			}, map[string]bool{"orders": true, "cart": true, "pay": true}},
		"bir seri hep ağır": {[]vmtest.Service{http("orders", slow), http("cart", slow), http("pay", slow)}, "422",
			func(q string) bool { return hours(q) > 0 && strings.Contains(q, "cart") }, map[string]bool{"orders": true, "pay": true}},
	} {
		t.Run(name, func(t *testing.T) {
			vm, d := setup(t, Options{}, c.services...)
			vm.Fail(func(q string) string {
				if c.heavy(q) {
					return c.mode
				}
				return ""
			})
			got := map[string]bool{}
			for m := range end {
				before := vm.Requests()
				for _, e := range tick(t, d, m).Events {
					if e.EndReason == pc.ReasonNewNormal && e.Measure == pc.MMedian {
						got[e.Service] = true
					}
				}
				if n := vm.Requests() - before; n > maxPerMinute {
					t.Fatalf("dk %d: %d istek", m, n)
				}
			}
			if len(got) != len(c.normal) {
				t.Errorf("kabul edilen %v, beklenen %v", got, c.normal)
			}
			for s := range c.normal {
				if !got[s] {
					t.Errorf("%s kabul edilmedi", s)
				}
			}
		})
	}
}

// Kabul edilen artıştan sonra: büyük düşüş yine olaydır, eskiye dönüş değildir;
// çağıranı hata alan serviste ise eskiye dönüş de görünür.
func TestDropAfterAcceptedRise(t *testing.T) {
	const from = 100
	drop := from + 4*dayMin
	load := "service|" + pc.MLoad
	for name, c := range map[string]struct {
		k    float64 // ilk olağana oranı
		held bool
		open bool
	}{
		"büyük düşüş":                     {0.6, false, true},
		"eskiye dönüş":                    {1, false, false},
		"eskiye dönüş, çağıranlar hatalı": {1, true, true},
	} {
		t.Run(name, func(t *testing.T) {
			f := fault(fault(steady(600, 0.002, 1), from, drop, busier(3)), drop, 1<<30, busier(c.k))
			vm, d := setup(t, Options{}, http("orders", f))
			if l := watchLevels(t, vm, d, 0, drop); l.normal[load] == 0 {
				t.Fatalf("artış kabul edilmedi: %v", l.opened)
			}
			if c.held {
				d.HoldLoad([]string{"svc:orders"})
			}
			l := watchLevels(t, vm, d, drop, drop+300)
			if at, ok := l.opened[load]; ok != c.open || ok && at > drop+20 {
				t.Errorf("açıldı %v (dk %d), beklenen %v", ok, at-drop, c.open)
			}
		})
	}
}

// İki kez kabul edilen yükte ilk olağana dönüş de sapma değildir.
func TestReturnToFirstLoadLevel(t *testing.T) {
	const from = 100
	second, back := from+4*dayMin, from+9*dayMin
	f := fault(steady(600, 0.002, 1), from, second, busier(3))
	vm, d := setup(t, Options{}, http("orders", fault(f, second, back, busier(9))))
	load := "service|" + pc.MLoad
	for _, to := range []struct{ from, to int }{{0, second}, {second, back}} {
		if l := watchLevels(t, vm, d, to.from, to.to); l.normal[load] == 0 {
			t.Fatalf("dk %d–%d: kabul edilmedi %v", to.from, to.to, l.opened)
		}
	}
	if l := watchLevels(t, vm, d, back, back+dayMin); len(l.opened) > 0 {
		t.Errorf("ilk olağana dönüş olay üretti: %v", l.opened)
	}
}

// Gün içinde dalgalanan ve yalnız mesaide trafik alan serviste kalıcı yavaşlama
// da kabul edilir, dalganın tepesi sonra olay açmaz.
func TestDailyShapeBecomesUsual(t *testing.T) {
	const from = 100
	median := "service|" + pc.MMedian
	wave := func(m time.Time) vmtest.Minute {
		x := steady(600, 0.002, 1)(m)
		x.Ms *= 1 + 0.4*math.Sin(float64(minuteOf(m))*2*math.Pi/dayMin)
		return x
	}
	office := func(m time.Time) vmtest.Minute {
		if h := m.Hour(); h >= 8 && h < 18 {
			return steady(600, 0.002, 1)(m)
		}
		return steady(5, 0, 1)(m)
	}
	for name, c := range map[string]struct {
		f    func(time.Time) vmtest.Minute
		days int // en geç
	}{"günlük dalga": {wave, 4}, "mesai saatleri": {office, 9}} {
		t.Run(name, func(t *testing.T) {
			vm, d := setup(t, Options{}, http("orders", fault(c.f, from, 1<<30, slower(5))))
			l := watchLevels(t, vm, d, 0, from+(c.days+2)*dayMin)
			at := l.normal[median]
			t.Logf("kapanış %.2f. gün", float64(at-from)/dayMin)
			if at < from+3*dayMin || at > from+c.days*dayMin || len(l.ids[median]) != 1 {
				t.Errorf("kapanış %d, kimlik %v", at, l.ids[median])
			}
		})
	}
}

// Devralınan yük olayının tabanı olaydan önceki günlerdir: yeni lider süren
// değişimi olağan sanmaz.
func TestAdoptedLoadKeepsItsBaseline(t *testing.T) {
	const from, day = 100, 5
	f := func(m time.Time) vmtest.Minute {
		x := steady(600, 0.002, 1)(m)
		if i := minuteOf(m) - from; i >= 0 { // büyümeye devam eder, kabul edilmez
			x.Load *= 3 * (1 + 0.3*float64(i)/dayMin)
		}
		return x
	}
	_, d := setup(t, Options{}, http("orders", f))
	start := from + day*dayMin
	id := svcKey("orders", pc.MLoad).name() + "|" + strconv.FormatInt(at(from).Unix()/60, 10)
	d.Resume(Carry{Loads: []string{id}}, at(start))
	var last *pc.Event
	for m := start; m < start+120; m++ {
		if e := find(tick(t, d, m), "orders", pc.MLoad); e != nil {
			last = e
		}
	}
	if last == nil || last.ID != id || last.State != pc.StOpen || math.Abs(last.Base-600) > 60 {
		t.Errorf("%+v", last)
	}
}

// Yeni lider yükü yargılamadan ve geçmişi okurken düşük yükü kabul etmez:
// servisin asılı olduğu ancak ondan sonra anlaşılır.
func TestLearningLeaderDoesNotAcceptLoad(t *testing.T) {
	const from = 100
	start := from + 3*dayMin + 300
	low := fault(steady(900, 0.002, 1), from, 1<<30, busier(0.2))
	id := svcKey("orders", pc.MLoad).name() + "|" + strconv.FormatInt(at(from).Unix()/60, 10)
	for name, fail := range map[string]bool{"geçmiş okunuyor": false, "taban okunamıyor": true} {
		t.Run(name, func(t *testing.T) {
			vm, d := auxSetup(t, Options{}, vmtest.Extra{Deps: []vmtest.Dep{db("orders", "ordersdb", steady(500, 0.002, 7))}}, http("orders", low))
			vm.Fail(func(q string) string {
				if fail && strings.Contains(q, "[3600s]") {
					return "422"
				}
				return ""
			})
			d.Resume(Carry{Loads: []string{id}}, at(start))
			accepted := false
			for m := start; m < start+400; m++ {
				d.bud.take(at(m), maxPerMinute-3) // geçmiş yavaş okunsun
				for _, e := range tick(t, d, m).Events {
					if e.EndReason != pc.ReasonNewNormal {
						continue
					}
					accepted = true
					r := &run{d: d, now: at(m), end: at(m).Add(-dataLag).Truncate(time.Minute).Unix()}
					if fail || len(r.fillJobs(1)) > 0 {
						t.Fatalf("dk %d: erken kabul", m-start)
					}
				}
			}
			if accepted == fail {
				t.Errorf("kabul %v", accepted)
			}
		})
	}
}

// Dolu bütçede de kararlılık sorgusuna sıra gelir.
func TestLevelQueryGetsATurnWhenBusy(t *testing.T) {
	const from, end = 100, 100 + 4*dayMin
	slow := fault(steady(600, 0.002, 1), from, 1<<30, slower(5))
	_, d := auxSetup(t, Options{}, vmtest.Extra{Deps: []vmtest.Dep{db("orders", "ordersdb", steady(500, 0.002, 7))}},
		routed(http("orders", slow), rota("/a", steady(400, 0.002, 11))))
	full, normal := 0, 0
	for m := range end {
		if m > from+dayMin { // başka tüketici: dakikada 4 istek kalır
			d.bud.take(at(m), maxPerMinute-3)
		}
		r := tick(t, d, m)
		if m > from+3*dayMin && r.Coverage.Queries == maxPerMinute {
			full++
		}
		for _, e := range r.Events {
			if normal == 0 && e.EndReason == pc.ReasonNewNormal {
				normal = m
			}
		}
	}
	t.Logf("dolu dakika %d, kapanış %d", full, normal-from-3*dayMin)
	if normal == 0 {
		t.Error("kabul edilmedi")
	}
}

// Son iki saatte ölçülmeyen seviyenin sürdüğü bilinmiyor: geçmiş 72 saat dolu
// olsa da karar ölçüm dönünce verilir.
func TestStaleLevelIsNotAccepted(t *testing.T) {
	const from = 100
	read, gap := from+4*dayMin, 170
	f := fault(fault(steady(600, 0.002, 1), from, 1<<30, slower(5)), read-160, read-160+gap, func(m *vmtest.Minute) { m.Absent = true })
	vm, d := setup(t, Options{}, http("orders", f))
	vm.Fail(func(q string) string {
		if strings.Contains(q, "[900s]") {
			return "422"
		}
		return ""
	})
	watchLevels(t, vm, d, 0, read)
	vm.Fail(nil)
	d.wait, d.splits = backoff{}, halvings{}
	k := "service|" + pc.MMedian
	if l := watchLevels(t, vm, d, read, read+dayMin); l.normal[k] < read-160+gap || len(l.ids[k]) != 1 {
		t.Errorf("kapanış %d, ölçüm dönüşü %d, %v", l.normal[k], read-160+gap, l.ids[k])
	}
}
