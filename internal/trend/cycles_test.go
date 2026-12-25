package trend

import (
	"math"
	"testing"
)

// saw — dakikada bir örnek, 6 saat: tur başında dip, sonunda ani düşüş.
func saw(periodMin, phase int) (xs, ys []float64) {
	for m := 0; m <= 360; m++ {
		xs = append(xs, float64(m)/60)
		ys = append(ys, 1000+1600*float64((m+phase)%periodMin)/float64(periodMin))
	}
	return xs, ys
}

func every(k int, xs, ys []float64) (ox, oy []float64) {
	for i := 0; i < len(xs); i += k {
		ox, oy = append(ox, xs[i]), append(oy, ys[i])
	}
	return ox, oy
}

// Testere dişi hiçbir başlangıçta "artıyor" sayılmaz ve hep en az 3 tam tur verir.
func TestSawtoothIsNeverSteadyGrowth(t *testing.T) {
	lim := LeakLimits{MinR2: 0.85, MinGrowthPct: 20, MinGrowthB: 100}
	for _, period := range []int{20, 30, 60} {
		for phase := 0; phase < period; phase++ {
			xs, ys := saw(period, phase)
			gx, gy := every(5, xs, ys)
			if st := Steady(gx, gy, 73, lim.Rule()); st.OK {
				t.Fatalf("%d dk, başlangıç %d: artıyor dedi (R² %.2f)", period, phase, st.R2)
			}
			c := Cycles(xs, ys)
			if c.Full < 3 || math.Abs(c.Period*60-float64(period)) > 1 || math.Abs(c.LowDrift) > 0.05 {
				t.Fatalf("%d dk, başlangıç %d: %+v", period, phase, c)
			}
		}
	}
}

func TestCycles(t *testing.T) {
	line := func(f func(m float64) float64) ([]float64, []float64) {
		var xs, ys []float64
		for m := 0; m <= 360; m++ {
			xs, ys = append(xs, float64(m)/60), append(ys, f(float64(m)))
		}
		return xs, ys
	}
	for _, c := range []struct {
		name    string
		f       func(m float64) float64
		minFull int
		maxFull int
		drift   bool
	}{
		{"düz", func(float64) float64 { return 5 }, 0, 0, false},
		{"düz artış", func(m float64) float64 { return m }, 0, 0, false},
		{"tek düşüş", func(m float64) float64 { return math.Mod(m, 200) }, 0, 0, false},
		{"150 dakikalık tur: 3'ten az", func(m float64) float64 { return math.Mod(m, 150) }, 0, 2, false},
		{"dipleri yükselen", func(m float64) float64 { return m/2 + 200*math.Mod(m, 40)/40 }, 3, 9, true},
	} {
		xs, ys := line(c.f)
		got := Cycles(xs, ys)
		if got.Full < c.minFull || got.Full > c.maxFull || (got.LowDrift > 0.2) != c.drift {
			t.Errorf("%s: %+v", c.name, got)
		}
	}
	if got := Cycles(nil, nil); got.Full != 0 {
		t.Errorf("boş seri: %+v", got)
	}
}

func TestLeakLimitsGrown(t *testing.T) {
	l := LeakLimits{MinR2: 0.85, MinGrowthPct: 20, MinGrowthB: 100}
	for _, c := range []struct {
		from, to float64
		want     bool
	}{{500, 620, true}, {500, 590, false}, {1000, 1150, false}, {100, 190, false}, {0, 100, true}} {
		if got := l.Grown(c.from, c.to); got != c.want {
			t.Errorf("%v → %v: %v", c.from, c.to, got)
		}
	}
}
