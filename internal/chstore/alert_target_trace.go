package chstore

// alert_target_trace.go — trace aramasına göre kural (docs/DECISIONS.md
// 2027-01-01 "Trace aramasına göre alarm"). Tanım alert_rules.target_json
// alanında yaşar; eşik, karşılaştırma, pencere, for, en az örnek ve bekleme
// kuralın kendi kolonlarındadır. Sorgu alert_trace_read.go, karar
// evaluator/trace_rule.go.
//
// SAYILAN: servisin giriş istekleri (kind server / consumer). Operasyon, yalnız
// hatalı, en az süre, ortam ve cluster bu giriş kaydına uygulanır. Öznitelik
// süzgeci iki türlüdür (traceRuleAnySpanKey): kimlik anahtarı (http.route,
// resource.*) giriş kaydında, özel öznitelik ve alt çağrı anahtarı (db.system…)
// isteğin BU SERVİSTEKİ herhangi bir kaydında aranır.
//
// ÖRNEKLEME: başarılı trace'ler kaynakta örneklenebilir, hatalılar tam tutulur.
// Yalnız hatalı istekleri sayan ölçü bundan etkilenmez ve her zaman sunulur.
// Ötekiler yalnız kayıtlar örnekleme ağırlığı taşıyorsa (ingest.sampling "on")
// ağırlıkla hesaplanır; taşımıyorsa kural ÖLÇÜLMEZ (ErrTraceRuleSampling) ve
// kaydedilmez: eksik sayıdan üretilmiş bir oran sessizce kullanılmaz.
//
// Eski sürüm bu türü tanımaz: Target dolu olduğu için servis yoluna düşmez,
// evaluateTargetRule'un switch'inde karşılığı olmadığı için kural sessiz kalır.

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
)

const (
	RuleTargetTraceQuery = "trace_query"

	TraceMetricCount      = "trace_count"       // eşleşen istek
	TraceMetricErrorCount = "trace_error_count" // eşleşen hatalı istek
	TraceMetricErrorRate  = "trace_error_rate"  // %
	TraceMetricP95        = "trace_p95_ms"
	TraceMetricP99        = "trace_p99_ms"

	TraceRuleMaxFilters = 5
	TraceRuleMinWindow  = 60  // sn
	TraceRuleMaxWindow  = 900 // sn; ham spans okumasının tavanı
	traceRuleMaxValues  = 20
	traceRuleMaxName    = 300
	traceRuleMaxMinDur  = 600_000 // ms; okuma gecikmesi bununla büyür (TraceRuleLag)
)

// TraceRuleMetrics — ölçüler, formdaki sırayla.
var TraceRuleMetrics = []string{TraceMetricErrorCount, TraceMetricErrorRate, TraceMetricCount, TraceMetricP95, TraceMetricP99}

func IsTraceRuleMetric(m string) bool { return slices.Contains(TraceRuleMetrics, m) }

// TraceMetricIsCount — SAF: sayım ölçüsü. Sıfır eşleşme onda gerçek bir değerdir;
// oran ve yüzdelikte "ölçüm yok" demektir.
func TraceMetricIsCount(m string) bool { return m == TraceMetricCount || m == TraceMetricErrorCount }

// ErrTraceRuleSampling — ölçü örneklemeden etkilenir, kayıtlar (ya da pencerenin
// başı) örnekleme ağırlığı taşımıyor.
var ErrTraceRuleSampling = errors.New("this measure needs the sampling weight of the spans: successful traces may be sampled at the source, and ingest.sampling is not \"on\" for the whole window")

// ErrTraceRuleTooMany — okuma satır / küme / bellek tavanına çarptı: cevap yok,
// kesilmiş bir sayı da yok.
var ErrTraceRuleTooMany = errors.New("too many requests match; narrow the filters or the window")

// TraceRuleNeedsWeight — SAF: ölçü başarılı istekleri de sayıyor mu.
func TraceRuleNeedsWeight(metric string, onlyErrors bool) bool {
	return !onlyErrors && metric != TraceMetricErrorCount
}

// traceRuleWeighted — SAF: [from, …) penceresindeki ham kayıtların ağırlığı
// güvenilir mi. OnSince öncesinde yazılan her kayıt 1 taşır; bir dakikalık pay
// pod'ların ayarı 30 sn'de bir okumasındandır.
func traceRuleWeighted(c IngestSampling, hasCol bool, from time.Time) bool {
	return hasCol && c.Mode == SamplingModeOn && !c.OnSince.IsZero() && !from.Before(c.OnSince.Add(time.Minute))
}

// TraceRuleWeightReady — form ve kayıt doğrulaması: örneklemeden etkilenen
// ölçüler bu kurulumda hesaplanabiliyor mu. Yeni açılmışsa ilk pencere dolana
// dek değerlendirici ErrTraceRuleSampling döner; kural yine kaydedilebilir.
func (s *Store) TraceRuleWeightReady() bool { return s != nil && s.rawSpansWeighted() }

var (
	traceRulePositiveOps = []string{"=", "IN", "LIKE", "=~", ">", ">=", "<", "<=", "EXISTS"}
	// traceRuleClientKeys — alt çağrının yazdığı tipli kolonlar: giriş kaydında hep boş.
	traceRuleClientKeys = []string{"db.system", "db.system.name", "db.statement", "db.query.text", StmtHashFilterKey, "peer.service", "rpc.system", "rpc.method", "messaging.system"}
	traceRuleOwnFields  = map[string]string{
		"service.name": "target.service", "service_name": "target.service",
		"status": "target.onlyErrors", "status_code": "target.onlyErrors",
		"duration_ms": "target.minDurationMs",
	}
	traceRuleNoKeys = []string{"kind", "trace_id", "trace.id", "traceId", "span_id", "span.id", ClusterRuleKey}
)

// traceRuleAnySpanKey — SAF: anahtar isteğin servisteki herhangi bir kaydında mı
// aranır (true), yoksa giriş kaydında mı.
func traceRuleAnySpanKey(key string) bool {
	return traceScopedChipKey(key) || slices.Contains(traceRuleClientKeys, strings.TrimPrefix(key, "span."))
}

func traceRuleOp(f FilterExpr) string {
	if op := strings.ToUpper(strings.TrimSpace(f.Op)); op != "" {
		return op
	}
	return "="
}

func validateTraceRuleFilter(f FilterExpr) error {
	const field = "target.traceFilters"
	if !cleanRuleText(f.Key, 200) || f.Key != strings.TrimSpace(f.Key) {
		return fmt.Errorf("%s: a filter needs a key (max 200 bytes, no control characters)", field)
	}
	bare := strings.TrimPrefix(strings.TrimPrefix(f.Key, "span."), "resource.")
	if own := traceRuleOwnFields[bare]; own != "" {
		return fmt.Errorf("%s: use %s instead of %q", field, own, f.Key)
	}
	if slices.Contains(traceRuleNoKeys, bare) || slices.Contains(traceRuleNoKeys, f.Key) {
		return fmt.Errorf("%s: %q cannot be used in a trace_query rule", field, f.Key)
	}
	if err := f.Validate(); err != nil {
		return fmt.Errorf("%s: %w", field, err)
	}
	op := traceRuleOp(f)
	if op == OpNotHas {
		return fmt.Errorf("%s: operator %s cannot be used in a trace_query rule", field, op)
	}
	if traceRuleAnySpanKey(f.Key) && !slices.Contains(traceRulePositiveOps, op) {
		return fmt.Errorf("%s: %q is looked up on any span of the request, so operator %s has no clear meaning; use one of %s",
			field, f.Key, op, strings.Join(traceRulePositiveOps, " "))
	}
	if op == "EXISTS" || op == "NOT EXISTS" {
		return nil
	}
	if len(f.Values) == 0 || len(f.Values) > traceRuleMaxValues {
		return fmt.Errorf("%s: %q needs 1 to %d values", field, f.Key, traceRuleMaxValues)
	}
	for _, v := range f.Values {
		if !cleanRuleText(v, vmRuleMaxValue) {
			return fmt.Errorf("%s: %q has an empty or too long value (max %d bytes)", field, f.Key, vmRuleMaxValue)
		}
	}
	if op == "=~" || op == "!~" {
		if _, err := regexp.Compile(f.Values[0]); err != nil {
			return fmt.Errorf("%s: %q: %w", field, f.Key, err)
		}
	}
	return nil
}

// validateTraceQueryTarget — SAF. Alan adları hata metninde geçer.
func validateTraceQueryTarget(r AlertRule) error {
	t := r.Target
	isCount := TraceMetricIsCount(r.Metric)
	optional := func(s string) bool { return s == "" || cleanRuleText(s, traceRuleMaxName) }
	switch {
	case !IsTraceRuleMetric(r.Metric):
		return fmt.Errorf("trace_query target requires metric %s, got %q", strings.Join(TraceRuleMetrics, " | "), r.Metric)
	case r.LogQuery != "" || r.WatcherJSON != "":
		return fmt.Errorf("trace_query target cannot be combined with logQuery or watcherJson")
	case strings.TrimSpace(r.Service) != "":
		return fmt.Errorf("a trace_query rule names its service in target.service")
	case !cleanRuleText(t.Service, traceRuleMaxName):
		return fmt.Errorf("target.service is required (max %d bytes)", traceRuleMaxName)
	case t.DBSystem != "" || t.DBName != "" || t.StmtHash != "" || t.Topic != "" || t.ClientID != "" || t.Route != "" ||
		t.MetricName != "" || len(t.MetricFilters) > 0 || t.Aggregation != "" || len(t.GroupBy) > 0 || t.NoData != "":
		return fmt.Errorf("trace_query target carries fields of another target kind")
	case !optional(t.Operation) || !optional(t.Env) || !optional(t.Cluster):
		return fmt.Errorf("target.operation, target.env and target.cluster: max %d bytes, no control characters", traceRuleMaxName)
	case t.MinDurationMs < 0 || t.MinDurationMs > traceRuleMaxMinDur:
		return fmt.Errorf("target.minDurationMs must be between 0 and %d", traceRuleMaxMinDur)
	case t.OnlyErrors && (r.Metric == TraceMetricErrorRate || r.Metric == TraceMetricErrorCount):
		return fmt.Errorf("target.onlyErrors has no effect on %s; use %s", r.Metric, TraceMetricCount)
	case t.MinDurationMs > 0 && (r.Metric == TraceMetricP95 || r.Metric == TraceMetricP99):
		return fmt.Errorf("target.minDurationMs would drop the fast requests and raise %s; remove it", r.Metric)
	case !slices.Contains([]string{">", ">=", "<", "<="}, r.Comparator):
		return fmt.Errorf("comparator must be one of > | >= | < | <=, got %q", r.Comparator)
	case r.Threshold < 0 || r.Threshold == 0 && r.Comparator != ">":
		return fmt.Errorf("threshold must be > 0 (0 is allowed only with the > comparator)")
	case r.Metric == TraceMetricErrorRate && r.Threshold > 100:
		return fmt.Errorf("threshold is a percentage for %s: at most 100", r.Metric)
	case !slices.Contains([]string{"info", "warning", "critical"}, r.Severity):
		return fmt.Errorf("severity must be one of info | warning | critical, got %q", r.Severity)
	case r.WindowSec < TraceRuleMinWindow || r.WindowSec > TraceRuleMaxWindow || r.WindowSec%60 != 0:
		return fmt.Errorf("windowSec must be a whole number of minutes between %d and %d", TraceRuleMinWindow, TraceRuleMaxWindow)
	case r.ForSec > vmRuleMaxDuration || r.CooldownSec > vmRuleMaxDuration:
		return fmt.Errorf("forSec and cooldownSec must be at most %d", vmRuleMaxDuration)
	case isCount && r.MinSamples != 0:
		return fmt.Errorf("minSamples is not used by %s", r.Metric)
	case len(t.TraceFilters) > TraceRuleMaxFilters:
		return fmt.Errorf("target.traceFilters: at most %d filters", TraceRuleMaxFilters)
	}
	for _, f := range t.TraceFilters {
		if err := validateTraceRuleFilter(f); err != nil {
			return err
		}
	}
	return nil
}

// traceRuleHeadline — SAF: trace kuralından açılan Problem'in manşeti. Ölçü ve
// eşik önde, kural adı sonda: uzun ad kırpılırsa sayı kalır.
func traceRuleHeadline(p Problem, sp, name string) (string, *StdMsg) {
	num := func(label, key string) (string, *StdMsg) {
		return sp + label + " " + trNum(p.Value) + ", eşik " + trNum(p.Threshold) + " — " + name,
			stdM(key, "sp", sp, "vNum", p.Value, "nNum", p.Threshold, "name", name)
	}
	ms := func(label, key string) (string, *StdMsg) {
		return sp + label + " " + trMs(p.Value) + ", eşik " + trMs(p.Threshold) + " — " + name,
			stdM(key, "sp", sp, "vMs", p.Value, "nMs", p.Threshold, "name", name)
	}
	switch p.Metric {
	case TraceMetricErrorCount:
		return num("hatalı istek sayısı", "h.traceErrCount")
	case TraceMetricErrorRate:
		return sp + "hata oranı " + trPct(p.Value) + ", eşik " + trPct(p.Threshold) + " — " + name,
			stdM("h.traceErrRate", "sp", sp, "vPct", p.Value, "nPct", p.Threshold, "name", name)
	case TraceMetricP95:
		return ms("istek süresi p95", "h.traceP95")
	case TraceMetricP99:
		return ms("istek süresi p99", "h.traceP99")
	}
	return num("eşleşen istek sayısı", "h.traceCount")
}
