// Package detect — Problem motoru v2'nin saf tespit kuralları
// (docs/anomaly/problem-motoru-v2.md §2.2–2.3, §8 D0 ve D2). Bu dosyada mantık
// yok.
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
// Spread = serinin geçmiş havuzlarının Poisson'dan fazla oynaklığı (Spread
// işlevi); 0 = ölçülmedi ya da yok, güven şartı düz Poisson'dur.
type Pool struct {
	Value    float64
	Calls    float64
	Failed   float64
	Expected float64
	Spread   float64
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
	Tail      bool    // güven şartı var (TailNB)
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
	CleanRun   int // sondan art arda ölçülmüş temiz dakika; güven şartlı ölçüde rastlantı dakikası da temizdir
	Threshold  float64
	Observed   float64
	Peak       float64
	PValue     float64

	Heavy bool // ihlal dizisi ağır (fast.go)
	Sure  bool // teyit beklemeden açılır
	Past  bool // ağır dizi açılmadan bitti: yalnız geçmiş kaydı
	Slow  bool // 30 dakikalık toplam ateşledi (steady.go); Onset uzun halkadadır
}
