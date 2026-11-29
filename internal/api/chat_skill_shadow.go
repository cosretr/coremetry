package api

// chat_skill_shadow.go — v0.10.2494 (cosre-convergence-audit dilim C9 GÖLGE,
// K1 a + K13 a): skill seçiminin ve basit/araştırma ayrımının gölge kaydı.
//
// Kapı: cosre_v2 işaretli istek VE cosre_conversation.skillShadow (varsayılan
// kapalı). Kapalıyken yardımcı nil: emit sarmalanmaz, span ve loop_stop
// künyesi değişmez, sağlayıcıya giden istek bayt aynı. AÇIKKEN de modelin
// gördüğü katalog DEĞİŞMEZ — yalnız şu kaydedilir:
//
//   - ai.chat span'ında coremetry.ai.chat.skill_shadow.{skills, would_tools,
//     would_bytes, would_route} (katalog kurulunca) ve .misses (döngü
//     bitince);
//   - loop_stop künyesinde (cosre_signals, yeni kolon yok) skills=… would_tools=…
//     would_bytes=… route=… misses=… (cosrelearn/loop_stop.go).
//
// would_* = daraltma açık olsaydı modele gidecek katalog (kayıtsız araçlar —
// dış MCP, onay aracı — daraltılmaz, sayıya girer), bayt CatalogSize tanımıyla
// (C1: açıklama + şema JSON'u). misses = modelin YÜRÜTTÜĞÜ yerli çağrılardan
// çekirdek+seçim dışında kalanların adları (ilk geliş sırası, tekil).

import (
	"context"
	"strings"
	"sync"

	"go.opentelemetry.io/otel/attribute"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/copilot"
	"github.com/cilcenk/coremetry/internal/mcptools"
)

// chatSkillShadow — alışveriş başına gölge kaydı; nil = kapalı.
type chatSkillShadow struct {
	span *chatSpan
	xch  *chatExchange
	rec  skillShadowRecord

	mu     sync.Mutex
	set    map[string]bool
	missed map[string]bool
}

// skillShadowRecord — SAF hesap sonucu (test doğrudan okur).
type skillShadowRecord struct {
	Skills     []string
	Route      string
	WouldTools int
	WouldBytes int
	TodayTools int
	TodayBytes int
	Misses     []string
}

// skillShadowOn — ayar kapısı. v0.10.2497 — döngü-önce turda KAPALI: skill
// listeleri eski kataloğun adlarıdır (mcptools/skills.go), 12 araçlık tabloda
// would_tools / misses yanlış okunurdu. Döngü-önce turun işareti alışveriş
// toplayıcısıdır (lfTurn; gölge kurulmadan önce ctx'e girer).
func skillShadowOn(ctx context.Context) bool {
	return cosreV2Marked(ctx) && chstore.CurrentCosreConversation().SkillShadow && lfTurnFrom(ctx) == nil
}

// computeSkillShadow — SAF: seçim + bugünkü katalog → kayıt.
func computeSkillShadow(in skillSelectIn, specs []copilot.ToolSpec) (skillShadowRecord, map[string]bool) {
	sel := selectChatSkills(in)
	set := mcptools.SkillToolSet(sel)
	var today, would mcptools.CatalogSize
	for _, sp := range specs {
		today.Add(sp.Description, sp.InputSchema)
		if mcptools.SkillKeeps(set, sp.Name) {
			would.Add(sp.Description, sp.InputSchema)
		}
	}
	return skillShadowRecord{Skills: sel, Route: chatWouldRoute(in.Question),
		WouldTools: would.Tools, WouldBytes: would.Bytes(), TodayTools: today.Tools, TodayBytes: today.Bytes()}, set
}

// newChatSkillShadow — ayar kapalıysa ya da istek v2 değilse nil.
func newChatSkillShadow(ctx context.Context, cs *chatSpan, xch *chatExchange, in skillSelectIn, specs []copilot.ToolSpec) *chatSkillShadow {
	if !skillShadowOn(ctx) {
		return nil
	}
	rec, set := computeSkillShadow(in, specs)
	h := &chatSkillShadow{span: cs, xch: xch, rec: rec, set: set, missed: map[string]bool{}}
	if cs != nil && cs.span != nil {
		cs.span.SetAttributes(
			attribute.StringSlice("coremetry.ai.chat.skill_shadow.skills", rec.Skills),
			attribute.Int("coremetry.ai.chat.skill_shadow.would_tools", rec.WouldTools),
			attribute.Int("coremetry.ai.chat.skill_shadow.would_bytes", rec.WouldBytes),
			attribute.String("coremetry.ai.chat.skill_shadow.would_route", rec.Route),
		)
	}
	return h
}

// noteCall — modelin yürüttüğü çağrı; seçim dışı kayıtlı yerli araç ıskadır.
func (h *chatSkillShadow) noteCall(name string) {
	if h == nil || mcptools.SkillKeeps(h.set, name) {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.missed[name] {
		h.missed[name] = true
		h.rec.Misses = append(h.rec.Misses, name)
	}
}

// record — o ana dek birikmiş kayıt (kopya).
func (h *chatSkillShadow) record() skillShadowRecord {
	h.mu.Lock()
	defer h.mu.Unlock()
	r := h.rec
	r.Misses = append([]string(nil), h.rec.Misses...)
	return r
}

// wrapEmit — döngünün "stop" olayında kaydı künyeye ve span'a yazar; olay
// AYNEN iletilir (tel sözleşmesi değişmez). nil alıcı → emit aynen.
func (h *chatSkillShadow) wrapEmit(emit func(string, any)) func(string, any) {
	if h == nil {
		return emit
	}
	return func(kind string, v any) {
		if kind == chatStopEventKind {
			h.finish()
		}
		emit(kind, v)
	}
}

// finish — künye + span (döngü sonu).
func (h *chatSkillShadow) finish() {
	r := h.record()
	if h.span != nil && h.span.span != nil {
		h.span.span.SetAttributes(attribute.StringSlice("coremetry.ai.chat.skill_shadow.misses", r.Misses))
	}
	h.xch.noteSkillShadow(r)
}

// noteSkillShadow — loop_stop künyesine gölge alanları.
func (x *chatExchange) noteSkillShadow(r skillShadowRecord) {
	if x == nil {
		return
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	x.loopShape.Skills = strings.Join(r.Skills, "+")
	x.loopShape.WouldTools, x.loopShape.WouldBytes = r.WouldTools, r.WouldBytes
	x.loopShape.Route = r.Route
	x.loopShape.Misses = strings.Join(r.Misses, "+")
}

// intentOrNone — devredilen guided niyeti (nil → yok).
func (g *guidedEscalation) intentOrNone() guidedIntent {
	if g == nil {
		return guidedNone
	}
	return g.Intent
}
