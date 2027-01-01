package api

// problem_engine_export.go — Problem motorunun dışa aktarması
// (docs/anomaly/problem-motoru-v2.md §7.5).
//
//	GET /api/admin/problem-engine/export?days=1|7|14|30   admin — gzip'li tek JSON
//
// Başlamadan denetim kaydı düşer (problem_engine.export), bitince ikinci satır özeti
// yazar. Yanıt akar: her bölümden ve ölçüm sorgusundan sonra iletilir, boşta
// kalan bağlantı kesilmez. Önbelleğe yazılmaz. Bu süreçte aynı anda tek dışa
// aktarma koşar: ölçüm dakikaları VictoriaMetrics'ten yeniden okunur.

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"sync"
	"time"

	"github.com/cilcenk/coremetry/internal/auth"
	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/problemexport"
)

const problemEngineExportFor = 3 * time.Minute

var problemEngineExporting sync.Mutex

func init() {
	registerRoutesExtra("problem-engine-export", func(s *Server, mux *http.ServeMux) {
		mux.HandleFunc("GET /api/admin/problem-engine/export", auth.RequireRole(auth.RoleAdmin, s.exportProblemEngine))
	})
}

// problemEngineExportDays — SAF: izin verilen dönemler.
func problemEngineExportDays(raw string) (int, error) {
	switch raw {
	case "1":
		return 1, nil
	case "", "7":
		return 7, nil
	case "14":
		return 14, nil
	case "30":
		return 30, nil
	}
	return 0, fmt.Errorf("days 1, 7, 14 ya da 30 olmalı")
}

func (s *Server) exportProblemEngine(w http.ResponseWriter, r *http.Request) {
	days, err := problemEngineExportDays(r.URL.Query().Get("days"))
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	if !problemEngineExporting.TryLock() {
		writeJSONError(w, http.StatusConflict, "bir dışa aktarma sürüyor; bitince yeniden deneyin")
		return
	}
	defer problemEngineExporting.Unlock()
	s.audit(r, "problem_engine.export", "problem_engine", chstore.ProblemEngineKey, fmt.Sprintf(`{"days":%d}`, days))

	to := time.Now().UTC()
	ctx, cancel := context.WithTimeout(r.Context(), problemEngineExportFor)
	defer cancel()
	o := problemexport.Options{Version: s.version, From: to.AddDate(0, 0, -days), To: to, Priority: chstore.CurrentProblemPriority()}
	if s.vmetrics != nil {
		o.VM = s.vmetrics
	}
	rc := http.NewResponseController(w)
	o.Flush = func() { _ = rc.Flush() }
	h := w.Header()
	h.Set("Content-Type", "application/gzip")
	h.Set("Content-Disposition", fmt.Sprintf(`attachment; filename="coremetry-problem-motoru-%dg-%s.json.gz"`, days, to.Format("20060102-1504")))
	h.Set("Cache-Control", "no-store")
	h.Set("X-Accel-Buffering", "no")
	st, err := problemexport.Write(ctx, w, s.store, o)
	sum, _ := json.Marshal(map[string]any{"days": days, "engine": st.Engine, "old": st.Old, "events": st.Events, "windows": st.Windows,
		"vmQueries": st.VMQueries, "bytes": st.Bytes, "truncated": len(st.Truncated), "ok": err == nil})
	s.audit(r, "problem_engine.export.done", "problem_engine", chstore.ProblemEngineKey, string(sum))
	log.Printf("[problem-engine] dışa aktarma: %s", sum)
	if err != nil {
		log.Printf("[problem-engine] dışa aktarma yarım kaldı: %v", err)
		panic(http.ErrAbortHandler) // yarım dosya tam görünmesin
	}
}
