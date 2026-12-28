//go:build chsmoke

package chstore

import (
	"context"
	"fmt"
	"math"
	"testing"
	"time"
)

// TestCHSmokeReadsSpanREDGroups — sorgular GERÇEK ClickHouse'ta: tipler,
// sıralama, giriş span'i ayrımı ve büyük filoda süre (log; eşik yok, CI
// makinesinin hızı değişir).
func TestCHSmokeReadsSpanREDGroups(t *testing.T) {
	st := smokeStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	svc := fmt.Sprintf("smoke-redg-%d", time.Now().UnixNano())
	to := time.Now().UTC().Truncate(time.Minute)
	from := to.Add(-10 * time.Minute)
	seed := func(service, name, kind string, n int, ms int, errEvery int) {
		q := fmt.Sprintf(`INSERT INTO spans (trace_id, span_id, name, service_name, kind, http_route, time, duration, status_code)
			SELECT concat('%[1]s%[2]s', toString(number)), concat('%[1]s%[2]s', toString(number)), '%[2]s', '%[1]s', '%[3]s', '%[2]s',
			       toDateTime64(%[4]d + number %% 600, 9, 'UTC'), %[5]d * 1000000, if(%[6]d > 0 AND number %% greatest(%[6]d, 1) = 0, 'error', 'ok')
			FROM numbers(%[7]d)`, service, name, kind, from.Unix(), ms, errEvery, n)
		if err := st.conn.Exec(ctx, q); err != nil {
			t.Fatalf("tohum: %v", err)
		}
	}
	seed(svc, "/busy", "server", 6000, 10, 0)
	seed(svc, "/slow", "server", 600, 900, 0)
	seed(svc, "/failing", "consumer", 1200, 20, 2)
	seed(svc, "SELECT", "client", 60000, 1, 0) // istek değil

	q := SpanREDQuery{Service: svc, By: "operation", From: from, To: to, Step: 60, Limit: 20}
	for rank, first := range map[string]string{"rate": "/busy", "error_rate": "/failing", "p95": "/slow"} {
		q.Rank = rank
		r, err := st.SpanREDGroups(ctx, q)
		if err != nil {
			t.Fatalf("%s: %v", rank, err)
		}
		if len(r.Groups) == 0 || r.Groups[0].Key != first || r.Total.Calls != 7800 || len(r.Times) != 10 {
			t.Fatalf("%s: %+v", rank, r)
		}
		if rank == "p95" && (r.Groups[0].P95Ms[3] == nil || math.Abs(*r.Groups[0].P95Ms[3]-900) > 45) {
			t.Fatalf("p95: %+v", r.Groups[0])
		}
		if rank == "error_rate" && (len(r.Groups) != 1 || math.Abs(*r.Groups[0].ErrorRate[3]-50) > 1) {
			t.Fatalf("hata oranı: %+v", r.Groups)
		}
	}
	q.By, q.Rank = "route", "rate"
	if r, err := st.SpanREDGroups(ctx, q); err != nil || len(r.Groups) != 3 {
		t.Fatalf("route: %+v %v", r, err)
	}
	q.By, q.Service, q.Step = "service", "", 20 // 10 sn'lik özet, bütün servisler
	if r, err := st.SpanREDGroups(ctx, q); err != nil || r.Tier != "10s" || r.Total.P95Ms != nil || len(r.Groups) == 0 {
		t.Fatalf("filo: %+v %v", r, err)
	}

	// Ölçüm: 2.000 servis × 10 operasyon × 60 dk = 1,2 milyon özet satırı.
	big := to.Add(-60 * time.Minute)
	if err := st.conn.Exec(ctx, fmt.Sprintf(`INSERT INTO spanmetrics_1m (service_name, name, kind, status_code, http_route, time_bucket,
		       calls_state, error_state, duration_sum_state, duration_q_state)
		SELECT concat('%s-', toString(number %% 2000)), concat('op-', toString(intDiv(number, 2000) %% 10)), 'server', 'ok', '/r',
		       toDateTime(%d + intDiv(number, 20000) * 60, 'UTC'),
		       countState(), countIfState(number %% 7 = 0), sumState(toInt64(number %% 1000)),
		       quantilesTDigestState(0.5, 0.9, 0.95, 0.99)(toInt64(number %% 1000) * 1000000)
		FROM numbers(1200000) GROUP BY number`, svc, big.Unix())); err != nil {
		t.Fatalf("büyük tohum: %v", err)
	}
	defer func() {
		if err := st.conn.Exec(context.Background(), "ALTER TABLE spanmetrics_1m DELETE WHERE startsWith(service_name, ?)", svc); err != nil {
			t.Logf("temizlik: %v", err)
		}
	}()
	for _, rank := range []string{"rate", "error_rate", "p95"} {
		start := time.Now()
		r, err := st.SpanREDGroups(ctx, SpanREDQuery{By: "service", Rank: rank, From: big, To: to, Step: 60})
		if err != nil {
			t.Fatalf("büyük filo %s: %v", rank, err)
		}
		t.Logf("ÖLÇÜM span-red 1,2M özet satırı, 2000 servis, 1 saat, %s: %s (%d değer)", rank, time.Since(start).Round(time.Millisecond), r.GroupsTotal)
	}
	start := time.Now()
	if _, err := st.SpanREDGroups(ctx, SpanREDQuery{Service: svc + "-7", By: "operation", Rank: "p95", From: big, To: to, Step: 60}); err != nil {
		t.Fatal(err)
	}
	t.Logf("ÖLÇÜM span-red tek servis, 10 operasyon, 1 saat, p95: %s", time.Since(start).Round(time.Millisecond))
}
