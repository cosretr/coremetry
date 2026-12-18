//go:build chsmoke

package chstore

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"testing"
	"time"
)

// TestCHSmokeTraceOpPick — operator-reported 2026-12-18: "selecting an
// operation from the picker sometimes returns nothing, a `name = …` chip
// works". On real ClickHouse: (1) the picker's chip key `operation` and the
// hand-built `name` chip answer identically on every /traces read (list,
// count, strip) for a NON-root span, with / without service, Root, Errors,
// env and sort; (2) the picker lists RAW span names (edge whitespace kept),
// so the page must send the picked value verbatim — a trimmed value finds
// nothing; (3) the picker is not window-scoped (by design today): it can
// offer an operation with no spans in the selected window; (4) with the
// page's window (the /traces Operation slot) it no longer does.
func TestCHSmokeTraceOpPick(t *testing.T) {
	st := smokeStore(t)
	ctx := context.Background()
	now := time.Now().UTC()
	tag := fmt.Sprintf("smoke-oppick-%d", now.UnixNano())
	gw, la, co := "gateway-"+tag, "login-api-"+tag, "checkout-"+tag
	const op = "POST /app/login/mobile/login"
	at := now.Add(-30 * time.Minute)
	ins := func(trace, span, parent, svc, name, kind, status string, ts time.Time) {
		t.Helper()
		if err := st.conn.Exec(ctx, `INSERT INTO spans (trace_id, span_id, parent_id, service_name, name, kind, time, duration, status_code, deploy_env, res_keys, res_values)
			VALUES (?, ?, ?, ?, ?, ?, ?, 72000000, ?, 'prod-a', ['deployment.environment', 'k8s.cluster.name'], ['prod-a', 'c1'])`,
			trace, span, parent, svc, name, kind, ts, status); err != nil {
			t.Fatal(err)
		}
	}
	// Five traces rooted in the gateway; the login-api span is NOT the root.
	for i := 0; i < 5; i++ {
		tid := fmt.Sprintf("%s-gw-%d", tag, i)
		ts := at.Add(time.Duration(i) * time.Second)
		status := "ok"
		if i == 0 {
			status = "error"
		}
		ins(tid, "a", "", gw, "POST /gw/login", "server", "ok", ts)
		ins(tid, "b", "a", gw, "POST", "client", "ok", ts)
		ins(tid, "c", "b", la, op, "server", status, ts)
		ins(tid, "d", "c", la, "SELECT users", "client", "ok", ts)
	}
	ins(tag+"-root", "a", "", la, op, "server", "ok", at)      // the span IS the root
	ins(tag+"-other", "a", "", co, op, "server", "ok", at)     // same name, other service
	ins(tag+"-ws", "a", "", la, op+"/ws ", "server", "ok", at) // trailing whitespace in the raw name
	ins(tag+"-old", "a", "", la, "GET /old/report", "server", "ok", now.Add(-48*time.Hour))

	from, to := now.Add(-3*time.Hour), now
	mine := func(rows []TraceRow) string {
		ids := []string{}
		for _, r := range rows {
			if strings.HasPrefix(r.TraceID, tag) {
				ids = append(ids, r.TraceID)
			}
		}
		sort.Strings(ids)
		return strings.Join(ids, ",")
	}
	list := func(f TraceFilter) string {
		t.Helper()
		rows, _, _, err := st.GetTraces(ctx, f)
		if err != nil {
			t.Fatalf("GetTraces %+v: %v", f, err)
		}
		return mine(rows)
	}
	chip := func(key, v string) []FilterExpr { return []FilterExpr{{Key: key, Op: "=", Values: []string{v}}} }

	// (1) Parity: operation chip == name chip.
	for _, svc := range []string{"", la} {
		for _, root := range []bool{false, true} {
			for _, errs := range []bool{false, true} {
				for _, env := range []string{"", "prod-a"} {
					for _, srt := range []string{"", "duration"} {
						base := TraceFilter{Service: svc, From: from, To: to, RootOnly: root, HasError: errs, Env: env, Sort: srt, Limit: 50, CountMode: "skip"}
						fn, fo := base, base
						fn.Filters, fo.Filters = chip("name", op), chip("operation", op)
						gotN, gotO := list(fn), list(fo)
						if gotN != gotO {
							t.Errorf("svc=%q root=%v errs=%v env=%q sort=%q: name chip [%s] != operation chip [%s]", svc, root, errs, env, srt, gotN, gotO)
						}
						if !root && !errs && gotO == "" {
							t.Errorf("svc=%q env=%q sort=%q: operation chip found nothing for a non-root span", svc, env, srt)
						}
						cn, errN := st.CountTracesCapped(ctx, fn)
						co, errO := st.CountTracesCapped(ctx, fo)
						if errN != nil || errO != nil || cn != co {
							t.Errorf("count svc=%q root=%v errs=%v env=%q: name %+v (%v) != operation %+v (%v)", svc, root, errs, env, cn, errN, co, errO)
						}
					}
				}
			}
		}
	}
	if got, want := list(TraceFilter{Service: la, From: from, To: to, Limit: 50, Filters: chip("operation", op)}), 6; strings.Count(got, ",")+1 != want {
		t.Errorf("service + operation: want %d traces (5 non-root + 1 root), got [%s]", want, got)
	}
	// Strip (metric-batch) as the page sends it: the chip + service.name.
	strip := func(key, svc string) float64 {
		t.Helper()
		fs := chip(key, op)
		if svc != "" {
			fs = append(fs, FilterExpr{Key: "service.name", Op: "=", Values: []string{svc}})
		}
		res, err := st.QuerySpanMetricMultiResult(ctx, SpanMetricBatchFilter{Filters: fs, From: from, To: to, StepSeconds: 120,
			Aggs: []SpanMetricAggSpec{{Name: "count", Aggregation: "count"}}})
		if err != nil {
			t.Fatalf("strip %s: %v", key, err)
		}
		var sum float64
		for _, s := range res.Series["count"] {
			for _, p := range s.Points {
				sum += p.Value
			}
		}
		return sum
	}
	for _, svc := range []string{"", la} {
		if n, o := strip("name", svc), strip("operation", svc); n != o || o == 0 {
			t.Errorf("strip svc=%q: name %v, operation %v", svc, n, o)
		}
	}

	// (2) The picker returns the raw name; only the verbatim value matches.
	names, _, err := st.ListOperationNames(ctx, la, "/ws", 10, 0)
	if err != nil || len(names) != 1 || names[0] != op+"/ws " {
		t.Fatalf("picker must list the raw name: %q err=%v", names, err)
	}
	if got := list(TraceFilter{Service: la, From: from, To: to, Limit: 50, Filters: chip("operation", names[0])}); got != tag+"-ws" {
		t.Errorf("verbatim pick: got [%s]", got)
	}
	if got := list(TraceFilter{Service: la, From: from, To: to, Limit: 50, Filters: chip("operation", strings.TrimSpace(names[0]))}); got != "" {
		t.Errorf("trimmed pick is expected to miss (exact match): got [%s]", got)
	}

	// (3) Un-windowed (shared OperationPicker, palette) the picker still
	// lists every operation the MV holds, including one outside the window.
	old, _, err := st.ListOperationNames(ctx, la, "/old/report", 10, 0)
	if err != nil || len(old) != 1 {
		t.Fatalf("picker lists an operation outside the window: %q err=%v", old, err)
	}
	if got := list(TraceFilter{Service: la, From: from, To: to, Limit: 50, Filters: chip("operation", old[0])}); got != "" {
		t.Errorf("out-of-window operation must list nothing in a 3h window: [%s]", got)
	}

	// (4) Windowed: only operations that ran in the last 3 h; an empty
	// windowed read stays empty (no raw-spans fallback) because the MV does
	// hold the service outside the window.
	win, total, err := st.ListOperationNamesInWindow(ctx, la, "", from, to, 50, 0)
	if err != nil {
		t.Fatalf("windowed picker: %v", err)
	}
	got := strings.Join(win, "|")
	for _, want := range []string{op, op + "/ws ", "SELECT users"} {
		if !strings.Contains("|"+got+"|", "|"+want+"|") {
			t.Errorf("windowed picker must list in-window %q: [%s]", want, got)
		}
	}
	if strings.Contains(got, "/old/report") || total != len(win) {
		t.Errorf("windowed picker must drop the 48 h old operation: [%s] total=%d", got, total)
	}
	none, total, err := st.ListOperationNamesInWindow(ctx, la, "/old/report", from, to, 10, 0)
	if err != nil || len(none) != 0 || total != 0 {
		t.Errorf("windowed search for an out-of-window operation must be empty: %q total=%d err=%v", none, total, err)
	}
	// A window that starts mid-bucket, AFTER the span but inside its 5-minute
	// bucket, still sees that bucket (lower bound widened to the bucket start).
	mid := at.Add(time.Second)
	if mid.Truncate(5 * time.Minute).Equal(at.Truncate(5 * time.Minute)) {
		if names, _, err := st.ListOperationNamesInWindow(ctx, co, "", mid, to, 10, 0); err != nil || len(names) != 1 || names[0] != op {
			t.Errorf("mid-bucket window start: %q err=%v", names, err)
		}
	}
}
