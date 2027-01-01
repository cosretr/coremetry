package chstore

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2"
)

// 2027-01-01 — trace aramasına göre kural: doğrulama, örnekleme kararı, SQL sınırları.

func traceRule(edit func(*AlertRule)) AlertRule {
	r := AlertRule{Name: "ödeme hataları", Metric: TraceMetricErrorCount, Comparator: ">", Threshold: 5, Severity: "warning",
		WindowSec: 300, ForSec: 60, Target: &RuleTarget{Kind: RuleTargetTraceQuery, Service: "checkout"}}
	if edit != nil {
		edit(&r)
	}
	return r
}

func flt(k, op string, v ...string) FilterExpr { return FilterExpr{Key: k, Op: op, Values: v} }

func TestValidateTraceQueryTarget(t *testing.T) {
	filters := func(f ...FilterExpr) func(*AlertRule) { return func(r *AlertRule) { r.Target.TraceFilters = f } }
	metric := func(m string, edit func(*AlertRule)) func(*AlertRule) {
		return func(r *AlertRule) {
			r.Metric = m
			if edit != nil {
				edit(r)
			}
		}
	}
	for _, c := range []struct {
		name string
		edit func(*AlertRule)
		want string // "" = geçerli
	}{
		{"yalın", nil, ""},
		{"bütün alanlar", func(r *AlertRule) {
			r.Metric = TraceMetricCount
			r.Target.Operation, r.Target.Env, r.Target.Cluster = "POST /pay", "prod", "c1"
			r.Target.OnlyErrors, r.Target.MinDurationMs = true, 2000
			r.Target.TraceFilters = []FilterExpr{flt("http.route", "!=", "/health"), flt("channel", "IN", "web", "mobile"), flt("db.system", "EXISTS")}
		}, ""},
		{"servis yok", func(r *AlertRule) { r.Target.Service = " " }, "target.service"},
		{"kuralın servis alanı", func(r *AlertRule) { r.Service = "checkout" }, "target.service"},
		{"yabancı ölçü", metric("error_rate", nil), "trace_error_rate"},
		{"ölçü hedefsiz", func(r *AlertRule) { r.Target = nil }, "trace_query"},
		{"log sorgusu", func(r *AlertRule) { r.LogQuery = "x" }, "logQuery"},
		{"başka türün alanı", func(r *AlertRule) { r.Target.Route = "/pay" }, "another target kind"},
		{"hatalı + oran", metric(TraceMetricErrorRate, func(r *AlertRule) { r.Target.OnlyErrors = true }), "target.onlyErrors"},
		{"en az süre + p95", metric(TraceMetricP95, func(r *AlertRule) { r.Target.MinDurationMs = 10 }), "target.minDurationMs"},
		{"en az süre tavanı", func(r *AlertRule) { r.Target.MinDurationMs = 600_001 }, "target.minDurationMs"},
		{"karşılaştırma", func(r *AlertRule) { r.Comparator = "==" }, "comparator"},
		{"eşik sıfır, büyük", func(r *AlertRule) { r.Threshold = 0 }, ""},
		{"eşik sıfır, küçük", func(r *AlertRule) { r.Threshold, r.Comparator = 0, "<" }, "threshold"},
		{"oran yüzden büyük", metric(TraceMetricErrorRate, func(r *AlertRule) { r.Threshold = 101 }), "percentage"},
		{"önem", func(r *AlertRule) { r.Severity = "page" }, "severity"},
		{"pencere tavanı", func(r *AlertRule) { r.WindowSec = 960 }, "windowSec"},
		{"pencere tam dakika değil", func(r *AlertRule) { r.WindowSec = 90 }, "windowSec"},
		{"sayımda en az örnek", func(r *AlertRule) { r.MinSamples = 5 }, "minSamples"},
		{"oranda en az örnek", metric(TraceMetricErrorRate, func(r *AlertRule) { r.MinSamples = 5 }), ""},
		{"çok süzgeç", filters(make([]FilterExpr, TraceRuleMaxFilters+1)...), "at most 5"},
		{"anahtarsız süzgeç", filters(flt("", "=", "a")), "needs a key"},
		{"değersiz süzgeç", filters(flt("channel", "=")), "target.traceFilters"},
		{"servis süzgeci", filters(flt("resource.service.name", "=", "a")), "target.service"},
		{"durum süzgeci", filters(flt("status", "=", "error")), "target.onlyErrors"},
		{"kind süzgeci", filters(flt("kind", "=", "client")), "kind"},
		{"özel anahtarda değil", filters(flt("channel", "!=", "web")), "any span"},
		{"alt çağrıda yok", filters(flt("db.system", "NOT EXISTS")), "any span"},
		{"trace düzeyinde dışlama", filters(flt("http.route", "NOT HAS", "/a")), "NOT HAS"},
		{"bozuk desen", filters(flt("http.route", "=~", "(")), "http.route"},
		{"bilinmeyen işleç", filters(flt("http.route", "~~", "a")), "target.traceFilters"},
	} {
		err := ValidateRuleTarget(traceRule(c.edit))
		if c.want == "" && err != nil || c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)) {
			t.Errorf("%s: %v, beklenen %q", c.name, err, c.want)
		}
	}
}

// Eski sürümün yazdığı hedefler yeni alanlarla değişmez; trace hedefi olduğu gibi döner.
func TestTraceRuleTargetRoundTrip(t *testing.T) {
	old, _ := json.Marshal(RuleTarget{Kind: RuleTargetHTTPRoute, Service: "checkout", Route: "/pay"})
	if string(old) != `{"kind":"http_route","service":"checkout","route":"/pay"}` {
		t.Errorf("eski hedefin yazımı değişti: %s", old)
	}
	want := RuleTarget{Kind: RuleTargetTraceQuery, Service: "checkout", Operation: "POST /pay", OnlyErrors: true,
		MinDurationMs: 1500, Env: "prod", Cluster: "c1", TraceFilters: []FilterExpr{flt("channel", "=", "web")}}
	b, _ := json.Marshal(want)
	var got RuleTarget
	if err := json.Unmarshal(b, &got); err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("%+v %v", got, err)
	}
}

func TestPlanTraceRule(t *testing.T) {
	now := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	old := now.Add(-24 * time.Hour)
	on := func(since time.Time) IngestSampling { return IngestSampling{Mode: SamplingModeOn, OnSince: since} }
	full := map[string]time.Time{"spanmetrics_1m": old}
	filtered := func(r *AlertRule) { r.Target.MinDurationMs = 10 }
	count := func(r *AlertRule) { r.Metric = TraceMetricCount }
	for _, c := range []struct {
		name    string
		edit    func(*AlertRule)
		cfg     IngestSampling
		hasCol  bool
		markers map[string]time.Time
		want    traceRulePlan
		err     bool
	}{
		{"hatalı sayısı her kipte", nil, IngestSampling{}, false, nil, traceRulePlan{mv: true}, false},
		{"hatalı sayısı, süzgeçli", filtered, IngestSampling{}, false, nil, traceRulePlan{}, false},
		{"yalnız hatalı isteklerin sayısı", func(r *AlertRule) { r.Metric, r.Target.OnlyErrors = TraceMetricCount, true }, IngestSampling{}, false, nil, traceRulePlan{mv: true}, false},
		{"toplam, ağırlık yok", count, IngestSampling{}, true, full, traceRulePlan{}, true},
		{"toplam, gölge kip", count, IngestSampling{Mode: "shadow"}, true, full, traceRulePlan{}, true},
		{"toplam, kolon yok", count, on(old), false, full, traceRulePlan{}, true},
		{"toplam, yeni açılmış", count, on(now), true, full, traceRulePlan{}, true},
		{"toplam, ağırlıklı özet", count, on(old), true, full, traceRulePlan{mv: true, weighted: true}, false},
		{"toplam, özet ağırlıksız", count, on(old), true, nil, traceRulePlan{weighted: true}, false},
		{"oran", func(r *AlertRule) { r.Metric = TraceMetricErrorRate }, IngestSampling{}, true, full, traceRulePlan{}, true},
		{"p99", func(r *AlertRule) { r.Metric = TraceMetricP99 }, IngestSampling{}, true, full, traceRulePlan{}, true},
	} {
		got, err := planTraceRule(traceRule(c.edit), c.cfg, c.hasCol, c.markers, now)
		if got != c.want || errors.Is(err, ErrTraceRuleSampling) != c.err {
			t.Errorf("%s: %+v %v", c.name, got, err)
		}
	}
}

func TestTraceRuleSQL(t *testing.T) {
	to := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	build := func(edit func(*AlertRule), p traceRulePlan) (string, []any) {
		t.Helper()
		sql, args, err := traceRuleSQL(traceRule(edit), p, "max_memory_usage = 2000000000", "cluster", nil, to.Add(-time.Minute), to, TraceRuleEvalLimits)
		if err != nil {
			t.Fatal(err)
		}
		if n := strings.Count(sql, "?"); n != len(args) {
			t.Fatalf("%d yer tutucu, %d bağ\n%s", n, len(args), sql)
		}
		for _, must := range []string{"service_name = ?", EntrySpanKindsWhere, "LIMIT 2000", "max_execution_time = 10", "timeout_overflow_mode = 'throw'",
			"max_rows_to_read = 100000000", "read_overflow_mode = 'throw'", "set_overflow_mode = 'throw'", "transfer_overflow_mode = 'throw'",
			"skip_unavailable_shards = 0", "RANGE BETWEEN 240 PRECEDING"} {
			if !strings.Contains(sql, must) {
				t.Errorf("%q yok:\n%s", must, sql)
			}
		}
		if strings.Contains(sql, "coremetry.") {
			t.Error("tablo adı niteliksiz olmalı")
		}
		return sql, args
	}

	sql, args := build(nil, traceRulePlan{mv: true})
	if !strings.Contains(sql, "FROM spanmetrics_1m") || strings.Contains(sql, "FROM spans") || args[1] != to.Add(-5*time.Minute).Unix() {
		t.Errorf("özet tablo ve 5 dakikalık okuma: %v\n%s", args, sql)
	}

	sql, args = build(func(r *AlertRule) {
		r.Metric = TraceMetricCount
		r.Target.OnlyErrors, r.Target.MinDurationMs, r.Target.Env, r.Target.Cluster = true, 1500, "prod", "c1"
		r.Target.TraceFilters = []FilterExpr{flt("http.route", "=", "/pay"), flt("channel", "=", "web"), flt("db.system", "=", "oracle")}
	}, traceRulePlan{})
	for _, must := range []string{"FROM spans", "status_code = 'error'", "duration >= ?", "deploy_env = ?", "cluster = ?", "trace_id GLOBAL IN", " OR ", "HAVING countIf("} {
		if !strings.Contains(sql, must) {
			t.Errorf("%q yok:\n%s", must, sql)
		}
	}
	if strings.Count(sql, "FROM spans") != 2 || strings.Count(sql, "time < toDateTime64(?, 9, 'UTC')") != 2 {
		t.Errorf("iki süzgeç tek ek okuma, ikisi de zaman sınırlı:\n%s", sql)
	}
	if args[3] != int64(1_500_000_000) || args[1] != "2027-01-01 11:55:00" {
		t.Errorf("bağlar: %v", args)
	}

	sql, _ = build(func(r *AlertRule) { r.Metric = TraceMetricErrorRate; r.Target.Env = "prod" }, traceRulePlan{weighted: true})
	if !strings.Contains(sql, "sum("+rawWeight+") AS c") || !strings.Contains(sql, "count() AS n") {
		t.Errorf("oran ağırlıklı, örnek sayısı saklanan satır:\n%s", sql)
	}
	sql, _ = build(func(r *AlertRule) { r.Metric = TraceMetricP99 }, traceRulePlan{mv: true, weighted: true})
	if !strings.Contains(sql, "quantilesTDigestWeightedMergeState") || !strings.Contains(sql, "OVER w, 4)") {
		t.Errorf("p99 ağırlıklı:\n%s", sql)
	}
}

func TestTraceRuleEnd(t *testing.T) {
	now := time.Date(2027, 1, 1, 12, 7, 40, 0, time.UTC)
	for ms, want := range map[float64]string{0: "12:06", 30_000: "12:05", 60_000: "12:05", 90_000: "12:04"} {
		if got := TraceRuleEnd(RuleTarget{MinDurationMs: ms}, now).Format("15:04"); got != want {
			t.Errorf("%v ms: %s, beklenen %s", ms, got, want)
		}
	}
}

func TestTraceRuleReadErr(t *testing.T) {
	for code, want := range map[int32]error{158: ErrTraceRuleTooMany, 191: ErrTraceRuleTooMany, 241: ErrTraceRuleTooMany, 307: ErrTraceRuleTooMany, 159: context.DeadlineExceeded} {
		if err := traceRuleReadErr(&clickhouse.Exception{Code: code}); !errors.Is(err, want) {
			t.Errorf("%d: %v", code, err)
		}
	}
	if err := traceRuleReadErr(&clickhouse.Exception{Code: 60}); errors.Is(err, ErrTraceRuleTooMany) || err == nil {
		t.Errorf("60: %v", err)
	}
}

// Problem'in manşeti, kanıtı ve sınıfı düz Türkçe.
func TestTraceRuleProblemText(t *testing.T) {
	now := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		metric, cmp     string
		v, th           float64
		headline, impct string
		cat             string
	}{
		{TraceMetricErrorCount, ">", 12, 5, "checkout: hatalı istek sayısı 12, eşik 5 — Ödeme", "değer 12 (eşik 5)", CategoryError},
		{TraceMetricErrorRate, ">", 12, 5, "checkout: hata oranı %12, eşik %5 — Ödeme", "değer %12 (eşik %5)", CategoryError},
		{TraceMetricP99, ">", 2500, 800, "checkout: istek süresi p99 2,5 sn, eşik 800 ms — Ödeme", "değer 2,5 sn (eşik 800 ms)", CategorySlowdown},
		{TraceMetricCount, "<", 3, 10, "checkout: eşleşen istek sayısı 3, eşik 10 — Ödeme", "değer 3 (eşik 10)", CategoryCustom},
	} {
		p := Problem{ID: "p1", RuleID: "0a1b2c", RuleName: "Ödeme", Service: "checkout", Kind: ProblemKindService, Metric: c.metric, Value: c.v,
			Threshold: c.th, Comparator: c.cmp, Status: "open", Severity: "warning", StartedAt: now.UnixNano(), UpdatedAt: now}
		std := StandardizeProblem(p, StdFacts{Now: now})
		if std.Headline != c.headline || std.Impact.Primary.Text != c.impct || ProblemCategory(p) != c.cat {
			t.Errorf("%s: %q / %q / %s", c.metric, std.Headline, std.Impact.Primary.Text, ProblemCategory(p))
		}
		if std.HeadlineMsg == nil || !strings.HasPrefix(std.HeadlineMsg.K, "h.trace") {
			t.Errorf("%s: İngilizce anahtarı yok: %+v", c.metric, std.HeadlineMsg)
		}
		k := classifyProblem(p)
		s, _ := problemEvidenceSentence(p, k, k.source, false)
		if want := map[bool]string{false: "eşiği aştı", true: "altına indi"}[c.cmp == "<"]; !strings.Contains(s, want) || !strings.Contains(s, "örnekleme hesaba katıldı") {
			t.Errorf("%s: kanıt %q", c.metric, s)
		}
	}
}
