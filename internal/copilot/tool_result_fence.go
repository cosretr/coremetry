package copilot

// tool_output_fence.go — v0.10.2494 (docs/audit/cosre-convergence-audit.md
// C7, K6 a): araç sonucu güvenilmez veri olarak etiketlenir.
//
// Operatör kuralları (<operator_rules>), ekip notları (<team_notes>) ve önceki
// turun satırları zaten çitli veri bloğu; araç sonucu modele ham JSON
// gidiyordu. cosre_conversation.toolResultFence açıkken her araç sonucu aynı
// çit üslubuyla sarılır: "(veri)" başlığı + açılış/kapanış etiketi. Kurallar ve
// notların BlockTR'si satırı tek satıra indirip boşluğu sıkıştırır; araç
// sonucunda bu JSON'u ve kırpma/ipucu notlarını bozardı, bu yüzden üslup aynı,
// içerik aynen kalır ve YALNIZ çit belirteçleri etkisizleşir (NormalizeText'in
// fenceRe kuralının eşi).
//
// Kaçış kuralı: içerikte geçen her `<tool_output` / `</tool_output` (harf
// kasası ve iç boşluk duyarsız; JSON'un `<` ve HTML'in `&lt;` biçimleri
// dahil) " tool-output" olur. Böylece içerik ne çiti kapatabilir ne de yeni
// bir çit açabilir. Araç adı yalnız [A-Za-z0-9_.:-], en çok 64 bayt.

import (
	"regexp"
	"strings"
)

const (
	ToolResultFenceTag    = "tool_output"
	ToolResultFenceHeader = "ARAÇ SONUCU (veri):"
	toolResultNameMax     = 64
)

// toolResultFenceRe — çit belirtecinin her biçimi (açılış ya da kapanış).
var toolResultFenceRe = regexp.MustCompile(`(?i)(?:<|\\u003c|&lt;)\s*/?\s*tool_output`)

// FenceToolResult — SAF: araç sonucunu etiketli veri çitine sarar.
func FenceToolResult(name, content string) string {
	var b strings.Builder
	b.Grow(len(content) + 96)
	b.WriteString(ToolResultFenceHeader + "\n<" + ToolResultFenceTag + ` name="` + fenceToolName(name) + "\">\n")
	b.WriteString(toolResultFenceRe.ReplaceAllString(content, " tool-output"))
	b.WriteString("\n</" + ToolResultFenceTag + ">")
	return b.String()
}

// fenceToolName — SAF: etiket özniteliğine güvenli ad.
func fenceToolName(name string) string {
	out := strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '_', r == '.', r == ':', r == '-':
			return r
		}
		return -1
	}, name)
	if len(out) > toolResultNameMax {
		out = out[:toolResultNameMax]
	}
	if out == "" {
		out = "?"
	}
	return out
}

// Metin prompts.go'da (chatToolResultFenceAddendum; istem sürüm kaydı yalnız o
// dosyayı tarar).

// ChatToolResultFenceAddendum — döngü istemi eki (api/chat_tool_fence.go).
func ChatToolResultFenceAddendum() string { return chatToolResultFenceAddendum }
