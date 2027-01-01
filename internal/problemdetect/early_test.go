package problemdetect

import (
	"strings"
	"testing"

	pc "github.com/cilcenk/coremetry/internal/problemcore"
	"github.com/cilcenk/coremetry/internal/problemdetect/vmtest"
)

// Ağır arıza üçüncü dakikası erken okunarak, erken okuma düşerse bir tik sonra
// kesinleşir; iki dakikalık sıçrama yalnız geçmiş kaydı için olay verir; hafif
// sapma erken sorgu doğurmaz. Bütçe hiçbirinde aşılmaz. Tik m, m−3 numaralı
// dakikayı okur: from+4'te iki bozuk dakika görünür.
func TestEarlyMinute(t *testing.T) {
	const from = 60
	for _, c := range []struct {
		name  string
		rate  float64
		ms    float64
		mins  int
		fail  string // erken sorgunun cevabı
		sure  int    // kesinleştiği tik; 0 = hiç
		past  bool
		asked bool
	}{
		{"ağır", .5, 1, 10, "", from + 4, false, true},
		{"ağır, erken okuma düştü", .5, 1, 10, "422", from + 5, false, true},
		{"iki dakikalık sıçrama", .5, 1, 2, "", 0, true, true},
		{"hafif", .02, 1, 10, "", 0, false, false},
		{"yalnız yavaş", .002, 6, 10, "", 0, false, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			vm, d := setup(t, Options{},
				http("orders", fault(steady(600, .002, 1), from, from+c.mins, func(m *vmtest.Minute) { m.Failed, m.Ms = m.Load*c.rate, m.Ms*c.ms })),
				http("search", steady(3000, .002, 3)))
			warm(t, d, from)
			asked, sure, past := false, 0, false
			vm.Fail(func(q string) string {
				if strings.Contains(q, `"f0h"`) || strings.Contains(q, `h")`) && strings.Contains(q, "orders") {
					asked = true
					return c.fail
				}
				return ""
			})
			prev := vm.Requests()
			for m := from; m < from+14; m++ {
				r := tick(t, d, m)
				if n := vm.Requests() - prev; n > maxPerMinute {
					t.Errorf("dk %d: %d istek", m, n)
				}
				prev = vm.Requests()
				if e := find(r, "orders", pc.MErr); e != nil {
					past = past || e.Past
					if e.Sure && sure == 0 {
						sure = m
						if want := at(from).Truncate(60e9).UnixNano(); e.StartNs != want {
							t.Errorf("başlangıç %d, beklenen %d", e.StartNs, want)
						}
					}
				}
			}
			if sure != c.sure || past != c.past || asked != c.asked {
				t.Errorf("kesin %d (beklenen %d), geçmiş %v (%v), erken sorgu %v (%v)", sure, c.sure, past, c.past, asked, c.asked)
			}
		})
	}
}

// Ölçümü hep 3 dakika geç gelen kurulumda motor kör kalmaz: bir dakika geriden
// yargılar, arıza yine açılır, geç gelen dakika hatasız sanılmaz.
func TestLateDataIsWaitedFor(t *testing.T) {
	const from = 70
	vm, d := setup(t, Options{}, http("orders", fault(steady(600, .002, 1), from, from+10, func(m *vmtest.Minute) { m.Failed = m.Load * .5 })))
	warm(t, d, from-20)
	now := 0
	vm.Late(func(end int64) bool { return at(now).Unix()-end < 180 })
	sure, blind, clean := 0, 0, 0
	for now = from - 18; now < from+30; now++ {
		r := tick(t, d, now)
		if now > from-14 && r.Coverage.Measured == 0 {
			blind++
		}
		if e := find(r, "orders", pc.MErr); e != nil {
			if e.Sure && sure == 0 {
				sure = now
			}
			if e.State == pc.StClean {
				clean = now
			}
		}
	}
	if sure != from+6 || clean == 0 || clean > from+10+10 || blind > 2 {
		t.Errorf("kesin %d (beklenen %d), kapanış %d, kör tik %d", sure, from+6, clean, blind)
	}
}
