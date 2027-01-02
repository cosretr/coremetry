package chstore

// problem_now.go — açık Problem'in ŞU ANKİ ölçümü. Satırdaki Value kayıttaki
// ölçümdür; sohbet onu güncel sanıp "%23 hâlâ aşılıyor" diyordu. Yalnız kuralın
// kendi ölçüsünü aynı tanımla veren toplam MV'ler okunur; ham span taranmaz.

import (
	"context"
	"sort"
	"strings"
	"time"
)

const (
	problemNowWindow     = 2 * summaryMVBucket
	problemNowMaxMetrics = 4  // ölçü başına tek sorgu
	problemNowMaxRows    = 10 // kanıta giren problem satırı
)

// ProblemNow — son birkaç dakikanın ölçümü; birim ProblemDisplay ile aynı.
// HasData=false: okundu, servisten veri gelmemiş.
type ProblemNow struct {
	Value    float64
	HasData  bool
	From, To time.Time
}

// problemNowPlan — SAF: bu Problem'in ölçüsü MV'den aynı tanımla okunabilir mi.
// Pod, veritabanı, monitör, ML ve motor Problem'lerinin değeri başka tanımla
// ölçülür; sayaçlar kuralın penceresine bağlıdır. Onlar okunmaz.
func problemNowPlan(p Problem, smSource string) (measureAllPlan, bool) {
	if p.Status == "resolved" || p.Service == "" || p.Pod != "" || (p.Kind != "" && p.Kind != "service") ||
		strings.Contains(p.RuleID, ":") || !ProblemMeasureIsOwn(p) {
		return measureAllPlan{}, false
	}
	plan, err := measureAllServicesPlan(p.Metric, smSource)
	if err != nil || plan.source == "spans" || plan.scan == scanCountRaw || plan.scan == scanCountScaled {
		return measureAllPlan{}, false
	}
	plan.sql = strings.Replace(plan.sql, "WHERE time_bucket >= ?", "WHERE time_bucket >= ? AND service_name IN (?)", 1)
	return plan, true
}

// ProblemNowValues — problem kimliği → şu anki ölçüm. Haritada olmayan
// ÖLÇÜLMEDİ demektir (ölçüsü MV'de yok, tavan doldu ya da okuma düştü).
func (s *Store) ProblemNowValues(ctx context.Context, probs []Problem, now time.Time) map[string]ProblemNow {
	out := map[string]ProblemNow{}
	if s == nil || s.conn == nil {
		return out
	}
	plans, rows := map[string]measureAllPlan{}, map[string][]Problem{}
	for i, p := range probs {
		if i == problemNowMaxRows {
			break
		}
		plan, ok := problemNowPlan(p, s.spanmetricsSourceFor("spanmetrics_1m"))
		if _, seen := plans[p.Metric]; !ok || (!seen && len(plans) == problemNowMaxMetrics) {
			continue
		}
		plans[p.Metric] = plan
		rows[p.Metric] = append(rows[p.Metric], p)
	}
	metrics := make([]string, 0, len(plans))
	for m := range plans {
		metrics = append(metrics, m)
	}
	sort.Strings(metrics)
	start, covered := MVWindowStart(now, problemNowWindow), MVCoveredSeconds(now, problemNowWindow)
	for _, m := range metrics {
		vals, err := s.readProblemNow(ctx, plans[m], rows[m], start, covered)
		if err != nil {
			continue
		}
		for _, p := range rows[m] {
			v, ok := vals[p.Service]
			out[p.ID] = ProblemNow{Value: v, HasData: ok, From: start, To: now}
		}
	}
	return out
}

func (s *Store) readProblemNow(ctx context.Context, plan measureAllPlan, probs []Problem, start time.Time, covered float64) (map[string]float64, error) {
	set := map[string]bool{}
	var services []string
	for _, p := range probs {
		if !set[p.Service] {
			set[p.Service] = true
			services = append(services, p.Service)
		}
	}
	rows, err := s.telemetryReadConn().Query(ctx, s.weighPlanSQL(plan.sql, plan.source, start), start, services)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]float64{}
	for rows.Next() {
		var svc string
		switch plan.scan {
		case scanNullableFloat:
			var v *float64
			if err := rows.Scan(&svc, &v); err != nil {
				return nil, err
			}
			if v != nil {
				out[svc] = *v
			}
		case scanCountRate:
			var n uint64
			if err := rows.Scan(&svc, &n); err != nil {
				return nil, err
			}
			out[svc] = float64(n) / covered
		default:
			var v float64
			if err := rows.Scan(&svc, &v); err != nil {
				return nil, err
			}
			out[svc] = v
		}
	}
	return out, rows.Err()
}
