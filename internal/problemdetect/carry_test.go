package problemdetect

// carry_test.go — uzun süren arıza lider devrinde tek olay kalır: önceki
// liderin tuttuğu taban ve oynaklık olayla birlikte gider.

import (
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	pc "github.com/cilcenk/coremetry/internal/problemcore"
	"github.com/cilcenk/coremetry/internal/problemdetect/vmtest"
)

// next — old'un devrini JSON'dan geçirip boş dedektöre verir.
func next(t *testing.T, old, d *Detector, m int) *Detector {
	t.Helper()
	raw, err := json.Marshal(old.Carry())
	if err != nil {
		t.Fatal(err)
	}
	var c Carry
	if err := json.Unmarshal(raw, &c); err != nil {
		t.Fatal(err)
	}
	d.Resume(c, at(m))
	return d
}

// eventKey — kimliğin dakikasız hâli.
func eventKey(e pc.Event) string { return e.ID[:strings.LastIndexByte(e.ID, '|')] }

// Devirden önce saatlerce ya da günlerce sürmüş hata ve yavaşlama (servis,
// çift, rota) aynı kimlikle ve hemen yeniden ölçülür; saatler sonra da sürer,
// bitince kapanır, yeni olay doğmaz.
func TestLongFaultIsOneEventAcrossLeaders(t *testing.T) {
	const from = 100
	slow := func(at time.Time, m *vmtest.Minute) { // saatten saate dalgalı: yeni olağan olmaz
		if m.Ms *= 12; at.Hour()%3 == 0 {
			m.Ms *= 2
		}
	}
	for name, bad := range map[string]func(time.Time, *vmtest.Minute){
		"hata":     func(_ time.Time, m *vmtest.Minute) { broke(0.2)(m) },
		"az hata":  func(_ time.Time, m *vmtest.Minute) { broke(0.03)(m) },
		"yavaşlık": slow,
	} {
		for _, age := range []int{300, 1500, 3*1440 + 400, 6 * 1440} {
			t.Run(fmt.Sprint(name, " ", age), func(t *testing.T) {
				t.Parallel()
				second := from + age
				to := second + 1500
				f := func(load float64, salt int) func(time.Time) vmtest.Minute {
					base := steady(load, 0.002, salt)
					return func(at time.Time) vmtest.Minute {
						return fault(base, from, to, func(m *vmtest.Minute) { bad(at, m) })(at)
					}
				}
				lead := func() (*vmtest.VM, *Detector) {
					return auxSetup(t, Options{}, vmtest.Extra{Deps: []vmtest.Dep{db("orders", "ordersdb", f(500, 7))}},
						routed(http("orders", f(600, 1)), rota("/a", f(400, 11))))
				}
				_, d := lead()
				ids := map[string]string{}
				for m := range from + 200 {
					for _, e := range tick(t, d, m).Events {
						ids[eventKey(e)] = e.ID
					}
				}
				if len(ids) < 3 {
					t.Fatalf("açılan %v", ids)
				}
				// Üç kısa liderlik: hiç ölçemeden devreden lider de kaybetmez.
				_, d2 := lead()
				d = next(t, d, d2, second-6)
				for m := second - 6; m < second; m += 3 {
					tick(t, d, m)
					_, d3 := lead()
					d = next(t, d, d3, m+1)
				}
				vm, prev := (*vmtest.VM)(nil), 0
				vm, d2 = lead()
				d = next(t, d, d2, second)
				closed := map[string]int{}
				for m := second; m < to+60; m++ {
					r := tick(t, d, m)
					if n := vm.Requests() - prev; n > maxPerMinute {
						t.Fatalf("dk %d: %d istek", m, n)
					}
					prev = vm.Requests()
					state := map[string]pc.EvState{}
					for _, e := range r.Events {
						k := eventKey(e)
						if ids[k] != e.ID {
							t.Fatalf("dk %d: yeni olay %+v", m, e)
						}
						if state[k] = e.State; e.State == pc.StClean {
							closed[k] = m
						}
					}
					for k := range ids {
						// Bağımlılık süresi sırasını bekleyebilir; hata her dakika ölçülür.
						late := strings.Contains(k, pc.MDepLat) || m < second+30
						if s, ok := state[k]; m < to && (!ok || s != pc.StOpen && !(s == pc.StBlind && late)) {
							t.Fatalf("dk %d: %s durum %v %v", m-second, k, s, ok)
						}
					}
				}
				for k := range ids {
					if closed[k] < to || closed[k] > to+20 {
						t.Errorf("%s: arıza %d, kapanış %d", k, to, closed[k])
					}
				}
			})
		}
	}
}

// Olağanı gün içinde 10 kat dalgalanan seride uzun arıza: önceki liderin saatlik
// tabanı da gider. Tek değer günün her saatine uygulanınca olay arıza sürerken
// "temiz" kapanıp yeni kimlikle açılıyordu. Devir öğlen, akşam ve gece.
func TestWavyUsualAcrossLeaders(t *testing.T) {
	const from = 120
	wave := func(at time.Time) float64 { // gece 1, öğlen 10
		return math.Pow(10, (1-math.Cos(2*math.Pi*float64(at.Unix()%86400)/86400))/2)
	}
	for _, stop := range []int{1620, 2220, 2480} { // önceki liderin son dakikası: 13:05, 23:05, 03:25
		t.Run(fmt.Sprint(stop), func(t *testing.T) {
			t.Parallel()
			second := stop + 4*1440
			to := second + 1500
			f := func(load float64, salt int) func(time.Time) vmtest.Minute {
				base := steady(load, 0.005, salt)
				return func(at time.Time) vmtest.Minute {
					m := base(at)
					m.Failed, m.Ms = m.Failed*wave(at), m.Ms*wave(at)/2
					return fault(func(time.Time) vmtest.Minute { return m }, from, to, func(m *vmtest.Minute) {
						m.Failed, m.Ms = m.Failed*12, m.Ms*32
						if at.Hour()%3 == 0 { // yeni olağan olmaz
							m.Ms *= 2
						}
					})(at)
				}
			}
			lead := func() *Detector {
				_, d := auxSetup(t, Options{}, vmtest.Extra{Deps: []vmtest.Dep{db("orders", "ordersdb", f(900, 7))}},
					routed(http("orders", f(900, 1)), rota("/a", f(800, 11))))
				return d
			}
			d, ids := lead(), map[string]string{}
			follow := func(from, until int) (closed map[string]int) {
				closed = map[string]int{}
				for m := from; m < until; m++ {
					for _, e := range tick(t, d, m).Events {
						if e.Measure == pc.MLoad {
							continue
						}
						k := eventKey(e)
						if old, ok := ids[k]; ok && old != e.ID || m < to && (e.State == pc.StClean || e.State == pc.StClosed) {
							t.Fatalf("dk %d: önceki %q, %+v", m-second, old, e)
						}
						if ids[k] = e.ID; e.State == pc.StClean {
							closed[k] = m
						}
					}
				}
				return closed
			}
			follow(0, stop)
			if len(ids) < 7 {
				t.Fatalf("açılan %v", ids)
			}
			d = next(t, d, lead(), second)
			follow(second, second+20)
			d = next(t, d, lead(), second+20) // ikinci devirde de kaybolmaz
			closed := follow(second+20, to+60)
			for k := range ids {
				if closed[k] < to || closed[k] > to+20 {
					t.Errorf("%s: arıza %d, kapanış %d", k, to, closed[k])
				}
			}
		})
	}
}

// Önce günlerce süren arıza ve öteki ölçüde hafif artış, sonra o ölçüde gerçek
// arıza, sonra devir: hafif artışlı günler devredilen düz tabanı ezmez. Eziyor,
// olay arıza sürerken "temiz" kapanıp yeni kimliklerle açılıyordu.
func TestMildDaysDoNotReplaceCarriedBase(t *testing.T) {
	const from, second, handover = 100, 100 + 4*1440, 100 + 6*1440
	const to = handover + 1500
	slow := func(k float64) during { return func(m *vmtest.Minute) { m.Ms *= k } }
	for _, c := range []struct {
		name             string
		first, mild, bad during
		svcOnly          bool // ilk arıza yalnız serviste, çift ve rotada hafif artış
		meas             []string
		want             int // hafif hatalı günler oynaklığı büyütür: serviste hata olayı doğmaz
	}{
		{"hata sonra yavaşlık", broke(0.2), slow(1.4), slow(2.5), false, []string{pc.MMedian, pc.MDepLat}, 3},
		{"yavaşlık sonra hata", slow(6), broke(0.018), broke(0.026), false, []string{pc.MErr, pc.MDepErr}, 2},
		{"servis hatası, çift ve rota yavaşlığı", broke(0.2), slow(1.4), slow(2.5), true, []string{pc.MMedian, pc.MDepLat}, 3},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			f := func(load float64, salt int, svc bool) func(time.Time) vmtest.Minute {
				g := fault(steady(load, 0.01, salt), from, second, c.mild)
				if svc || !c.svcOnly {
					g = fault(g, from, to+9999, c.first)
				}
				g = fault(g, second, to, c.bad)
				return func(at time.Time) vmtest.Minute {
					m := g(at)
					if c.meas[0] == pc.MErr && at.Hour()%3 == 0 { // yavaşlık yeni olağan olmaz
						m.Ms *= 2
					}
					return m
				}
			}
			lead := func() *Detector {
				_, d := auxSetup(t, Options{}, vmtest.Extra{Deps: []vmtest.Dep{db("orders", "ordersdb", f(1500, 7, false))}},
					routed(http("orders", f(3000, 1, true)), rota("/a", f(1400, 11, false))))
				return d
			}
			d, ids := lead(), map[string]string{}
			for m := range to {
				if m == handover || m == handover+30 { // ikinci devirde de kaybolmaz
					d = next(t, d, lead(), m)
				}
				for _, e := range tick(t, d, m).Events {
					if m < second || !slices.Contains(c.meas, e.Measure) {
						continue
					}
					k := eventKey(e)
					if old := ids[k]; old != "" && old != e.ID || e.State == pc.StClean || e.State == pc.StClosed {
						t.Fatalf("devir%+d: önceki %q, %+v", m-handover, old, e)
					}
					ids[k] = e.ID
				}
			}
			if len(ids) != c.want {
				t.Errorf("açılan %v", ids)
			}
		})
	}
}

// Düz seride yalnız önceki liderin gördüğü saatler tabanlı sayılır; görülmeyen
// saatte yeni lider kendi okuduğunu kullanır.
func TestCarryKnownHours(t *testing.T) {
	lead := func() *Detector {
		_, d := setup(t, Options{}, http("orders", steady(600, 0.002, 1)))
		tick(t, d, 0)
		return d
	}
	d, key := lead(), svcKey("orders", pc.MMedian)
	ep := &episode{}
	ep.begin(key.name(), at(0).UnixNano())
	ep.fam = 0
	d.eps[key] = ep
	d.hold("orders")
	for _, h := range []int{-1, 0, 5, 23} {
		d.held["orders"].refs[refKey{false, 0, h}] = [2]float64{80, 200}
	}
	for range 2 {
		d = next(t, d, lead(), 1)
		s := series{"orders", false}
		doubt := usual{v: [2]float64{120, 300}, ok: true}
		if v, ok := d.ref(s, 0, 5*hourSec, doubt); !ok || v[0] != 80 {
			t.Errorf("görülen saat: %v %v", v, ok)
		}
		if n := len(d.held["orders"].refs); n != 4 {
			t.Errorf("%d taban", n)
		}
	}
	if v, _ := d.ref(series{"orders", false}, 0, 6*hourSec, usual{v: [2]float64{120, 300}, ok: true}); v[0] != 120 {
		t.Errorf("görülmeyen saat: %v", v)
	}
	if v, _ := d.ref(series{"orders", false}, 0, 5*hourSec, usual{v: [2]float64{90, 210}, ok: true, sure: true}); v[0] != 90 {
		t.Errorf("sağlam okuma öne geçmedi: %v", v)
	}
}

// Filo çapında süren yük değişimi Problem açan olayı devirden düşürmez; yer
// daralınca da önce yük olayları, sonra saatlik taban, en son olaylar gider.
func TestLoadEventsDoNotCrowdOut(t *testing.T) {
	d := New(Options{})
	d.lv.closed = at(3 * 1440).Unix()
	add := func(key epKey, start time.Time) {
		ep := &episode{}
		ep.begin(key.name(), start.UnixNano())
		ep.fam = 0
		d.eps[key] = ep
	}
	const loads, faults = 1300, 8
	for i := range loads {
		add(svcKey(fmt.Sprintf("svc-%04d", i), pc.MLoad), at(0))
	}
	for i := range faults {
		svc := fmt.Sprintf("svc-%04d", i)
		add(svcKey(svc, pc.MErr), at(2*1440+i))
		d.hold(svc)
		for h := range 24 {
			d.held[svc].refs[refKey{true, 0, h}] = [2]float64{0.01 * float64(1+h)}
		}
		d.held[svc].refs[refKey{true, 0, -1}] = [2]float64{0.01}
	}
	c := d.Carry()
	count := func() (alone, day int) {
		for _, x := range c.Opens {
			if x.alone() {
				alone++
			}
			if x.Day != nil {
				day++
			}
		}
		return alone, day
	}
	if a, day := count(); len(c.Opens) != opensMost || a != faults || day != faults {
		t.Fatalf("%d olay, Problem açan %d, saatlik taban %d", len(c.Opens), a, day)
	}
	whole := c
	for c.Shorten() {
		a, day := count()
		if len(c.Opens) > a && (a != faults || day != faults) || day > 0 && a != faults || a > 0 && len(c.Loads) != levelMost {
			t.Fatalf("%d olay, Problem açan %d, saatlik taban %d, yük %d", len(c.Opens), a, day, len(c.Loads))
		}
	}
	if len(c.Opens)+len(c.Loads)+len(c.Levels) != 0 || whole.Opens[faults-1].Day == nil {
		t.Errorf("kalan %+v", c)
	}
}

// Devir sırasında biten arıza geçmiş okunmadan kapanır.
func TestFaultEndedDuringHandover(t *testing.T) {
	const from, to = 100, 100 + 3*1440
	services := []vmtest.Service{http("orders", steady(600, 0.002, 1))}
	x := vmtest.Extra{Deps: []vmtest.Dep{db("orders", "ordersdb", fault(steady(500, 0.002, 7), from, to, broke(0.2)))}}
	_, d := auxSetup(t, Options{}, x, services...)
	for m := range from + 100 {
		tick(t, d, m)
	}
	_, d2 := auxSetup(t, Options{}, x, services...)
	d = next(t, d, d2, to+5)
	for m := to + 5; m < to+300; m++ {
		for _, e := range tick(t, d, m).Events {
			if e.State == pc.StClean {
				if m > to+30 {
					t.Errorf("kapanış %d dk sonra", m-to)
				}
				return
			}
			if e.State != pc.StBlind && e.State != pc.StOpen {
				t.Fatalf("dk %d: %+v", m, e)
			}
		}
	}
	t.Error("kapanmadı")
}

// Mutlak kuralın olayı devirden sonra aynı kimlikle, Problem açarak sürer.
func TestAbsoluteSurvivesHandover(t *testing.T) {
	const from = 60
	f := fault(fault(steady(600, 0.002, 1), -99999, 0, func(m *vmtest.Minute) { m.Absent = true }), from, 9999, broke(0.5))
	_, d := setup(t, Options{}, http("fresh", f))
	id := ""
	for m := range from + 30 {
		if e := find(tick(t, d, m), "fresh", pc.MErr); e != nil {
			id = e.ID
		}
	}
	_, d2 := setup(t, Options{}, http("fresh", f))
	d = next(t, d, d2, from+30)
	open := 0
	for m := from + 30; m < from+400; m++ {
		e := find(tick(t, d, m), "fresh", pc.MErr)
		if e == nil || e.ID != id || !e.Opens || e.State == pc.StClosed {
			t.Fatalf("dk %d: %q %+v", m, id, e)
		}
		if e.State == pc.StOpen {
			open++
		}
	}
	if id == "" || open < 300 {
		t.Errorf("%q, ölçülen %d", id, open)
	}
}

// İş yükü olayları da aynı kimlikle sürer ve arıza bitince kapanır.
func TestWorkloadAcrossLeaders(t *testing.T) {
	const from, second, to = 20, 20 + 2*1440, 20 + 2*1440 + 300
	th := &fakeThanos{down: func(c string, m int) bool { return c == "c1" && in(m, from, to) },
		kills: func(c string, m int) []string {
			if c == "c2" && in(m, from, to) && m%10 == 0 {
				return []string{"api-0", "api-1"}
			}
			return nil
		}}
	lead := func() *Detector {
		_, d := setup(t, Options{Thanos: th, Live: th}, http("orders", steady(600, 0.002, 1)))
		return d
	}
	d, ids, closed := lead(), map[string]string{}, map[string]int{}
	for m := range 60 {
		for _, e := range tick(t, d, m).Events {
			ids[eventKey(e)] = e.ID
		}
	}
	d = next(t, d, lead(), second)
	for m := second; m < to+90; m++ {
		n := 0
		for _, e := range tick(t, d, m).Events {
			if ids[eventKey(e)] != e.ID || e.State == pc.StClosed {
				t.Fatalf("dk %d: %+v", m, e)
			}
			if n++; e.State == pc.StClean {
				closed[eventKey(e)] = m
			}
		}
		if m < to && n != len(ids) {
			t.Fatalf("dk %d: %d olay", m, n)
		}
	}
	if len(ids) != 2 || len(closed) != 2 {
		t.Errorf("olay %v, kapanış %v", ids, closed)
	}
}
