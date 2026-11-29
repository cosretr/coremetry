package api

// ai_settings_key_reveal_test.go — v0.10.2496: kayıtlı CoSRE API anahtarının isteğe bağlı
// gösterimi. Rol matrisi (gerçek mux, defter kaydı dahil), yanıt şekli + no-store, audit
// satırı anahtarın HİÇBİR parçasını taşımaz, başarısız istek audit yazmaz ve
// GET /api/settings/ai bu değişiklikten sonra da anahtar döndürmez. Anahtarlar uydurma.

import (
	"encoding/json"
	"net/http"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/cilcenk/coremetry/internal/auth"
	"github.com/cilcenk/coremetry/internal/cache"
	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/copilot"
)

const (
	fakeGlobalKey  = "ZQ7xJw2LmVb9-KpR4tYh3"
	fakeProfileKey = "Nd8sWc5uGe1-HaX6oBf0-Uj"
	keyRevealPath  = "/api/settings/ai/key-reveal"
)

func newKeyRevealEnv(t *testing.T) (*Server, *http.ServeMux) {
	t.Helper()
	c, _ := cache.NewNoop()
	cop := copilot.New(copilot.ProviderOpenAI, "", "m")
	cop.SetProfiles([]copilot.ModelProfile{
		{ID: "main", Provider: copilot.ProviderAnthropic, APIKey: fakeGlobalKey, Model: "m"},
		{ID: "side", Provider: copilot.ProviderOpenAI, APIKey: fakeProfileKey, Model: "m", BaseURL: "http://llm.example.test/v1",
			Headers: map[string]string{"x-route": "route-a"}},
		{ID: "nokey", Provider: copilot.ProviderOpenAI, Model: "m", BaseURL: "http://llm.example.test/v1"},
	}, "main", nil)
	s := &Server{cache: c, l1: newL1Cache(16), stats: newCacheStats(), copilot: cop, auditQ: make(chan chstore.AuditEntry, 16)}
	return s, s.buildMux()
}

// Uydurma anahtarlar sözlük sözcüğü taşımaz (4'lü parça taraması yanlış alarm vermesin).
// leaksKey — anahtarın tamamı ya da herhangi bir 4 karakterlik parçası metinde var mı.
func leaksKey(text, key string) bool {
	for i := 0; i+4 <= len(key); i++ {
		if strings.Contains(text, key[i:i+4]) {
			return true
		}
	}
	return false
}

func TestAIKeyRevealRoleMatrix(t *testing.T) {
	s, mux := newKeyRevealEnv(t)
	for _, body := range []string{`{"scope":"global"}`, `{"scope":"profile","profile":"side"}`} {
		for role, want := range map[string]int{"": http.StatusUnauthorized, auth.RoleViewer: http.StatusForbidden, auth.RoleEditor: http.StatusForbidden} {
			w := rulesDo(mux, "POST", keyRevealPath, body, role, "")
			if w.Code != want {
				t.Fatalf("role %q %s → %d, want %d", role, body, w.Code, want)
			}
			if leaksKey(w.Body.String(), fakeGlobalKey) || leaksKey(w.Body.String(), fakeProfileKey) {
				t.Fatalf("role %q yanıtı anahtar taşıyor: %s", role, w.Body)
			}
		}
	}
	if len(s.auditQ) != 0 {
		t.Fatalf("reddedilen istek audit yazmamalı: %d", len(s.auditQ))
	}
	// GET değil: yanıt önbelleğe / geçmişe girmesin.
	if w := rulesDo(mux, "GET", keyRevealPath, "", auth.RoleAdmin, ""); w.Code == http.StatusOK && strings.Contains(w.Body.String(), "apiKey") {
		t.Fatalf("GET anahtar döndürmemeli: %d %s", w.Code, w.Body)
	}
}

func TestAIKeyRevealAdminResponsesAndAudit(t *testing.T) {
	s, mux := newKeyRevealEnv(t)
	for _, tc := range []struct{ body, key, id, details string }{
		{`{"scope":"global"}`, fakeGlobalKey, "main", "scope=global"},
		{`{"scope":"profile","profile":" side "}`, fakeProfileKey, "side", "scope=profile"},
	} {
		w := rulesDo(mux, "POST", keyRevealPath, tc.body, auth.RoleAdmin, "")
		if w.Code != http.StatusOK {
			t.Fatalf("%s → %d: %s", tc.body, w.Code, w.Body)
		}
		if cc := w.Header().Get("Cache-Control"); cc != "no-store" {
			t.Fatalf("Cache-Control %q, no-store bekleniyor", cc)
		}
		var out map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || len(out) != 1 || out["apiKey"] != tc.key {
			t.Fatalf("yanıt yalnız istenen anahtarı taşımalı: %v (%v)", out, err)
		}
		a := nextAudit(t, s)
		if a.Action != "settings.ai.key_reveal" || a.TargetKind != "settings" || a.TargetID != tc.id || a.Details != tc.details || a.ActorEmail != "admin@example.test" {
			t.Fatalf("audit %+v", a)
		}
		raw, _ := json.Marshal(a)
		if leaksKey(string(raw), tc.key) || strings.Contains(a.Details+a.TargetID, strconv.Itoa(len(tc.key))) {
			t.Fatalf("audit anahtarın bir parçasını ya da uzunluğunu taşıyor: %s", raw)
		}
	}
	if len(s.auditQ) != 0 {
		t.Fatalf("gösterim başına tek audit: %d fazla", len(s.auditQ))
	}
}

func TestAIKeyRevealErrorsNoAuditNoLeak(t *testing.T) {
	s, mux := newKeyRevealEnv(t)
	for _, tc := range []struct {
		body string
		code int
		msg  string
	}{
		{`{"scope":"profile","profile":"ghost"}`, http.StatusNotFound, "profil yok"},
		{`{"scope":"profile","profile":"nokey"}`, http.StatusNotFound, "kayıtlı anahtar yok"},
		{`{"scope":"profile"}`, http.StatusBadRequest, "profile zorunlu"},
		{`{"scope":"all"}`, http.StatusBadRequest, "scope"},
		{`{}`, http.StatusBadRequest, "scope"},
		{`{not json`, http.StatusBadRequest, "geçersiz JSON"},
	} {
		w := rulesDo(mux, "POST", keyRevealPath, tc.body, auth.RoleAdmin, "")
		if w.Code != tc.code || !strings.Contains(w.Body.String(), tc.msg) {
			t.Fatalf("%s → %d %s, want %d %q", tc.body, w.Code, w.Body, tc.code, tc.msg)
		}
		if w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("%s: hata yanıtı da no-store olmalı", tc.body)
		}
		if leaksKey(w.Body.String(), fakeGlobalKey) || leaksKey(w.Body.String(), fakeProfileKey) {
			t.Fatalf("%s: hata mesajı anahtar taşıyor: %s", tc.body, w.Body)
		}
	}
	if len(s.auditQ) != 0 {
		t.Fatalf("başarısız istek audit yazmamalı: %d", len(s.auditQ))
	}

	// Varsayılan profilin anahtarı yoksa global de 404 (düz mesaj).
	s.copilot.SetProfiles([]copilot.ModelProfile{{ID: "main", Provider: copilot.ProviderOpenAI, Model: "m", BaseURL: "http://llm.example.test/v1"}}, "main", nil)
	if w := rulesDo(mux, "POST", keyRevealPath, `{"scope":"global"}`, auth.RoleAdmin, ""); w.Code != http.StatusNotFound || !strings.Contains(w.Body.String(), "kayıtlı anahtar yok") {
		t.Fatalf("anahtarsız global → %d %s", w.Code, w.Body)
	}
}

// GET /api/settings/ai sözleşmesi DEĞİŞMEDİ: gösterimden sonra da anahtar yok, hasKey var.
func TestAISettingsGetStillHasNoKey(t *testing.T) {
	_, mux := newKeyRevealEnv(t)
	if w := rulesDo(mux, "POST", keyRevealPath, `{"scope":"profile","profile":"side"}`, auth.RoleAdmin, ""); w.Code != http.StatusOK {
		t.Fatalf("reveal %d", w.Code)
	}
	w := rulesDo(mux, "GET", "/api/settings/ai", "", auth.RoleAdmin, "")
	body := w.Body.String()
	if w.Code != http.StatusOK || !strings.Contains(body, `"hasKey":true`) {
		t.Fatalf("GET %d: %s", w.Code, body)
	}
	if leaksKey(body, fakeGlobalKey) || leaksKey(body, fakeProfileKey) || strings.Contains(body, "apiKey") {
		t.Fatalf("GET /api/settings/ai anahtar taşıyor: %s", body)
	}
}

func TestAIKeyRevealOwnFileNoCache(t *testing.T) {
	src, err := os.ReadFile("ai_settings_key_reveal.go")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(src), `registerRoutesExtra("ai-settings-key-reveal"`) || strings.Contains(string(src), "s.serveCached(") {
		t.Fatal("uç kendi dosyasında defterle kaydolmalı ve serveCached kullanmamalı")
	}
	apiGo, _ := os.ReadFile("api.go")
	if strings.Contains(string(apiGo), "key-reveal") {
		t.Fatal("api.go must not carry the route")
	}
}
