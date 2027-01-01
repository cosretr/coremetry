package api

// alert_trace_rule.go — "trace aramasına göre alarm" kuralının ek uçları
// (docs/DECISIONS.md 2027-01-01). Kuralın kendisi var olan /api/alert-rules
// uçlarıyla yazılır (admin / editor + audit).
//
//	POST /api/alert-rules/trace-preview  admin / editor; gövde = kural taslağı.
//	     "Bu kural son 1 saatte kaç kez açılırdı." Yazmaz.
//	GET  /api/alert-rules/trace-status   herkes; değerlendiricinin son tikte her
//	     kural için bulduğu durum + başarılı istekleri de sayan ölçüler bu
//	     kurulumda hesaplanabiliyor mu (weightReady).
//
// Önizleme ve Problem grafiği değerlendiricinin sorgusunu kullanır
// (chstore.TraceRulePoints). Tek sorgu, en çok 1 saat (özet tablodan okunan
// kuralın grafiğinde 24 saat), chstore.TraceRulePreviewLimits; aynı taslak 5
// dakikalık pencerede önbellekten.

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/cilcenk/coremetry/internal/auth"
	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/evaluator"
)

func init() { registerRoutesExtra("alert-trace-rule", (*Server).registerAlertTraceRuleRoutes) }

func (s *Server) registerAlertTraceRuleRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/alert-rules/trace-preview", auth.RequireAnyRole(editorRoles, s.previewTraceRule))
	mux.HandleFunc("GET /api/alert-rules/trace-status", s.traceRuleStatus)
}

const (
	traceRulePreviewWindow = time.Hour
	traceRulePreviewGrid   = 5 * time.Minute
	traceRulePreviewTTL    = 5 * time.Minute
	traceRuleSeriesMVSpan  = 24 * time.Hour
)

// traceRuleStore — okumanın dikişi (test).
type traceRuleStore interface {
	TraceRulePoints(ctx context.Context, r chstore.AlertRule, from, to time.Time, lim chstore.TraceRuleLimits) ([]chstore.TraceRulePoint, error)
	TraceRuleWeightReady() bool
}

var traceRuleStoreOf = func(s *Server) traceRuleStore { return s.store }

type traceRulePreviewResponse struct {
	// Code — evaluator.TraceRule* sözlüğü; ok ve no_match dışında sayılar 0'dır.
	Code    string `json:"code"`
	Message string `json:"message,omitempty"`
	From    int64  `json:"from"` // ns
	To      int64  `json:"to"`   // ns
	Opened  int    `json:"opened"`
	OpenNow bool   `json:"openNow"`
	OpenSec int64  `json:"openSec"`
	// Matched — bir pencerede saklanan, eşleşen en çok istek.
	Matched uint64                     `json:"matched"`
	Points  []chstore.AlertMetricPoint `json:"points"`
}

// validateRuleTarget — acceptRuleTarget'ın doğrulaması. Ağırlık isteyen ölçü bu
// kurulumda hesaplanamıyorsa kural kaydedilmez; kapalı kural (durdurma) kaydedilir.
func (s *Server) validateRuleTarget(r chstore.AlertRule) error {
	if err := chstore.ValidateRuleTarget(r); err != nil {
		return err
	}
	if r.Target != nil && r.Target.Kind == chstore.RuleTargetTraceQuery && r.Enabled &&
		chstore.TraceRuleNeedsWeight(r.Metric, r.Target.OnlyErrors) && !traceRuleStoreOf(s).TraceRuleWeightReady() {
		return chstore.ErrTraceRuleSampling
	}
	return nil
}

func (s *Server) previewTraceRule(w http.ResponseWriter, r *http.Request) {
	var in chstore.AlertRule
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10)).Decode(&in); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return
	}
	if in.Target == nil || in.Target.Kind != chstore.RuleTargetTraceQuery {
		writeJSONError(w, http.StatusBadRequest, "target.kind must be "+chstore.RuleTargetTraceQuery)
		return
	}
	// Ad, kimlik, önem ve bildirim önizlemeyi değiştirmez.
	rule := chstore.AlertRule{Service: in.Service, Metric: in.Metric, Comparator: in.Comparator, Threshold: in.Threshold, Severity: "warning",
		WindowSec: in.WindowSec, ForSec: in.ForSec, CooldownSec: in.CooldownSec, MinSamples: in.MinSamples,
		LogQuery: in.LogQuery, WatcherJSON: in.WatcherJSON, Target: in.Target}
	if err := chstore.ValidateRuleTarget(rule); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	to := chstore.TraceRuleEnd(*rule.Target, time.Now()).Truncate(traceRulePreviewGrid)
	st := traceRuleStoreOf(s)
	s.serveCached(w, r, traceRuleKey("preview", rule, st.TraceRuleWeightReady(), to.Add(-traceRulePreviewWindow), to), traceRulePreviewTTL, func(ctx context.Context) (any, error) {
		return buildTraceRulePreview(ctx, st, rule, to)
	})
}

// traceRuleKey — SAF: cevabı değiştiren her girdi.
func traceRuleKey(what string, r chstore.AlertRule, weightReady bool, from, to time.Time) string {
	b, _ := json.Marshal([]any{r, weightReady, from.Unix(), to.Unix()})
	return fmt.Sprintf("alert-trace-%s:v1:%x", what, sha256.Sum256(b))
}

// buildTraceRulePreview — oku + benzet. Tavan, zaman aşımı ve örnekleme bir
// CEVAPTIR (200 + code): operatör kuralı değiştirmeli. Gerisi 502.
func buildTraceRulePreview(ctx context.Context, st traceRuleStore, rule chstore.AlertRule, to time.Time) (traceRulePreviewResponse, error) {
	from := to.Add(-traceRulePreviewWindow)
	out := traceRulePreviewResponse{Code: evaluator.TraceRuleNoMatch, From: from.UnixNano(), To: to.UnixNano(), Points: []chstore.AlertMetricPoint{}}
	pts, err := st.TraceRulePoints(ctx, rule, from, to, chstore.TraceRulePreviewLimits)
	if err != nil {
		if ctx.Err() != nil {
			return out, ctx.Err()
		}
		if out.Code = evaluator.TraceRuleErrorCode(err); out.Code != evaluator.TraceRuleFailed {
			out.Message = err.Error()
			return out, nil
		}
		return out, fmt.Errorf("%w: trace rule preview: %v", errUpstream, err)
	}
	for _, p := range pts {
		out.Matched = max(out.Matched, p.N)
	}
	if out.Matched > 0 {
		out.Code = evaluator.TraceRuleOK
	}
	sim := evaluator.SimulateTraceRule(pts, rule)
	out.Opened, out.OpenNow, out.OpenSec = sim.Opened, sim.OpenNow, sim.OpenSec
	out.Points = traceRuleSeriesPoints(pts, rule)
	return out, nil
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
	span := traceRulePreviewWindow
	if chstore.TraceRuleFromSummary(rule) {
		span = traceRuleSeriesMVSpan
	}
	f, t, ok := snapAlertRuleSeriesWindow(from, to, chstore.TraceRuleEnd(*rule.Target, time.Now()), chstore.AlertSeriesSpec{StepSec: int(chstore.TraceRuleStep / time.Second), MaxSpan: span})
	if !ok {
		writeJSONError(w, http.StatusBadRequest, "from, to'dan önce olmalı")
		return
	}
	st := traceRuleStoreOf(s)
	s.serveCached(w, r, traceRuleKey("series", rule, st.TraceRuleWeightReady(), f, t), alertRuleSeriesTTL, func(ctx context.Context) (any, error) {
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
