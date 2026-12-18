//go:build chsmoke

// trace_error_histogram_env_chsmoke_test.go — 2026-12-18 operator-reported
// (prod): /traces, one environment, all clusters, 3 h, Errors only, no
// service, no chips → the list shows error traces, the strip says "No traces
// in view to bucket." with REQUESTS 0. This pins the store-level contract on
// a real ClickHouse: whenever the list has error traces for env X, the
// strip's own reading (TraceErrorHistogram, scope-only mode) for env X is
// non-zero, with and without a service, and other environments do not leak.
package chstore

import (
	"context"
	"fmt"
	"testing"
	"time"
)

func TestCHSmokeTraceErrorHistogramEnvScope(t *testing.T) {
	st := smokeStore(t)
	ctx := context.Background()
	now := time.Now().UTC()
	tag := fmt.Sprintf("%d", now.UnixNano())
	envA, envB := "prod-a-"+tag, "prod-b-"+tag
	svcCheckout, svcLogin := "checkout-"+tag, "login-api-"+tag

	type sp struct {
		trace, span, parent, svc, env, kind, status, name string
		ago                                                time.Duration
	}
	var seed []sp
	add := func(s sp) { seed = append(seed, s) }
	// env A — error on the entry span (single span trace)
	add(sp{"a1-" + tag, "s1", "", svcCheckout, envA, "server", "error", "POST /app/checkout", 20 * time.Minute})
	// env A — error on a client span, entry span ok
	add(sp{"a2-" + tag, "s1", "", svcLogin, envA, "server", "ok", "POST /app/login/mobile/login", 70 * time.Minute})
	add(sp{"a2-" + tag, "s2", "s1", svcLogin, envA, "client", "error", "GET", 70 * time.Minute})
	// env A — error on an internal span of another service
	add(sp{"a3-" + tag, "s1", "", svcCheckout, envA, "server", "unset", "POST /app/checkout", 150 * time.Minute})
	add(sp{"a3-" + tag, "s2", "s1", svcCheckout, envA, "internal", "error", "persist", 150 * time.Minute})
	// env A — ok trace (must not count)
	add(sp{"a4-" + tag, "s1", "", svcCheckout, envA, "server", "ok", "POST /app/checkout", 30 * time.Minute})
	// env B and no env — error traces that must NOT count for env A
	add(sp{"b1-" + tag, "s1", "", svcCheckout, envB, "server", "error", "POST /app/checkout", 25 * time.Minute})
	add(sp{"n1-" + tag, "s1", "", svcLogin, "", "server", "error", "POST /app/login/mobile/login", 40 * time.Minute})
	for _, s := range seed {
		if err := st.conn.Exec(ctx, `INSERT INTO spans (trace_id, span_id, parent_id, service_name, deploy_env, kind, status_code, name, time, duration)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			s.trace, s.span, s.parent, s.svc, s.env, s.kind, s.status, s.name, now.Add(-s.ago), int64(800_000)); err != nil {
			t.Fatal(err)
		}
	}

	sum := func(ps []SpanMetricPoint) (n float64) {
		for _, p := range ps {
			n += p.Value
		}
		return n
	}
	from, to := now.Add(-3*time.Hour), now
	cases := []struct {
		name      string
		f         TraceFilter
		wantSpans float64
	}{
		{"env only", TraceFilter{Env: envA, HasError: true, From: from, To: to}, 3},
		{"env + service", TraceFilter{Env: envA, Service: svcCheckout, HasError: true, From: from, To: to}, 2},
		{"env + cluster (none on spans)", TraceFilter{Env: envA, Cluster: "missing-" + tag, HasError: true, From: from, To: to}, 0},
		{"other env", TraceFilter{Env: envB, HasError: true, From: from, To: to}, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			lf := tc.f
			lf.Limit = 50
			rows, _, _, err := st.GetTraces(ctx, lf)
			if err != nil {
				t.Fatalf("list: %v", err)
			}
			listErr := 0
			for _, r := range rows {
				if r.HasError {
					listErr++
				}
			}
			for _, step := range []int{30, 60, 300} {
				h, err := st.TraceErrorHistogram(ctx, tc.f, step, TraceHistStatMean)
				if err != nil {
					t.Fatalf("strip (step %d): %v", step, err)
				}
				got := sum(h.Count)
				t.Logf("step=%d mode=%s source=%s strip=%v list rows=%d (error %d)", h.Step, h.Mode, h.Source, got, len(rows), listErr)
				if listErr > 0 && got == 0 {
					t.Fatalf("list has %d error traces but strip count is 0 (step %d, source %s)", listErr, step, h.Source)
				}
				if got != tc.wantSpans {
					t.Fatalf("strip error spans = %v, want %v (step %d, source %s)", got, tc.wantSpans, step, h.Source)
				}
				if sum(h.Errors) != got {
					t.Fatalf("errors %v != count %v in scope-only mode", sum(h.Errors), got)
				}
			}
		})
	}
}
