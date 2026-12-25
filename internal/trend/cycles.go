package trend

import (
	"math"
	"slices"
)

// CyclesResult — inip çıkan bir serinin turları.
type CyclesResult struct {
	Full     int     // tepe ile tepe arasındaki tam tur sayısı
	Period   float64 // turların ortancası (x biriminde); düzensizse 0
	Low      float64 // dip ortancası
	High     float64 // tepe ortancası
	LowDrift float64 // son dipler − ilk dipler, salınımın payı olarak
}

// Cycles — SAF: yarı salınımdan küçük oynamalar gürültüdür. Pencerenin ucunda
// kalan yarım dalga sayılmaz; seri xs'e göre artan sırada gelir.
func Cycles(xs, ys []float64) CyclesResult {
	var out CyclesResult
	if len(xs) < 3 {
		return out
	}
	lo, hi := slices.Min(ys), slices.Max(ys)
	h := (hi - lo) / 2
	if h <= 0 {
		return out
	}
	var peaks, lows []int
	top, bot, dir := 0, 0, 0
	for i, y := range ys {
		if y > ys[top] {
			top = i
		}
		if y < ys[bot] {
			bot = i
		}
		switch {
		case dir >= 0 && ys[top]-y >= h:
			if top > 0 {
				peaks = append(peaks, top)
			}
			dir, bot = -1, i
		case dir <= 0 && y-ys[bot] >= h:
			if bot > 0 {
				lows = append(lows, bot)
			}
			dir, top = 1, i
		}
	}
	if len(peaks) < 2 || len(lows) < 2 {
		return out
	}
	out.Full = len(peaks) - 1
	gaps := make([]float64, out.Full)
	for i := range gaps {
		gaps[i] = xs[peaks[i+1]] - xs[peaks[i]]
	}
	if slices.Max(gaps) <= 2*slices.Min(gaps) {
		out.Period = median(gaps)
	}
	at := func(idx []int) []float64 {
		v := make([]float64, len(idx))
		for i, k := range idx {
			v[i] = ys[k]
		}
		return v
	}
	low, high := at(lows), at(peaks)
	out.Low, out.High = median(low), median(high)
	half := len(low) / 2
	if swing := out.High - out.Low; swing > 0 {
		out.LowDrift = (median(low[len(low)-half:]) - median(low[:half])) / swing
	} else {
		out.LowDrift = math.Inf(1)
	}
	return out
}

func median(in []float64) float64 {
	v := slices.Clone(in)
	slices.Sort(v)
	n := len(v) / 2
	if len(v)%2 == 1 {
		return v[n]
	}
	return (v[n-1] + v[n]) / 2
}
