package api

// entity_view_settings_test.go — v0.10.2498: yeni görünüm anahtarının rol
// kapısı, denetim satırı ve kabuk bayrağı (features.entityTrio).

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/cilcenk/coremetry/internal/auth"
	"github.com/cilcenk/coremetry/internal/cache"
	"github.com/cilcenk/coremetry/internal/chstore"
)

type entityViewFakeStore struct {
	saved chstore.EntityViewSettings
	saves int
}

func (f *entityViewFakeStore) SaveEntityView(_ context.Context, a chstore.EntityViewSettings) (chstore.EntityViewSettings, error) {
	f.saves++
	f.saved = a
	return a, nil
}

func setEntityView(t *testing.T, on bool) {
	t.Helper()
	prev := chstore.CurrentEntityView()
	t.Cleanup(func() { chstore.SetEntityView(prev) })
	chstore.SetEntityView(chstore.EntityViewSettings{NewView: on})
}

func TestEntityViewSettingsRolesAuditRoundTrip(t *testing.T) {
	c, _ := cache.NewNoop()
	s := &Server{cache: c, l1: newL1Cache(16), stats: newCacheStats(), auditQ: make(chan chstore.AuditEntry, 16)}
	st := &entityViewFakeStore{}
	prevStore := entityViewStoreOf
	entityViewStoreOf = func(*Server) entityViewStore { return st }
	t.Cleanup(func() { entityViewStoreOf = prevStore })
	setEntityView(t, false)
	mux := http.NewServeMux()
	s.registerEntityViewSettingsRoutes(mux)

	// Viewer durumu GÖRÜR (salt-okunur), varsayılan kapalı.
	w := rulesDo(mux, "GET", "/api/settings/entity-view", "", auth.RoleViewer, "")
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"newView":false`) {
		t.Fatalf("viewer GET %d: %s", w.Code, w.Body)
	}
	for _, role := range []string{auth.RoleViewer, auth.RoleEditor} {
		if w := rulesDo(mux, "PUT", "/api/settings/entity-view", `{"newView":true}`, role, ""); w.Code != http.StatusForbidden {
			t.Fatalf("%s PUT %d", role, w.Code)
		}
	}
	if st.saves != 0 || len(s.auditQ) != 0 || chstore.CurrentEntityView().NewView {
		t.Fatal("reddedilen istek yazmamalı")
	}
	for _, bad := range []string{`{}`, `{"newView":"yes"}`, `{bozuk`} {
		if w := rulesDo(mux, "PUT", "/api/settings/entity-view", bad, auth.RoleAdmin, ""); w.Code != http.StatusBadRequest {
			t.Fatalf("%s → %d", bad, w.Code)
		}
	}
	if st.saves != 0 || len(s.auditQ) != 0 {
		t.Fatal("400 yazmamalı")
	}
	w = rulesDo(mux, "PUT", "/api/settings/entity-view", `{"newView":true}`, auth.RoleAdmin, "")
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"newView":true`) {
		t.Fatalf("admin PUT %d: %s", w.Code, w.Body)
	}
	if !st.saved.NewView || st.saved.UpdatedBy != "admin@example.test" || st.saved.UpdatedAt.IsZero() {
		t.Fatalf("saklanan = %+v", st.saved)
	}
	if !chstore.CurrentEntityView().NewView {
		t.Fatal("süreç-içi değer güncellenmedi")
	}
	a := nextAudit(t, s)
	if a.Action != "settings.entity_view.update" || a.TargetID != chstore.EntityViewKey ||
		a.Details != `{"before":{"newView":false},"after":{"newView":true}}` {
		t.Fatalf("audit = %+v", a)
	}
}

// Kabuk bayrağı: istemci anahtarı oturum gövdesinden okur (ek istek yok).
func TestShellFeaturesCarriesEntityTrioFlag(t *testing.T) {
	for _, on := range []bool{false, true} {
		setEntityView(t, on)
		if got := shellFeatures(false)["entityTrio"]; got != on {
			t.Errorf("entityTrio=%v → %v", on, got)
		}
		p := (&Server{}).userPayload(&chstore.User{ID: "u", Email: "a@example.com", Role: "viewer"})
		f, ok := p["features"].(map[string]any)
		if !ok || f["entityTrio"] != on {
			t.Fatalf("userPayload features.entityTrio=%v taşımalı: %v", on, p["features"])
		}
	}
}

// v0.10.2503 (operatör: "Aç") — ayar hiç yüklenmemiş / blob yokken kabuk
// bayrağı AÇIK; yönetici PUT ile kapatınca kapalı (anahtar durur).
func TestEntityViewDefaultOnInShellAndSwitchStillTurnsOff(t *testing.T) {
	c, _ := cache.NewNoop()
	s := &Server{cache: c, l1: newL1Cache(16), stats: newCacheStats(), auditQ: make(chan chstore.AuditEntry, 16)}
	st := &entityViewFakeStore{}
	prevStore := entityViewStoreOf
	entityViewStoreOf = func(*Server) entityViewStore { return st }
	t.Cleanup(func() { entityViewStoreOf = prevStore })
	prev := chstore.CurrentEntityView()
	t.Cleanup(func() { chstore.SetEntityView(prev) })
	chstore.SetEntityView(chstore.DefaultEntityView())
	if got := shellFeatures(false)["entityTrio"]; got != true {
		t.Fatalf("varsayılan kabuk bayrağı açık olmalı: %v", got)
	}
	mux := http.NewServeMux()
	s.registerEntityViewSettingsRoutes(mux)
	if w := rulesDo(mux, "GET", "/api/settings/entity-view", "", auth.RoleViewer, ""); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"newView":true`) {
		t.Fatalf("varsayılan GET %d: %s", w.Code, w.Body)
	}
	if w := rulesDo(mux, "PUT", "/api/settings/entity-view", `{"newView":false}`, auth.RoleAdmin, ""); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"newView":false`) {
		t.Fatalf("admin PUT %d: %s", w.Code, w.Body)
	}
	if st.saved.NewView || shellFeatures(false)["entityTrio"] != false {
		t.Fatalf("kapatılan görünüm kapalı kalmalı: %+v", st.saved)
	}
}
