package api

// trace_explain_narrative_code.go — v0.10.2482 (operatör onaylı): "Kodu da
// incele" dalının ANLATIM hâli. Model TÜR + KARAR + kısa "Kod bulgusu"
// (dosya:satır, kodun başarısız değerle ne yaptığı) + "Önerilen düzeltme"
// (cümle + yeni kod) + Sonraki adım yazar. Bulgunun andığı satırları sunucu
// okuduğu pencereden kod bloğu olarak ekler (operatör, 2026-12-17: "kod
// bloğunu ve tavsiye edilen iyileştirmeyi de göstersin"; v0.9.1254'ün "kod
// tarayıcıya gitmez" kuralı bu satırlar için kalktı). `trace_evidence` bloğu
// ve MCP cevabı yine kod taşımaz.

import (
	"context"

	"github.com/cilcenk/coremetry/internal/copilot"
	"github.com/cilcenk/coremetry/internal/devops"
)

// traceNarrativeCodeMaxTokens — kod dalında Kod bulgusu için ek pay.
const traceNarrativeCodeMaxTokens = 2400 // iki paragraflık KARAR + Kod bulgusu + Önerilen düzeltme (≤15 satır kod)

// traceNarrativeCodeCtx — kod dalının anlatım ctx'i (tavan daha geniş).
func traceNarrativeCodeCtx(ctx context.Context) context.Context {
	return copilot.WithAnswerCap(traceNarrativeCtx(ctx), traceNarrativeCodeMaxTokens)
}

// traceCodePromptAndKeyFor — SAF: biçime göre kod dalının sistem istemi.
// Bölümlü = traceCodePromptAndKey bayt bayt; anlatımda aynı kod bloğu +
// anlatım kod eki (aday operasyonda aday eki). Anahtar parçası iki biçimde
// aynı (sistem metni zaten anahtara girer).
func traceCodePromptAndKeyFor(narrative bool, cc devops.CodeContext, se schemaEvidence) (system, keyExtra string) {
	system, keyExtra = traceCodePromptAndKey(cc, se)
	if !narrative {
		return system, keyExtra
	}
	chain := traceExplainChainOn() // v0.10.2511 — zincir biçimi: aynı kod ekleri, zincir çıktı sırası
	if cc.Source == devops.CodeSourceOperation && !cc.Empty() && cc.OperationSource == devops.OperationSourceFunctionCode {
		if chain {
			return copilot.SystemPromptTraceChainWithCandidate(), keyExtra
		}
		return copilot.SystemPromptTraceNarrativeWithCandidate(), keyExtra
	}
	if chain {
		return copilot.SystemPromptTraceChainWithCode(), keyExtra
	}
	return copilot.SystemPromptTraceNarrativeWithCode(), keyExtra
}
