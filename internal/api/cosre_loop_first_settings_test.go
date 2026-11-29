package api

// cosre_loop_first_settings_test.go — v0.10.2497 (loop-first audit dilim 3):
// cosre_conversation.loopFirst / loopFirstTeams PUT, GET ve audit.

import (
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/cilcenk/coremetry/internal/auth"
	"github.com/cilcenk/coremetry/internal/cache"
	"github.com/cilcenk/coremetry/internal/chstore"
)

func TestCosreLoopFirstPutGetAudit(t *testing.T) {
	c, _ := cache.NewNoop()
	s := &Server{cache: c, l1: newL1Cache(16), stats: newCacheStats(), auditQ: make(chan chstore.AuditEntry, 16)}
	st := &conversationFakeStore{}
	prevStore := cosreConversationStoreOf
	cosreConversationStoreOf = func(*Server) cosreConversationStore { return st }
	t.Cleanup(func() { cosreConversationStoreOf = prevStore })
	setLoopFirst(t, chstore.CosreLoopFirstOff)
	mux := http.NewServeMux()
	s.registerCosreConversationRoutes(mux)
	if w := rulesDo(mux, "GET", "/api/ai/cosre-conversation", "", auth.RoleViewer, ""); !strings.Contains(w.Body.String(), `"loopFirst":"off"`) {
		t.Fatalf("GET: %s", w.Body)
	}
	if w := rulesDo(mux, "PUT", "/api/ai/cosre-conversation", `{"loopFirst":"herkes"}`, auth.RoleAdmin, ""); w.Code != http.StatusBadRequest {
		t.Fatalf("geçersiz kitle %d", w.Code)
	}
	if w := rulesDo(mux, "PUT", "/api/ai/cosre-conversation", `{"loopFirst":"admin"}`, auth.RoleEditor, ""); w.Code != http.StatusForbidden {
		t.Fatalf("editor %d", w.Code)
	}
	w := rulesDo(mux, "PUT", "/api/ai/cosre-conversation", `{"loopFirst":"admin"}`, auth.RoleAdmin, "")
	if w.Code != http.StatusOK || chstore.CurrentCosreConversation().LoopFirst != chstore.CosreLoopFirstAdmin || st.saved.LoopFirst != chstore.CosreLoopFirstAdmin {
		t.Fatalf("PUT %d: %s", w.Code, w.Body)
	}
	_ = nextAudit(t, s) // ortak satır (değişmeyen alanlar)
	if a := nextAudit(t, s); a.Action != "settings.cosre_conversation.update" ||
		a.Details != `{"after":{"loopFirst":"admin","loopFirstTeams":[]},"before":{"loopFirst":"off","loopFirstTeams":[]}}` {
		t.Fatalf("loopFirst audit = %+v", a)
	}
	// Takım listesi: tam liste yazılır, kırpılır; ayrı audit satırı.
	w = rulesDo(mux, "PUT", "/api/ai/cosre-conversation", `{"loopFirst":"team","loopFirstTeams":[" platform ","Platform","payments"]}`, auth.RoleAdmin, "")
	if w.Code != http.StatusOK || !reflect.DeepEqual(chstore.CurrentCosreConversation().LoopFirstTeams, []string{"platform", "payments"}) {
		t.Fatalf("PUT takım %d: %s", w.Code, w.Body)
	}
	_ = nextAudit(t, s)
	if a := nextAudit(t, s); !strings.Contains(a.Details, `"after":{"loopFirst":"team","loopFirstTeams":["platform","payments"]}`) {
		t.Fatalf("takım audit = %+v", a)
	}
	// Değişmeyen kitle ek audit satırı yazmaz; diğer alanlar kitleye dokunmaz.
	if w := rulesDo(mux, "PUT", "/api/ai/cosre-conversation", `{"stuckHint":true}`, auth.RoleAdmin, ""); w.Code != http.StatusOK {
		t.Fatalf("PUT %d", w.Code)
	}
	_ = nextAudit(t, s)
	if len(s.auditQ) != 0 || chstore.CurrentCosreConversation().LoopFirst != chstore.CosreLoopFirstTeam {
		t.Fatal("ilgisiz alan kitleyi değiştirdi ya da ek audit satırı yazdı")
	}
}
