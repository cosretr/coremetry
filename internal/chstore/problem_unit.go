package chstore

import "strings"

// ProblemMetricUnit — problem satırındaki sayının BİRİMİ (v0.10.405, CoSRE
// denetimi P4). api'den buraya taşındı ki problemi modele anlatan HER yol
// (tık anında explain, arka plan açıklayıcısı, olay ve runbook satırları)
// aynı birimi yazsın: error_rate yüzde puanı (evaluator `* 100`), gecikme
// aileleri ms, throughput req/s; tanınmayan metrik birimsiz kalır (tahmin
// yok — yanlış birim birimsizden kötü).
func ProblemMetricUnit(metric string) string {
	m := strings.ToLower(metric)
	switch {
	case strings.Contains(m, "error_rate") || strings.HasSuffix(m, "_pct") || strings.Contains(m, "percent"):
		return "%"
	case strings.Contains(m, "p50") || strings.Contains(m, "p95") || strings.Contains(m, "p99") ||
		strings.Contains(m, "latency") || strings.Contains(m, "duration"):
		return " ms"
	case m == "rps" || strings.Contains(m, "throughput") || strings.Contains(m, "req_per_s"):
		return " req/s"
	}
	return ""
}

// ProblemValueScale — Problem satırındaki Value/Threshold'u ProblemMetricUnit'in
// söylediği birime çeviren çarpan (denetim 2026-12-19 S1, B5). Kural
// değerlendiricisi error_rate'i yüzde puanı yazar (`* 100`), ama ML'den terfi
// eden satır ("anomaly-auto:", metrik error_rate) 0–1 KESİR saklar: api-gateway
// 0.0133 / 0.005 → CoSRE satırı "değer 0.01% / eşik 0.01%" diyordu (gerçek
// %1.33 / %0.5). Ön yüz aynı ayrımı yapıyor (alertDetailBoxes detailMeasureLine:
// `ruleId.startsWith('anomaly-auto:') && metric === 'error_rate'` → ratio);
// iki taraf aynı kuralı okusun diye kural tek: önek + tam metrik adı.
func ProblemValueScale(ruleID, metric string) float64 {
	if strings.HasPrefix(ruleID, PromotedAnomalyRulePrefix) && strings.TrimSpace(metric) == "error_rate" {
		return 100
	}
	return 1
}

// ProblemDisplay — modele ya da kullanıcıya yazılacak değer, eşik ve birim
// (ölçek uygulanmış). Problemi metne döken HER yol bunu kullanır.
func ProblemDisplay(p Problem) (value, threshold float64, unit string) {
	s := ProblemValueScale(p.RuleID, p.Metric)
	return p.Value * s, p.Threshold * s, ProblemMetricUnit(p.Metric)
}
