package detect

import (
	"math"
	"math/rand"
	"testing"

	"github.com/cilcenk/coremetry/internal/problemcore"
)

func TestTailP(t *testing.T) {
	for _, c := range []struct {
		failed, expected float64
		below            bool
	}{{13, 2, true}, {12, 2, false}, {29, 10, true}, {28, 10, false}} {
		if p := TailP(c.failed, c.expected); (p < 1e-6) != c.below {
			t.Errorf("TailP(%v, %v) = %v", c.failed, c.expected, p)
		}
	}
	for _, c := range [][2]float64{{0, 5}, {-1, 5}, {5, 0}, {5, -1}, {5, math.NaN()}, {math.NaN(), 5}} {
		if p := TailP(c[0], c[1]); p != 1 {
			t.Errorf("TailP(%v, %v) = %v, beklenen 1", c[0], c[1], p)
		}
	}
}

// Doğrudan toplamla karşılaştırma, iki hesap dalı da.
func TestTailPMatchesDirectSum(t *testing.T) {
	for _, l := range []float64{0.1, 0.5, 2, 10, 50, 400} {
		for k := 1; k <= int(2*l)+20; k++ {
			lg, _ := math.Lgamma(float64(k) + 1)
			term := math.Exp(float64(k)*math.Log(l) - l - lg)
			want := 0.0
			for i := k; i < k+2000; i++ {
				want += term
				term *= l / float64(i+1)
			}
			if got := TailP(float64(k), l); math.Abs(got-want) > 1e-9*want+1e-300 {
				t.Fatalf("λ=%v k=%d: %v, beklenen %v", l, k, got, want)
			}
		}
	}
	// Büyük hacim: sonlu, tekdüze.
	prev := 1.0
	for k := 0.99e6; k <= 1.01e6; k += 1000 {
		p := TailP(k, 1e6)
		if math.IsNaN(p) || p > prev {
			t.Fatalf("k=%v: %v (önceki %v)", k, p, prev)
		}
		prev = p
	}
}

func poisson(r *rand.Rand, l float64) int {
	limit, p, k := math.Exp(-l), r.Float64(), 0
	for p > limit {
		p *= r.Float64()
		k++
	}
	return k
}

func randMinute(r *rand.Rand, load, rate float64) Sample {
	n, failed := poisson(r, load), 0
	for i := 0; i < n; i++ {
		if r.Float64() < rate {
			failed++
		}
	}
	if n == 0 {
		return Sample{}
	}
	return Sample{Value: float64(failed) / float64(n), Load: float64(n), Failed: float64(failed), OK: true}
}

// Senaryo 47: arızasız sabit hata, 30 gün → 0 ateşleme.
func TestErrorRuleSilentOnSteadyErrors(t *testing.T) {
	r := rand.New(rand.NewSource(47))
	oldRule := 0
	for _, load := range []float64{20, 100, 200} {
		for _, base := range []float64{0.005, 0.02, 0.05} {
			fires := 0
			var w []Sample
			for m := 0; m < 30*24*60; m++ {
				w = append(w, randMinute(r, load, base))
				if len(w) > window {
					w = w[1:]
				}
				if v := Decide(problemcore.MErr, w, base, poolOf(w, base)); v.Fire {
					fires++
				} else if v.Violations >= minViolations && w[len(w)-1].Value >= v.Threshold {
					oldRule++
				}
			}
			if fires != 0 {
				t.Errorf("yük %v taban %v: %d ateşleme", load, base, fires)
			}
		}
	}
	if oldRule == 0 {
		t.Error("5'te 3 kuralı hiç sağlanmadı: seri havuz ve güven şartını sınamıyor")
	}
	t.Logf("havuz ve güven şartının tuttuğu dakika: %d", oldRule)
}

// %2 → %8, 100 istek/dk: denemelerin ≥ %95'i en geç 5. dakikada.
func TestErrorRuleCatchesStep(t *testing.T) {
	const trials, base = 200, 0.02
	r := rand.New(rand.NewSource(48))
	hit := 0
	for i := 0; i < trials; i++ {
		var w []Sample
		for m := 0; m < window; m++ {
			w = append(w, randMinute(r, 100, base))
		}
		for m := 0; m < 5; m++ {
			w = append(w, randMinute(r, 100, 0.08))
			if Decide(problemcore.MErr, w, base, poolOf(w, base)).Fire {
				hit++
				break
			}
		}
	}
	t.Logf("5. dakikaya kadar yakalanan: %d/%d", hit, trials)
	if hit*100 < trials*95 {
		t.Errorf("yakalama %d/%d, en az %%95 beklenir", hit, trials)
	}
}
