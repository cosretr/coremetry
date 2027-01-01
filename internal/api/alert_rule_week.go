package api

// alert_rule_week.go — alarm formunun önizlemesi ve koşullu kuralların durumu
// (docs/DECISIONS.md 2027-01-01).
//
//	POST /api/alert-rules/week-preview  admin / editor; gövde = kural taslağı, her
//	     hedef ve her koşul. "Bu kural son 7 günde N kez çalardı." Yazmaz. Ölçü ve
//	     karar canlı değerlendiricinin işlevleridir (evaluator.BuildRuleWeek).
//	GET  /api/alert-rules/condition-status  herkes; "normalinin üstüne çıkarsa" ve
//	     "veri kesilirse" kurallarının son tikteki durumu.
//
// Aynı taslak 5 dakika önbellekten; anahtar cevabı değiştiren her girdiyi taşır.
// Okunamayan kaynak bir CEVAPTIR (200 + code): form sebebini söyler.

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
	"github.com/cilcenk/coremetry/internal/vmetrics"
)

func init() { registerRoutesExtra("alert-rule-week", (*Server).registerAlertRuleWeekRoutes) }

func (s *Server) registerAlertRuleWeekRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/alert-rules/week-preview", auth.RequireAnyRole(editorRoles, s.previewRuleWeek))
	mux.HandleFunc("GET /api/alert-rules/condition-status", s.conditionRuleStatus)
}

const (
	ruleWeekGrid = 5 * time.Minute
	ruleWeekTTL  = 5 * time.Minute
)

func (s *Server) ruleReader() evaluator.RuleReader {
	return evaluator.RuleReader{CH: s.store, VM: s.vmetrics, AlertVM: alertVMReaderPtr.Load(), Logs: s.logs}
}

// buildRuleWeek — test dikişi.
var buildRuleWeek = func(s *Server, ctx context.Context, sens chstore.AnomalySensitivityConfig, r chstore.AlertRule, now time.Time) (evaluator.RuleWeekPreview, error) {
	return evaluator.BuildRuleWeek(ctx, s.ruleReader(), s.store, sens, r, now)
}

// ruleWeekDraft — SAF: önizlemeyi değiştiren alanlar. Ad, önem ve alıcılar
// değiştirmez; form henüz doldurmamış olabilir. Kimlik kalır: kuralın kendi
// çaldığı dönemler normalden atılır.
func ruleWeekDraft(in chstore.AlertRule) chstore.AlertRule {
	return chstore.AlertRule{ID: in.ID, Service: in.Service, Metric: in.Metric, Comparator: in.Comparator, Threshold: in.Threshold, Severity: "warning",
		WindowSec: in.WindowSec, ForSec: in.ForSec, CooldownSec: in.CooldownSec, MinSamples: in.MinSamples, LogQuery: in.LogQuery, Target: in.Target}
}

// ruleWeekKey — SAF: taslak + kaynakların ayarı + aralığın sonu.
func ruleWeekKey(r chstore.AlertRule, source []any, to time.Time) string {
	b, _ := json.Marshal([]any{r, source, to.Unix()})
	return fmt.Sprintf("alert-rule-week:v1:%x", sha256.Sum256(b))
}

func (s *Server) previewRuleWeek(w http.ResponseWriter, r *http.Request) {
	var in chstore.AlertRule
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10)).Decode(&in); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return
	}
	if in.WatcherJSON != "" {
		writeJSONError(w, http.StatusBadRequest, "a watcher rule has no preview")
		return
	}
	rule := ruleWeekDraft(in)
	if err := chstore.ValidateRuleTarget(rule); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	if rule.WindowSec == 0 || rule.WindowSec > chstore.RuleNoDataMaxWindow {
		writeJSONError(w, http.StatusBadRequest, "windowSec is required")
		return
	}
	if s.rejectDeadLogQuery(w, rule) {
		return
	}
	sens := ruleWeekSensitivity(s)
	to := time.Now().UTC().Truncate(ruleWeekGrid)
	if m := chstore.MeasuredRule(rule); m.Target != nil && m.Target.Kind == chstore.RuleTargetTraceQuery {
		to = chstore.TraceRuleEnd(*m.Target, time.Now()).Truncate(ruleWeekGrid)
	}
	source := []any{alertSourceKeyPart(sens, alertVMReaderPtr.Load() != nil), sens.Calendar, sens.SeasonalTimezone, traceRuleStoreOf(s).TraceRuleWeightReady()}
	if s.vmetrics.Available() {
		source = append(source, s.vmetrics.CurrentSettings().BaseURL, s.vmetrics.MetricLabelMap())
	}
	s.serveCached(w, r, ruleWeekKey(rule, source, to), ruleWeekTTL, func(ctx context.Context) (any, error) {
		out, err := buildRuleWeek(s, ctx, sens, rule, to)
		if t := rule.Target; err == nil && t != nil && t.MetricName != "" && s.vmetrics.Available() {
			md, _ := s.vmMetadata(ctx)
			out.Warnings = vmetrics.AlertWarnings(*t, vmLadder(chstore.MetricInfo{Name: t.MetricName}, md).Type)
		}
		return out, err
	})
}

// ruleWeekSensitivity — takvim ve alarm kaynağı ayarı (bellekten).
var ruleWeekSensitivity = func(s *Server) chstore.AnomalySensitivityConfig { return s.store.AnomalySensitivity() }

// conditionRuleStatus — at=0: henüz durum yok (kural yok ya da değerlendirici 15
// dakikadır yazmadı).
func (s *Server) conditionRuleStatus(w http.ResponseWriter, r *http.Request) {
	out := evaluator.CondRuleStatuses{Rules: map[string]evaluator.CondRuleStatus{}}
	if s.cache != nil {
		b, ok, err := s.cache.Get(r.Context(), evaluator.CondRuleStatusKey)
		if err == nil && ok {
			err = json.Unmarshal(b, &out)
		}
		if err != nil {
			writeErr(w, err)
			return
		}
	}
	writeJSON(w, out)
}
