package api

// ml_measure_gaps.go — servis alarmlarının ölçülemediği süreler.
//
//	GET /api/ml/measure-gaps
//
// Sayfa "anomali yok" ile "ölçülemedi"yi ayırır. Rol kapısı YOK: salt-okunur
// (viewer görür). Girdisiz; pencereye göre süzmeyi istemci yapar.

import (
	"context"
	"net/http"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

func init() { registerRoutesExtra("ml-measure-gaps", (*Server).registerMLMeasureGapRoutes) }

func (s *Server) registerMLMeasureGapRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/ml/measure-gaps", s.getMLMeasureGaps)
}

type mlMeasureGapsResponse struct {
	Gaps []chstore.MLMeasureGap `json:"gaps"`
}

func (s *Server) getMLMeasureGaps(w http.ResponseWriter, r *http.Request) {
	s.serveCached(w, r, "ml:measure-gaps:v1", 30*time.Second, func(ctx context.Context) (any, error) {
		st, err := s.store.GetMLMeasureState(ctx)
		if err != nil {
			return nil, err
		}
		return mlMeasureGapsResponse{Gaps: st.Visible(s.store.GetMLConfig(ctx), time.Now())}, nil
	})
}
