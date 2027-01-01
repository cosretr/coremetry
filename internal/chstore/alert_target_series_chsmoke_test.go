//go:build chsmoke

package chstore

import (
	"context"
	"fmt"
	"math"
	"testing"
	"time"
)

// TestCHSmokeTargetSeries — dizinin son noktası canlı pencere okumasıyla (Route /
// StatementWindowStats) aynı sayıdır; hiç çağrı olmayan pencere boşluktur; 7 ve 14
// günlük okuma özet tablodan kalır.
func TestCHSmokeTargetSeries(t *testing.T) {
	st := smokeStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	tag := fmt.Sprintf("smoke-series-%d", time.Now().UnixNano())
	now := time.Now().UTC()
	// Son 20 dakikada dakikada 10 istek, 2'si hatalı, süre 100..1000 ms.
	q := fmt.Sprintf(`INSERT INTO spans (trace_id, span_id, name, service_name, kind, time, duration, status_code, http_route, db_system, db_statement, attr_keys, attr_values)
		SELECT lower(hex(MD5(toString(number)))), toString(number), 'GET /a', '%[1]s', 'server', toDateTime64(%[2]d - 60 * intDiv(number, 10), 9, 'UTC'), (1 + number %% 10) * 100000000,
		       if(number %% 10 < 2, 'error', 'ok'), '/a', 'oracle', concat('SELECT 1 FROM ', '%[1]s'), ['db.name'], ['DB1']
		FROM numbers(200)`, tag, now.Unix()-30)
	if err := st.conn.Exec(ctx, q); err != nil {
		t.Fatalf("tohum: %v", err)
	}
	route := RuleTarget{Kind: RuleTargetHTTPRoute, Service: tag, Route: "/a"}
	live, err := st.RouteWindowStats(ctx, route, 5*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	to := time.Now().UTC().Truncate(time.Minute)
	last := func(metric string) AlertMetricPoint {
		t.Helper()
		pts, err := st.RouteMetricSeries(ctx, route, metric, 300, 60, to.Add(-time.Hour), to)
		if err != nil || len(pts) != 60 {
			t.Fatalf("%s: %d nokta %v", metric, len(pts), err)
		}
		if pts[0].V != nil || *pts[0].N != 0 {
			t.Errorf("%s: çağrı yokken değer: %+v", metric, pts[0])
		}
		return pts[len(pts)-1]
	}
	near := func(name string, got *float64, want, tol float64) {
		t.Helper()
		if got == nil || math.Abs(*got-want) > tol*want {
			t.Errorf("%s: %v, beklenen %v", name, got, want)
		}
	}
	near("hata oranı", last("http_route_error_rate").V, 20, 0.01)
	near("p95", last("http_route_p95_ms").V, live.P95Ms, 0.1)
	near("hız", last("http_route_rate").V, 50.0/300, 0.01)

	var hash uint64
	if err := st.conn.QueryRow(ctx, `SELECT any(db_stmt_hash) FROM spans WHERE service_name = ? AND time > now() - INTERVAL 1 HOUR LIMIT 1`, tag).Scan(&hash); err != nil || hash == 0 {
		t.Fatalf("hash %d %v", hash, err)
	}
	stmt := RuleTarget{Kind: RuleTargetDBStatement, StmtHash: fmt.Sprint(hash), DBSystem: "oracle", DBName: "DB1"}
	sl, err := st.StatementWindowStats(ctx, stmt, 5*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	f5 := time.Now().UTC().Truncate(5 * time.Minute)
	sp, err := st.StatementMetricSeries(ctx, stmt, "db_stmt_p95_ms", 300, f5.Add(-time.Hour), f5.Add(5*time.Minute))
	if err != nil || len(sp) != 13 {
		t.Fatalf("ifade: %d %v", len(sp), err)
	}
	near("ifade p95", sp[12].V, sl.P95Ms, 0.1)
	if int(*sp[12].N) != int(sl.Count) {
		t.Errorf("ifade çağrı: %v, canlı %v", *sp[12].N, sl.Count)
	}

	if b, err := st.IngestBuckets(ctx, time.Now().Add(-330*time.Second), time.Now()); err != nil || len(b) == 0 {
		t.Errorf("alım kovası: %v %v", b, err)
	}
	// 14 gün: nokta sayısı dolgu dahil tam, LIMIT kesmiyor.
	wide := now.Truncate(5 * time.Minute)
	if pts, err := st.RouteMetricSeries(ctx, route, "http_route_p95_ms", 300, 300, wide.Add(-14*24*time.Hour), wide); err != nil || len(pts) != 14*288 {
		t.Errorf("14 gün: %d %v", len(pts), err)
	}
	r := AlertRule{Service: tag, Metric: TraceMetricErrorCount, Comparator: ">", Threshold: 1, WindowSec: 300, Severity: "warning", Target: &RuleTarget{Kind: RuleTargetTraceQuery, Service: tag}}
	if pts, err := st.TraceRulePoints(ctx, r, to.Add(-7*24*time.Hour), to, TraceRulePreviewLimits); err != nil || len(pts) != 7*1440 {
		t.Errorf("süzgeçsiz trace, 7 gün: %d %v", len(pts), err)
	}
}
