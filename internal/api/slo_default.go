package api

// slo_default.go — v0.10.2579: SLO'su olmayan servisler için varsayılan SLO
// hedefi (chstore slo_default.go), YALNIZ GÖLGE.
//
//	GET /api/admin/slo-default   admin
//	PUT /api/admin/slo-default   admin, audit `slo.default`
//
// Ayarı yalnız bildirim replay'i okur (`burnDefault` bölümü); hiçbir bildirim,
// Problem, öncelik ya da SLO ekranı değeri değişmez. Bu yüzden atomic /
// 30 sn yenileme yok: tek okuyucu istek anında okur.
//
// Kayıt init()'te registerRoutesExtra ile (api.go büyümez).

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"time"

	"github.com/cilcenk/coremetry/internal/auth"
	"github.com/cilcenk/coremetry/internal/chstore"
)

func init() { registerRoutesExtra("slo-default", (*Server).registerSLODefaultRoutes) }

func (s *Server) registerSLODefaultRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/admin/slo-default", auth.RequireRole(auth.RoleAdmin, s.getSLODefault))
	mux.HandleFunc("PUT /api/admin/slo-default", auth.RequireRole(auth.RoleAdmin, s.putSLODefault))
}

func (s *Server) getSLODefault(w http.ResponseWriter, r *http.Request) {
	c, err := s.store.ReadSLODefault(r.Context())
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, c)
}

// decodeSLODefaultPut — SAF: gövde → ayar. Eksik alan kayıtlı değeri korur;
// aralık dışı değer HATA (PUT'ta sessizce varsayılana dönmez).
func decodeSLODefaultPut(stored chstore.SLODefault, body []byte) (chstore.SLODefault, error) {
	c := stored
	if err := json.Unmarshal(body, &c); err != nil {
		return chstore.SLODefault{}, fmt.Errorf("geçersiz JSON: %w", err)
	}
	if err := chstore.ValidateSLODefault(c); err != nil {
		return chstore.SLODefault{}, err
	}
	return c, nil
}

func (s *Server) putSLODefault(w http.ResponseWriter, r *http.Request) {
	var raw json.RawMessage
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&raw); err != nil {
		writeJSONError(w, http.StatusBadRequest, "geçersiz JSON: "+err.Error())
		return
	}
	prev, err := s.store.ReadSLODefault(r.Context())
	if err != nil {
		writeErr(w, err)
		return
	}
	c, err := decodeSLODefaultPut(prev, raw)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	c.UpdatedAt, c.UpdatedBy = time.Now().UnixNano(), ""
	if cl := auth.FromContext(r.Context()); cl != nil {
		c.UpdatedBy = cl.Email
		if c.UpdatedBy == "" {
			c.UpdatedBy = cl.UserID
		}
	}
	if err := s.store.SaveSLODefault(r.Context(), c); err != nil {
		writeErr(w, err)
		return
	}
	saved := chstore.NormalizeSLODefault(c)
	s.audit(r, "slo.default", "slo_default", chstore.SLODefaultKey,
		fmt.Sprintf(`{"mode":%q,"availabilityTarget":%g,"latencyTarget":%g,"latencyBaselineFactor":%g,"previous":{"mode":%q,"availabilityTarget":%g}}`,
			saved.Mode, saved.AvailabilityTarget, saved.LatencyTarget, saved.LatencyBaselineFactor, prev.Mode, prev.AvailabilityTarget))
	log.Printf("[settings] slo_default: mode=%s availability=%g", saved.Mode, saved.AvailabilityTarget)
	writeJSON(w, saved)
}
