//go:build chsmoke

package chstore

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"
)

// db_summary_10s_chsmoke_test.go — v0.10.2672. db_summary_10s GERÇEK
// ClickHouse'ta: MV kurulur ve dolar, okuyucu 10 sn seriyi döndürür (hız =
// kova çağrısı / 10), 1m ve 10s toplamları aynı, kapsama probu → seçici
// (ilk kovadan önce başlayan pencere 10s okumaz; sonrası 10s), EXPLAIN
// indexes=1 birincil anahtarı db_system ile kullanır.
func TestCHSmokeDBSummary10s(t *testing.T) {
	st := smokeStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	stamp := time.Now().UnixNano()
	system := fmt.Sprintf("smoke-db10-%d", stamp)
	inst := fmt.Sprintf("orders-db-%d", stamp)
	svc := fmt.Sprintf("billing-api-%d", stamp)
	base := time.Now().UTC().Add(-20 * time.Minute).Truncate(time.Minute)

	// 60 span, 2 sn arayla (2 dakika): her 10 sn kovaya 5 span; her 6. hatalı.
	if err := st.conn.Exec(ctx, fmt.Sprintf(`INSERT INTO spans (trace_id, span_id, name, service_name, kind, time, duration,
		status_code, db_system, peer_service, attr_keys, attr_values)
		SELECT concat('%[1]s', toString(number)), concat('%[1]s', toString(number)), 'SELECT', '%[1]s', 'client',
		       toDateTime64(%[2]d + number * 2, 9, 'UTC'), (number + 1) * 1000000, if(number %% 6 = 0, 'error', 'ok'),
		       '%[3]s', '%[4]s', ['db.name'], ['orders']
		FROM numbers(60)`, svc, base.Unix(), system, inst)); err != nil {
		t.Fatalf("tohum: %v", err)
	}

	from, to := base.Add(-time.Minute), base.Add(5*time.Minute)
	g10 := dbTrendGrainOf(dbTrendTable10s)
	var tr *DBDetailTrend
	var err error
	for i := 0; i < 20; i++ {
		if tr, err = st.GetDBDetailTrend(ctx, g10, system, inst, "orders", from, to); err != nil {
			t.Fatalf("10s trend: %v", err)
		}
		if len(tr.Points) >= 12 {
			break
		}
		time.Sleep(200 * time.Millisecond)
	}
	if tr.Source != "db_summary_10s" || tr.BucketSec != 10 || len(tr.Points) != 12 {
		t.Fatalf("10s seri: kaynak %s, kova %d, %d nokta (12 beklenir)", tr.Source, tr.BucketSec, len(tr.Points))
	}
	var calls float64
	for i, p := range tr.Points {
		if want := base.Add(time.Duration(i*10) * time.Second).UnixNano(); p.T != want {
			t.Errorf("nokta %d zamanı %d, beklenen %d (10 sn ızgara)", i, p.T, want)
		}
		if p.Rps != 0.5 { // 5 span / 10 sn
			t.Errorf("nokta %d hız %v, 0.5 beklenir", i, p.Rps)
		}
		if p.P99Ms <= 0 || p.AvgMs <= 0 || p.P50Ms <= 0 || p.P50Ms > p.P99Ms {
			t.Errorf("nokta %d süre: %+v", i, p)
		}
		calls += p.Rps * 10
	}
	fine, err := st.GetDBDetailTrend(ctx, dbTrendGrainOf(dbTrendTableFine), system, inst, "orders", from, to)
	if err != nil || len(fine.Points) != 2 {
		t.Fatalf("1m seri: %v %+v", err, fine)
	}
	if fc := fine.Points[0].Rps*60 + fine.Points[1].Rps*60; fc != calls || calls != 60 {
		t.Errorf("toplam çağrı 10s %v vs 1m %v (60 beklenir)", calls, fc)
	}

	// EXPLAIN: tek DB okuması birincil anahtarı kullanır.
	nameSQL, nameArgs := dbDetailNameFilter("db_name", "orders")
	args := append([]any{system, inst}, nameArgs...)
	args = append(args, from, to)
	r, err := st.conn.Query(ctx, "EXPLAIN indexes = 1 "+dbDetailTrendSQL(dbTrendTable10s, nameSQL), args...)
	if err != nil {
		t.Fatalf("EXPLAIN: %v", err)
	}
	var plan []string
	for r.Next() {
		var ln string
		if err := r.Scan(&ln); err != nil {
			t.Fatal(err)
		}
		plan = append(plan, ln)
	}
	r.Close()
	p := strings.Join(plan, "\n")
	if !strings.Contains(p, "PrimaryKey") || !strings.Contains(p, "db_system") {
		t.Errorf("10s okuması birincil anahtarı db_system ile kullanmıyor:\n%s", p)
	}
	t.Logf("db_summary_10s okuması EXPLAIN:\n%s", p)

	// Kapsama → seçici: ilk kovadan önce başlayan pencere 10s okumaz; sonrası
	// (≤ 1 sa, canlı) 10s okur.
	var first time.Time
	var n uint64
	if err := st.conn.QueryRow(ctx, "SELECT min(time_bucket), count() FROM db_summary_10s").Scan(&first, &n); err != nil || n == 0 {
		t.Fatalf("10s probu: %v n=%d", err, n)
	}
	if g := st.DBDetailTrendGrain(ctx, first.Add(-time.Hour), first); g.Table == dbTrendTable10s {
		t.Errorf("ilk kovadan önceki pencere 10s okudu: %+v", g)
	}
	// Paylaşılan duman veritabanında ilk kova eski bir koşudan olabilir: o
	// zaman canlı pencere şimdiye göre kurulur (her iki hâlde kapsanır).
	cf := first.Add(10 * time.Second)
	if time.Since(first) > 23*time.Hour {
		cf = time.Now().Add(-30 * time.Minute)
	}
	if g := st.DBDetailTrendGrain(ctx, cf, cf.Add(30*time.Minute)); g.Table != dbTrendTable10s || g.BucketSec != 10 {
		t.Errorf("kapsanan 30 dk canlı pencere 10s okumalı: %+v", g)
	}
	// Uzun pencere 10s okumaz (≤ 1 sa kuralı).
	if g := st.DBDetailTrendGrain(ctx, cf, cf.Add(2*time.Hour)); g.Table == dbTrendTable10s {
		t.Errorf("2 sa pencere 10s okudu: %+v", g)
	}
}
