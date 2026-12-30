package problemdetect

// level_test.go — "yeni olağan": 3 gün kararlı seviye olayı kapatır ve taban
// olur; kötüleşen, dalgalanan ve boşluklu seviye kapatmaz.

import (
	"encoding/json"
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
