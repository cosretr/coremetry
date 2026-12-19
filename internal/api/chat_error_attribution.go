package api

// chat_error_attribution.go — canlı QA 2026-12-19 (operatör onayı): "X
// hataları hangi alt servisten kaynaklanıyor?" / "X hangi servise giderken
// hata alıyor?" İLK turda servis sağlığı süpürmesine gidiyordu; hedef sorusu
// (hasPeerSignal) yalnız önceki turda gecikme/hata konuşulduysa trace
// kırılımına geçiyordu (v0.10.1327, chat_trace_drill.go). Artık hata işareti +
// kaynak işareti ilk turda da trace_drill rotasına gider ve demet HATA
// KAYNAĞI biçiminde okunur (guidedErrorAttributionBundle):
//   1. aşağı çağrı kenarları (topology_edges_5m, MV): hedef başına hata sayısı,
//      çağrı, hata %, aşağı hataların içindeki pay;
//   2. hata dağılımı (get_service_health 3-4. bölüm, kök-neden demetiyle aynı
//      okuma ve önbellek — chat_root_cause_errors.go);
//   3. en yavaş 1–2 HATALI trace'in kritik yolu + o trace'lerin logları (örnek
//      hata mesajı).
// Geçmişli "nereye giderken timeout almış" (gecikme sorusu) bugünkü en yavaş
// trace demetinde kalır.

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/sourcestate"
)

// errorAttributionOverridable — hata kaynağı sorusunun ezebileceği rotalar:
// sağlık / problem / exception / topoloji kademeleri. Log rotası (log sorusu
// logda kalır), kök neden, trace, çift ve endpoint rotaları aynen.
var errorAttributionOverridable = map[guidedIntent]bool{
	guidedNone: true, guidedServiceHealth: true, guidedProblems: true,
	guidedServiceExceptions: true, guidedServiceTopology: true,
}

// hasStrongErrorSourceCue — SAF: tek başına aşağı-kaynak soran işaret
// ("kaynaklanıyor", "giderken", "nereye", "downstream", "alt servis",
// "coming from"). Özne ekran servisi olabilir.
func hasStrongErrorSourceCue(toks []string) bool {
	if tokenHasPrefix(toks, "kaynaklan", "originat", "nereye", "giderken", "downstream") {
		return true
	}
	for i := 0; i+1 < len(toks); i++ {
		if toks[i] == "alt" && strings.HasPrefix(toks[i+1], "servis") { // "alt" TAM jeton ("altyapı" değil)
			return true
		}
		if toks[i] == "coming" && toks[i+1] == "from" {
			return true
		}
	}
	return false
}

// hasWeakErrorSourceCue — SAF: "hangi servisten / servise / bağımlılıktan /
// hedefte", "kime" — yalnız açık özne servisle (yoksa filo sorusu: "hangi
// servis hata veriyor"). Yalın "servis/servisler" sayılmaz.
func hasWeakErrorSourceCue(toks []string) bool {
	for i, t := range toks {
		if t == "kime" {
			return true
		}
		if t == "hangi" || t == "which" {
			for j := i + 1; j < len(toks) && j <= i+2; j++ {
				if tokenHasPrefix(toks[j:j+1], "servisten", "servise", "bağımlılık", "hedef", "dependenc") {
					return true
				}
			}
		}
	}
	return false
}

// isKimeOwnershipAsk — SAF: "kime ait / kime atanmış / kime atandı" sahiplik
// sorusudur, hata kaynağı değil.
func isKimeOwnershipAsk(toks []string) bool {
	for i := 0; i+1 < len(toks); i++ {
		if toks[i] == "kime" && tokenHasPrefix(toks[i+1:i+2], "ait", "atan") {
			return true
		}
	}
	return false
}

// hasThisServiceCue — SAF: "bu servis(in) …" ekran servisini özne yapar.
func hasThisServiceCue(toks []string) bool {
	for i := 0; i+1 < len(toks); i++ {
		if toks[i] == "bu" && strings.HasPrefix(toks[i+1], "servis") {
			return true
		}
	}
	return false
}

// errorAttributionAsk — SAF: hata işareti + kaynak işareti (güçlü ya da zayıf).
// Demet seçimi içindir; rota kararı errorAttributionRoute'ta (özne kuralıyla).
func errorAttributionAsk(norm string) bool {
	toks := guidedTokens(norm)
	if !hasErrorSignal(toks) || isKimeOwnershipAsk(toks) {
		return false
	}
	return hasStrongErrorSourceCue(toks) || hasWeakErrorSourceCue(toks)
}

// errorAttributionRoute — SAF: ilk turda da hata kaynağı sorusu → trace_drill.
// explicitSvc: soruda AÇIKÇA anılan servis (extractServiceEntity). Açık özne
// yoksa ekran servisi yalnız güçlü işaretle ya da "bu servis" + zayıf işaretle
// özne olur ("hangi servis hata veriyor?" filo sorusu, "hangi altyapıda hata
// var" kaynak sorusu değil). Log sorusu logda kalır.
func errorAttributionRoute(route guidedRoute, norm, explicitSvc, ctxService string) (guidedRoute, bool) {
	toks := guidedTokens(norm)
	if !errorAttributionOverridable[route.Intent] || !errorAttributionAsk(norm) || hasLogSignal(toks) {
		return route, false
	}
	if hasWhySignal(toks) && route.Intent == guidedNone {
		return route, false
	}
	strong := hasStrongErrorSourceCue(toks)
	var svc string
	switch {
	case explicitSvc != "":
		svc = explicitSvc
		if route.Service != "" {
			svc = route.Service
		}
	case strong || hasThisServiceCue(toks):
		svc = route.Service
		if svc == "" {
			svc = ctxService
		}
	}
	if svc == "" {
		return route, false
	}
	return guidedRoute{Intent: guidedTraceDrill, Service: svc, Env: route.Env, EnvInherited: route.EnvInherited}, true
}

// guidedTraceDrillBundleFor — trace_drill demeti: hata kaynağı sorusu hata
// kaynağı demetini, diğerleri bugünkü en yavaş trace demetini okur.
func (s *Server) guidedTraceDrillBundleFor(ctx context.Context, emit func(string, any), service, env, question string, from, to time.Time, rangeS int64) (string, string, error) {
	if errorAttributionAsk(normalizeGuidedMsg(question)) {
		return s.guidedErrorAttributionBundle(ctx, emit, service, env, from, to, rangeS)
	}
	return s.guidedTraceDrillBundle(ctx, emit, service, env, from, to, rangeS)
}

// errAttribEdgesMax — okunan aşağı kenar tavanı (DownstreamEdges ≤30).
const errAttribEdgesMax = 30

// renderDownstreamErrorShareTR — SAF: aşağı kenarlar → hata sayısı / payı.
// Okuma hatası "hata yok" demez.
func renderDownstreamErrorShareTR(service string, edges []chstore.DownstreamEdge, err error) string {
	if err != nil {
		return "AŞAĞI ÇAĞRILAR OKUNAMADI (" + string(sourcestate.Classify(err)) + ") — hatanın hangi aşağı servisten geldiği bilinmiyor; hedef UYDURMA.\n"
	}
	if len(edges) == 0 {
		return fmt.Sprintf("AŞAĞI ÇAĞRILAR: %s pencerede hiçbir aşağı hedefi çağırmamış (topology_edges_5m) — hatalar bir aşağı servisten gelmiyor; servisin kendi operasyonlarına bak.\n", service)
	}
	var total uint64
	for _, e := range edges {
		total += e.Errors
	}
	unit := "örneklenmiş span"
	if edges[0].Weighted {
		unit = "temsil edilen çağrı"
	}
	var b strings.Builder
	if total == 0 {
		fmt.Fprintf(&b, "AŞAĞI ÇAĞRILAR (%s; topology_edges_5m; yalnız çağrı sayısına göre ilk %d hedef okundu): okunan %d hedefte hata yok — hata bu hedeflerden gelmiyor; daha az çağrılan hedefler okunmadı, onlar için \"yok\" deme. Servisin kendi operasyonlarına da bak.\n", unit, errAttribEdgesMax, len(edges))
		return b.String()
	}
	rows := append([]chstore.DownstreamEdge(nil), edges...)
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].Errors > rows[j].Errors })
	fmt.Fprintf(&b, "AŞAĞI ÇAĞRI HATALARI (%s; topology_edges_5m; çağrı sayısına göre ilk %d hedef okundu; okunanlarda toplam %d aşağı hata, hata sayısına göre):\n", unit, errAttribEdgesMax, total)
	shown := 0
	for _, e := range rows {
		if e.Errors == 0 || shown >= 8 {
			break
		}
		shown++
		kind := ""
		if e.Kind != "" {
			kind = " (" + e.Kind + ")"
		}
		fmt.Fprintf(&b, "- %s%s: %d hata / %d çağrı (hata %%%.1f), aşağı hataların %%%.0f'i\n",
			e.Target, kind, e.Errors, e.Calls, 100*float64(e.Errors)/float64(max(e.Calls, 1)), 100*float64(e.Errors)/float64(total))
	}
	if clean := len(rows) - shown; clean > 0 {
		fmt.Fprintf(&b, "- diğer %d hedef: hata yok ya da listelenmedi\n", clean)
	}
	return b.String()
}

// errorAttributionRuleTR — anlatım kuralı.
const errorAttributionRuleTR = "KURAL: Cevabın ilk cümlesi hataların en çok geldiği aşağı servis(ler)i hata sayısı ve payıyla söyler (AŞAĞI ÇAĞRI HATALARI satırlarından aynen). " +
	"Ardından hatalı trace kırılımından ya da loglardan bir örnek hata mesajını aynen ver. " +
	"Aşağı çağrılarda hata yoksa bunu söyle ve hatanın servisin kendi operasyonlarında olduğunu belirt. " +
	"Kanıtta olmayan servis adı, sayı ya da mesaj UYDURMA; sağlık hükmü (Sağlıklı / Dikkat / Sorunlu) yazma.\n"

// guidedErrorAttributionBundle — hata kaynağı demeti (dosya başı).
func (s *Server) guidedErrorAttributionBundle(ctx context.Context, emit func(string, any), service, env string, from, to time.Time, rangeS int64) (string, string, error) {
	var b strings.Builder
	fmt.Fprintf(&b, "SORU ŞEKLİ: hata kaynağı — %q servisinin hataları HANGİ aşağı servisten / hedeften geliyor.\n\n", service)

	n := emitGuidedStep(emit, "downstream_calls", `{"service":"`+service+`"}`)
	edges, eerr := s.store.DownstreamEdges(ctx, service, from, to, errAttribEdgesMax)
	edgeText := renderDownstreamErrorShareTR(service, edges, eerr)
	if env != "" && eerr == nil {
		edgeText += fmt.Sprintf("Not: aşağı çağrılar tüm ortamların toplamı — %q ortam süzgeci uygulanmadı.\n", env)
	}
	emitGuidedStepResult(emit, n, "downstream_calls", edgeText, eerr)
	b.WriteString(edgeText)

	s.guidedRootCauseErrorStep(ctx, emit, &b, service, env, from, to)

	m := emitGuidedStep(emit, "error_traces", withEnvArg(`{"service":"`+service+`","errors_only":true,"sort":"duration"}`, env))
	f := guidedTraceFilter(service, env, from, to)
	f.HasError = true
	rows, _, _, terr := s.store.GetTraces(ctx, f)
	if terr != nil {
		emitGuidedStepResult(emit, m, "error_traces", "", terr)
		fmt.Fprintf(&b, "\nHATALI TRACE'LER OKUNAMADI (%s) — örnek hata mesajı UYDURMA.\n", sourcestate.Classify(terr))
	} else {
		emitGuidedStepResult(emit, m, "error_traces", fmt.Sprintf("%d hatalı trace", len(rows)), nil)
		if drill := s.traceDrillEvidence(ctx, emit, pickErrorDrillTraces(rows), service, from, to); drill != "" {
			b.WriteString("\nHATALI TRACE KIRILIMI (örnek hata mesajı buradan):\n" + drill)
		} else {
			b.WriteString("\nPencerede hatalı trace yok — örnek hata mesajı verilemez.\n")
		}
	}
	b.WriteString("\n" + errorAttributionRuleTR)
	src := fmt.Sprintf("aşağı çağrı hataları (topology_edges_5m) + hata dağılımı + hatalı trace kritik yolu ve logları (son %s)", fmtAgoTR(rangeS))
	if env != "" {
		src += fmt.Sprintf(", ortam: %s", env)
	}
	return b.String(), src, nil
}

// pickErrorDrillTraces — SAF: en yavaş iki HATALI trace (tekrarsız).
func pickErrorDrillTraces(rows []chstore.TraceRow) []drillCandidate {
	rs := make([]chstore.TraceRow, 0, len(rows))
	for _, r := range rows {
		if r.HasError {
			rs = append(rs, r)
		}
	}
	sort.SliceStable(rs, func(i, j int) bool { return rs[i].DurationMs > rs[j].DurationMs })
	var out []drillCandidate
	for _, r := range rs {
		if len(out) == 2 {
			break
		}
		if len(out) == 1 && out[0].Row.TraceID == r.TraceID {
			continue
		}
		label := "en yavaş hatalı"
		if len(out) == 1 {
			label = "2. en yavaş hatalı"
		}
		out = append(out, drillCandidate{Row: r, Label: label})
	}
	return out
}
