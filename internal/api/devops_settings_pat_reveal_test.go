package api

// devops_settings_pat_reveal_test.go — v0.10.2539: kayıtlı DevOps PAT'inin isteğe bağlı
// gösterimi. CoSRE anahtar gösterimiyle aynı sözleşme: rol matrisi (gerçek mux), yanıt şekli
// + no-store, audit satırı PAT'in hiçbir parçasını taşımaz, başarısız istek audit yazmaz ve
// GET /api/settings/devops bu değişiklikten sonra da PAT döndürmez. Değerler uydurma.

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/cilcenk/coremetry/internal/auth"
	"github.com/cilcenk/coremetry/internal/cache"
	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/devops"
)

const (
	fakeDevOpsPAT = "Vq3zKx8LnWb5-TgR7yMh2-Pd"
	patRevealPath = "/api/settings/devops/pat-reveal"
)

func newPATRevealEnv(t *testing.T, pat string) (*Server, *http.ServeMux) {
	t.Helper()
	c, _ := cache.NewNoop()
	d := devops.New()
	d.Configure(devops.Settings{BaseURL: "https://devops.example.test/tfs", Collection: "DefaultCollection",
		Username: "svc-reader", PAT: pat})
	s := &Server{cache: c, l1: newL1Cache(16), stats: newCacheStats(), devops: d, auditQ: make(chan chstore.AuditEntry, 16)}
	return s, s.buildMux()
}

func TestDevOpsPATRevealRoleMatrix(t *testing.T) {
	s, mux := newPATRevealEnv(t, fakeDevOpsPAT)
	for role, want := range map[string]int{"": http.StatusUnauthorized, auth.RoleViewer: http.StatusForbidden, auth.RoleEditor: http.StatusForbidden} {
		w := rulesDo(mux, "POST", patRevealPath, "", role, "")
		if w.Code != want {
			t.Fatalf("role %q → %d, want %d", role, w.Code, want)
		}
		if leaksKey(w.Body.String(), fakeDevOpsPAT) {
			t.Fatalf("role %q yanıtı PAT taşıyor: %s", role, w.Body)
		}
	}
	if len(s.auditQ) != 0 {
		t.Fatalf("reddedilen istek audit yazmamalı: %d", len(s.auditQ))
	}
	// GET değil: yanıt önbelleğe / geçmişe girmesin.
	if w := rulesDo(mux, "GET", patRevealPath, "", auth.RoleAdmin, ""); w.Code == http.StatusOK && leaksKey(w.Body.String(), fakeDevOpsPAT) {
		t.Fatalf("GET PAT döndürmemeli: %d %s", w.Code, w.Body)
	}
}

func TestDevOpsPATRevealAdminResponseAndAudit(t *testing.T) {
	s, mux := newPATRevealEnv(t, fakeDevOpsPAT)
	w := rulesDo(mux, "POST", patRevealPath, "", auth.RoleAdmin, "")
	if w.Code != http.StatusOK {
		t.Fatalf("→ %d: %s", w.Code, w.Body)
	}
	if cc := w.Header().Get("Cache-Control"); cc != "no-store" {
		t.Fatalf("Cache-Control %q, no-store bekleniyor", cc)
	}
	var out map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || len(out) != 1 || out["pat"] != fakeDevOpsPAT {
		t.Fatalf("yanıt yalnız PAT'i taşımalı: %v (%v)", out, err)
	}
	a := nextAudit(t, s)
	if a.Action != "settings.devops.pat_reveal" || a.TargetKind != "settings" || a.TargetID != "devops" || a.Details != "" || a.ActorEmail != "admin@example.test" {
		t.Fatalf("audit %+v", a)
	}
	raw, _ := json.Marshal(a)
	if leaksKey(string(raw), fakeDevOpsPAT) || strings.Contains(string(raw), "svc-reader") ||
		strings.Contains(a.Details+a.TargetID, strconv.Itoa(len(fakeDevOpsPAT))) {
		t.Fatalf("audit PAT'in bir parçasını, uzunluğunu ya da kullanıcı adını taşıyor: %s", raw)
	}
	if len(s.auditQ) != 0 {
		t.Fatalf("gösterim başına tek audit: %d fazla", len(s.auditQ))
	}
}

func TestDevOpsPATRevealNoStoredPAT(t *testing.T) {
	s, mux := newPATRevealEnv(t, "")
	w := rulesDo(mux, "POST", patRevealPath, "", auth.RoleAdmin, "")
	if w.Code != http.StatusNotFound || !strings.Contains(w.Body.String(), "kayıtlı PAT yok") {
		t.Fatalf("PAT'siz → %d %s", w.Code, w.Body)
	}
	if w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("hata yanıtı da no-store olmalı")
	}
	if len(s.auditQ) != 0 {
		t.Fatalf("başarısız istek audit yazmamalı: %d", len(s.auditQ))
	}
	// DevOps servisi hiç yoksa da aynı düz cevap.
	s.devops = nil
	if w := rulesDo(s.buildMux(), "POST", patRevealPath, "", auth.RoleAdmin, ""); w.Code != http.StatusNotFound {
		t.Fatalf("DevOps'suz → %d", w.Code)
	}
}

// GET /api/settings/devops sözleşmesi DEĞİŞMEDİ: gösterimden sonra da PAT yok, hasPat var.
func TestDevOpsSettingsGetStillHasNoPAT(t *testing.T) {
	_, mux := newPATRevealEnv(t, fakeDevOpsPAT)
	if w := rulesDo(mux, "POST", patRevealPath, "", auth.RoleAdmin, ""); w.Code != http.StatusOK {
		t.Fatalf("reveal %d", w.Code)
	}
	w := rulesDo(mux, "GET", "/api/settings/devops", "", auth.RoleAdmin, "")
	body := w.Body.String()
	if w.Code != http.StatusOK || !strings.Contains(body, `"hasPat":true`) {
		t.Fatalf("GET %d %s", w.Code, body)
	}
	if leaksKey(body, fakeDevOpsPAT) {
		t.Fatalf("ayar yanıtı PAT taşıyor: %s", body)
	}
}
