package detect

import (
	"math"
	"math/rand"
	"testing"

	"github.com/cilcenk/coremetry/internal/problemcore"
)

// Doğrudan toplamla karşılaştırma.
func TestTailNBMatchesDirectSum(t *testing.T) {
	for _, mu := range []float64{0.5, 4, 40, 400} {
		for _, phi := range []float64{0.01, 0.1, 1} {
			r := 1 / phi
			for _, k := range []int{1, 3, 10, 60, 500, 900} {
				want := 0.0
				for i := k; i < k+60000; i++ {
					a, _ := math.Lgamma(float64(i) + r)
					b, _ := math.Lgamma(r)
					c, _ := math.Lgamma(float64(i) + 1)
					want += math.Exp(a - b - c + r*math.Log(r/(r+mu)) + float64(i)*math.Log(mu/(r+mu)))
				}
				if got := TailNB(float64(k), mu, phi); math.Abs(got-want) > 1e-7*want+1e-12 {
					t.Errorf("μ=%v φ=%v k=%d: %v, beklenen %v", mu, phi, k, got, want)
				}
			}
		}
	}
	if TailNB(13, 2, 0) != TailP(13, 2) {
		t.Error("oynaklık 0 iken Poisson olmalı")
	}
	if TailNB(40, 10, 0.2) <= TailP(40, 10) {
		t.Error("oynak seride aynı sapma daha olası olmalı")
	}
}

func pastOf(r *rand.Rand, n int, load, base, sigma, bias float64) []Pool {
	var out []Pool
	for range n {
		var w []Sample
		for range window {
			w = append(w, randMinute(r, load, base*math.Exp(sigma*r.NormFloat64()-sigma*sigma/2)))
		}
		out = append(out, poolOf(w, base*(1+bias)))
	}
	return out
}

func TestSpread(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	if s := Spread(pastOf(r, 800, 200, 0.02, 0, 0)); s > 0.02 {
		t.Errorf("Poisson serisinde oynaklık %v", s)
	}
	if s := Spread(pastOf(r, 800, 200, 0.02, 0.5, 0)); s < 0.03 || s > 0.09 { // (e^0,25 − 1) ÷ 5 = 0,057
		t.Errorf("sigma 0,5: %v", s)
	}
	if s := Spread(pastOf(r, 800, 200, 0.02, 0, -0.2)); s < 0.04 || s > 0.09 { // taban %20 düşük: 0,25²
		t.Errorf("taban hatası: %v", s)
	}
	if s := Spread(pastOf(r, 100, 200, 0.02, 0.8, 0)); s != 0 {
		t.Errorf("az geçmişte oynaklık bilinmiyor sayılmalı: %v", s)
	}
	if s := Spread(pastOf(r, 800, 200, 0.02, 2, 0)); s != maxSpread && s < 0.5 {
		t.Errorf("çok oynak: %v", s)
	}
}

func errMins(load float64, failed ...float64) []Sample {
	var out []Sample
	for _, f := range failed {
		out = append(out, Sample{Value: f / load, Load: load, Failed: f, OK: true})
	}
	return out
}

func TestRepeatingFault(t *testing.T) {
	for _, c := range []struct {
		name   string
		failed []float64
		fire   bool
		onset  int
	}{
		{"iki pencere de bozuk", []float64{0, 60, 60, 0, 0, 0, 60, 0, 0, 60}, true, 1},
		{"önceki pencere temiz", []float64{0, 0, 0, 0, 0, 0, 0, 0, 60, 60}, false, 0},
		{"son dakika temiz", []float64{0, 60, 60, 0, 0, 60, 60, 0, 0, 0}, false, 0},
		{"tek ihlal", []float64{0, 60, 60, 0, 0, 0, 0, 0, 0, 60}, false, 0},
		{"önceki pencere rastlantı", []float64{0, 2, 0, 0, 0, 0, 0, 0, 60, 60}, false, 0},
	} {
		s := errMins(100, c.failed...)
		v := Decide(problemcore.MErr, s, 0.002, poolOf(s[5:], 0.002))
		if v.Fire != c.fire || (c.fire && v.Onset != c.onset) || v.Fire != (v.Reason == "") {
			t.Errorf("%s: %+v", c.name, v)
		}
	}
}

// Sıçramadan sonra 200 istekte 2–3 hata rastlantıdır; süren düşük oran değildir.
func TestCleanRunIgnoresChance(t *testing.T) {
	for _, c := range []struct {
		failed []float64
		want   int
	}{
		{[]float64{0, 50, 100, 50, 0, 2}, 2},
		{[]float64{0, 50, 100, 50, 3, 0}, 2},
		{[]float64{0, 50, 100, 50, 0, 0}, 2},
		{[]float64{0, 50, 100, 50, 0, 12}, 0},
		{[]float64{0, 12, 12, 12, 12, 12}, 0},
	} {
		s := errMins(200, c.failed...)
		if v := Decide(problemcore.MErr, s, 0.002, poolOf(s[1:], 0.002)); v.CleanRun != c.want {
			t.Errorf("%v: temiz %d, beklenen %d", c.failed, v.CleanRun, c.want)
		}
	}
}

// Dakikada 8 istekli endpoint'te tek hata eşiği aşar ama yük az: yargılanamaz
// dakika kapanışı süresiz ertelemez; yüksek oranlı az yüklü dakika erteler.
func TestLowLoadChanceDoesNotBlockClose(t *testing.T) {
	const base = 0.047
	for _, c := range []struct {
		failed []float64
		clear  bool
	}{
		{[]float64{3, 0, 1, 0, 0, 0}, true},
		{[]float64{3, 0, 1, 0, 0, 1}, true},
		{[]float64{0, 0, 6, 0, 0, 0}, false},
	} {
		s := errMins(8, c.failed...)
		if v := Decide(problemcore.MErr, s, base, poolOf(s[1:], base)); v.Clear != c.clear {
			t.Errorf("%v: %+v", c.failed, v)
		}
	}
}

func TestDownEvidence(t *testing.T) {
	for _, c := range [][5]int{{20, 10, 0, 20, 10}, {20, 10, 1, 20, 10}, {20, 10, 2, 5, 3}, {10, 10, 6, 5, 3}, {1, 1, 6, 1, 1}} {
		if w, n := DownEvidence(c[0], c[1], c[2]); w != c[3] || n != c[4] {
			t.Errorf("%v: %d dakikanın %d'i", c, w, n)
		}
	}
}
