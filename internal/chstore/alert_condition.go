package chstore

// alert_condition.go — sabit sınır dışındaki iki kural türü: "normalinin üstüne
// çıkarsa" ve "veri kesilirse" (docs/DECISIONS.md 2027-01-01).
//
// SAKLAMA. Kural target_json'da kind = "condition" ile durur; neyin ölçüldüğü
// base alanında, ölçünün kendi alanları (service, route, metricName …) hedefin
// bildik alanlarındadır. Yeni kolon yok. Eski bir sürüm bu türü tanımaz:
// değerlendiricisi hedefli kuralı türüne göre dağıtır, tanımadığını atlar
// (evaluateTargetRule), kaydetmeye kalkarsa "unknown target kind" der. Sabit
// sınır sanıp çalıştırması mümkün değildir; log kuralı da bu yüzden logQuery'yi
// kuralın değil hedefin alanında taşır.
//
// ALANLAR (bildik kolonlar, anlamı moda göre):
//
//	normal  : sınır = o saatin normali × factor ("<" ise ÷ factor).
//	          threshold = alt sınır: ">" ise sınır bunun altına inmez; "<" ise
//	          normali bunun altındaki saatte kural çalışmaz.
//	no_data : windowSec boyunca hiç ölçüm gelmedi. comparator "<", threshold 1.

import (
	"fmt"
	"slices"
	"strings"
)

const (
	RuleTargetCondition = "condition"

	RuleWhenNormal = "normal"
	RuleWhenNoData = "no_data"

	// RuleBaseService / RuleBaseLog — kuralın hedefsiz iki türü; ötekiler RuleTarget* ile aynı ad.
	RuleBaseService = "service"
	RuleBaseLog     = "log_query"

	// NoDataProblemMetric — "veri kesildi" Problem'inin ölçü adı. Value = kaç dakikadır.
	NoDataProblemMetric = "no_data"

	RuleFactorMin = 1.2
	RuleFactorMax = 100

	RuleNormalMinWindow = 300
	RuleNormalMaxWindow = 3600
	RuleNoDataMinWindow = 300
	RuleNoDataMaxWindow = 24 * 3600
)

// RuleCondition — SAF: RuleWhenNormal, RuleWhenNoData ya da "" (sabit sınır).
func RuleCondition(r AlertRule) string {
	if r.Target == nil || r.Target.Kind != RuleTargetCondition {
		return ""
	}
	return r.Target.When
}

// RuleBase — SAF: kuralın neyi ölçtüğü; sabit sınırlı kuralda da aynı adlar.
func RuleBase(r AlertRule) string {
	switch {
	case r.WatcherJSON != "":
		return "watcher"
	case r.Target != nil && r.Target.Kind == RuleTargetCondition:
		return r.Target.Base
	case r.Target != nil:
		return r.Target.Kind
	case r.LogQuery != "":
		return RuleBaseLog
	}
	return RuleBaseService
}

// MeasuredRule — SAF: kuralın ölçtüğü şeyin sabit sınırlı eşdeğeri. Ölçüyü okuyan
// her yol (pencere, seri, doğrulama) bunu alır; koşulu bilmez.
func MeasuredRule(r AlertRule) AlertRule {
	if r.Target == nil || r.Target.Kind != RuleTargetCondition {
		return r
	}
	t := *r.Target
	base := t.Base
	t.Kind, t.Base, t.When, t.Factor, t.LogQuery = base, "", "", 0, ""
	out := r
	switch base {
	case RuleBaseService:
		out.Service, out.Target = t.Service, nil
	case RuleBaseLog:
		out.LogQuery, out.Target = r.Target.LogQuery, nil
	default:
		out.Target = &t
	}
	return out
}

// noDataMetrics — "veri kesildi" kuralında verinin varlığını gösteren ölçü.
var noDataMetrics = map[string]string{
	RuleBaseService:       "request_rate",
	RuleBaseLog:           RuleBaseLog,
	RuleTargetHTTPRoute:   "http_route_rate",
	RuleTargetDBStatement: "db_stmt_p95_ms",
	RuleTargetKafkaClient: "kafka_lag_max",
	RuleTargetVMMetric:    VMRuleMetric,
	RuleTargetTraceQuery:  TraceMetricCount,
}

// RuleConditionSupported — SAF: bu ölçü bu koşulla izlenebilir mi. Normal, 14
// günlük geçmişi ön özetten ya da VictoriaMetrics'ten okunabilen ölçü ister:
// süzgeçli trace araması, log sorgusu ve ham kayıttan okunan http_* / db_* /
// rpc_* ölçüleri için geçmiş her gün milyarlarca kaydı tarardı.
func RuleConditionSupported(when, base, metric string) bool {
	switch when {
	case "":
		return true
	case RuleWhenNoData:
		return noDataMetrics[base] != ""
	case RuleWhenNormal:
		switch base {
		case RuleBaseService:
			sp, err := AlertMetricSeriesSpec(metric, RuleNormalMinWindow)
			return err == nil && !sp.RawSpans
		case RuleTargetHTTPRoute, RuleTargetDBStatement, RuleTargetKafkaClient, RuleTargetVMMetric:
			return true
		}
	}
	return false
}

func validateConditionTarget(r AlertRule) error {
	t := r.Target
	if r.LogQuery != "" || r.WatcherJSON != "" {
		return fmt.Errorf("a condition rule carries its log query in target.logQuery")
	}
	if t.When != RuleWhenNormal && t.When != RuleWhenNoData {
		return fmt.Errorf("target.when must be %s or %s", RuleWhenNormal, RuleWhenNoData)
	}
	if !RuleConditionSupported(t.When, t.Base, r.Metric) {
		return fmt.Errorf("%s is not available for %s / %s", t.When, t.Base, r.Metric)
	}
	m := MeasuredRule(r)
	switch t.Base {
	case RuleBaseService:
		if strings.TrimSpace(t.Service) == "" {
			return fmt.Errorf("target.service is required: this condition watches one service")
		}
		if r.Service != t.Service {
			return fmt.Errorf("service and target.service must be the same")
		}
	case RuleBaseLog:
		if strings.TrimSpace(t.LogQuery) == "" {
			return fmt.Errorf("target.logQuery is required")
		}
		if len(t.LogQuery) > 4000 {
			return fmt.Errorf("target.logQuery too long")
		}
	case RuleTargetVMMetric:
		if len(t.GroupBy) > 0 { // tek özne: her grubun ayrı normali ve ayrı sessizliği izlenmez
			return fmt.Errorf("target.groupBy must be empty for a %s rule", t.When)
		}
	}
	if err := ValidateRuleTarget(m); err != nil {
		return err
	}
	switch {
	case !slices.Contains([]string{"info", "warning", "critical"}, r.Severity):
		return fmt.Errorf("severity must be one of info | warning | critical, got %q", r.Severity)
	case r.ForSec > vmRuleMaxDuration || r.CooldownSec > vmRuleMaxDuration:
		return fmt.Errorf("forSec and cooldownSec must be at most %d", vmRuleMaxDuration)
	}
	if t.When == RuleWhenNoData {
		switch {
		case r.Metric != noDataMetrics[t.Base] && t.Base != RuleTargetKafkaClient: // istemci üretici de olabilir
			return fmt.Errorf("no_data on %s takes metric %q, got %q", t.Base, noDataMetrics[t.Base], r.Metric)
		case r.Comparator != "<" || r.Threshold != 1 || t.Factor != 0:
			return fmt.Errorf("no_data takes comparator \"<\", threshold 1 and no factor")
		case r.WindowSec < RuleNoDataMinWindow || r.WindowSec > RuleNoDataMaxWindow:
			return fmt.Errorf("windowSec must be between %d and %d", RuleNoDataMinWindow, RuleNoDataMaxWindow)
		}
		return nil
	}
	switch {
	case r.Comparator != ">" && r.Comparator != "<":
		return fmt.Errorf("normal takes comparator \">\" or \"<\"")
	case t.Factor < RuleFactorMin || t.Factor > RuleFactorMax:
		return fmt.Errorf("target.factor must be between %v and %v", RuleFactorMin, RuleFactorMax)
	case r.Threshold <= 0:
		return fmt.Errorf("threshold is the lowest limit and must be > 0")
	case r.WindowSec < RuleNormalMinWindow || r.WindowSec > RuleNormalMaxWindow || r.WindowSec%60 != 0:
		return fmt.Errorf("windowSec must be whole minutes between %d and %d", RuleNormalMinWindow, RuleNormalMaxWindow)
	}
	return nil
}

// noDataHeadline — SAF: manşet, açıklamanın ilk satırıdır: "card-service
// servisinden 10 dakikadır veri gelmiyor". Dakika Value'dadır.
func noDataHeadline(p Problem, sp, name string) (string, *StdMsg) {
	if first, _, _ := strings.Cut(StripProblemHold(p.Description), "\n"); strings.HasSuffix(first, "veri gelmiyor") {
		return first, nil
	}
	return sp + trNum(p.Value) + " dakikadır veri gelmiyor — " + name, stdM("h.noData", "sp", sp, "vNum", p.Value, "name", name)
}
