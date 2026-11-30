package api

// entity_view_settings.go — v0.10.2498: servis / endpoint / pod sayfalarının
// "yeni görünüm" kurulum anahtarının operatör yüzeyi (Ayarlar › Genel).
//
//   GET /api/settings/entity-view  → {newView, updatedBy, updatedAt}   her rol (viewer GÖRÜR)
//   PUT /api/settings/entity-view  {newView}                            admin · audit settings.entity_view.update
//
// Depo system_settings `ui.entityView` (chstore/entity_view_settings.go; boot
// + 30 s cfgRefresh). Varsayılan newView=TRUE (v0.10.2503, operatör: "Aç";
// mevcut kurulum bir kez açık okunur, sonraki PUT saklanır): üç rota yeni
// sayfaları çizer, false = klasik. Kabuk bu değeri AYRI istekle okumaz — oturum gövdesinin
// `features.entityTrio` alanıyla gelir (shellFeatures, incidents_gone.go);
// buradaki GET yalnız ayar ekranının "son değiştiren" satırı için.
//
// Neden api.go değil: api.go BÜYÜMEZ (TestApiGoDoesNotGrow); kayıt init()'te
// registerRoutesExtra ile. GET serveCached'siz: atomic okuma, sorgu yok.
// PUT'ta "newView" ZORUNLU — boş gövde "açtım / kapattım" yanılsaması
// üretmesin (400). Rol kapısı kayıt satırında (/api-route §5).

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/cilcenk/coremetry/internal/auth"
	"github.com/cilcenk/coremetry/internal/chstore"
)

func init() {
	registerRoutesExtra("entity-view-settings", (*Server).registerEntityViewSettingsRoutes)
}

func (s *Server) registerEntityViewSettingsRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/settings/entity-view", s.getEntityViewSettings)
	mux.Handle("PUT /api/settings/entity-view", auth.RequireRole(auth.RoleAdmin, http.HandlerFunc(s.putEntityViewSettings)))
}

// entityViewStore — depo dikişi (test sahte depo verir).
type entityViewStore interface {
	SaveEntityView(ctx context.Context, a chstore.EntityViewSettings) (chstore.EntityViewSettings, error)
}

var entityViewStoreOf = func(s *Server) entityViewStore {
	if s.store == nil {
		return nil
	}
	return s.store
}

func (s *Server) getEntityViewSettings(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, chstore.CurrentEntityView())
}

func (s *Server) putEntityViewSettings(w http.ResponseWriter, r *http.Request) {
	st := entityViewStoreOf(s)
	if st == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "ayar deposu yok")
		return
	}
	var in struct {
		NewView *bool `json:"newView"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4<<10)
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeJSONError(w, http.StatusBadRequest, "geçersiz JSON: "+err.Error())
		return
	}
	if in.NewView == nil {
		writeJSONError(w, http.StatusBadRequest, "newView alanı zorunlu (true | false)")
		return
	}
	prev := chstore.CurrentEntityView()
	next := chstore.EntityViewSettings{NewView: *in.NewView, UpdatedAt: time.Now().UTC()}
	if c := auth.FromContext(r.Context()); c != nil {
		next.UpdatedBy = c.Email
		if next.UpdatedBy == "" {
			next.UpdatedBy = c.UserID
		}
	}
	saved, err := st.SaveEntityView(r.Context(), next)
	if err != nil {
		writeErr(w, err)
		return
	}
	chstore.SetEntityView(saved) // sahte depo testleri için de yayınla
	s.audit(r, "settings.entity_view.update", "settings", chstore.EntityViewKey,
		fmt.Sprintf(`{"before":{"newView":%v},"after":{"newView":%v}}`, prev.NewView, saved.NewView))
	writeJSON(w, saved)
}
