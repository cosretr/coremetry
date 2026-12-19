package mcptools

// error_rate_names.go — 2026-12-19 (servis sağlığı / log / CoSRE audit'i S4,
// operatör kararı D1 a): "hata oranı" iki ayrı ölçüyü taşıyordu. Servis karosu
// metrikten (VictoriaMetrics, yalnız 5xx), Services / Operations / sağlık
// kontrolü / HÜKÜM span'den (hatalı span payı, 4xx dahil) okur; aynı ekranda
// %0.3 ile %5 yan yana "hata oranı" diye duruyordu. İki ad, her yüzey kendi
// kaynağını yazar. FE karşılıkları i18n kataloğunda `err.name.metric` /
// `err.name.span` (aynı sözcükler).
const (
	// ErrNameMetricTR — metrik RED'in hata oranı (HTTP 5xx; gRPC'de sunucu
	// hatası kodları). Örneklemeden bağımsız.
	ErrNameMetricTR = "hata oranı (5xx, metrik)"
	// ErrNameSpanTR — hatalı span'lerin saklanan span'lere oranı (span durumu
	// ERROR; 4xx dahil). Örneklenmiş veride trafik oranı değil.
	ErrNameSpanTR = "hatalı span payı (4xx dahil)"
)
