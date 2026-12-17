package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/cilcenk/coremetry/internal/auth"
	"github.com/cilcenk/coremetry/internal/chstore"
)

// admin_trace_thinning.go — kademeli trace saklama (chstore/trace_thinning*.go).
// Silmeyi bu uçlar yapmaz: ayarı yazar, lider işçinin gün gün durumunu okur.
//
//	GET /api/admin/trace-thinning           admin — ayar + gün tahminleri + toplam
//	PUT /api/admin/trace-thinning/settings  admin — {mode: off|shadow|on, keepPercent, fullDays}; on yalnız confirmDelete=true ile (audit)
//	GET /api/trace-thinning/coverage        herkes — trace'lerin bütün olduğu başlangıç anı (listeler "inceltildi" desin)
func init() {
	registerRoutesExtra("trace-thinning", (*Server).registerTraceThinningRoutes)
}

func (s *Server) registerTraceThinningRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/admin/trace-thinning", auth.RequireRole(auth.RoleAdmin, s.getTraceThinning))
	mux.HandleFunc("GET /api/trace-thinning/coverage", s.getTraceThinningCoverage)
	mux.HandleFunc("PUT /api/admin/trace-thinning/settings", auth.RequireRole(auth.RoleAdmin, s.putTraceThinningSettings))
}

func (s *Server) getTraceThinning(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	st, err := s.store.ThinningStatus(ctx)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, st)
}

func (s *Server) putTraceThinningSettings(w http.ResponseWriter, r *http.Request) {
	var in chstore.ThinningSettings
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in); err != nil {
		writeJSONError(w, http.StatusBadRequest, "geçersiz JSON: {mode, keepPercent, fullDays}")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	saved, err := s.store.SaveThinningSettings(ctx, in)
	detail := fmt.Sprintf(`{"mode":%q,"keepPercent":%d,"fullDays":%d}`, saved.Mode, saved.KeepPercent, saved.FullDays)
	if err != nil {
		s.audit(r, "trace_thinning.settings", "retention", chstore.ThinningSettingKey, "REDDEDİLDİ: "+err.Error())
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.audit(r, "trace_thinning.settings", "retention", chstore.ThinningSettingKey, detail)
	st, err := s.store.ThinningStatus(ctx)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, st)
}

// traceThinningCoverage — fullSince unix ms; 0 = hiçbir gün inceltilmedi.
type traceThinningCoverage struct {
	FullSince   int64 `json:"fullSince"`
	KeepPercent int   `json:"keepPercent"`
}

func (s *Server) getTraceThinningCoverage(w http.ResponseWriter, r *http.Request) {
	s.serveCached(w, r, "trace-thinning-coverage", time.Minute, func(ctx context.Context) (any, error) {
		since, percent, err := s.store.TraceFullSince(ctx)
		if err != nil || since.IsZero() {
			return traceThinningCoverage{}, err
		}
		return traceThinningCoverage{FullSince: since.UnixMilli(), KeepPercent: percent}, nil
	})
}
