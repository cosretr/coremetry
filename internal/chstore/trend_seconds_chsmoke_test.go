//go:build chsmoke

package chstore

import (
	"context"
	"fmt"
	"testing"
	"time"
)

// trend_seconds_chsmoke_test.go — GERÇEK ClickHouse'ta: ham span'den saniyelik
// seri (servis, endpoint, veritabanı) ve spanmetrics_1s kademesi aynı sayıyı
// verir; seyrek öğe nedenini söyler.
func TestCHSmokeSecondTrend(t *testing.T) {
	st := smokeStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	stamp := time.Now().UnixNano()
	svc, quiet, inst := fmt.Sprintf("sn-shop-%d", stamp), fmt.Sprintf("sn-quiet-%d", stamp), fmt.Sprintf("sn-db-%d", stamp)
	from := time.Now().UTC().Add(-8 * time.Minute).Truncate(time.Minute)
	to := from.Add(5 * time.Minute)
	// 300 sn × 10 server span (100. saniyede hepsi hatalı) + 10 veritabanı span'i.
	seed := func(service string, perSec int) {
		if err := st.conn.Exec(ctx, fmt.Sprintf(`INSERT INTO spans (trace_id, span_id, name, service_name, kind, time, duration,
			status_code, http_route, http_method, db_system, peer_service, attr_keys, attr_values)
			SELECT concat('%[1]s', toString(number)), concat('%[1]s', toString(number)), if(number %% 2 = 0, 'GET /pay', 'SELECT'), '%[1]s',
			       if(number %% 2 = 0, 'server', 'client'), toDateTime64(%[2]d + intDiv(number, %[3]d), 9, 'UTC'), 5000000,
			       if(intDiv(number, %[3]d) = 100, 'error', 'ok'), if(number %% 2 = 0, '/pay', ''), 'GET',
			       if(number %% 2 = 0, '', 'postgresql'), if(number %% 2 = 0, '', '%[4]s'), ['db.name'], ['orders']
			FROM numbers(%[5]d)`, service, from.Unix(), perSec*2, inst, 300*perSec*2)); err != nil {
			t.Fatalf("tohum: %v", err)
		}
	}
	seed(svc, 10)
	seed(quiet, 1)
	for _, c := range []struct {
		name string
		q    SecondTrendQuery
		per  uint64
	}{
		{"servis", SecondTrendQuery{Kind: "service", Service: svc}, 20},
		{"servis giriş", SecondTrendQuery{Kind: "service", Service: svc, EntryOnly: true}, 10},
		{"endpoint", SecondTrendQuery{Kind: "endpoint", Service: svc, Path: "/pay", Method: "GET"}, 10},
		{"veritabanı", SecondTrendQuery{Kind: "db", System: "postgresql", Instance: inst, DBName: "orders"}, 11},
	} {
		c.q.From, c.q.To = from, to
		var out *SecondTrend
		var err error
		for i := 0; i < 20; i++ { // MV / async insert payı
			if out, err = st.GetSecondTrend(ctx, c.q); err != nil {
				t.Fatalf("%s: %v", c.name, err)
			}
			if len(out.Points) == 300 {
				break
			}
			time.Sleep(200 * time.Millisecond)
		}
		if len(out.Points) != 300 {
			t.Fatalf("%s: %d nokta (%s), 300 beklenir", c.name, len(out.Points), out.Reason)
		}
		for i, p := range out.Points {
			wantErr := uint64(0)
			if i == 100 {
				wantErr = c.per
			}
			if p.Sec != from.Unix()+int64(i) || p.Calls != c.per || p.Errors != wantErr {
				t.Fatalf("%s nokta %d: %+v (%d çağrı, %d hata beklenir)", c.name, i, p, c.per, wantErr)
			}
		}
	}
	out, err := st.GetSecondTrend(ctx, SecondTrendQuery{Kind: "service", Service: quiet, From: from, To: to})
	if err != nil || out.Reason != SecondTrendSparse || len(out.Points) != 0 {
		t.Errorf("saniyede 2 çağrılı servis seyrek sayılmalı: %+v %v", out, err)
	}
	// Tablo yolu: 1 sn kademesi aynı sayıyı verir, seyrekse 10 sn'ye döner.
	for service, want := range map[string]int{svc: 1, quiet: 10} {
		res, err := st.ResolveMetricQuery(ctx, MetricResolveQuery{Source: "spanmetrics", Agg: "count", StepSeconds: 1,
			Filters: map[string]string{"service.name": service}, From: from, To: to})
		if err != nil {
			t.Fatal(err)
		}
		if res.Tier == "spans" {
			t.Skip("spanmetrics bu veritabanında pencereyi kapsamıyor")
		}
		if res.StepSeconds != want {
			t.Errorf("%s: adım %d, beklenen %d (kademe %s)", service, res.StepSeconds, want, res.Tier)
		}
	}
}
