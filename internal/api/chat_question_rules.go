package api

// chat_question_rules.go — sorunun şeklinden seçilen kısa kurallar ve hazır
// okumalar (v2 sohbet). Metinler copilot/prompts_question_rules.go'da.

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/cilcenk/coremetry/internal/copilot"
)

var (
	askedThresholdRe = regexp.MustCompile(`(\d{1,6}(?:[.,]\d+)?)\s*(ms|milisaniye|sn|saniye|s)['’]?\p{L}*\s+(?:alt|üst|üzer|aş|geç)`)
	repeatAskRe      = regexp.MustCompile(`(aynı (saat|zaman)|bu saat).*\b(ol(ur|uyor|acak)|tekrar)|tekrar(lar| eder| ediyor| olur)|her gün (mü|ol)|yine olur`)
)

// askedThresholdMs — SAF: "200 ms altında" → 200 (0 = eşik yok).
func askedThresholdMs(q string) float64 {
	m := askedThresholdRe.FindStringSubmatch(normalizeGuidedMsg(q))
	if m == nil {
		return 0
	}
	v, err := strconv.ParseFloat(strings.ReplaceAll(m[1], ",", "."), 64)
	if err != nil {
		return 0
	}
	if m[2] == "sn" || m[2] == "saniye" || m[2] == "s" {
		v *= 1000
	}
	return v
}

// whoDeployedAsk — SAF: "kim deploy etti".
func whoDeployedAsk(q string) bool {
	toks := guidedTokens(normalizeGuidedMsg(q))
	return hasDeploySignal(toks) && (hasTok(toks, "kim", "kimin", "kimler") || tokenHasPrefix(toks, "kimdi"))
}

// questionRulesFor — SAF: prevAnswer, önceki cevap ("peki o niye öyle").
func questionRulesFor(q, prevAnswer string) []copilot.QuestionRule {
	low := normalizeGuidedMsg(q)
	toks := guidedTokens(low)
	var out []copilot.QuestionRule
	if hasTok(toks, "hangisi") || tokenHasPrefix(toks, classCompareStems...) {
		out = append(out, copilot.RuleCompareWords)
	}
	if askedThresholdMs(q) > 0 {
		out = append(out, copilot.RuleThreshold)
	}
	if repeatAskRe.MatchString(low) {
		out = append(out, copilot.RuleRepeat)
	}
	why := hasWhySignal(toks) || tokenHasPrefix(toks, "nereden", "nerden", "kaynak")
	if why && !hasErrorSignal(toks) && (hasLatencyAsk(low) || len(toks) <= 4 && hasLatencyAsk(normalizeGuidedMsg(prevAnswer))) {
		out = append(out, copilot.RuleSlowTrace)
	}
	if whoDeployedAsk(q) {
		out = append(out, copilot.RuleWhoDeployed)
	}
	return out
}

// ── filo geneli endpoint sorusu ──────────────────────────────────────

var worseStems = []string{"kötüleş", "bozul", "yavaşla", "geriledi", "regres"}

// fleetEndpointSort — SAF: bütün servislerin endpoint'lerini soran soru →
// get_operation_health sırası ("" = bu şekil değil).
func fleetEndpointSort(q string) string {
	low := normalizeGuidedMsg(q)
	toks := guidedTokens(low)
	if !tokenHasPrefix(toks, "endpoint") || namesIdentifier(q) || hasTeamWord(toks) || hasTeamSelfSignal(toks) || hasHowToShape(toks) || hasLogSignal(toks) ||
		hasWhySignal(toks) || hasDeploySignal(toks) || tokenHasPrefix(toks, "servis", "service", "trace", "bu", "şu", "son") && tokenHasPrefix(toks, "servisin", "trace") {
		return ""
	}
	switch {
	case leastAsk(toks): // okuma yalnız azalan sıralar
		return ""
	case tokenHasPrefix(toks, worseStems...):
		return "worsened"
	case !hasTok(toks, "en"):
		return ""
	case hasErrorSignal(toks) && tokenHasPrefix(toks, "oran", "yüzde"):
		return "error_rate"
	case worstErrorWord(toks):
		return "errors"
	case hasLatencyAsk(low):
		return "p99"
	case tokenHasPrefix(toks, "çağr", "istek", "trafik", "kullanıl", "yoğun"):
		return "calls"
	}
	return ""
}

// ── sunucu (host) sorusu ─────────────────────────────────────────────

// hostAskArgs — SAF: "windows sunucuların diski dolmuş mu" → list_hosts
// argümanları (ok=false: sunucu doluluk sorusu değil).
func hostAskArgs(q string) (map[string]any, bool) {
	toks := guidedTokens(normalizeGuidedMsg(q))
	if !tokenHasPrefix(toks, "sunucu", "host", "makine", "server") || namesIdentifier(q) || hasHowToShape(toks) || hasLogSignal(toks) ||
		hasTeamWord(toks) || hasTeamSelfSignal(toks) || hasDeploySignal(toks) || tokenHasPrefix(toks, "servis", "pod", "trace", "sahib", "kim", "lisans", "destek") {
		return nil, false
	}
	a := map[string]any{}
	switch {
	case tokenHasPrefix(toks, "disk"):
		a["metric"] = "disk"
	case tokenHasPrefix(toks, "bellek", "belleğ", "memory", "ram"):
		a["metric"] = "memory"
	case tokenHasPrefix(toks, "cpu", "işlemci"):
		a["metric"] = "cpu"
	default:
		return nil, false
	}
	switch {
	case tokenHasPrefix(toks, "windows"):
		a["os"] = "windows"
	case tokenHasPrefix(toks, "linux"):
		a["os"] = "linux"
	}
	return a, true
}
