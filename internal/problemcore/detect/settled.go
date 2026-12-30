package detect

// settled.go — kalıcı seviye değişiminin kararlılığı (§8b, "Yeni olağan").

import (
	"math"
	"slices"
)

const (
	// SettledHours — kararlılık için gereken ölçülmüş saat (3 gün).
	SettledHours = 72

	settledBand  = 1.5  // saatlik değerin medyana göre en büyük oranı
	settledOut   = 3    // bandın dışına çıkabilen saat (72'de ~%4)
	settledDrift = 1.10 // ilk ve son 24 ölçülmüş saatin medyan oranı; bucket çözünürlüğü artışı küçük gösterir
	settledNow   = 1.25 // en yeni 3 saatin medyana oranı
	settledLast  = 3
	waveSteps    = 4 // günlük dalgada komşu saatler arasındaki sıçrama: iki yoğun dönem
)

// Settled — seviye 3 gündür kararlı mı. v eskiden yeniye SettledHours saatlik
// değer; ölçülmeyen saat listede bulunmaz. Dalgalanma bandı, yavaş kötüleşme (ya
// da düzelme) ilk ve son günün farkını, yeni sıçrama son saatleri bozar.
func Settled(v []float64) bool {
	if len(v) != SettledHours {
		return false
	}
	m := Median(v)
	if !(m > 0) || math.IsInf(m, 0) {
		return false
	}
	near := func(x, ref, band float64) bool { return x <= ref*band && x*band >= ref }
	out := 0
	for i, x := range v {
		if !near(x, m, settledBand) {
			out++
		}
		if i >= len(v)-settledLast && !near(x, m, settledNow) {
			return false
		}
	}
	return out <= settledOut && near(Median(v[len(v)-24:]), Median(v[:24]), settledDrift)
}

// DailyWave — günün saatlerinin olağanları (0–23) günlük bir dalga mı. Saat başı
// inip çıkan arıza da her gün aynı saate denk gelebilir; onu sıçrama sayısı
// ayırır.
func DailyWave(usual map[int64]float64) bool {
	n := 0
	for h, a := range usual {
		if b, ok := usual[(h+1)%24]; ok && !(a <= b*settledBand && b <= a*settledBand) {
			n++
		}
	}
	return n <= waveSteps
}

// Median — sıralanmamış değerlerin medyanı; girdi değişmez. Boşta 0.
func Median(v []float64) float64 {
	if len(v) == 0 {
		return 0
	}
	v = slices.Sorted(slices.Values(v))
	n := len(v) / 2
	if len(v)%2 == 1 {
		return v[n]
	}
	return (v[n-1] + v[n]) / 2
}
