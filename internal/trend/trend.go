// Package trend — v0.10.2515: bellek sızıntısı eğiliminin SAF matematiği,
// tek yerde. İki çağıran:
//   - runtimesig (uygulamanın kendi runtime belleği, .NET heap / working set;
//     60 dk doğrusal uyum + R² + büyüme) — LinReg buradan, davranış aynı;
//   - ml pod_mem_leak (cluster metriğinden container working set; 6 sa) —
//     LinReg + Steady'nin ek düzenlilik kuralları.
//
// Steady kuralları (operatör isteği 2026-11-30: "düzenli memory'si artan"):
//  1. doğrusal uyum eğimi > 0 ve R² ≥ eşik;
//  2. üçte birler: her üçte birin medyanı bir öncekinden yüksek VE son
//     üçte birin kendi eğimi hâlâ pozitif (ısınıp düzleşen önbellek sızıntı
//     değil; gürültüye karşı en az bütün eğimin MinLastThirdFrac'ı);
//  3. basamak değil: tek adımdaki en büyük artış toplam (uyumdan) büyümenin
//     yarısını aşmaz;
//  4. veri yeterli: beklenen noktaların ≥ %80'i var.
//
// Testere dişi (GC döngüsü) yalnız bütün pencerenin uyumu 1–3'ü yine
// karşılıyorsa geçer.
package trend

import (
	"math"
	"sort"
)

// LinReg — en küçük kareler: eğim, kesişim, R². (runtimesig.linreg'den
// taşındı; aritmetik bayt bayt aynı.)
func LinReg(xs, ys []float64) (slope, icpt, r2 float64) {
	n := float64(len(xs))
	if n < 2 {
		return 0, 0, 0
	}
	var mx, my float64
	for i := range xs {
		mx += xs[i]
		my += ys[i]
	}
	mx /= n
	my /= n
	var sxx, sxy, syy float64
	for i := range xs {
		dx, dy := xs[i]-mx, ys[i]-my
		sxx += dx * dx
		sxy += dx * dy
		syy += dy * dy
	}
	if sxx == 0 {
		return 0, my, 0
	}
	slope = sxy / sxx
	icpt = my - slope*mx
	if syy > 0 {
		r2 = (sxy * sxy) / (sxx * syy)
	}
	return slope, icpt, r2
}

// Steady sonuç nedenleri (Reason; OK iken boş).
const (
	ReasonCoverage  = "coverage"  // beklenen noktaların < MinCoverage'ı
	ReasonFit       = "fit"       // eğim ≤ 0 ya da R² < MinR2
	ReasonThirds    = "thirds"    // üçte bir medyanları artmıyor
	ReasonFlattened = "flattened" // son üçte birin eğimi ≤ 0
	ReasonStep      = "step"      // tek basamak toplam büyümenin yarısından büyük
)

// SteadyRule — eşikler.
type SteadyRule struct {
	MinR2       float64 // ör. 0.85
	MinCoverage float64 // ör. 0.8
	MaxStepFrac float64 // ör. 0.5
	// MinLastThirdFrac — "son üçte bir hâlâ pozitif" gürültüye karşı: son
	// üçte birin eğimi bütün pencere eğiminin en az bu payı (ör. 0.2).
	MinLastThirdFrac float64
}

// SteadyResult — uyum + karar. Slope x biriminde (çağıranın seçtiği; ör. saat).
type SteadyResult struct {
	OK                bool
	Reason            string
	Slope, Icpt, R2   float64
	FitStart, FitEnd  float64 // uyumun ilk ve son x'teki değeri
	LastThirdSlope    float64
	MaxStep, Coverage float64
}

// Steady — SAF: xs artan sırada; expected = pencerede beklenen nokta sayısı.
func Steady(xs, ys []float64, expected int, r SteadyRule) SteadyResult {
	var out SteadyResult
	n := len(xs)
	if expected > 0 {
		out.Coverage = float64(n) / float64(expected)
	}
	if n < 6 || expected <= 0 || out.Coverage < r.MinCoverage {
		out.Reason = ReasonCoverage
		return out
	}
	out.Slope, out.Icpt, out.R2 = LinReg(xs, ys)
	out.FitStart, out.FitEnd = out.Slope*xs[0]+out.Icpt, out.Slope*xs[n-1]+out.Icpt
	if !(out.Slope > 0) || out.R2 < r.MinR2 {
		out.Reason = ReasonFit
		return out
	}
	// üçte birler x aralığına göre (eksik nokta kayması olmasın)
	span := xs[n-1] - xs[0]
	var parts [3][]int
	for i, x := range xs {
		k := int(3 * (x - xs[0]) / span)
		if k > 2 {
			k = 2
		}
		parts[k] = append(parts[k], i)
	}
	med := func(idx []int) float64 {
		v := make([]float64, len(idx))
		for j, i := range idx {
			v[j] = ys[i]
		}
		sort.Float64s(v)
		if len(v)%2 == 1 {
			return v[len(v)/2]
		}
		return (v[len(v)/2-1] + v[len(v)/2]) / 2
	}
	for _, p := range parts {
		if len(p) < 2 {
			out.Reason = ReasonCoverage
			return out
		}
	}
	if !(med(parts[0]) < med(parts[1]) && med(parts[1]) < med(parts[2])) {
		out.Reason = ReasonThirds
		return out
	}
	lx, ly := make([]float64, 0, len(parts[2])), make([]float64, 0, len(parts[2]))
	for _, i := range parts[2] {
		lx, ly = append(lx, xs[i]), append(ly, ys[i])
	}
	out.LastThirdSlope, _, _ = LinReg(lx, ly)
	if !(out.LastThirdSlope > 0) || out.LastThirdSlope < r.MinLastThirdFrac*out.Slope {
		out.Reason = ReasonFlattened
		return out
	}
	for i := 1; i < n; i++ {
		out.MaxStep = math.Max(out.MaxStep, ys[i]-ys[i-1])
	}
	if growth := out.FitEnd - out.FitStart; out.MaxStep > r.MaxStepFrac*growth {
		out.Reason = ReasonStep
		return out
	}
	out.OK = true
	return out
}
