//go:build chsmoke

package chstore

import (
	"context"
	"fmt"
	"testing"
	"time"
)

// dbstmt_trend_10s_chsmoke_test.go — GERÇEK ClickHouse'ta: ifade trendi 10 sn
// ikizinden okunur, toplam 1m ile aynıdır, seyrek ifade 3 saatte 1 dk'ya
// döner; /endpoint detayının 10 sn dilimleri satırın çağrı sayısını tutar.
func TestCHSmokeDBStmtSummary10s(t *testing.T) {
	st := smokeStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	stamp := time.Now().UnixNano()
	sql := fmt.Sprintf("SELECT a FROM smoke_%d WHERE id = ?", stamp)
	base := time.Now().UTC().Add(-20 * time.Minute).Truncate(time.Minute)
	if err := st.conn.Exec(ctx, fmt.Sprintf(`INSERT INTO spans (trace_id, span_id, name, service_name, kind, time, duration,
		status_code, db_system, db_statement, attr_keys, attr_values)
		SELECT concat('st%[1]d', toString(number)), concat('st%[1]d', toString(number)), 'SELECT', 'billing-api', 'client',
		       toDateTime64(%[2]d + number * 2, 9, 'UTC'), (number + 1) * 1000000, if(number %% 6 = 0, 'error', 'ok'),
		       'postgresql', '%[3]s', ['db.name'], ['orders'] FROM numbers(60)`, stamp, base.Unix(), sql)); err != nil {
		t.Fatalf("tohum: %v", err)
	}
	var hash uint64
	if err := st.conn.QueryRow(ctx, "SELECT any(db_stmt_hash) FROM spans WHERE db_statement = ? AND time >= ?", sql, base).Scan(&hash); err != nil || hash == 0 {
		t.Fatalf("ifade kimliği: %v %d", err, hash)
	}
	ten := DBStmtTrendGrain{Table: dbStmtTrendTable10s, GrainSec: 10, BucketSec: 10}
	q := DBStmtDetailQuery{Hash: hash, From: base.Add(-time.Minute), To: base.Add(5 * time.Minute)}
	var pts []DBStmtTrendPoint
	for i := 0; i < 20 && len(pts) < 12; i++ {
		var used DBStmtTrendGrain
		var err error
		if pts, used, err = st.GetDBStmtTrend(ctx, q, ten); err != nil || used != ten {
			t.Fatalf("10s trend: %v %+v", err, used)
		}
		time.Sleep(200 * time.Millisecond)
	}
	var calls, errs uint64
	for i, p := range pts {
		if want := base.Add(time.Duration(i*10) * time.Second).UnixNano(); p.TsNs != want || p.Calls != 5 || p.P95Ms <= 0 {
			t.Errorf("nokta %d: %+v (zaman %d, 5 çağrı beklenir)", i, p, want)
		}
		calls, errs = calls+p.Calls, errs+p.Errors
	}
	sum, err := st.GetDBStmtSummaryGrain(ctx, q, ten)
	if err != nil || sum == nil || sum.Calls != calls || sum.Errors != errs || calls != 60 {
		t.Fatalf("özet %+v, trend toplamı %d / %d (60 beklenir): %v", sum, calls, errs, err)
	}
	// Seyreklik kuralı, 1m tablo pencereyi kapsıyorsa (paylaşılan veritabanı).
	q.From, q.To = base.Add(-time.Hour), base.Add(20*time.Minute)
	pts, used, err := st.GetDBStmtTrend(ctx, q, ten)
	if err != nil {
		t.Fatal(err)
	}
	want := ten
	if st.sourceCovers(ctx, priorSrcDBStmtSummary1m, q.From.Truncate(time.Minute)) {
		want = DBStmtTrendGrain{Table: dbStmtTrendTableFine, GrainSec: 60, BucketSec: 60}
	}
	if used != want || len(pts) == 0 {
		t.Errorf("60 çağrılı ifade 80 dk'da %+v ile okunmalı, %+v (%d nokta)", want, used, len(pts))
	}
}

func TestCHSmokeEndpointDetailGrid(t *testing.T) {
	st := smokeStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	svc := fmt.Sprintf("smoke-ep-%d", time.Now().UnixNano())
	base := time.Now().UTC().Add(-20 * time.Minute).Truncate(time.Minute)
	seed := func(route string, perSec int) {
		if err := st.conn.Exec(ctx, fmt.Sprintf(`INSERT INTO spans (trace_id, span_id, name, service_name, kind, time, duration,
			status_code, http_method, http_route, http_status)
			SELECT concat('%[1]s%[2]s', toString(number)), toString(number), 'GET', '%[1]s', 'server',
			       toDateTime64(%[3]d + intDiv(number, %[4]d), 9, 'UTC'), 5000000, 'ok', 'GET', '%[2]s', 200
			FROM numbers(%[4]d * 600)`, svc, route, base.Unix(), perSec)); err != nil {
			t.Fatalf("tohum %s: %v", route, err)
		}
	}
	seed("/dense", 6)
	seed("/sparse", 1)
	for _, c := range []struct {
		route string
		step  float64
		calls uint64
	}{{"/dense", 10, 3600}, {"/sparse", 0, 600}} {
		var r EndpointRow
		for i := 0; i < 20 && r.Calls != c.calls; i++ {
			rows, err := st.GetEndpoints(ctx, EndpointsQuery{From: base, To: base.Add(10 * time.Minute), Limit: 5, Detail: true,
				Service: svc, OnlyServices: []string{svc}, OnlyPaths: []string{c.route}})
			if err != nil {
				t.Fatal(err)
			}
			if len(rows) == 1 {
				r = rows[0]
			}
			time.Sleep(200 * time.Millisecond)
		}
		var sum float64
		for _, v := range r.Sparkline {
			sum += v
		}
		if r.Calls != c.calls || sum != float64(c.calls) || r.Http2xx != c.calls {
			t.Errorf("%s: çağrı %d, dilim toplamı %v, 2xx %d (%d beklenir)", c.route, r.Calls, sum, r.Http2xx, c.calls)
		}
		if c.step > 0 && (r.SparkStepSec != c.step || len(r.Sparkline) != 60) {
			t.Errorf("%s: adım %v sn, %d dilim (10 sn, 60 beklenir)", c.route, r.SparkStepSec, len(r.Sparkline))
		}
	}
}
