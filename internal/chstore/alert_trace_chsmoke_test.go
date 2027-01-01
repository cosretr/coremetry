//go:build chsmoke

package chstore

import (
	"context"
	"errors"
	"fmt"
	"math"
	"testing"
	"time"
)

// TestCHSmokeTraceRule — trace aramasına göre kural GERÇEK ClickHouse'ta: özet ve
// ham okuma aynı sayıyı verir, süzgeç isteğin başka kaydında da aranır, örnekleme
// ağırlığı orana girer, tavan kesilmiş sayı yerine hata döner.
func TestCHSmokeTraceRule(t *testing.T) {
	st := smokeStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	svc := fmt.Sprintf("smoke-trace-rule-%d", time.Now().UnixNano())
	end := time.Now().UTC().Add(-10 * time.Minute).Truncate(time.Minute)
	// Dakika başına n istek: her biri bir giriş kaydı ve bir db alt çağrısı.
	seed := func(min, n int, status string, weight, durMs int, channel string) {
		t.Helper()
		at := end.Add(-time.Duration(min) * time.Minute).Unix()
		for _, sp := range []string{"server", "client"} {
			sys, keys, vals := "", "[]", "[]"
			if sp == "client" {
				sys, keys, vals = "oracle", "['channel']", "['"+channel+"']"
			}
			q := fmt.Sprintf(`INSERT INTO spans (trace_id, span_id, name, service_name, kind, time, duration, status_code, db_system, attr_keys, attr_values, deploy_env, sample_weight)
				SELECT lower(hex(MD5(concat('%[1]s', '%[2]s', toString(%[3]d), toString(number))))), concat(substring('%[4]s', 1, 1), toString(number)),
				       'POST /pay', '%[1]s', '%[4]s', toDateTime64(%[3]d + number %% 60, 9, 'UTC'), %[5]d * 1000000, '%[2]s', '%[6]s', %[7]s, %[8]s, 'prod', %[9]d
				FROM numbers(%[10]d)`, svc, status, at, sp, durMs, sys, keys, vals, weight, n)
			if err := st.conn.Exec(ctx, q); err != nil {
				t.Fatalf("tohum: %v", err)
			}
		}
	}
	for m := 1; m <= 5; m++ {
		seed(m, 10, "ok", 9, 100, "web") // saklanan 10, gerçekte 90
		seed(m, 2, "error", 1, 3000, "mobile")
	}
	read := func(edit func(*AlertRule)) (TraceRulePoint, error) {
		r := traceRule(func(r *AlertRule) { r.Target.Service = svc; edit(r) })
		if err := ValidateRuleTarget(r); err != nil {
			t.Fatal(err)
		}
		pts, err := st.TraceRulePoints(ctx, r, end.Add(-time.Minute), end, TraceRuleEvalLimits)
		if err != nil {
			return TraceRulePoint{}, err
		}
		return pts[len(pts)-1], nil
	}
	want := func(name string, v float64, n uint64, edit func(*AlertRule)) {
		t.Helper()
		p, err := read(edit)
		if err != nil || p.V == nil || math.Abs(*p.V-v) > 0.02*v+1e-9 || p.N != n {
			got := math.NaN()
			if p.V != nil {
				got = *p.V
			}
			t.Errorf("%s: %v (n=%d) %v, beklenen %v (n=%d)", name, got, p.N, err, v, n)
		}
	}
	env := func(r *AlertRule) { r.Target.Env = "prod" } // ham yol

	want("hatalı, özet", 10, 60, func(*AlertRule) {})
	want("hatalı, ham", 10, 60, env)
	want("yalnız hatalı ve yavaş", 10, 10, func(r *AlertRule) {
		r.Metric, r.Target.OnlyErrors, r.Target.MinDurationMs, r.Target.Operation = TraceMetricCount, true, 2000, "POST /pay"
	})
	want("iki süzgeç, başka kayıtta", 10, 10, func(r *AlertRule) {
		r.Target.TraceFilters = []FilterExpr{flt("channel", "=", "mobile"), flt("db.system", "=", "oracle")}
	})
	want("eşleşmeyen süzgeç sıfırdır", 0, 0, func(r *AlertRule) { r.Target.TraceFilters = []FilterExpr{flt("channel", "=", "yok")} })
	want("3 dakikalık pencere", 6, 36, func(r *AlertRule) { r.WindowSec = 180 })
	if _, err := read(func(r *AlertRule) { r.Metric = TraceMetricErrorRate }); !errors.Is(err, ErrTraceRuleSampling) {
		t.Errorf("ağırlık kapalıyken oran sunulmaz: %v", err)
	}

	smokeWeightedSince(t, st, SamplingModeOn, end.Add(-2*time.Hour))
	cfg := CurrentIngestSampling()
	cfg.OnSince = end.Add(-2 * time.Hour)
	SetIngestSampling(cfg)
	rate := 100 * 10.0 / 460
	want("oran, ağırlıklı ham", rate, 60, func(r *AlertRule) { r.Metric = TraceMetricErrorRate; env(r) })
	want("toplam, ağırlıklı özet", 460, 60, func(r *AlertRule) { r.Metric = TraceMetricCount })
	want("toplam, ağırlıklı ham", 460, 60, func(r *AlertRule) { r.Metric = TraceMetricCount; env(r) })
	want("p95, ağırlıklı özet", 100, 60, func(r *AlertRule) { r.Metric = TraceMetricP95 })
	want("p99, ağırlıklı ham", 3000, 60, func(r *AlertRule) { r.Metric = TraceMetricP99; env(r) })
	if p, err := read(func(r *AlertRule) { r.Metric, r.Target.Operation = TraceMetricErrorRate, "yok" }); err != nil || p.V != nil || p.N != 0 {
		t.Errorf("eşleşme yokken oran yoktur: %+v %v", p, err)
	}

	r := traceRule(func(r *AlertRule) { r.Target.Service = svc; env(r) })
	if _, err := st.TraceRulePoints(ctx, r, end.Add(-time.Minute), end, TraceRuleLimits{MaxSec: 10, MaxRows: 1}); !errors.Is(err, ErrTraceRuleTooMany) {
		t.Errorf("satır tavanı: %v", err)
	}
	pts, err := st.TraceRulePoints(ctx, r, end.Add(-time.Hour), end, TraceRulePreviewLimits)
	if err != nil || len(pts) != 60 || pts[0].V == nil || *pts[0].V != 0 || pts[59].T != end.UnixNano() {
		t.Errorf("1 saat: %d nokta %v", len(pts), err)
	}
}
