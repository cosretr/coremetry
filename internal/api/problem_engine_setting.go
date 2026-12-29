package api

// problem_engine_setting.go — Problem motoru v2'nin kipi
// (docs/anomaly/problem-motoru-v2.md §4.1; chstore problem_engine_setting.go).
//
//	GET /api/admin/problem-engine          admin — kayıtlı kip (satır yoksa varsayılan `shadow`)
//	GET /api/admin/problem-engine/shadow   admin — son karşılaştırma raporu; yoksa null
//	PUT /api/admin/problem-engine   admin — {"mode":"off|shadow"}; audit problem_engine.mode
//
// Gölge kipi Problem listesini ve bildirimi değiştirmez; yalnız worker'da ek
// okuma ve iki ayar satırı demektir. "on" bu sürümde yoktur, reddedilir. Worker
// kipi 30 sn'lik ayar yenilemesinde alır.

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"

	"github.com/cilcenk/coremetry/internal/auth"
	"github.com/cilcenk/coremetry/internal/chstore"
)

func init() {
	registerRoutesExtra("problem-engine", (*Server).registerProblemEngineRoutes)
}

func (s *Server) registerProblemEngineRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/admin/problem-engine", auth.RequireRole(auth.RoleAdmin, s.getProblemEngine))
	mux.HandleFunc("GET /api/admin/problem-engine/shadow", auth.RequireRole(auth.RoleAdmin, s.getProblemEngineShadow))
	mux.HandleFunc("PUT /api/admin/problem-engine", auth.RequireRole(auth.RoleAdmin, s.putProblemEngine))
}

func (s *Server) getProblemEngine(w http.ResponseWriter, r *http.Request) {
	c, err := s.store.ReadProblemEngine(r.Context())
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, c)
}

func (s *Server) getProblemEngineShadow(w http.ResponseWriter, r *http.Request) {
	raw, ok, err := s.store.GetProblemEngineShadow(r.Context())
	if err != nil {
		writeErr(w, err)
		return
	}
	if !ok {
		raw = json.RawMessage("null")
	}
	writeJSON(w, raw)
}

// decodeProblemEnginePut — SAF: gövde → ayar.
func decodeProblemEnginePut(body []byte) (chstore.ProblemEngineSetting, error) {
	var in chstore.ProblemEngineSetting
	if err := json.Unmarshal(body, &in); err != nil {
		return in, fmt.Errorf("geçersiz JSON: %w", err)
	}
	if !chstore.ValidProblemEngineMode(in.Mode) {
		return in, chstore.ErrProblemEngineMode
	}
	return in, nil
}

func (s *Server) putProblemEngine(w http.ResponseWriter, r *http.Request) {
	var raw json.RawMessage
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&raw); err != nil {
		writeJSONError(w, http.StatusBadRequest, "geçersiz JSON: "+err.Error())
		return
	}
	c, err := decodeProblemEnginePut(raw)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	prev := "okunamadı"
	if old, err := s.store.ReadProblemEngine(r.Context()); err == nil {
		prev = old.Mode
	}
	if err := s.store.SaveProblemEngine(r.Context(), c); err != nil {
		writeErr(w, err)
		return
	}
	s.audit(r, "problem_engine.mode", "problem_engine", chstore.ProblemEngineKey,
		fmt.Sprintf(`{"mode":%q,"previous":%q}`, c.Mode, prev))
	log.Printf("[settings] problem_engine: mode=%s (önceki %s)", c.Mode, prev)
	writeJSON(w, c)
}
