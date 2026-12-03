package api

// chat_stuck_hint.go — v0.10.2493 (yakınsama audit'i C4, karar K3 (a)):
// serbest döngüde tıkanma ipucu. Tespit SAF ve agent/tools'ta
// (StuckDetector: aynı araç farklı argüman + aynı sonuç imzası; art arda iki
// boş sonuç); burada yalnız ayar kapısı, modele giden sonuca ekleme, span
// özniteliği ve "stop" olayı alanı.
//
// Kapı: cosre_v2 işaretli istek VE cosre_conversation.stuckHint (v0.10.2494'ten
// beri varsayılan açık). Kapalıyken yardımcı nil: içerik ve olay haritası aynen döner
// (istek baytı ve olaylar değişmez). Yeni durma koşulu yok; tavanlar aynı
// (K17). Kayıt: ai.chat span'ında coremetry.ai.chat.stuck_hints (tetiklenen
// nedenler), "stop" olayında "stuck" ve oradan loop_stop künyesinde
// stuck=… (cosre_signals; yeni CH kolonu yok).

import (
	"context"
	"encoding/json"

	"go.opentelemetry.io/otel/attribute"

	agenttools "github.com/cilcenk/coremetry/internal/ai/agent/tools"
	"github.com/cilcenk/coremetry/internal/chstore"
)

// chatStuckHint — alışveriş başına tıkanma durumu; nil = kapalı.
type chatStuckHint struct {
	det  *agenttools.StuckDetector
	span *chatSpan
}

// newChatStuckHint — ayar kapalıysa ya da istek v2 değilse nil.
func newChatStuckHint(ctx context.Context, cs *chatSpan) *chatStuckHint {
	if !cosreV2Marked(ctx) || !chstore.CurrentCosreConversation().StuckHint {
		return nil
	}
	return &chatStuckHint{det: agenttools.NewStuckDetector(), span: cs}
}

// annotate — yürüyen çağrının TAM çıktısını (full) gözler; bu çağrıda ilk
// kez tetiklenen neden varsa ipucu modele giden metne (model) eklenir.
// nil alıcı → model aynen.
func (h *chatStuckHint) annotate(name string, args json.RawMessage, full string, isErr bool, model string) string {
	if h == nil {
		return model
	}
	reasons := h.det.Observe(name, args, full, isErr)
	if len(reasons) == 0 {
		return model
	}
	if h.span != nil && h.span.span != nil {
		h.span.span.SetAttributes(attribute.StringSlice("coremetry.ai.chat.stuck_hints", h.det.Fired()))
	}
	return agenttools.AppendStuckHint(model, agenttools.StuckHintText(reasons))
}

// wrapEmit — döngünün "stop" olayına mark uygular; nil alıcı → emit aynen
// (kapalıyken sarmalayıcı yok).
func (h *chatStuckHint) wrapEmit(emit func(string, any)) func(string, any) {
	if h == nil {
		return emit
	}
	return func(kind string, v any) {
		if m, ok := v.(map[string]any); ok && kind == chatStopEventKind {
			v = h.mark(m)
		}
		emit(kind, v)
	}
}

// mark — "stop" olayına tetiklenen nedenler (yoksa olay aynen).
func (h *chatStuckHint) mark(ev map[string]any) map[string]any {
	if h == nil {
		return ev
	}
	if fired := h.det.Fired(); len(fired) > 0 {
		ev["stuck"] = fired
	}
	return ev
}
