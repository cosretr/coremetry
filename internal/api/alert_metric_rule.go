package api

// alert_metric_rule.go — "herhangi bir metriğe alarm" kuralının iki ek ucu
// (docs/DECISIONS.md 2026-12-29). Kuralın kendisi var olan /api/alert-rules
// uçlarıyla yazılır; doğrulama (chstore.ValidateRuleTarget) ve audit orada.
//
//	POST /api/alert-rules/metric-preview  admin / editor; gövde = kural taslağı
//	     (AlertRule). "Bu kural son 24 saatte kaç kez açılırdı." Yazmaz.
//	GET  /api/alert-rules/metric-status   herkes; değerlendiricinin son tikte
//	     her kural için bulduğu durum (tavan, zaman aşımı, veri yok…).
//
// Önizleme değerlendiricinin sorgusunu (vmetrics.BuildAlertExpr) ve karar
// işlevini (evaluator.StepVMRule) kullanır; ayrı bir taklit değildir.
// VictoriaMetrics'e giden iş sınırlı: tek aralık sorgusu, 60 sn adım, 24 saat,
// metricRulePreviewMaxSeries grup, 15 sn; aynı taslak 5 dakikalık pencerede önbellekten.

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"time"

	"github.com/cilcenk/coremetry/internal/auth"
	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/evaluator"
	"github.com/cilcenk/coremetry/internal/vmetrics"
)

func init() { registerRoutesExtra("alert-metric-rule", (*Server).registerAlertMetricRuleRoutes) }

func (s *Server) registerAlertMetricRuleRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/alert-rules/metric-preview", auth.RequireAnyRole(editorRoles, s.previewMetricRule))
	mux.HandleFunc("GET /api/alert-rules/metric-status", s.metricRuleStatus)
}

const (
	metricRulePreviewWindow  = 24 * time.Hour
	metricRulePreviewStep    = 60 // sn; değerlendiricinin tik aralığı
	metricRulePreviewGrid    = 5 * time.Minute
	metricRulePreviewTTL     = 5 * time.Minute
	metricRulePreviewTimeout = 15 * time.Second
	metricRulePreviewCharts  = 5 // noktaları dönen grup sayısı
	// 24 saatte görülen BÜTÜN gruplar (yenilenen pod'lar dahil). Kuralın kendi
	// tavanı (VMRuleMaxSeries) ise tek andaki gruplaradır, ona ayrıca bakılır.
	metricRulePreviewMaxSeries = 200
	// metricRuleTooManyDay — yalnız önizlemenin tavanı aşıldı; kural çalışabilir.
	metricRuleTooManyDay = "too_many_series_day"
)

// metricRuleGroupLabel — grubun bir etiketi, kuraldaki yazımıyla.
type metricRuleGroupLabel struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

type metricRulePreviewSeries struct {
	Group   []metricRuleGroupLabel `json:"group"`
	Service string                 `json:"service"` // Problem'in servisi; "" = yok
	Opened  int                    `json:"opened"`
	OpenNow bool                   `json:"openNow"`
	OpenSec int64                  `json:"openSec"`
	Min     float64                `json:"min"`
	Max     float64                `json:"max"`
	Last    float64                `json:"last"`
	// Points — [unix saniye, değer]; yalnız ilk metricRulePreviewCharts grupta.
	// Ölçüm olmayan dakika listede yoktur.
	Points [][2]float64 `json:"points,omitempty"`
}

type metricRulePreviewResponse struct {
	// Code — evaluator.VMRule* sözlüğü. ok ve no_data dışında sayılar 0'dır.
	Code     string   `json:"code"`
	Message  string   `json:"message,omitempty"`
	Warnings []string `json:"warnings"` // vmetrics.AlertWarn*
	Query    string   `json:"query"`
	From     int64    `json:"from"` // ns
	To       int64    `json:"to"`   // ns
	StepSec  int      `json:"stepSec"`
	// Opened — 24 saatte açılacak Problem; MaxOpen — aynı anda açık en çok.
	Opened      int                       `json:"opened"`
	OpenNow     int                       `json:"openNow"`
	MaxOpen     int                       `json:"maxOpen"`
	SeriesLimit int                       `json:"seriesLimit"` // kuralın tek andaki tavanı
	DayLimit    int                       `json:"dayLimit"`    // önizlemenin 24 saatlik tavanı
	Series      []metricRulePreviewSeries `json:"series"`
}

// metricRuleDraft — SAF: önizlemeyi etkileyen alanlar. Ad, kimlik ve bildirim
// önizlemeyi değiştirmez; form henüz doldurmamış olabilir.
func metricRuleDraft(in chstore.AlertRule) chstore.AlertRule {
	out := in
	out.ID, out.Name, out.Notify, out.RunbookURL, out.CreatedAt, out.Enabled, out.BuiltIn = "", "", nil, "", 0, false, false
	out.Metric = chstore.VMRuleMetric
	out.Severity = "warning"
	return out
}

// metricRulePreviewKey — SAF: cevabı değiştiren her girdi (taslağın tamamı, VM
// adresi, servis ve cluster etiketi, pencere).
func metricRulePreviewKey(r chstore.AlertRule, vmURL, serviceLabel, clusterLabel string, to time.Time) string {
	b, _ := json.Marshal([]any{r, vmURL, serviceLabel, clusterLabel, to.Unix()})
	return fmt.Sprintf("alert-metric-preview:v2:%x", sha256.Sum256(b))
}

func (s *Server) previewMetricRule(w http.ResponseWriter, r *http.Request) {
	var in chstore.AlertRule
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10)).Decode(&in); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return
	}
	if in.Target == nil || in.Target.Kind != chstore.RuleTargetVMMetric {
		writeJSONError(w, http.StatusBadRequest, "target.kind must be "+chstore.RuleTargetVMMetric)
		return
	}
	rule := metricRuleDraft(in)
	if err := chstore.ValidateRuleTarget(rule); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	to := time.Now().Truncate(metricRulePreviewGrid)
	if !s.vmetrics.Available() {
		q, _ := vmetrics.BuildAlertExpr(*rule.Target, rule.WindowSec)
		writeJSON(w, newMetricRulePreview(evaluator.VMRuleNoBackend, q, to))
		return
	}
	labels := s.vmetrics.MetricLabelMap()
	label, cluster := labels.Get(vmetrics.RoleService), labels.Get(vmetrics.RoleCluster)
	key := metricRulePreviewKey(rule, s.vmetrics.CurrentSettings().BaseURL, label, cluster, to)
	s.serveCached(w, r, key, metricRulePreviewTTL, func(ctx context.Context) (any, error) {
		md, _ := s.vmMetadata(ctx)
		typ := vmLadder(chstore.MetricInfo{Name: rule.Target.MetricName}, md).Type
		return buildMetricRulePreview(ctx, s.vmetrics, rule, typ, label, cluster, to)
	})
}

func newMetricRulePreview(code, query string, to time.Time) metricRulePreviewResponse {
	return metricRulePreviewResponse{
		Code: code, Query: query, Warnings: []string{}, Series: []metricRulePreviewSeries{},
		From: to.Add(-metricRulePreviewWindow).UnixNano(), To: to.UnixNano(),
		StepSec: metricRulePreviewStep, SeriesLimit: evaluator.VMRuleMaxSeries, DayLimit: metricRulePreviewMaxSeries,
	}
}

// buildMetricRulePreview — oku + simüle et. Seri tavanı bir CEVAPTIR (200 +
// code): operatör süzgeç eklemeli. VM'in kendi hatası 502.
func buildMetricRulePreview(ctx context.Context, vm *vmetrics.Service, rule chstore.AlertRule, catalogType, serviceLabel, clusterLabel string, to time.Time) (metricRulePreviewResponse, error) {
	q, err := vmetrics.BuildAlertExpr(*rule.Target, rule.WindowSec)
	if err != nil {
		return metricRulePreviewResponse{}, fmt.Errorf("%w: %v", errBadRequest, err)
	}
	out := newMetricRulePreview(evaluator.VMRuleOK, q, to)
	out.Warnings = vmetrics.AlertWarnings(*rule.Target, catalogType)
	from := to.Add(-metricRulePreviewWindow)
	qctx, cancel := context.WithTimeout(ctx, metricRulePreviewTimeout)
	defer cancel()
	series, err := vm.AlertRange(qctx, *rule.Target, rule.WindowSec, from, to, metricRulePreviewStep, metricRulePreviewMaxSeries)
	switch {
	case errors.Is(err, vmetrics.ErrAlertTooManySeries):
		out.Code, out.Message = metricRuleTooManyDay, err.Error()
		return out, nil
	case errors.Is(err, context.Canceled):
		return out, err
	case err != nil:
		return out, fmt.Errorf("%w: metric rule preview: %v", errUpstream, err)
	}
	if n := maxGroupsAtOnce(series); n > evaluator.VMRuleMaxSeries {
		out.Code, out.Message = evaluator.VMRuleTooMany, fmt.Sprintf("%d groups at once, limit %d", n, evaluator.VMRuleMaxSeries)
		return out, nil
	}
	sim := evaluator.SimulateVMRule(series, rule, clusterLabel, from, to, metricRulePreviewStep)
	out.Opened, out.OpenNow, out.MaxOpen = sim.Opened, sim.OpenNow, sim.MaxOpen
	order := make([]int, 0, len(series))
	for i, sr := range series {
		if len(sr.Points) > 0 {
			order = append(order, i)
		}
	}
	if len(order) == 0 {
		out.Code = evaluator.VMRuleNoData
		return out, nil
	}
	slices.SortStableFunc(order, func(a, b int) int {
		if d := sim.Groups[b].Opened - sim.Groups[a].Opened; d != 0 {
			return d
		}
		if d := sim.Groups[b].OpenSec - sim.Groups[a].OpenSec; d != 0 {
			return int(d)
		}
		return slices.Compare(series[a].Group, series[b].Group)
	})
	for n, i := range order {
		sr, g := series[i], sim.Groups[i]
		row := metricRulePreviewSeries{
			Group: []metricRuleGroupLabel{}, Service: vmetrics.AlertService(*rule.Target, sr.Group, serviceLabel),
			Opened: g.Opened, OpenNow: g.OpenNow, OpenSec: g.OpenSec,
			Min: sr.Points[0].V, Max: sr.Points[0].V, Last: sr.Points[len(sr.Points)-1].V,
		}
		for j, k := range rule.Target.GroupBy {
			row.Group = append(row.Group, metricRuleGroupLabel{Key: k, Value: sr.Group[j]})
		}
		for _, p := range sr.Points {
			row.Min, row.Max = min(row.Min, p.V), max(row.Max, p.V)
			if n < metricRulePreviewCharts {
				row.Points = append(row.Points, [2]float64{float64(p.T), p.V})
			}
		}
		out.Series = append(out.Series, row)
	}
	return out, nil
}

// maxGroupsAtOnce — SAF: aynı anda ölçülen en çok grup.
func maxGroupsAtOnce(series []vmetrics.AlertSeries) int {
	at, most := map[int64]int{}, 0
	for _, s := range series {
		for _, p := range s.Points {
			at[p.T]++
			most = max(most, at[p.T])
		}
	}
	return most
}

// alertRuleAudit — SAF: kural yazımının audit ayrıntısı. Hedefli kuralda ölçülen
// şey Metric / Service alanlarında değil hedeftedir; o da kaydedilir.
func alertRuleAudit(r chstore.AlertRule) string {
	d := map[string]any{"name": r.Name, "service": r.Service, "metric": r.Metric, "notify": r.Notify}
	if r.Target != nil {
		d["target"], d["comparator"], d["threshold"] = r.Target, r.Comparator, r.Threshold
	}
	b, _ := json.Marshal(d)
	return string(b)
}

// metricRuleStatus — değerlendiricinin yayımladığı durum. at=0: henüz durum yok
// (kural yok, ya da değerlendirici 15 dakikadır yazmadı).
func (s *Server) metricRuleStatus(w http.ResponseWriter, r *http.Request) {
	out := evaluator.VMRuleStatuses{Rules: map[string]evaluator.VMRuleStatus{}}
	if s.cache != nil {
		b, ok, err := s.cache.Get(r.Context(), evaluator.VMRuleStatusKey)
		if err != nil {
			writeErr(w, err)
			return
		}
		if ok {
			if err := json.Unmarshal(b, &out); err != nil {
				writeErr(w, err)
				return
			}
		}
	}
	writeJSON(w, out)
}
