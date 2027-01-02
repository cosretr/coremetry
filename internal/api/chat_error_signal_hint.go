package api

// chat_error_signal_hint.go — v0.10.2494 (yakınsama audit'i K14 a, "Kural
// A"): hata sinyali görülen ama hata mesajı okunmamış alışverişte modele
// "önce mesajı oku" ipucu. Tespit SAF ve agent/tools'ta
// (ErrorSignalDetector: yapısal hata payı > eşik VE ErrorMessageTools'tan
// hiçbiri çağrılmamış); burada yalnız ayar kapısı, modele giden sonuca
// ekleme (tıkanma ipucunun AppendStuckHint'i, aynı "stuck_hint" alanı),
// span özniteliği ve "stop" olayı alanı.
//
// Kapı: cosre_v2 işaretli istek VE cosre_conversation.errorSignalHint
// (varsayılan kapalı); eşik cosre_conversation.errorSignalThreshold
// (varsayılan 0.10). Kapalıyken yardımcı nil: içerik ve olay aynen (istek
// baytı aynı). Kapsam yalnız sohbet cevabı: Problem kaydı, öncelik ve
// bildirim hattına dokunmaz. Kayıt: ai.chat span'ında
// coremetry.ai.chat.error_signal_hint (tetikleyen araç), "stop" olayının
// "stuck" listesinde error_signal_unread ve oradan loop_stop künyesinde
// stuck=…+error_signal_unread.

import (
	"context"
	"encoding/json"

	"go.opentelemetry.io/otel/attribute"

	agenttools "github.com/cilcenk/coremetry/internal/ai/agent/tools"
	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/mcptools"
)

// lfErrorMessageViews — v0.10.2497: döngü-önce sohbet araçlarının hata
// MESAJI taşıyan görünümleri (araç tablosunun döngü-önce yarısı). Yedi yeni
// araç tek adla birkaç guided rotayı sarar; mesajı taşıyan rota görünümle
// seçilir, bu yüzden tablo (araç, görünüm) çiftidir. Tabloda olmayan beş
// araç ve görünümler mesaj taşımaz: problems, metric_chart, compare_windows,
// dependencies ve sayısal sağlık görünümleri. explain_trace ve search_logs
// zaten ErrorMessageTools'tadır. SİNYAL tarafı: service_health genel görünümü
// gövdesinde yapısal error_rate_pct taşır (chat_loopfirst_tools.go); diğer
// altı aracın sayıları kanıt metnindedir ve sinyal üretmez.
var lfErrorMessageViews = map[string]map[string]bool{
	mcptools.LFTopErrorsName:     {"exceptions": true, lfExcDetailView: true, lfErrSearchView: true, dbUsersView: true, logPatternsViewName: true},
	mcptools.LFTeamOverviewName:  {"exceptions": true},
	mcptools.LFServiceHealthName: {"report": true},
}

// lfReadsErrorMessage — SAF: çağrı, döngü-önce aracının mesaj taşıyan bir
// görünümü mü (gövdedeki `view` alanı; lfResult).
func lfReadsErrorMessage(name, content string) bool {
	views := lfErrorMessageViews[name]
	if views == nil {
		return false
	}
	var r struct {
		View string `json:"view"`
	}
	return json.Unmarshal([]byte(content), &r) == nil && views[r.View]
}

// chatErrorSignalHint — alışveriş başına durum; nil = kapalı.
type chatErrorSignalHint struct {
	det  *agenttools.ErrorSignalDetector
	span *chatSpan
}

// newChatErrorSignalHint — ayar kapalıysa ya da istek v2 değilse nil.
func newChatErrorSignalHint(ctx context.Context, cs *chatSpan) *chatErrorSignalHint {
	c := chstore.CurrentCosreConversation()
	if !cosreV2Marked(ctx) || !c.ErrorSignalHint {
		return nil
	}
	return &chatErrorSignalHint{det: agenttools.NewErrorSignalDetector(c.ErrorSignalThreshold), span: cs}
}

// annotate — yürüyen çağrının TAM çıktısı (full) gözlenir; tetiklenirse
// ipucu modele giden metne (model) eklenir. nil alıcı → model aynen.
func (h *chatErrorSignalHint) annotate(name, full string, isErr bool, model string) string {
	if h == nil {
		return model
	}
	if !isErr && lfReadsErrorMessage(name, full) {
		h.det.MarkRead()
		return model
	}
	reasons := h.det.Observe(name, full, isErr)
	if len(reasons) == 0 {
		return model
	}
	if h.span != nil && h.span.span != nil {
		h.span.span.SetAttributes(attribute.String("coremetry.ai.chat.error_signal_hint", name))
	}
	return agenttools.AppendStuckHint(model, agenttools.StuckHintText(reasons))
}

// wrapEmit — "stop" olayının "stuck" listesine nedeni EKLER (tıkanma
// nedenleri korunur); nil alıcı → emit aynen.
func (h *chatErrorSignalHint) wrapEmit(emit func(string, any)) func(string, any) {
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

// mark — tetiklendiyse "stuck" listesine error_signal_unread.
func (h *chatErrorSignalHint) mark(ev map[string]any) map[string]any {
	if h == nil {
		return ev
	}
	fired := h.det.Fired()
	if len(fired) == 0 {
		return ev
	}
	prev, _ := ev["stuck"].([]string)
	ev["stuck"] = append(append([]string(nil), prev...), fired...)
	return ev
}
