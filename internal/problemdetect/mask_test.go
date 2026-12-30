package problemdetect

// mask_test.go — bir olayın öteki ölçüleri, çiftleri ve rotaları kör etmediği;
// devralınan eski arızanın yeniden ölçüldüğü.

import (
	"fmt"
	"testing"
	"time"

	pc "github.com/cilcenk/coremetry/internal/problemcore"
	"github.com/cilcenk/coremetry/internal/problemdetect/vmtest"
)

// errEvents — hata olayları: servis, çift, rota.
func errEvents(r Result) map[string]pc.Event {
	out := map[string]pc.Event{}
	for _, e := range r.Events {
		switch {
		case e.Measure == pc.MDepErr:
			out["çift"] = e
		case e.Measure == pc.MErr && e.Kind == "endpoint":
			out["rota"] = e
		case e.Measure == pc.MErr:
			out["servis"] = e
		}
	}
	return out
}

// Günlerce süren yavaşlama aynı servisin hata oranını, çiftini ve rotasını kör
// etmez; yeni liderde de.
func TestLongSlowdownDoesNotBlindErrors(t *testing.T) {
	const slowFrom, length = 100, 100
	run := func(t *testing.T, first, end int, faults ...int) {
		at := func(load float64, salt int, slow bool) func(time.Time) vmtest.Minute {
			f := steady(load, 0.002, salt)
			if slow {
				f = fault(f, slowFrom, 1<<30, func(m *vmtest.Minute) { m.Ms *= 4 })
			}
			for _, x := range faults {
				f = fault(f, x, x+length, broke(0.15))
			}
			return f
		}
		_, d := auxSetup(t, Options{}, vmtest.Extra{Deps: []vmtest.Dep{db("orders", "ordersdb", at(500, 7, false))}},
			routed(http("orders", at(600, 1, true)), rota("/a", at(400, 11, true))))
		open := map[string]map[int]int{"servis": {}, "çift": {}, "rota": {}}
		for m := first; m < end; m++ {
			r := tick(t, d, m)
			for k, e := range errEvents(r) {
				for _, x := range faults {
					if e.State == pc.StOpen && e.Opens && m >= x && m < x+length {
						open[k][x]++
					}
				}
			}
			if c := r.Coverage; m == end-1 && c.NoBaseline+c.Learning+c.PairsLearning+c.RoutesLearning != 0 {
				t.Errorf("dk %d: %+v", m, c)
			}
		}
		for k, by := range open {
			for _, x := range faults {
				if by[x] < length-25 {
					t.Errorf("%s: %.1f. günde gelen %d dakikalık hata %d dakika açık", k, float64(x-slowFrom)/1440, length, by[x])
				}
			}
		}
	}
	t.Run("aynı lider", func(t *testing.T) {
		run(t, 0, slowFrom+8*1440+300, slowFrom+1440, slowFrom+2*1440, slowFrom+3*1440, slowFrom+5*1440, slowFrom+8*1440)
	})
	t.Run("yeni lider", func(t *testing.T) {
		run(t, slowFrom+6*1440, slowFrom+6*1440+1100, slowFrom+6*1440+700)
	})
}

// Hatalı çağrı hızlı dönerse günler süren hata arızası süre tabanını düşürmez:
// arıza bitince yavaşlama olayı doğmaz.
func TestLongErrorKeepsTimeBaseline(t *testing.T) {
	const from, to = 100, 100 + 5*1440
	bad := func(m *vmtest.Minute) { m.Failed, m.Ms = m.Load*0.6, m.Ms*0.1 }
	_, d := auxSetup(t, Options{}, vmtest.Extra{Deps: []vmtest.Dep{db("orders", "ordersdb", fault(steady(500, 0.002, 7), from, to, bad))}},
		routed(http("orders", fault(steady(600, 0.002, 1), from, to, bad)), rota("/a", fault(steady(400, 0.002, 11), from, to, bad))))
	for m := range to + 1500 {
		for _, e := range tick(t, d, m).Events {
			if e.Class == pc.ClsSlow && e.Opens {
				t.Fatalf("dk %d: %+v", m, e)
			}
		}
	}
}

// Devralınan çift ve rota olayı, arıza devirden saatler önce başlamış olsa da
// aynı kimlikle yeniden ölçülür.
func TestAdoptedOldFaultIsMeasuredAgain(t *testing.T) {
	for _, ago := range []int{20, 60, 180, 720} {
		t.Run(fmt.Sprint(ago), func(t *testing.T) {
			f := func(load float64, salt int) func(time.Time) vmtest.Minute {
				return fault(steady(load, 0.002, salt), -ago, 1<<30, broke(0.2))
			}
			_, d := auxSetup(t, Options{}, vmtest.Extra{Deps: []vmtest.Dep{db("orders", "ordersdb", f(500, 7))}},
				routed(http("orders", f(600, 1)), rota("/a", f(400, 11))))
			start := t0.Add(-time.Duration(ago)*time.Minute).Unix() / 60
			ids := map[string]string{}
			for k, key := range map[string]epKey{"servis": svcKey("orders", pc.MErr),
				"çift": {svc: "orders", measure: pc.MDepErr, sub: "db@ordersdb"}, "rota": epKeyOf(pc.MErr, EndpointID("orders", "/a"))} {
				ids[k] = fmt.Sprintf("%s|%d", key.name(), start)
			}
			d.Adopt([]string{ids["servis"], ids["çift"], ids["rota"]}, at(0))
			again := map[string]int{}
			for m := range 1000 {
				l := errEvents(tick(t, d, m))
				for k, id := range ids {
					e, ok := l[k]
					if !ok || e.ID != id || e.State != pc.StOpen && e.State != pc.StBlind {
						t.Fatalf("dk %d: %s %+v", m, k, e)
					}
					if e.State == pc.StOpen && again[k] == 0 {
						again[k] = m
					} else if again[k] > 0 && e.State != pc.StOpen {
						t.Fatalf("dk %d: %s yeniden ölçülemez oldu", m, k)
					}
				}
			}
			if len(again) != 3 {
				t.Errorf("yeniden ölçülen %v", again)
			}
			t.Logf("yeniden ölçüm %v", again)
		})
	}
}
