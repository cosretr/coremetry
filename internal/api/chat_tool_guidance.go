package api

// chat_tool_guidance.go — v0.10.2493 (docs/audit/cosre-convergence-audit.md,
// dilim C3, karar K1): araç açıklamasına "ne zaman / ne zaman değil".
//
// Ayar cosre_conversation.toolDescriptions (chstore): v1 (varsayılan) =
// spec açıklaması bugünkü ChatDescriptionFor, modele giden istek BAYT AYNI;
// v2 = aynı açıklama + mcp.Tool.WhenToUse / WhenNot iki satırı
// (mcp.ChatDescriptionGuidedFor biçimi). Yalnız yerli araçlar; dış MCP
// araçları ve araç adı / şema / sıra değişmez.

import "github.com/cilcenk/coremetry/internal/mcp"

// chatToolSpecDescription — SAF: yerli aracın modele giden açıklaması.
func chatToolSpecDescription(t mcp.Tool, simple, guided bool) string {
	if guided {
		return t.ChatDescriptionGuidedFor(simple)
	}
	return t.ChatDescriptionFor(simple)
}
