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
// sıralama ve giriş span'i ayrımı.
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
}
