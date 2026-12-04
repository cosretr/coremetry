package api

// trace_nav.go — v0.10.2548 (operatör onayı 2026-12-04): dev trace'te kalan
// span'lere ulaşım. Kısmi açılan trace'in (toplam > 50.000) sayfası şu üç
// ucu YALNIZ o durumda ister; 50.000 altı trace'in sayfası hiçbirine dokunmaz.
//
//   GET /api/traces/{id}/timeline              — zaman şeridi (kova başına span / hata)
//   GET /api/traces/{id}/steps                 — adım özeti (servis + span adı)
//   GET /api/traces/{id}/steps/samples?service=&name=  — grubun en yavaş + hatalı örnekleri
//   GET /api/traces/{id}/groups?path=[{service,name}…]  — v0.10.2549: yolun çocuk grupları
//                                                          (gruplu şelale; path boş = kökler)
//
// Neden ayrı uçlar, trace gövdesinin alanı DEĞİL: gövde imleçle her dilimde
// yeniden okunur; şerit ve özet trace başına bir kez, 60 sn önbellekli. Okuma
// gerekçesi (ham spans üzerinde tek trace, dar kolon, zaman sınırlı) ve
// sorgular: chstore/trace_nav.go. Rol kapısı yok (viewer görür; küresel
// middleware kimliksizi 401'ler). Server-Timing: window / totals /
// timeline | steps | samples / json.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"net/http"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

func init() { registerRoutesExtra("trace-nav", (*Server).registerTraceNavRoutes) }

func (s *Server) registerTraceNavRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/traces/{id}/timeline", s.getTraceTimeline)
	mux.HandleFunc("GET /api/traces/{id}/steps", s.getTraceSteps)
	mux.HandleFunc("GET /api/traces/{id}/steps/samples", s.getTraceStepSamples)
	// v0.10.2549 — bütün trace için gruplu şelale (chstore/trace_groups.go).
	mux.HandleFunc("GET /api/traces/{id}/groups", s.getTraceGroups)
	// v0.10.2553 — gruplu şelalede dala özel örnekler (grubun yolu).
	mux.HandleFunc("GET /api/traces/{id}/groups/samples", s.getTraceGroupSamples)
}

// traceNavTTL — trace değişmez; şerit / özet pahalı, kısa bir pencere yeter.
const traceNavTTL = 60 * time.Second

// traceNavStepTextMax — servis / span adı parametre tavanı (bayt).
const traceNavStepTextMax = 1024

// traceNavID — yol kimliği doğrulaması (link-identity ile aynı kural).
func traceNavID(w http.ResponseWriter, r *http.Request) (string, bool) {
	id := r.PathValue("id")
	if id == "" || !linkIdentityIDOK(id) {
		writeJSONError(w, http.StatusBadRequest, "trace id required (hex, ≤64)")
		return "", false
	}
	return id, true
}

// traceNavErr — pencere çözülemedi 404 (trace yok / yaşlandı), diğerleri aynen.
func traceNavErr(err error) error {
	if errors.Is(err, chstore.ErrTraceWindowUnknown) {
		return fmt.Errorf("%w: %v", errNotFound, err)
	}
	return err
}

func (s *Server) getTraceTimeline(w http.ResponseWriter, r *http.Request) {
	id, ok := traceNavID(w, r)
	if !ok {
		return
	}
	r = withServerTiming(r)
	s.serveCached(w, r, "trace-timeline:v2:"+id, traceNavTTL, func(ctx context.Context) (any, error) {
		tl, err := s.store.TraceTimeline(ctx, id)
		return tl, traceNavErr(err)
	})
}

func (s *Server) getTraceSteps(w http.ResponseWriter, r *http.Request) {
	id, ok := traceNavID(w, r)
	if !ok {
		return
	}
	r = withServerTiming(r)
	s.serveCached(w, r, "trace-steps:v1:"+id, traceNavTTL, func(ctx context.Context) (any, error) {
		st, err := s.store.TraceSteps(ctx, id)
		return st, traceNavErr(err)
	})
}

// traceStepSamplesKey — SAF: id + servis + ad (tüm girdiler, özetle).
func traceStepSamplesKey(id, service, name string) string {
	h := fnv.New64a()
	h.Write([]byte(service))
	h.Write([]byte{0})
	h.Write([]byte(name))
	return fmt.Sprintf("trace-step-samples:v1:%s:%x", id, h.Sum64())
}

func (s *Server) getTraceStepSamples(w http.ResponseWriter, r *http.Request) {
	id, ok := traceNavID(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	service, name := strings.TrimSpace(q.Get("service")), q.Get("name")
	if service == "" || name == "" || len(service) > traceNavStepTextMax || len(name) > traceNavStepTextMax {
		writeJSONError(w, http.StatusBadRequest, fmt.Sprintf("service ve name gerekli (≤%d bayt)", traceNavStepTextMax))
		return
	}
	r = withServerTiming(r)
	s.serveCached(w, r, traceStepSamplesKey(id, service, name), traceNavTTL, func(ctx context.Context) (any, error) {
		sm, err := s.store.TraceStepSamples(ctx, id, service, name)
		return sm, traceNavErr(err)
	})
}

// parseTraceGroupPath — SAF: `path` JSON dizisi [{service, name}, …]; boş =
// kökler. Derinlik ve alan uzunluğu sınırlı (cache anahtarı kardinalitesi).
func parseTraceGroupPath(raw string) ([]chstore.TraceGroupKey, error) {
	if strings.TrimSpace(raw) == "" {
		return []chstore.TraceGroupKey{}, nil
	}
	var path []chstore.TraceGroupKey
	if err := json.Unmarshal([]byte(raw), &path); err != nil {
		return nil, fmt.Errorf("path: JSON [{service,name}] bekleniyor: %v", err)
	}
	if len(path) > chstore.TraceGroupsMaxDepth {
		return nil, fmt.Errorf("path en çok %d halka", chstore.TraceGroupsMaxDepth)
	}
	for i, g := range path {
		// v0.10.2553 — yetim dalı işareti yalnız ilk halkada ve adsız.
		if g.Orphan {
			if i != 0 || g.Service != "" || g.Name != "" {
				return nil, fmt.Errorf("path: yetim işareti yalnız ilk halkada ve adsız")
			}
			continue
		}
		if g.Service == "" || g.Name == "" || len(g.Service) > traceNavStepTextMax || len(g.Name) > traceNavStepTextMax {
			return nil, fmt.Errorf("path halkası: service ve name gerekli (≤%d bayt)", traceNavStepTextMax)
		}
	}
	return path, nil
}

// traceGroupsKey — SAF: id + yolun tamamının özeti (girdinin hepsi).
func traceGroupsKey(id string, path []chstore.TraceGroupKey) string {
	h := fnv.New64a()
	for _, g := range path {
		h.Write([]byte(g.Service))
		h.Write([]byte{0})
		h.Write([]byte(g.Name))
		if g.Orphan {
			h.Write([]byte{2})
		}
		h.Write([]byte{1})
	}
	return fmt.Sprintf("trace-groups:v2:%s:%d:%x", id, len(path), h.Sum64())
}

func (s *Server) getTraceGroups(w http.ResponseWriter, r *http.Request) {
	id, ok := traceNavID(w, r)
	if !ok {
		return
	}
	path, err := parseTraceGroupPath(r.URL.Query().Get("path"))
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	r = withServerTiming(r)
	s.serveCached(w, r, traceGroupsKey(id, path), traceNavTTL, func(ctx context.Context) (any, error) {
		g, err := s.store.TraceGroupsFor(ctx, id, path)
		return g, traceNavErr(err)
	})
}

// getTraceGroupSamples — v0.10.2553: grubun (yolun son halkası) DALA ÖZEL
// en yavaş + hatalı örnekleri. Adım özetinin yolsuz örnekleri
// (/steps/samples) aynen kalır.
func (s *Server) getTraceGroupSamples(w http.ResponseWriter, r *http.Request) {
	id, ok := traceNavID(w, r)
	if !ok {
		return
	}
	path, err := parseTraceGroupPath(r.URL.Query().Get("path"))
	if err == nil && (len(path) == 0 || path[len(path)-1].Orphan) {
		err = fmt.Errorf("path: örnek için grup halkası gerekli")
	}
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	r = withServerTiming(r)
	s.serveCached(w, r, "trace-group-samples:"+strings.TrimPrefix(traceGroupsKey(id, path), "trace-groups:"), traceNavTTL, func(ctx context.Context) (any, error) {
		sm, err := s.store.TraceGroupSamples(ctx, id, path)
		return sm, traceNavErr(err)
	})
}
