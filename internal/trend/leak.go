package trend

// LeakLimits — sızıntı kuralının ayarlanan eşikleri. İki okuyan: ml
// pod_mem_leak dedektörü ve pod sayfasının bellek cümlesi; aynı kural, tek yer.
type LeakLimits struct {
	MinR2        float64
	MinGrowthPct float64
	MinGrowthB   float64
}

// Rule — "düzenli artıyor"un sabit yarısı + ayarlanan R².
func (l LeakLimits) Rule() SteadyRule {
	return SteadyRule{MinR2: l.MinR2, MinCoverage: 0.8, MaxStepFrac: 0.5, MinLastThirdFrac: 0.2}
}

// Grown — büyüme tabanı: bayt ve yüzde birden.
func (l LeakLimits) Grown(from, to float64) bool {
	return to-from >= l.MinGrowthB && to >= from*(1+l.MinGrowthPct/100)
}
