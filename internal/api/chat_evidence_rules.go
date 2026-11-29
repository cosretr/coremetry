package api

// chat_evidence_rules.go — v0.10.2493 (docs/audit/cosre-convergence-audit.md
// C8): serbest döngü istemine kanıt disiplini eki, cosre_conversation
// .evidenceRules anahtarıyla (varsayılan kapalı). Ek sohbet çekirdeğinin
// (systemChat) ÖNÜNE girer: SON KONTROL ve DataNotInstruction sonda kalır.
// Kapalıyken "" — istem bayt bayt eskisi.

import "github.com/cilcenk/coremetry/internal/copilot"

// evidenceRulesLoopPromptTR — SAF: anahtar açıksa ek, değilse "".
func evidenceRulesLoopPromptTR(on bool) string {
	if !on {
		return ""
	}
	return copilot.ChatEvidenceRulesAddendum()
}
