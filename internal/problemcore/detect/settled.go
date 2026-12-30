package detect

// settled.go — kalıcı seviye değişiminin kararlılığı (§8b, "Yeni olağan").

import (
	"cmp"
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
	groupDrift   = 1.15 // öbeğin sınırı: 8 saatin medyanı 24 saatinkinden gürültülüdür
	hourGroups   = 3    // SteadyHours: günün saatleri seviyelerine göre kaç öbeğe ayrılır
	waveSteps    = 4    // günlük dalgada komşu saatler arasındaki sıçrama: iki yoğun dönem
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

func near(x, ref, band float64) bool { return x <= ref*band && x*band >= ref }

// SteadyHours — günün bir bölümünde kötüleşen (ya da düzelen) seviyeyi ayırır:
// saatlerin yarıdan azı kayıyorsa günlük medyan yerinde durur. byHour: günün
// saati → değerleri, eskiden yeniye. Saatler seviyelerine göre öbeklenir (kayan
// saatler en üstte ya da en altta toplanır) ve her öbeğin en yeni/en eski gün
// oranının medyanı sınanır; tek saatin gürültüsü kararı bozmaz.
func SteadyHours(byHour map[int64][]float64) bool {
	type hour struct{ level, drift float64 }
	var l []hour
	for _, v := range byHour {
		if r := v[len(v)-1] / v[0]; !math.IsNaN(r) { // iki uç da ölçülemez: Settled sayar
			l = append(l, hour{Median(v), r})
		}
	}
	slices.SortFunc(l, func(a, b hour) int { return cmp.Or(cmp.Compare(a.level, b.level), cmp.Compare(a.drift, b.drift)) })
	for i := range hourGroups {
		var drift []float64
		for _, h := range l[i*len(l)/hourGroups : (i+1)*len(l)/hourGroups] {
			drift = append(drift, h.drift)
		}
		if len(drift) > 0 && !near(Median(drift), 1, groupDrift) {
			return false
		}
	}
	return true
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
