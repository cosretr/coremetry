package api

// sade_shell_settings.go — yeni temaların kurulum bayrağı (sade tema dilim 1).
//
//	GET /api/settings/sade-shell  → {enabled, updatedBy, updatedAt}   her rol (viewer GÖRÜR)
//	PUT /api/settings/sade-shell  {enabled}                            admin · audit settings.sade_shell.update
//
// Depo system_settings `ui.sadeShell` (chstore/sade_shell_settings.go; boot +
// 30 s cfgRefresh; varsayılan KAPALI). Kabuk bayrağı oturum gövdesinin
// `features.sadeShell` alanından okur (shellFeatures); GET yalnız ayar ekranı
// için. serveCached'siz: atomic okuma, sorgu yok. `enabled` PUT'ta zorunlu.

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
	registerRoutesExtra("sade-shell-settings", (*Server).registerSadeShellSettingsRoutes)
}

func (s *Server) registerSadeShellSettingsRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/settings/sade-shell", s.getSadeShellSettings)
	mux.Handle("PUT /api/settings/sade-shell", auth.RequireRole(auth.RoleAdmin, http.HandlerFunc(s.putSadeShellSettings)))
}

// sadeShellStore — depo dikişi (test sahte depo verir).
type sadeShellStore interface {
	SaveSadeShell(ctx context.Context, a chstore.SadeShellSettings) (chstore.SadeShellSettings, error)
}

var sadeShellStoreOf = func(s *Server) sadeShellStore {
	if s.store == nil {
		return nil
	}
	return s.store
}

func (s *Server) getSadeShellSettings(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, chstore.CurrentSadeShell())
}

func (s *Server) putSadeShellSettings(w http.ResponseWriter, r *http.Request) {
	st := sadeShellStoreOf(s)
	if st == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "ayar deposu yok")
		return
	}
	var in struct {
		Enabled *bool `json:"enabled"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4<<10)
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeJSONError(w, http.StatusBadRequest, "geçersiz JSON: "+err.Error())
		return
	}
	if in.Enabled == nil {
		writeJSONError(w, http.StatusBadRequest, "enabled alanı zorunlu (true | false)")
		return
	}
	prev := chstore.CurrentSadeShell()
	next := chstore.SadeShellSettings{Enabled: *in.Enabled, UpdatedAt: time.Now().UTC()}
	if c := auth.FromContext(r.Context()); c != nil {
		next.UpdatedBy = c.Email
		if next.UpdatedBy == "" {
			next.UpdatedBy = c.UserID
		}
	}
	saved, err := st.SaveSadeShell(r.Context(), next)
	if err != nil {
		writeErr(w, err)
		return
	}
	chstore.SetSadeShell(saved) // sahte depo testleri için de yayınla
	s.audit(r, "settings.sade_shell.update", "settings", chstore.SadeShellKey,
		fmt.Sprintf(`{"before":{"enabled":%v},"after":{"enabled":%v}}`, prev.Enabled, saved.Enabled))
	writeJSON(w, saved)
}
