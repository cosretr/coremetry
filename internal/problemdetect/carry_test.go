package problemdetect

// carry_test.go — uzun süren arıza lider devrinde tek olay kalır: önceki
// liderin tuttuğu taban ve oynaklık olayla birlikte gider.

import (
	"encoding/json"
	"fmt"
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

// Mutlak kuralın olayı devirden sonra da Problem açmaz (karar 4).
func TestPendingSurvivesHandover(t *testing.T) {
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
		if e == nil || e.ID != id || e.Opens || e.State == pc.StClosed {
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
