package api

// cosre_tool_transport_settings_test.go — v0.10.2495 (loop-first audit dilim 1):
// cosre_conversation.toolTransport PUT / GET ve audit; profil textToolCalls
// alanının PUT gövdesi → profil → audit yolu.

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/cilcenk/coremetry/internal/auth"
	"github.com/cilcenk/coremetry/internal/cache"
	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/copilot"
)

func TestCosreToolTransportPutGetAudit(t *testing.T) {
	c, _ := cache.NewNoop()
	s := &Server{cache: c, l1: newL1Cache(16), stats: newCacheStats(), auditQ: make(chan chstore.AuditEntry, 16)}
	st := &conversationFakeStore{}
	prevStore := cosreConversationStoreOf
	cosreConversationStoreOf = func(*Server) cosreConversationStore { return st }
	t.Cleanup(func() { cosreConversationStoreOf = prevStore })
	setToolTransport(t, chstore.CosreToolTransportV1)
	mux := http.NewServeMux()
	s.registerCosreConversationRoutes(mux)
	if w := rulesDo(mux, "GET", "/api/ai/cosre-conversation", "", auth.RoleViewer, ""); !strings.Contains(w.Body.String(), `"toolTransport":"v1"`) {
		t.Fatalf("GET: %s", w.Body)
	}
	if w := rulesDo(mux, "PUT", "/api/ai/cosre-conversation", `{"toolTransport":"v3"}`, auth.RoleAdmin, ""); w.Code != http.StatusBadRequest {
		t.Fatalf("geçersiz kip %d", w.Code)
	}
	if w := rulesDo(mux, "PUT", "/api/ai/cosre-conversation", `{"toolTransport":"v2"}`, auth.RoleEditor, ""); w.Code != http.StatusForbidden {
		t.Fatalf("editor %d", w.Code)
	}
	w := rulesDo(mux, "PUT", "/api/ai/cosre-conversation", `{"toolTransport":"v2"}`, auth.RoleAdmin, "")
	if w.Code != http.StatusOK || chstore.CurrentCosreConversation().ToolTransport != chstore.CosreToolTransportV2 || st.saved.ToolTransport != chstore.CosreToolTransportV2 {
		t.Fatalf("PUT %d: %s", w.Code, w.Body)
	}
	_ = nextAudit(t, s) // ortak satır (değişmeyen alanlar)
	if a := nextAudit(t, s); a.Action != "settings.cosre_conversation.update" || a.Details != `{"before":{"toolTransport":"v1"},"after":{"toolTransport":"v2"}}` {
		t.Fatalf("toolTransport audit = %+v", a)
	}
	// Değişmeyen kip ek audit satırı yazmaz.
	if w := rulesDo(mux, "PUT", "/api/ai/cosre-conversation", `{"toolTransport":"v2"}`, auth.RoleAdmin, ""); w.Code != http.StatusOK {
		t.Fatalf("PUT %d", w.Code)
	}
	_ = nextAudit(t, s)
	if len(s.auditQ) != 0 {
		t.Fatal("değişmeyen kip için ek audit satırı yazıldı")
	}
}

func TestAIProfileTextToolCallsInputAudit(t *testing.T) {
	var in aiProfileInput
	if err := json.Unmarshal([]byte(`{"provider":"openai","baseUrl":"http://llm.example.test/v1","model":"model-a","textToolCalls":" off "}`), &in); err != nil {
		t.Fatal(err)
	}
	p := aiProfileFromInput("profil-hizli", in)
	if p.TextToolCalls != "off" || !strings.HasSuffix(aiProfileUpsertAudit(p, false), " textToolCalls=off") {
		t.Fatalf("gövde → profil → audit: %+v", p)
	}
	if v := aiProfileViews(nil, ""); len(v) != 0 {
		t.Fatal("boş liste")
	}
	if v := aiProfileViews([]copilot.ModelProfile{p}, ""); v[0].TextToolCalls != "off" {
		t.Fatalf("görünüm: %+v", v[0])
	}
	p.TextToolCalls = ""
	if strings.Contains(aiProfileUpsertAudit(p, false), "textToolCalls") {
		t.Fatal("boşken audit satırı bayt bayt eski olmalı")
	}
}
