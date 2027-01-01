package chstore

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func normalRule() AlertRule {
	return AlertRule{ID: "n1", Name: "Hata oranı", Service: "card-service", Metric: "error_rate", Comparator: ">", Threshold: 2,
		WindowSec: 300, ForSec: 300, MinSamples: 100, Severity: "warning", Enabled: true,
		Target: &RuleTarget{Kind: RuleTargetCondition, Base: RuleBaseService, When: RuleWhenNormal, Factor: 3, Service: "card-service"}}
}

func silentRule(base, metric string) AlertRule {
	r := AlertRule{ID: "s1", Name: "Veri", Metric: metric, Comparator: "<", Threshold: 1, WindowSec: 600, Severity: "critical", Enabled: true,
		Target: &RuleTarget{Kind: RuleTargetCondition, Base: base, When: RuleWhenNoData}}
	switch t := r.Target; base {
	case RuleBaseService:
		r.Service, t.Service = "card-service", "card-service"
	case RuleBaseLog:
		t.LogQuery = "level:error"
	case RuleTargetHTTPRoute:
		t.Service, t.Route = "card-service", "/v1/pay"
	case RuleTargetDBStatement:
		t.StmtHash = "42"
	case RuleTargetKafkaClient, RuleTargetTraceQuery:
		t.Service = "card-service"
	case RuleTargetVMMetric:
		t.MetricName, t.Aggregation = "queue_depth", "max"
	}
	return r
}

func TestValidateConditionTarget(t *testing.T) {
	if err := ValidateRuleTarget(normalRule()); err != nil {
		t.Fatalf("normale göre kural: %v", err)
	}
	for base, metric := range noDataMetrics {
		if err := ValidateRuleTarget(silentRule(base, metric)); err != nil {
			t.Errorf("veri kesildi, %s: %v", base, err)
		}
	}
	silent := func(mut func(*AlertRule)) func(*AlertRule) {
		return func(r *AlertRule) { *r = silentRule(RuleBaseService, "request_rate"); mut(r) }
	}
	for _, c := range []struct {
		name string
		mut  func(*AlertRule)
		want string
	}{
		{"bilinmeyen koşul", func(r *AlertRule) { r.Target.When = "forecast" }, "target.when"},
		{"servissiz", func(r *AlertRule) { r.Service, r.Target.Service = "", "" }, "one service"},
		{"iki ayrı servis", func(r *AlertRule) { r.Service = "b" }, "must be the same"},
		{"kat yok", func(r *AlertRule) { r.Target.Factor = 0 }, "factor"},
		{"kat büyük", func(r *AlertRule) { r.Target.Factor = 1000 }, "factor"},
		{"alt sınır yok", func(r *AlertRule) { r.Threshold = 0 }, "lowest limit"},
		{"pencere kısa", func(r *AlertRule) { r.WindowSec = 60 }, "windowSec"},
		{"pencere yarım dakika", func(r *AlertRule) { r.WindowSec = 330 }, "windowSec"},
		{"karşılaştırma", func(r *AlertRule) { r.Comparator = ">=" }, "comparator"},
		{"şiddet", func(r *AlertRule) { r.Severity = "P1" }, "severity"},
		{"ham kayıttan okunan ölçü", func(r *AlertRule) { r.Metric = "http_p99_ms" }, "not available"},
		{"log normali", func(r *AlertRule) {
			*r = silentRule(RuleBaseLog, "log_query")
			r.Target.When, r.Target.Factor = RuleWhenNormal, 3
		}, "not available"},
		{"log sorgusu kuralın alanında", func(r *AlertRule) { r.LogQuery = "x" }, "target.logQuery"},
		{"veri kesildi: eşik", silent(func(r *AlertRule) { r.Threshold = 5 }), "threshold 1"},
		{"veri kesildi: başka ölçü", silent(func(r *AlertRule) { r.Metric = "error_rate" }), "takes metric"},
		{"veri kesildi: bir dakika", silent(func(r *AlertRule) { r.WindowSec = 60 }), "windowSec"},
		{"gruplu metrik", func(r *AlertRule) {
			*r = silentRule(RuleTargetVMMetric, VMRuleMetric)
			r.Target.GroupBy = []string{"pod"}
		}, "groupBy"},
	} {
		r := normalRule()
		c.mut(&r)
		if err := ValidateRuleTarget(r); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, beklenen %q", c.name, err, c.want)
		}
	}
}

// Kural hedef JSON'unda gidip gelir; sabit sınırlı hedefin JSON'una yeni alan girmez
// (var olan satırın baytı değişmez).
func TestConditionTargetRoundTrip(t *testing.T) {
	r := normalRule()
	if got := decodeRuleTarget(encodeRuleTarget(r.Target)); got == nil || got.Factor != 3 || got.When != RuleWhenNormal || got.Base != RuleBaseService {
		t.Errorf("%+v", got)
	}
	b, _ := json.Marshal(RuleTarget{Kind: RuleTargetHTTPRoute, Service: "a", Route: "/b"})
	for _, k := range []string{"base", "when", "factor", "logQuery"} {
		if strings.Contains(string(b), `"`+k+`"`) {
			t.Errorf("eski hedefe %q girdi: %s", k, b)
		}
	}
}

func TestMeasuredRule(t *testing.T) {
	if m := MeasuredRule(normalRule()); m.Target != nil || m.Service != "card-service" || RuleBase(m) != RuleBaseService {
		t.Errorf("servis: %+v", m)
	}
	if m := MeasuredRule(silentRule(RuleBaseLog, "log_query")); m.Target != nil || m.LogQuery != "level:error" || RuleBase(m) != RuleBaseLog {
		t.Errorf("log: %+v", m)
	}
	r := silentRule(RuleTargetHTTPRoute, "http_route_rate")
	if m := MeasuredRule(r); m.Target.Kind != RuleTargetHTTPRoute || m.Target.When != "" || r.Target.Kind != RuleTargetCondition {
		t.Errorf("endpoint: %+v (girdi değişmez: %+v)", m.Target, r.Target)
	}
}

func TestNoDataProblemText(t *testing.T) {
	p := Problem{ID: "p", RuleID: "s1", RuleName: "Kart verisi", Service: "card-service", Metric: NoDataProblemMetric, Value: 10, Severity: "critical", Status: "open",
		StartedAt: time.Now().Add(-5 * time.Minute).UnixNano(), Description: "card-service servisinden 10 dakikadır veri gelmiyor\nKural: Kart verisi."}
	k := classifyProblem(p)
	if k.family != StdFamilyAvailability || k.kind != "rule.no_data" {
		t.Fatalf("%+v", k)
	}
	if got, _ := problemHeadline(p, k, StdImpact{}); got != "card-service servisinden 10 dakikadır veri gelmiyor" {
		t.Error(got)
	}
	p.Description = "elle yazılmış"
	if got, _ := noDataHeadline(p, "card-service: ", "Kart verisi"); got != "card-service: 10 dakikadır veri gelmiyor — Kart verisi" {
		t.Error(got)
	}
	// Dakika bir eşiğin katı değildir: öncelik yalnız önem derecesi ve açık kalma süresinden.
	if prio, why := computePriority(p, time.Now().UnixNano(), DefaultProblemPriority()); prio != "P2" {
		t.Errorf("%s %s", prio, why)
	}
}

// 7 günlük önizleme ve normal: özet tablo, zaman sınırı, LIMIT ve süre tavanı.
func TestTargetSeriesSQLBounds(t *testing.T) {
	for name, p := range map[string]targetSeriesPlan{
		"route p95":  routeSeriesPlan("http_route_p95_ms", 300, 300),
		"route hata": routeSeriesPlan("http_route_error_rate", 300, 60),
		"route hız":  routeSeriesPlan("http_route_rate", 600, 60),
		"ifade p95":  statementSeriesPlan("db_stmt_p95_ms", 300, true, true),
		"ifade ort.": statementSeriesPlan("db_stmt_avg_ms", 900, false, false),
	} {
		p.rows = 7
		q := targetSeriesSQL(p)
		for _, want := range []string{"time_bucket >= toDateTime(?)", "time_bucket < toDateTime(?)", "LIMIT 7", "max_execution_time = 15"} {
			if !strings.Contains(q, want) {
				t.Errorf("%s: %q yok", name, want)
			}
		}
		if p.table != "spanmetrics_1m" && p.table != "db_statement_summary_5m" {
			t.Errorf("%s: tablo %s", name, p.table)
		}
	}
	if p := routeSeriesPlan("http_route_rate", 600, 60); p.frame != 540 {
		t.Errorf("10 dakikalık pencere 10 kova: çerçeve %d", p.frame)
	}
}
