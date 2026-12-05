package chstore

// ml_latency_priority.go — v0.10.2564 (operatör fotoğrafları: 11 P1, 0 P2;
// 15–22 istek/dk servislerde P1; "normalde 100 ms" tabanında her ateşleme
// doğuştan P1, toparlanan koşu yaşla P1). ML servis yanıt süresi Problem'inin
// (`anomaly-auto:svc:*`, Metric p50_ms / p90_ms) KENDİ öncelik kuralı —
// onaylı karar D6 (DECISIONS: "gecikme … ≥ +300 ms VE ≥30 çağrı / 5 dk …
// Asla yalnız yüzde"):
//
//	P1 = oran ≥ 2 VE (değer − taban) ≥ 300 ms VE (çağrı biliniyorsa) ≥ 30 çağrı / 5 dk
//	P2 = diğer her durum; bayat-critical (4 sa) kuralı bu satırları ASLA terfi ettirmez
//
// Hata oranı satırları ve diğer aileler bugünkü merdivenle kalır.
//
// YÜK İŞARETİ: problems tablosunda çağrı kolonu yok (şema göçü yok); ML tiki
// Problem açıklamasına dedektörün ölçtüğü 5 dakikalık havuzdaki istek
// sayısını bir işaret cümlesiyle yazar (MLRTLoadSentence), öncelik ve problem
// standardı geri okur (ParseMLRTLoad) — request_split.go ile aynı desen. Manşet
// cümleyi taşımaz (StripRequestSplit atar).

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
)

const (
	// MLLatencyP1DeltaMs — D6 gecikme tabanı: P1 için değer − taban en az bu kadar (ms).
	MLLatencyP1DeltaMs = 300.0
	// MLLatencyP1Calls5m — D6 çağrı tabanı: P1 için 5 dakikada en az bu kadar çağrı.
	MLLatencyP1Calls5m = 30.0
)

// MLRTLoadSentence — SAF: açıklamadaki yük işareti cümlesi
// ("Son 5 dakikada 1.234 istek."). calls < 0 / NaN → "".
func MLRTLoadSentence(calls float64) string {
	if !finiteNonNeg(calls) {
		return ""
	}
	return "Son 5 dakikada " + groupInt(calls, '.') + " istek."
}

var mlRTLoadRe = regexp.MustCompile(`Son 5 dakikada ([0-9][0-9.]*) istek\.`)

// ParseMLRTLoad — SAF: açıklamadaki yük işaretinden 5 dakikalık çağrı sayısı.
func ParseMLRTLoad(desc string) (float64, bool) {
	m := mlRTLoadRe.FindStringSubmatch(desc)
	if m == nil {
		return 0, false
	}
	v, err := strconv.ParseFloat(strings.ReplaceAll(m[1], ".", ""), 64)
	return v, err == nil
}

// stripMLRTLoad — SAF: açıklamadan yük işaretini atar (manşete girmez).
func stripMLRTLoad(desc string) string {
	loc := mlRTLoadRe.FindStringIndex(desc)
	if loc == nil {
		return desc
	}
	return strings.TrimSpace(strings.TrimRight(desc[:loc[0]], " ") + desc[loc[1]:])
}

// isMLSvcLatencyRow — SAF: ML servis Problem'inin gecikme satırı mı.
func isMLSvcLatencyRow(p Problem) bool {
	return IsMLSvcProblem(p.RuleID) && (p.Metric == "p50_ms" || p.Metric == "p90_ms")
}

// mlLatencyProblemPriority — SAF: ML servis gecikme satırının önceliği (ok=false:
// satır bu aileden değil; genel merdiven sürer). info şiddeti çağırandan önce P3.
func mlLatencyProblemPriority(p Problem, cfg ProblemPriorityConfig) (string, string, *StdMsg, bool) {
	if !isMLSvcLatencyRow(p) {
		return "", "", nil, false
	}
	ratio := 0.0
	if p.Threshold > 0 {
		ratio = p.Value / p.Threshold
	}
	delta := p.Value - p.Threshold
	calls, known := ParseMLRTLoad(p.Description)
	rs, ds, th := fmt.Sprintf("%.1f", ratio), strconv.FormatFloat(math.Round(delta), 'f', 0, 64), fmt.Sprintf("%.1f", cfg.BigBreachRatio)
	switch {
	case ratio < cfg.BigBreachRatio:
		return "P2", "gecikme normalin " + rs + " katı (P1 için en az " + th + " kat ve +300 ms gerekir)",
			stdM("prio.latRatio", "ratio", rs, "thr", th), true
	case delta < MLLatencyP1DeltaMs:
		return "P2", "gecikme normalden yalnız +" + ds + " ms fazla (P1 için en az +300 ms gerekir)",
			stdM("prio.latDelta", "d", ds), true
	case known && calls < MLLatencyP1Calls5m:
		c := strconv.FormatFloat(math.Round(calls), 'f', 0, 64)
		return "P2", "son 5 dakikada yalnız " + c + " çağrı (P1 için en az 30 gerekir)",
			stdM("prio.latCalls", "n", c), true
	}
	if known {
		c := strconv.FormatFloat(math.Round(calls), 'f', 0, 64)
		return "P1", "gecikme normalin " + rs + " katı, +" + ds + " ms fazla, son 5 dakikada " + c + " çağrı",
			stdM("prio.latP1Calls", "ratio", rs, "d", ds, "n", c), true
	}
	return "P1", "gecikme normalin " + rs + " katı ve +" + ds + " ms fazla",
		stdM("prio.latP1", "ratio", rs, "d", ds), true
}

// mlLatencyFloor — SAF: D6 taban alanları (bildirim politikası impactFloorHold
// bunları değerlendirir): fark = değer − taban (5 dk havuz değerinden, ms),
// çağrı = yük işareti (dedektörün ölçtüğü 5 dakikalık istek).
func mlLatencyFloor(p Problem, fl *StdFloorMeasures) {
	if !isMLSvcLatencyRow(p) || p.Threshold <= 0 {
		return
	}
	fl.P99DeltaMs = f64(p.Value - p.Threshold)
	if c, ok := ParseMLRTLoad(p.Description); ok {
		fl.Calls5m = f64(c)
	}
}
