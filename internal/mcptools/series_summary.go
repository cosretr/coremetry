package mcptools

import "math"

// series_summary.go — zaman serisinin modele giden özeti. Ham noktalar küçük
// modele bir şey söylemiyor: en düşük / ortalama / en yüksek / son değer
// sunucuda, TÜM noktalardan (inceltmeden önce) hesaplanır.

type seriesSummary struct {
	Unit string  `json:"unit"`
	Min  float64 `json:"min"`
	Avg  float64 `json:"avg"`
	Max  float64 `json:"max"`
	Last float64 `json:"last"`
}

// summarizeSeries — SAF: nokta yoksa nil (0 yazılmaz: sıfır ölçüm değildir).
func summarizeSeries[T any](pts []T, unit string, val func(T) float64) *seriesSummary {
	if len(pts) == 0 {
		return nil
	}
	s := seriesSummary{Unit: unit, Min: math.Inf(1), Max: math.Inf(-1)}
	sum := 0.0
	for _, p := range pts {
		v := val(p)
		s.Min, s.Max = math.Min(s.Min, v), math.Max(s.Max, v)
		sum += v
		s.Last = v
	}
	s.Min, s.Avg, s.Max, s.Last = sig4(s.Min), sig4(sum/float64(len(pts))), sig4(s.Max), sig4(s.Last)
	return &s
}

// sig4 — SAF: 4 anlamlı hane.
func sig4(v float64) float64 {
	if v == 0 || math.IsNaN(v) || math.IsInf(v, 0) {
		return v
	}
	m := math.Pow(10, 3-math.Floor(math.Log10(math.Abs(v))))
	return math.Round(v*m) / m
}
