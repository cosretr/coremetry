package api

// sade_shell_settings_test.go — bayrağın rol kapısı, denetim satırı ve kabuk alanı.

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/cilcenk/coremetry/internal/auth"
	"github.com/cilcenk/coremetry/internal/cache"
	"github.com/cilcenk/coremetry/internal/chstore"
)

type sadeShellFakeStore struct {
	saved chstore.SadeShellSettings
	saves int
}

func (f *sadeShellFakeStore) SaveSadeShell(_ context.Context, a chstore.SadeShellSettings) (chstore.SadeShellSettings, error) {
	f.saves++
	f.saved = a
	return a, nil
}

func setSadeShell(t *testing.T, on bool) {
	t.Helper()
	prev := chstore.CurrentSadeShell()
	t.Cleanup(func() { chstore.SetSadeShell(prev) })
	chstore.SetSadeShell(chstore.SadeShellSettings{Enabled: on})
}

func TestSadeShellSettingsRolesAuditRoundTrip(t *testing.T) {
	c, _ := cache.NewNoop()
	s := &Server{cache: c, l1: newL1Cache(16), stats: newCacheStats(), auditQ: make(chan chstore.AuditEntry, 16)}
	st := &sadeShellFakeStore{}
	prevStore := sadeShellStoreOf
	sadeShellStoreOf = func(*Server) sadeShellStore { return st }
	t.Cleanup(func() { sadeShellStoreOf = prevStore })
	setSadeShell(t, false)
	mux := http.NewServeMux()
	s.registerSadeShellSettingsRoutes(mux)

	// Viewer durumu GÖRÜR (salt-okunur), varsayılan kapalı.
	w := rulesDo(mux, "GET", "/api/settings/sade-shell", "", auth.RoleViewer, "")
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"enabled":false`) {
		t.Fatalf("viewer GET %d: %s", w.Code, w.Body)
	}
	for _, role := range []string{auth.RoleViewer, auth.RoleEditor} {
		if w := rulesDo(mux, "PUT", "/api/settings/sade-shell", `{"enabled":true}`, role, ""); w.Code != http.StatusForbidden {
			t.Fatalf("%s PUT %d", role, w.Code)
		}
	}
	if st.saves != 0 || len(s.auditQ) != 0 || chstore.CurrentSadeShell().Enabled {
		t.Fatal("reddedilen istek yazmamalı")
	}
	for _, bad := range []string{`{}`, `{"enabled":"yes"}`, `{bozuk`} {
		if w := rulesDo(mux, "PUT", "/api/settings/sade-shell", bad, auth.RoleAdmin, ""); w.Code != http.StatusBadRequest {
			t.Fatalf("%s → %d", bad, w.Code)
		}
	}
	if st.saves != 0 || len(s.auditQ) != 0 {
		t.Fatal("400 yazmamalı")
	}
	w = rulesDo(mux, "PUT", "/api/settings/sade-shell", `{"enabled":true}`, auth.RoleAdmin, "")
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"enabled":true`) {
		t.Fatalf("admin PUT %d: %s", w.Code, w.Body)
	}
	if !st.saved.Enabled || st.saved.UpdatedBy != "admin@example.test" || st.saved.UpdatedAt.IsZero() {
		t.Fatalf("saklanan = %+v", st.saved)
	}
	if !chstore.CurrentSadeShell().Enabled {
		t.Fatal("süreç-içi değer güncellenmedi")
	}
	a := nextAudit(t, s)
	if a.Action != "settings.sade_shell.update" || a.TargetID != chstore.SadeShellKey ||
		a.Details != `{"before":{"enabled":false},"after":{"enabled":true}}` {
		t.Fatalf("audit = %+v", a)
	}
}

// Kabuk bayrağı: istemci anahtarı oturum gövdesinden okur (ek istek yok).
func TestShellFeaturesCarriesSadeShellFlag(t *testing.T) {
	for _, on := range []bool{false, true} {
		setSadeShell(t, on)
		if got := shellFeatures(false)["sadeShell"]; got != on {
			t.Errorf("sadeShell=%v → %v", on, got)
		}
		p := (&Server{}).userPayload(&chstore.User{ID: "u", Email: "a@example.com", Role: "viewer"})
		f, ok := p["features"].(map[string]any)
		if !ok || f["sadeShell"] != on {
			t.Fatalf("userPayload features.sadeShell=%v taşımalı: %v", on, p["features"])
		}
	}
}
