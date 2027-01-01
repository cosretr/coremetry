package e2e

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/cilcenk/coremetry/internal/problemcore/sim"
)

// seeded — ayar tohumları 1–10, doğrulama tohumları 101 ve sonrası: kural yalnız
// ilkine bakılarak değişir, sonuç ikincisinden raporlanır.
func seeded(sc sim.Scenario, k int) sim.Scenario { sc.Seed += int64(k) * 1_000_003; return sc }

// TestValidationSeeds — sınav ve gürültü senaryoları doğrulama tohumlarında.
func TestValidationSeeds(t *testing.T) {
	if testing.Short() {
		t.Skip("koşmadı: doğrulama tohumları -short ile atlanır")
	}
	var heavy []int
	runs, bad, quiet, opened, briefs := 0, 0, 0, 0, 0
	per := map[string]int{}
	for _, sc := range append(sim.ExamCatalog(), sim.Catalog()...) {
		if sc.Minutes > 1440 || sc.ID == 25 {
			continue
		}
		for k := 101; k <= 103; k++ { // sınavda 101–110 koştu (§7.4)
			for _, off := range sc.OffsetsSec {
				r := play(seeded(sc, k), off, false)
				runs++
				if sc.Expect.Problems == 0 {
					quiet++
				}
				for _, p := range r.res.Problems {
					switch {
					case p.OpenNs > 0 && sc.Expect.Problems == 0:
						opened++
					case p.OpenNs == 0 && p.Status == "closed":
						briefs++
					}
				}
				if sc.Expect.DetectMaxMin == 5 {
					heavy = append(heavy, r.res.Detect...)
				}
				if !r.rep.Pass && knownExam[r.name] == "" && known[r.name] == "" {
					bad++
					per[r.name]++
					t.Logf("%s doğrulama tohumu %d kayma %d: %s", r.name, k, off, strings.Join(r.rep.Fails, "; "))
				}
			}
		}
	}
	slices.Sort(heavy)
	t.Logf("doğrulama: %d koşu, %d düştü %v; Problem beklenmeyen %d koşuda %d Problem, toplam %d kısa kayıt", runs, bad, per, quiet, opened, briefs)
	t.Logf("ağır arıza: n %d, medyan %d, p95 %d, en kötü %d", len(heavy), median(heavy), heavy[len(heavy)*95/100], worstOf(heavy))
	if float64(bad) > 0.02*float64(runs) {
		t.Errorf("%d / %d koşu düştü", bad, runs)
	}
}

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
			s := seeded(sc, k+1)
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
