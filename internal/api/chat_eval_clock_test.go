package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/auth"
	"github.com/cilcenk/coremetry/internal/cache"
	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/mcptools"
)

func TestChatClockNow(t *testing.T) {
	real := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	fb := func() time.Time { return real }
	fixed := time.Date(2026, 12, 3, 15, 30, 0, 0, time.UTC)
	if got := chatClockNow(context.Background(), fb); !got.Equal(real) {
		t.Fatalf("saatsiz bağlam yedek saati okumalı: %v", got)
	}
	if got := chatClockNow(withEvalClock(context.Background(), fixed), fb); !got.Equal(fixed) {
		t.Fatalf("değerlendirme saati okunmalı: %v", got)
	}
	ctx := context.Background()
	if withEvalClock(ctx, time.Time{}) != ctx {
		t.Fatal("sıfır saat bağlamı değiştirmemeli")
	}
}

func TestEvalAgentRequestClock(t *testing.T) {
	c := evalCase{User: "dün gece kasa-api", Clock: "2026-12-03T15:30:00+03:00"}
	if got := evalAgentRequest(c).Context.Tz; got != evalConvTZ {
		t.Fatalf("sabit saatli vaka saat dilimini sabitlemeli: %q", got)
	}
	if !evalCaseClock(c).Equal(time.Date(2026, 12, 3, 12, 30, 0, 0, time.UTC)) {
		t.Fatalf("saat: %v", evalCaseClock(c))
	}
	c.Clock = ""
	if got := evalAgentRequest(c).Context.Tz; got != "" {
		t.Fatalf("saatsiz vaka canlı istek gibi: %q", got)
	}
	if !evalCaseClock(evalCase{Clock: "dün"}).IsZero() {
		t.Fatal("bozuk saat sıfır olmalı")
	}
}

// evalClockedArgs — sabit saatte sunucunun boş argümana doldurduğu pencere
// (durum çözücüsü → çıpa → ekran kapsamı; canlı yolun aynı fonksiyonları).
func evalClockedArgs(t *testing.T, q, tool string, schema map[string]any, now time.Time) string {
	t.Helper()
	loc := chatLocationNamed(evalConvTZ, 0)
	r := resolveChatState(stateResolveIn{Question: q, Now: now, Loc: loc, Services: slotTestServices, ArgFill: true})
	if !r.WindowSet {
		t.Fatalf("%q: pencere çözülmedi", q)
	}
	at, anchored := chatAnchorTime(r.Next.WinToMs, now)
	args, _ := applyScreenContext(tool, json.RawMessage(`{}`), schema, toolScreenScope{RangeS: r.Next.RangeS, AnchorTo: at, Anchored: anchored}, now)
	return string(args)
}

// TestEvalClockedDetailArgsPinned — sabit saatli her detay vakasının beklenen
// argümanı o saatte sunucunun doldurduğu pencereyle aynı; saat başka bir an
// olsa mutlak uçlu beklenti tutmazdı (vaka gerçekten saate bağlı).
func TestEvalClockedDetailArgsPinned(t *testing.T) {
	all, err := loadEvalsetCases()
	if err != nil {
		t.Fatal(err)
	}
	schemas := map[string]map[string]any{}
	for _, tl := range mcptools.V2ToolList(tfuAllDeps(), "full") {
		schemas[tl.Name] = tl.InputSchema
	}
	n := 0
	for _, c := range evalDetailCases(all) {
		if c.Clock == "" {
			continue
		}
		n++
		now := evalCaseClock(c)
		if now.IsZero() {
			t.Errorf("%s: clock RFC 3339 değil: %q", c.ID, c.Clock)
			continue
		}
		dependsOnClock := false
		for _, e := range c.Expect.ExpectArgs {
			for _, tool := range e.Tools {
				if mcptools.IsLoopFirstTool(tool) { // v0.10.2599 — range_s süresiyle anlamca puanlanır (TestEvalLFWindowAndOrderEquivalents)
					continue
				}
				got := evalClockedArgs(t, c.User, tool, schemas[tool], now)
				if !evalArgCallMatches(e.Args, evalLFCall{Name: tool, Args: got}) {
					t.Errorf("%s: %s sabit saatte %s dolduruyor, beklenen %s", c.ID, tool, got, evalArgText(e.Args))
				}
				later := evalClockedArgs(t, c.User, tool, schemas[tool], now.AddDate(0, 0, 7))
				if !evalArgCallMatches(e.Args, evalLFCall{Name: tool, Args: later}) {
					dependsOnClock = true
				}
			}
		}
		// Mutlak uçlu beklenti (from_ms) saate bağlı olmalı; enum / range_s
		// beklentisi pencere boyudur (aynı saatle yine sabit).
		if _, abs := c.Expect.ExpectArgs[0].Args["from_ms"]; abs && !dependsOnClock {
			t.Errorf("%s: beklenti saatten bağımsız; clock gereksiz", c.ID)
		}
	}
	if n != 7 {
		t.Fatalf("sabit saatli detay vakası %d, beklenen 7 (yuva tablosunun saate bağlı tarih satırları)", n)
	}
}

func TestEvalArgValueMillis(t *testing.T) {
	var m map[string]any
	_ = json.Unmarshal([]byte(`{"from_ms":1796238000000,"range_s":86400}`), &m)
	if got := evalArgValue(m["from_ms"]); got != "1796238000000" {
		t.Fatalf("ms damgası: %q", got)
	}
	if got := evalArgValue(m["range_s"]); got != "86400" {
		t.Fatalf("range_s: %q", got)
	}
}

// v0.10.2582 — Ayarlar ekranının "Ayrıntı devri" anahtarı mevcut PUT'u
// kullanır: GET alanı taşır, yalnız admin yazar, değişiklik ayrı audit satırı.
func TestDetailRoutePutAudited(t *testing.T) {
	c, _ := cache.NewNoop()
	s := &Server{cache: c, l1: newL1Cache(16), stats: newCacheStats(), auditQ: make(chan chstore.AuditEntry, 16)}
	st := &conversationFakeStore{}
	prevStore := cosreConversationStoreOf
	cosreConversationStoreOf = func(*Server) cosreConversationStore { return st }
	t.Cleanup(func() { cosreConversationStoreOf = prevStore })
	prev := chstore.CurrentCosreConversation()
	cur := prev
	cur.DetailRoute = chstore.CosreArgFillOn
	chstore.SetCosreConversation(cur)
	t.Cleanup(func() { chstore.SetCosreConversation(prev) })
	mux := http.NewServeMux()
	s.registerCosreConversationRoutes(mux)
	if w := rulesDo(mux, "GET", "/api/ai/cosre-conversation", "", auth.RoleViewer, ""); !strings.Contains(w.Body.String(), `"detailRoute":"on"`) {
		t.Fatalf("GET: %s", w.Body)
	}
	if w := rulesDo(mux, "PUT", "/api/ai/cosre-conversation", `{"detailRoute":"off"}`, auth.RoleEditor, ""); w.Code != http.StatusForbidden {
		t.Fatalf("editor %d", w.Code)
	}
	w := rulesDo(mux, "PUT", "/api/ai/cosre-conversation", `{"detailRoute":"off"}`, auth.RoleAdmin, "")
	if w.Code != http.StatusOK || st.saved.DetailRoute != "off" {
		t.Fatalf("PUT %d: %s", w.Code, w.Body)
	}
	_ = nextAudit(t, s) // ortak satır
	if a := nextAudit(t, s); a.Action != "settings.cosre_conversation.update" || a.Details != `{"before":{"detailRoute":"on"},"after":{"detailRoute":"off"}}` {
		t.Fatalf("detailRoute audit = %+v", a)
	}
}
