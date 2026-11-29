package api

// chat_external_approval.go — v0.10.2494 (docs/audit/cosre-convergence-audit.md
// C7, K5 a; Risk 2): dış MCP aracı salt-okur değilse onaya bağlı. Ayar
// cosre_conversation.externalToolApproval (varsayılan kapalı) +
// externalReadOnlyTools (operatör listesi).
//
// Salt-okur = sunucunun tools/list'te ilan ettiği annotations.readOnlyHint
// true (mcpclient.ToolDef.Annotations) YA DA önekli ad operatör listesinde.
// İpucu sunucunun beyanıdır; Coremetry doğrulamaz — listeye almak operatörün
// kararıdır.
//
// Salt-okur olmayan dış araç:
//   - onay verilebilen oturumda (v2 akışı + ai.toolApproval açık + rol ≥
//     approverMinRole, normalize edilince en az editor; değerlendirme kipi
//     değil) mevcut onay akışından geçer: Hooks.Approve ASK → jeton +
//     data-approval, tur approval_pending ile biter; devam isteğinde jeton
//     doğrulanır ve araç TEK kez yürür (chat_approval_resume.go). Yerli onay
//     listesinden (ai.toolApproval.tools) bağımsızdır: dış araç için açma
//     anahtarı bu ayardır.
//   - onay verilemeyen oturumda (viewer, v1 çekmece, ai.toolApproval kapalı)
//     Hooks.Approve DENY: handler çağrılmaz, model approval_unavailable
//     ToolError'unu görür, adım "skipped / approval_unavailable" olarak çizilir.
//     Kapalı-başarısız: onaysız yürütme yok.
//
// Yerli araçlar değişmez. C6 eşzamanlı yürütme dış araçları zaten dışarıda
// tutar. Ayar kapalıyken plan boş: onay haritası ve kanca aynen (bayt aynı).

import (
	"context"
	"encoding/json"

	agenttools "github.com/cilcenk/coremetry/internal/ai/agent/tools"
	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/mcp"
	"github.com/cilcenk/coremetry/internal/mcpclient"
)

// externalAnnotatedReadOnly — SAF: readOnlyHint=true ilan eden önekli adlar.
func externalAnnotatedReadOnly(pts []mcpclient.PrefixedTool) map[string]bool {
	out := map[string]bool{}
	for _, pt := range pts {
		if a := pt.Def.Annotations; a != nil && a.ReadOnlyHint != nil && *a.ReadOnlyHint {
			out[pt.Name] = true
		}
	}
	return out
}

// externalApprovalCanAsk — SAF: bu oturumda onay istenebilir mi (yerli onay
// akışının kapısıyla aynı koşullar, araç listesi hariç).
func externalApprovalCanAsk(cfg chstore.AIToolApproval, v2, eval bool, role string) bool {
	cfg = chstore.NormalizeAIToolApproval(cfg)
	return cfg.Enabled && v2 && !eval && roleSatisfies(role, cfg.ApproverMinRole)
}

// planExternalApproval — SAF: sunulan dış araçlardan onaya bağlananlar
// (gated: onay istenir) ve yürütülmeyenler (blocked: onay verilemez).
// Ayar kapalıysa ikisi de nil.
func planExternalApproval(on bool, ext []mcp.Tool, annotatedRO map[string]bool, allow []string, canAsk bool) (gated, blocked map[string]bool) {
	if !on {
		return nil, nil
	}
	listed := make(map[string]bool, len(allow))
	for _, n := range allow {
		listed[n] = true
	}
	for _, t := range ext {
		if annotatedRO[t.Name] || listed[t.Name] {
			continue
		}
		if canAsk {
			if gated == nil {
				gated = map[string]bool{}
			}
			gated[t.Name] = true
		} else {
			if blocked == nil {
				blocked = map[string]bool{}
			}
			blocked[t.Name] = true
		}
	}
	return gated, blocked
}

// mergeApprovalGated — yerli onay haritasına dış kapılı adları ekler; ek
// yoksa AYNI harita (kapalıyken davranış aynen).
func mergeApprovalGated(native, ext map[string]bool) map[string]bool {
	if len(ext) == 0 {
		return native
	}
	out := make(map[string]bool, len(native)+len(ext))
	for n := range native {
		out[n] = true
	}
	for n := range ext {
		out[n] = true
	}
	return out
}

// withExternalBlock — Approve kancasının önüne kapalı-başarısız katman:
// blocked adı DENY; diğerleri alttaki kancaya (yoksa ALLOW). blocked boşsa
// kanca aynen döner (nil kalabilir).
func withExternalBlock(next func(context.Context, string, json.RawMessage) agenttools.ApprovalDecision, blocked map[string]bool) func(context.Context, string, json.RawMessage) agenttools.ApprovalDecision {
	if len(blocked) == 0 {
		return next
	}
	return func(ctx context.Context, name string, cargs json.RawMessage) agenttools.ApprovalDecision {
		if blocked[name] {
			return agenttools.ApprovalDeny
		}
		if next == nil {
			return agenttools.ApprovalAllow
		}
		return next(ctx, name, cargs)
	}
}
