package api

// native_detectors.go — v0.10.1746: yerleşik dedektör anahtarları
// (chstore/native_detectors.go). api.go BÜYÜMEZ: registerRoutesExtra.
//
//   GET /api/admin/native-detectors — admin
//   PUT /api/admin/native-detectors — admin; audit eski/yeni; bir sonraki
//                                     tikte geçerli (15 sn önbellek), restart yok.

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/cilcenk/coremetry/internal/auth"
	"github.com/cilcenk/coremetry/internal/chstore"
)

func init() { registerRoutesExtra("native-detectors", (*Server).registerNativeDetectorRoutes) }

func (s *Server) registerNativeDetectorRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/admin/native-detectors", auth.RequireRole(auth.RoleAdmin, s.getNativeDetectors))
	mux.HandleFunc("PUT /api/admin/native-detectors", auth.RequireRole(auth.RoleAdmin, s.putNativeDetectors))
	mux.HandleFunc("POST /api/admin/native-detectors/off-all", auth.RequireRole(auth.RoleAdmin, s.postNativeDetectorsOffAll))
}

func nativeView(c chstore.NativeDetectorsConfig) map[string]any {
	return map[string]any{"names": chstore.NativeDetectorNames, "detectors": c.Detectors}
}

func (s *Server) getNativeDetectors(w http.ResponseWriter, r *http.Request) {
	c, err := s.store.ReadNativeDetectors(r.Context())
	settingReply(w)(nativeView(c), err)
}

// postNativeDetectorsOffAll — A3: tek tıkla eski dedektörlerin hepsi kapalı.
func (s *Server) postNativeDetectorsOffAll(w http.ResponseWriter, r *http.Request) {
	nat := chstore.AllNativeOff()
	before := s.store.GetNativeDetectors(r.Context())
	if err := s.store.SaveNativeDetectors(r.Context(), nat); err != nil {
		writeErr(w, err)
		return
	}
	details, _ := json.Marshal(map[string]any{"before": before.Detectors, "after": nat.Detectors})
	s.audit(r, "native_detectors.off_all", "settings", "native_detectors", string(details))
	s.cacheInvalidatePrefix(r.Context(), "anomaly:")
	writeJSON(w, nativeView(nat)) // kaydedilen
}

func (s *Server) putNativeDetectors(w http.ResponseWriter, r *http.Request) {
	var c struct {
		chstore.NativeDetectorsConfig
	}
	if err := json.NewDecoder(r.Body).Decode(&c); err != nil {
		writeJSONError(w, http.StatusBadRequest, "geçersiz JSON: "+err.Error())
		return
	}
	c.NativeDetectorsConfig = chstore.NormalizeNativeDetectors(c.NativeDetectorsConfig)
	ctx := context.WithoutCancel(r.Context())
	before := s.store.GetNativeDetectors(ctx)
	if err := s.store.SaveNativeDetectors(ctx, c.NativeDetectorsConfig); err != nil {
		writeErr(w, err)
		return
	}
	details, _ := json.Marshal(map[string]any{"before": before.Detectors, "after": c.Detectors})
	s.audit(r, "native_detectors.config", "settings", "native_detectors", string(details))
	s.cacheInvalidatePrefix(ctx, "anomaly:")
	writeJSON(w, nativeView(c.NativeDetectorsConfig)) // kaydedilen
}
