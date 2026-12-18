//go:build chsmoke

package chstore

import (
	"context"
	"fmt"
	"testing"
	"time"
)

// TestCHSmokeDatabasesRound2Trends — 2026-12-18 (Databases tur 2, madde 6):
// liste trendi GERÇEK ClickHouse'ta pencere adımıyla yeniden gruplanır.
// 24 sa pencere → 30 dk adım; 5 dk kovalara dağılmış 120 span 30 dk
// kovalarda toplanır, toplam korunur, nokta sayısı ≤ 61, zarf adımı taşır.
func TestCHSmokeDatabasesRound2Trends(t *testing.T) {
	st := smokeStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	stamp := time.Now().UnixNano()
	system := fmt.Sprintf("smoke-db2-%d", stamp)
	inst := fmt.Sprintf("orders-db-%d", stamp)
	svc := fmt.Sprintf("orders-api-%d", stamp)
	// 30 dk kovanın başı; 120 span 60 sn arayla → iki 30 dk kova, 5 dk'da 24 kova.
	base := time.Now().UTC().Add(-6 * time.Hour).Truncate(30 * time.Minute)
	q := fmt.Sprintf(`INSERT INTO spans (trace_id, span_id, name, service_name, kind, time, duration, status_code,
		db_system, db_statement, peer_service, attr_keys, attr_values, sample_weight)
		SELECT concat('%[1]s', toString(number)), concat('%[1]s', toString(number)), 'SELECT', '%[1]s', 'client',
		       toDateTime64(%[2]d + number * 30, 9, 'UTC'), 1000000, if(number %% 10 = 0, 'error', 'ok'),
		       '%[3]s', 'SELECT 1', '%[4]s', ['db.name'], ['orders'], 1
		FROM numbers(120)`, svc, base.Unix(), system, inst)
	if err := st.conn.Exec(ctx, q); err != nil {
		t.Fatalf("tohum: %v", err)
	}

	to := time.Now().UTC()
	from := to.Add(-24 * time.Hour)
	res, err := st.GetDBTrends(ctx, from, to)
	if err != nil {
		t.Fatalf("GetDBTrends: %v", err)
	}
	if res.BucketSec != 1800 || res.Capped {
		t.Fatalf("zarf: bucketSec=%d capped=%v (1800, false beklendi)", res.BucketSec, res.Capped)
	}
	var got *DBTrend
	for i := range res.Trends {
		if res.Trends[i].DbSystem == system {
			got = &res.Trends[i]
		}
	}
	if got == nil {
		t.Fatal("tohumlanan DB'nin trendi yok")
	}
	if len(got.Points) != 2 || got.BucketSec != 1800 {
		t.Fatalf("2 nokta (30 dk kova) beklendi: %+v", got.Points)
	}
	total := 0.0
	for _, p := range got.Points {
		if (p.T/1e9)%1800 != 0 {
			t.Errorf("kova başı adıma hizalı değil: %d", p.T/1e9)
		}
		total += p.Rps * 1800
		if p.ErrorRate < 9.9 || p.ErrorRate > 10.1 {
			t.Errorf("hata oranı %%10 beklendi: %v", p.ErrorRate)
		}
	}
	if total < 119.5 || total > 120.5 {
		t.Errorf("toplam çağrı 120 beklendi, %v", total)
	}
	if got.Points[0].T/1e9 != base.Unix() {
		t.Errorf("ilk kova %d, beklenen %d", got.Points[0].T/1e9, base.Unix())
	}
}

// TestCHSmokeDatabasesRound2TrendCurrent5m — inceleme (2026-12-18): 7 g
// pencerede (3 sa adım) sağlık çipi son TAM 5 dk kovadan okunur. Tohum:
// 2 sa önce 100 hatasız span, 15 dk önce 10 span (hepsi hata). Seri noktası
// 3 sa'lik kovada hatayı seyreltir; Cur* %100 hata ve 5 dk kovasını söyler.
func TestCHSmokeDatabasesRound2TrendCurrent5m(t *testing.T) {
	st := smokeStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	stamp := time.Now().UnixNano()
	system := fmt.Sprintf("smoke-db2cur-%d", stamp)
	inst := fmt.Sprintf("orders-db-%d", stamp)
	svc := fmt.Sprintf("orders-api-%d", stamp)
	now := time.Now().UTC()
	oldAt := now.Add(-2 * time.Hour).Truncate(5 * time.Minute)
	newAt := now.Add(-15 * time.Minute).Truncate(5 * time.Minute)
	ins := func(at time.Time, n int, status string, tag string) {
		q := fmt.Sprintf(`INSERT INTO spans (trace_id, span_id, name, service_name, kind, time, duration, status_code,
			db_system, db_statement, peer_service, attr_keys, attr_values, sample_weight)
			SELECT concat('%[1]s%[6]s', toString(number)), concat('%[1]s%[6]s', toString(number)), 'SELECT', '%[1]s', 'client',
			       toDateTime64(%[2]d + number, 9, 'UTC'), 1000000, '%[5]s',
			       '%[3]s', 'SELECT 1', '%[4]s', ['db.name'], ['orders'], 1
			FROM numbers(%[7]d)`, svc, at.Unix(), system, inst, status, tag, n)
		if err := st.conn.Exec(ctx, q); err != nil {
			t.Fatalf("tohum: %v", err)
		}
	}
	ins(oldAt, 100, "ok", "a")
	ins(newAt, 10, "error", "b")

	res, err := st.GetDBTrends(ctx, now.Add(-7*24*time.Hour), now)
	if err != nil {
		t.Fatalf("GetDBTrends: %v", err)
	}
	if res.BucketSec != 10800 {
		t.Fatalf("7 g adımı 10800 beklendi: %d", res.BucketSec)
	}
	var got *DBTrend
	for i := range res.Trends {
		if res.Trends[i].DbSystem == system {
			got = &res.Trends[i]
		}
	}
	if got == nil {
		t.Fatal("tohumlanan DB'nin trendi yok")
	}
	if got.CurErrorRate < 99.9 || got.CurBucketSec != 300 || got.CurFromPartial {
		t.Fatalf("çip son TAM 5 dk kovadan okunmalı: curErr=%v curBucketSec=%d partial=%v", got.CurErrorRate, got.CurBucketSec, got.CurFromPartial)
	}
	if r := got.CurRps * 300; r < 9.5 || r > 10.5 {
		t.Errorf("son 5 dk kova 10 çağrı beklendi: %v", r)
	}
}

// TestCHSmokeDBDetailTrendAvgP50 — 2026-12-18 (detay grafikleri): süre
// grafiğinin Avg ve P50'si P99 ile AYNI okumadan gelir, gerçek ClickHouse'ta
// iki tabloda da (1m + 5m). Tohum: bir dakikada 10 span, süreler 1..10 ms →
// Avg 5.5 ms, P50 ≈ 5–6 ms, P99 ≈ 10 ms; çağrısız dakikalar yükte YOK.
func TestCHSmokeDBDetailTrendAvgP50(t *testing.T) {
	st := smokeStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	stamp := time.Now().UnixNano()
	system := fmt.Sprintf("smoke-dbdur-%d", stamp)
	inst := fmt.Sprintf("orders-db-%d", stamp)
	svc := fmt.Sprintf("orders-api-%d", stamp)
	at := time.Now().UTC().Add(-40 * time.Minute).Truncate(5 * time.Minute)
	q := fmt.Sprintf(`INSERT INTO spans (trace_id, span_id, name, service_name, kind, time, duration, status_code,
		db_system, db_statement, peer_service, attr_keys, attr_values, sample_weight)
		SELECT concat('%[1]s', toString(number)), concat('%[1]s', toString(number)), 'SELECT', '%[1]s', 'client',
		       toDateTime64(%[2]d + number, 9, 'UTC'), (number + 1) * 1000000, 'ok',
		       '%[3]s', 'SELECT 1', '%[4]s', ['db.name'], ['orders'], 1
		FROM numbers(10)`, svc, at.Unix(), system, inst)
	if err := st.conn.Exec(ctx, q); err != nil {
		t.Fatalf("tohum: %v", err)
	}
	to := time.Now().UTC()
	from := to.Add(-time.Hour)
	for _, g := range []DBTrendGrain{{Table: "db_summary_1m", BucketSec: 60}, {Table: "db_summary_5m", BucketSec: 300}} {
		got, err := st.GetDBDetailTrend(ctx, g, system, inst, "orders", from, to)
		if err != nil {
			t.Fatalf("%s: %v", g.Table, err)
		}
		if len(got.Points) != 1 {
			t.Fatalf("%s: tek dolu kova beklendi (boş kova yükte yok): %+v", g.Table, got.Points)
		}
		p := got.Points[0]
		if p.AvgMs < 5.49 || p.AvgMs > 5.51 {
			t.Errorf("%s: Avg 5.5 ms beklendi: %v", g.Table, p.AvgMs)
		}
		if p.P50Ms < 4.5 || p.P50Ms > 6.5 {
			t.Errorf("%s: P50 ≈ 5.5 ms beklendi: %v", g.Table, p.P50Ms)
		}
		if p.P99Ms < 9 || p.P99Ms > 10.5 || p.P50Ms >= p.P99Ms || p.AvgMs >= p.P99Ms {
			t.Errorf("%s: P99 ≈ 10 ms ve Avg/P50'den büyük beklendi: %+v", g.Table, p)
		}
	}
}
