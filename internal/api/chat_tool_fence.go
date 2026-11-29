package api

// chat_tool_fence.go — v0.10.2494 (cosre-convergence-audit C7, K6 a): araç
// sonucu güvenilmez veri çitine sarılır (copilot.FenceToolResult), ayar
// cosre_conversation.toolResultFence (varsayılan kapalı).
//
// Sarma modele GİDEN kopyada yapılır (loopTurnOne, exception takip döngüsü):
// konuşmadaki ToolResult.Content ham kalır, çünkü özet, kanıt, tıkanma ve
// anlatıcı yolları onu JSON olarak okur. Kırpma notu, tıkanma ipucu ve saklanan
// sonuç notu Content'in parçası olduğundan çitin İÇİNDE kalır. Dış MCP
// araçlarının sonucu da aynı yoldan geçer. Kapalıyken konuşma dilimi ve istem
// aynen döner (bayt aynı).

import (
	"context"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/copilot"
)

type toolFenceCtxKey struct{}

// withToolResultFence — istek başında okunan ayar; tur boyunca sabit kalır.
func withToolResultFence(ctx context.Context, on bool) context.Context {
	if !on {
		return ctx
	}
	return context.WithValue(ctx, toolFenceCtxKey{}, true)
}

func toolResultFenceFrom(ctx context.Context) bool {
	on, _ := ctx.Value(toolFenceCtxKey{}).(bool)
	return on
}

// toolResultFenceOn — süreç-içi ayar okuması.
func toolResultFenceOn() bool { return chstore.CurrentCosreConversation().ToolResultFence }

// toolResultFenceLoopPromptTR — SAF: açıkken döngü istemi cümlesi, değilse "".
func toolResultFenceLoopPromptTR(on bool) string {
	if !on {
		return ""
	}
	return copilot.ChatToolResultFenceAddendum()
}

// fenceToolResultConv — SAF: açıkken araç sonuçları çitli YENİ konuşma;
// kapalıyken ya da sonuç yoksa aynı dilim.
func fenceToolResultConv(on bool, conv []copilot.ChatMessage) []copilot.ChatMessage {
	if !on {
		return conv
	}
	var out []copilot.ChatMessage
	for i, m := range conv {
		if len(m.ToolResults) == 0 {
			continue
		}
		if out == nil {
			out = append([]copilot.ChatMessage(nil), conv...)
		}
		rs := make([]copilot.ToolResult, len(m.ToolResults))
		for j, tr := range m.ToolResults {
			tr.Content = copilot.FenceToolResult(tr.Name, tr.Content)
			rs[j] = tr
		}
		out[i].ToolResults = rs
	}
	if out == nil {
		return conv
	}
	return out
}
