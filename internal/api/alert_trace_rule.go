package api

// alert_trace_rule.go — "trace aramasına göre alarm" kuralının ek uçları
// (docs/DECISIONS.md 2027-01-01). Kuralın kendisi var olan /api/alert-rules
// uçlarıyla yazılır (admin / editor + audit).
//
//	GET  /api/alert-rules/trace-status   herkes; değerlendiricinin son tikte her
//	     kural için bulduğu durum + başarılı istekleri de sayan ölçüler bu
//	     kurulumda hesaplanabiliyor mu (weightReady).
//
// Problem grafiği değerlendiricinin sorgusunu kullanır (chstore.TraceRulePoints):
// tek sorgu, en çok 1 saat (özet tablodan okunan kuralda 24 saat),
// chstore.TraceRulePreviewLimits. Önizleme alert_rule_week.go'da.

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/evaluator"
)

func init() { registerRoutesExtra("alert-trace-rule", (*Server).registerAlertTraceRuleRoutes) }

func (s *Server) registerAlertTraceRuleRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/alert-rules/trace-status", s.traceRuleStatus)
}

const (
	traceRuleSeriesSpan   = time.Hour
	traceRuleSeriesMVSpan = 24 * time.Hour
)

// traceRuleStore — okumanın dikişi (test).
type traceRuleStore interface {
	TraceRulePoints(ctx context.Context, r chstore.AlertRule, from, to time.Time, lim chstore.TraceRuleLimits) ([]chstore.TraceRulePoint, error)
	TraceRuleWeightReady() bool
}

var traceRuleStoreOf = func(s *Server) traceRuleStore { return s.store }

// validateRuleTarget — acceptRuleTarget'ın doğrulaması. Ağırlık isteyen ölçü bu
// kurulumda hesaplanamıyorsa kural kaydedilmez; kapalı kural (durdurma) kaydedilir.
func (s *Server) validateRuleTarget(r chstore.AlertRule) error {
	if err := chstore.ValidateRuleTarget(r); err != nil {
		return err
	}
	if m := chstore.MeasuredRule(r); m.Target != nil && m.Target.Kind == chstore.RuleTargetTraceQuery && r.Enabled &&
		chstore.TraceRuleNeedsWeight(m.Metric, m.Target.OnlyErrors) && !traceRuleStoreOf(s).TraceRuleWeightReady() {
		return chstore.ErrTraceRuleSampling
	}
	return nil
}

// traceRuleKey — SAF: cevabı değiştiren her girdi.
func traceRuleKey(r chstore.AlertRule, weightReady bool, from, to time.Time) string {
	b, _ := json.Marshal([]any{r, weightReady, from.Unix(), to.Unix()})
	return fmt.Sprintf("alert-trace-series:v1:%x", sha256.Sum256(b))
}

// traceRuleSeriesPoints — SAF: grafik noktaları; en az örneğin altı boşluktur.
func traceRuleSeriesPoints(pts []chstore.TraceRulePoint, r chstore.AlertRule) []chstore.AlertMetricPoint {
	out := make([]chstore.AlertMetricPoint, 0, len(pts))
	for _, p := range pts {
		n := float64(p.N)
		q := chstore.AlertMetricPoint{T: p.T, V: p.V, N: &n}
		if r.MinSamples > 0 && p.N < uint64(r.MinSamples) {
			q.V, q.BelowFloor = nil, true
		}
		out = append(out, q)
	}
	return out
}

// serveTraceRuleSeries — GET /api/alert-rules/{id}/series'in trace kuralı kolu:
// Problem detayındaki grafik. Ham okunan kural en çok 1 saat çizilir.
func (s *Server) serveTraceRuleSeries(w http.ResponseWriter, r *http.Request, rule chstore.AlertRule, from, to time.Time) {
	span := traceRuleSeriesSpan
	if chstore.TraceRuleFromSummary(rule) {
		span = traceRuleSeriesMVSpan
	}
	f, t, ok := snapAlertRuleSeriesWindow(from, to, chstore.TraceRuleEnd(*rule.Target, time.Now()), chstore.AlertSeriesSpec{StepSec: int(chstore.TraceRuleStep / time.Second), MaxSpan: span})
	if !ok {
		writeJSONError(w, http.StatusBadRequest, "from, to'dan önce olmalı")
		return
	}
	st := traceRuleStoreOf(s)
	s.serveCached(w, r, traceRuleKey(rule, st.TraceRuleWeightReady(), f, t), alertRuleSeriesTTL, func(ctx context.Context) (any, error) {
		pts, err := st.TraceRulePoints(ctx, rule, f, t, chstore.TraceRulePreviewLimits)
		if err != nil {
			return nil, fmt.Errorf("%w: trace rule series: %v", errUpstream, err)
		}
		return alertRuleSeriesResponse{Metric: rule.Metric, Service: rule.Target.Service, WindowSec: int(rule.WindowSec),
			StepSec: int(chstore.TraceRuleStep / time.Second), From: f.UnixNano(), To: t.UnixNano(), Points: traceRuleSeriesPoints(pts, rule)}, nil
	})
}

type traceRuleStatusResponse struct {
	evaluator.TraceRuleStatuses
	WeightReady bool `json:"weightReady"`
}

// traceRuleStatus — at=0: henüz durum yok (kural yok, ya da değerlendirici 15
// dakikadır yazmadı).
func (s *Server) traceRuleStatus(w http.ResponseWriter, r *http.Request) {
	out := traceRuleStatusResponse{WeightReady: traceRuleStoreOf(s).TraceRuleWeightReady()}
	if s.cache != nil {
		b, ok, err := s.cache.Get(r.Context(), evaluator.TraceRuleStatusKey)
		if err == nil && ok {
			err = json.Unmarshal(b, &out.TraceRuleStatuses)
		}
		if err != nil {
			writeErr(w, err)
			return
		}
	}
	if out.Rules == nil {
		out.Rules = map[string]evaluator.TraceRuleStatus{}
	}
	writeJSON(w, out)
}
