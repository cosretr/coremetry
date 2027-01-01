package api

// alert_metric_rule.go — "herhangi bir metriğe alarm" kuralının durumu
// (docs/DECISIONS.md 2026-12-29). Kuralın kendisi var olan /api/alert-rules
// uçlarıyla yazılır; doğrulama (chstore.ValidateRuleTarget) ve audit orada,
// önizleme alert_rule_week.go'da.
//
//	GET  /api/alert-rules/metric-status   herkes; değerlendiricinin son tikte
//	     her kural için bulduğu durum (tavan, zaman aşımı, veri yok…).

import (
	"encoding/json"
	"net/http"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/evaluator"
)

func init() { registerRoutesExtra("alert-metric-rule", (*Server).registerAlertMetricRuleRoutes) }

func (s *Server) registerAlertMetricRuleRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/alert-rules/metric-status", s.metricRuleStatus)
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
