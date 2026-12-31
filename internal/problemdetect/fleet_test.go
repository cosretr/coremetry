package problemdetect

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/problemdetect/vmtest"
)

// 1.400 servislik filoda yük: dakikada en çok 8 VM isteği, tik 20 saniyenin
// altında, servislerin hepsi ölçülür. Süre sahte VM'in işini de içerir; gerçek
// VM'in cevap süresi burada ÖLÇÜLMEZ.
func TestFleetOf1400StaysInBudget(t *testing.T) {
	const n, minutes = 1400, 32
	services := fleet(n)
	var x vmtest.Extra
	for i := range services {
		services[i] = routed(services[i], rota("/a", constant(60)), rota("/b", constant(40)))
		x.Deps = append(x.Deps, db(services[i].Name, fmt.Sprintf("db%d", i%40), constant(200)),
			vmtest.Dep{Caller: services[i].Name, Target: services[(i+1)%n].Name, Family: "http", At: constant(80)})
		if i%10 == 0 {
			x.Lag = append(x.Lag, vmtest.Gauge{Service: services[i].Name, Name: "olay", At: func(time.Time) (float64, bool) { return 5, true }})
		}
	}
	vm, d := auxSetup(t, Options{}, x, services...)
	var took []time.Duration
	var asked []int
	var r Result
	learned := -1
	for m := range minutes {
		prev, began := vm.Requests(), time.Now()
		r = tick(t, d, m)
		took, asked = append(took, time.Since(began)), append(asked, vm.Requests()-prev)
		if learned < 0 && r.Coverage.Learning == 0 && r.Coverage.Measured == n {
			learned = m
		}
	}
	total := 0
	for _, a := range asked {
		total += a
	}
	slices.Sort(took)
	t.Logf("istek/dk en çok %d, ortalama %.1f; tik ortanca %v, p95 %v, en uzun %v; öğrenme %d. dakikada bitti; %+v",
		slices.Max(asked), float64(total)/minutes, took[minutes/2], took[minutes*95/100], took[minutes-1], learned, r.Coverage)
	if slices.Max(asked) > maxPerMinute || took[minutes-1] > 20*time.Second || r.Coverage.Measured != n || learned < 0 || len(r.Events) > 0 {
		t.Errorf("bütçe aşıldı ya da filo eksik okundu")
	}
}
