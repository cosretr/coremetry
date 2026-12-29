package e2e

import (
	"reflect"
	"strings"
	"testing"

	"github.com/cilcenk/coremetry/internal/problemcore/sim"
)

// TestCatalogSeeds — katalog başka tohumlarla: kabul tek tohumun şansına
// dayanmasın. Oran sınırı (%98) belgede yok; düşen koşular adıyla yazılır.
// Gürültü senaryosunda pay yoktur: sağlıklı seride açılan her Problem düşüştür.
// 25 ile 1 günden uzun senaryolar süre yüzünden dışarıda.
func TestCatalogSeeds(t *testing.T) {
	if testing.Short() {
		t.Skip("koşmadı: ek tohumlar -short ile atlanır")
	}
	runs, bad := 0, 0
	per := map[string]int{}
	for _, sc := range sim.Catalog() {
		if sc.Minutes > 1440 || sc.ID == 25 {
			continue
		}
		for k := range 10 {
			s := sc
			s.Seed += int64(k+1) * 1_000_003
			for _, off := range sc.OffsetsSec {
				r := play(s, off, false)
				runs++
				if !r.rep.Pass {
					bad++
					per[r.name]++
					if sc.Noise {
						t.Errorf("%s gürültüde Problem: ek tohum %d kayma %d", r.name, k+1, off)
					}
					t.Logf("%s ek tohum %d kayma %d: %s", r.name, k+1, off, strings.Join(r.rep.Fails, "; "))
				}
			}
		}
	}
	t.Logf("ek tohumlar: %d koşu, %d düştü: %v", runs, bad, per)
	if float64(bad) > 0.02*float64(runs) {
		t.Errorf("%d / %d koşu düştü", bad, runs)
	}
}

// Aynı senaryo iki koşuda aynı sonucu verir (seriler çekirdeklere bölünse de).
func TestRunDeterministic(t *testing.T) {
	for _, sc := range sim.Catalog() {
		if sc.ID != 4 && sc.ID != 18 && (sc.ID != 25 || testing.Short()) {
			continue
		}
		a, b := run(sc, 0, false), run(sc, 0, false)
		if !reflect.DeepEqual(a.Problems, b.Problems) || !reflect.DeepEqual(a.Ops, b.Ops) || a.Notifications != b.Notifications {
			t.Errorf("%d%s: iki koşu farklı", sc.ID, sc.Variant)
		}
	}
}
