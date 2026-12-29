// Package detect — Problem motoru v2'nin saf tespit kuralları
// (docs/anomaly/problem-motoru-v2.md §2.2–2.3, §8 D0 ve D2). Bu dosyada mantık
// yok ve D0'dan sonra dondurulmuştur.
package detect

// Sample — bir dakikalık örnek. OK = false: o dakika ölçülmedi. Birimler
// problemcore ölçü adlarındaki gibidir (oran 0..1, süre ms, lag kayıt).
type Sample struct {
	Value  float64
	Load   float64
	Failed float64
	OK     bool
}

// Pool — 5 dakikalık havuz. Expected = max(taban, 0,001) × Calls; çağıran doldurur.
type Pool struct {
	Value    float64
	Calls    float64
	Failed   float64
	Expected float64
	OK       bool
}

// Rule — bir ölçünün eşik kuralı: eşik = max(Floor, taban × Rel, taban + Abs).
type Rule struct {
	Rel       float64
	Abs       float64
	Floor     float64
	MinLoad   float64 // istek/dk
	MinFailed float64 // havuzdaki başarısız istek
	Pooled    bool    // havuz şartı var
	Tail      bool    // Poisson güven şartı var
}

// Verdict — tespit kararı.
type Verdict struct {
	Fire       bool
	Hold       bool // açık olay uzar
	Clear      bool // pencere tam ölçüldü, ihlal yok
	Reason     string
	Violations int
	Measured   int
	Onset      int // örnekler içinde ilk ihlalin indisi; −1 = yok
	CleanRun   int // sondan art arda ölçülmüş temiz dakika
	Threshold  float64
	Observed   float64
	Peak       float64
	PValue     float64
}
