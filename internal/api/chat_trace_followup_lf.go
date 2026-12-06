package api

// chat_trace_followup_lf.go — v0.10.2600 (docs/plans/spec-trace-followup-loop-first.md,
// operatör 2026-12-06: "modelin trace bağlamını görmesi ve araçları seçmesi
// mantıklı").
//
// Kusur (prod AI paketi 2026-12-06): trace açıkken sorulan takip sorusu
// döngü-önce turundan bloklanıyordu (panel bağlamı) ve guided kademesi trace
// takibi kararından ÖNCE koşuyordu. "hangi poda erişimde sorun var" pod
// sağlığına, "timeout mu yoksa <Sınıf>.java:57 mi" servis sağlığına gitti;
// rotalar trace'i görmeden servisin genelini anlattı ("Sağlıklı").
//
// Kural: ayar `cosre_conversation.loopFirstTraceFollowUp` açıkken (varsayılan)
// trace / span öznesinin takibi (drawerTraceFollowUp'ın aynı kararı) panel
// bağlamı yüzünden döngü-önce dışında KALMAZ. Tur döngü-önce turudur: guided ve
// orta kademeler atlanır, katalog 12 araç + bugünkü takibin kaynak kod aracı
// (sourceCodeToolsFor), istemde AKTİF BAĞLAM + önceki açıklama
// (traceFollowUpPromptTR) ve sayı denetimi aynen. Derin, kod turu, yapışkan
// kod, onay devamı ve yapısal açıklama (explainAsk) bugünkü gibi bloklar.
// Kapalıyken karar false: akış bayt bayt eski.

import (
	agentctx "github.com/cilcenk/coremetry/internal/ai/agent/context"
	"github.com/cilcenk/coremetry/internal/chstore"
)

// lfTraceFollowUpOn — ayar kapısı (alan yok / bilinmeyen = on).
func lfTraceFollowUpOn() bool {
	return chstore.CurrentCosreConversation().LoopFirstTraceFU != chstore.CosreArgFillOff
}

// lfTraceFollowUpTurn — SAF: bu istek döngü-önceye alınacak bir trace takibi
// mi (ayar ayrı okunur). Karar drawerTraceFollowUp'ın aynısıdır.
func lfTraceFollowUpTurn(on bool, explain, subject string, page *agentctx.PageContext) bool {
	if !on {
		return false
	}
	pageTraceID := ""
	if p := agentctx.Sanitize(page); p != nil {
		pageTraceID = p.TraceID
	}
	_, ok := drawerTraceFollowUp(explain, subject, pageTraceID)
	return ok
}

// loopFirstPanelBlocked — SAF: panel bağlamı döngü-önceyi blokluyor mu. Trace
// takibi açıksa bloklamaz; diğer özneler (exception, problem, log …) bugünkü gibi.
func loopFirstPanelBlocked(panelContext, traceFollowUpLF bool) bool {
	return panelContext && !traceFollowUpLF
}
