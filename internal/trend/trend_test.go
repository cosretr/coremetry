package trend

// trend_test.go — v0.10.2515: Steady düzenlilik kuralları (pod_mem_leak'in
// çekirdeği). Seriler 6 sa / 5 dk (73 nokta), x saat, y MiB; deterministik.

import (
	"math"
	"testing"
)

const pts = 73 // 6 sa / 5 dk + 1

func series(f func(h float64, i int) float64) ([]float64, []float64) {
	xs, ys := make([]float64, pts), make([]float64, pts)
	for i := range xs {
		h := float64(i) * 5 / 60
		xs[i], ys[i] = h, f(h, i)
	}
	return xs, ys
}

var rule = SteadyRule{MinR2: 0.85, MinCoverage: 0.8, MaxStepFrac: 0.5, MinLastThirdFrac: 0.2}

func TestLinRegExact(t *testing.T) {
	s, c, r2 := LinReg([]float64{0, 1, 2, 3}, []float64{1, 3, 5, 7})
	if s != 2 || c != 1 || r2 != 1 {
		t.Fatalf("got %v %v %v", s, c, r2)
	}
	if s, c, r2 := LinReg([]float64{1}, []float64{5}); s != 0 || c != 0 || r2 != 0 {
		t.Fatal("tek nokta sıfır dönmeli")
	}
}

func TestSteady(t *testing.T) {
	// küçük deterministik gürültü (±3 MiB)
	noise := func(i int) float64 { return 3 * math.Sin(float64(i)*1.7) }
	cases := []struct {
		name   string
		f      func(h float64, i int) float64
		drop   int // sondan değil: her drop'uncu noktayı at (0 = hiç)
		ok     bool
		reason string
	}{
		{"düzenli sızıntı", func(h float64, i int) float64 { return 512 + 45*h + noise(i) }, 0, true, ""},
		{"ısınıp düzleşen (plato)", func(h float64, i int) float64 { return 512 + 400*(1-math.Exp(-h/0.6)) + noise(i) }, 0, false, ReasonFit},
		{"geç plato (son üçte bir düz)", func(h float64, i int) float64 { return 512 + 100*math.Min(h, 4) + noise(i) }, 0, false, ReasonFlattened},
		{"tek basamak (R² düşük)", func(h float64, i int) float64 {
			if h >= 3 {
				return 900 + 2*h + noise(i)
			}
			return 500 + 2*h + noise(i)
		}, 0, false, ReasonFit},
		{"testere dişi + artış", func(h float64, i int) float64 { return 400 + 60*h + 25*math.Mod(h*6, 1) }, 0, true, ""},
		{"düz testere dişi", func(h float64, i int) float64 { return 600 + 80*math.Mod(h*6, 1) }, 0, false, ReasonFit},
		{"eksik veri", func(h float64, i int) float64 { return 512 + 45*h }, 3, false, ReasonCoverage},
		{"düşen", func(h float64, i int) float64 { return 900 - 30*h + noise(i) }, 0, false, ReasonFit},
	}
	for _, c := range cases {
		xs, ys := series(c.f)
		if c.drop > 0 {
			var kx, ky []float64
			for i := range xs {
				if i%c.drop != 0 {
					kx, ky = append(kx, xs[i]), append(ky, ys[i])
				}
			}
			xs, ys = kx, ky
		}
		got := Steady(xs, ys, pts, rule)
		if got.OK != c.ok || got.Reason != c.reason {
			t.Errorf("%s: OK=%v reason=%q (R²=%.3f slope=%.2f last=%.2f step=%.1f) beklenen OK=%v %q",
				c.name, got.OK, got.Reason, got.R2, got.Slope, got.LastThirdSlope, got.MaxStep, c.ok, c.reason)
		}
	}
}

// Basamak kuralı tek başına (R² eşiği gevşek): eğimli seride büyümenin
// yarısından büyük tek sıçrama.
func TestSteadyStep(t *testing.T) {
	xs, ys := series(func(h float64, i int) float64 {
		if h >= 3 {
			return 900 + 30*h
		}
		return 500 + 30*h
	})
	got := Steady(xs, ys, pts, SteadyRule{MinR2: 0.5, MinCoverage: 0.8, MaxStepFrac: 0.5, MinLastThirdFrac: 0.2})
	if got.Reason != ReasonStep {
		t.Fatalf("basamak beklenirdi: %+v", got)
	}
}

// Üçte bir medyanı: ortası çökük seri (R² eşiği gevşek).
func TestSteadyThirds(t *testing.T) {
	xs, ys := series(func(h float64, i int) float64 {
		switch {
		case h < 2:
			return 500 + 50*h
		case h < 4:
			return 520 // orta üçte birin medyanı ilk üçte birinkinin altında
		default:
			return 610 + 60*(h-4)
		}
	})
	got := Steady(xs, ys, pts, SteadyRule{MinR2: 0.3, MinCoverage: 0.8, MaxStepFrac: 0.9, MinLastThirdFrac: 0.2})
	if got.Reason != ReasonThirds {
		t.Fatalf("beklenmedik OK: %+v", got)
	}
}
