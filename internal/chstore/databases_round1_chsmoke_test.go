//go:build chsmoke

package chstore

import (
	"context"
	"fmt"
	"math"
	"testing"
	"time"
)

// TestCHSmokeDatabasesRound1 — 2026-12-18 (Databases tur 1): değişen SQL'ler
// GERÇEK ClickHouse'ta.
//
//   - D1: ifade kataloğu (slow-queries + statements) servis süzgeciyle
//     daralır — MV yolu (≥ 5 dk) ve ham yol (< 5 dk).
//   - D8: liste satırının P50'si dolu, min ≤ P50 ≤ P99 ve 1..100 ms tohumda
//     ortanca ≈ 50 ms (MV ve env ham yolu).
//   - D6: env ham okuması ağırlık 1'de ağırlıksız okumayla aynı, ağırlık 3'te
//     sayaçlar üç katı; üst sınır yarı açık (tam `to` anındaki span dışarıda).
func TestCHSmokeDatabasesRound1(t *testing.T) {
	st := smokeStore(t)
	if !st.hasDBStmtHashCol {
		t.Skip("db_stmt_hash kolonu yok — ifade MV'si kurulmadı")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	stamp := time.Now().UnixNano()
	system := fmt.Sprintf("smoke-db-%d", stamp)
	inst := fmt.Sprintf("orders-db-%d", stamp)
	svcA := fmt.Sprintf("billing-api-%d", stamp)
	svcB := fmt.Sprintf("orders-api-%d", stamp)
	env1 := fmt.Sprintf("smoke-env-w1-%d", stamp)
	env3 := fmt.Sprintf("smoke-env-w3-%d", stamp)
	base := time.Now().UTC().Add(-30 * time.Minute).Truncate(time.Minute)

	// 100 span, süre 1..100 ms, saniyede bir; ağırlık w.
	seed := func(svc, env, stmt string, w float64, offset int) {
		t.Helper()
		q := fmt.Sprintf(`INSERT INTO spans (trace_id, span_id, name, service_name, kind, time, duration, status_code,
			deploy_env, db_system, db_statement, peer_service, attr_keys, attr_values, sample_weight)
			SELECT concat('%[1]s', toString(number + %[2]d)), concat('%[1]s', toString(number + %[2]d)), 'SELECT', '%[1]s', 'client',
			       toDateTime64(%[3]d + number, 9, 'UTC'), (number + 1) * 1000000, 'ok',
			       '%[4]s', '%[5]s', '%[6]s', '%[7]s', ['db.name'], ['orders'], %[8]g
			FROM numbers(100)`, svc, offset, base.Unix(), env, system, stmt, inst, w)
		if err := st.conn.Exec(ctx, q); err != nil {
			t.Fatalf("tohum: %v", err)
		}
	}
	seed(svcA, env1, "SELECT * FROM invoices WHERE id = 1", 1, 0)
	seed(svcB, env3, "SELECT * FROM orders WHERE id = 2", 3, 1000)
	// Yarı açık sınır tanığı: tam `edge` anında tek span (env1, ağırlık 1).
	edge := base.Add(200 * time.Second)
	if err := st.conn.Exec(ctx, fmt.Sprintf(`INSERT INTO spans (trace_id, span_id, name, service_name, kind, time, duration, status_code,
		deploy_env, db_system, db_statement, peer_service, attr_keys, attr_values, sample_weight)
		VALUES ('%[1]s-edge', '%[1]s-edge', 'SELECT', '%[1]s', 'client', toDateTime64(%[2]d, 9, 'UTC'), 1000000, 'ok',
		'%[3]s', '%[4]s', 'SELECT * FROM invoices WHERE id = 9', '%[5]s', ['db.name'], ['orders'], 1)`,
		svcA, edge.Unix(), env1, system, inst)); err != nil {
		t.Fatalf("sınır tohumu: %v", err)
	}

	from, to := base.Add(-time.Hour), time.Now().UTC().Add(time.Minute)

	t.Run("D1 servis süzgeci", func(t *testing.T) {
		for _, w := range []struct {
			name     string
			from, to time.Time
		}{
			{"mv", from, to},
			{"raw", base.Add(-time.Minute), base.Add(3 * time.Minute)}, // < 5 dk → ham yol
		} {
			all, err := st.GetSlowQueriesGlobal(ctx, w.from, w.to, system, "orders", "", 50)
			if err != nil {
				t.Fatalf("%s: tümü: %v", w.name, err)
			}
			if len(all) != 2 {
				t.Fatalf("%s: süzgeçsiz 2 satır beklendi: %+v", w.name, all)
			}
			only, err := st.GetSlowQueriesGlobal(ctx, w.from, w.to, system, "orders", svcA, 50)
			if err != nil {
				t.Fatalf("%s: süzgeçli: %v", w.name, err)
			}
			if len(only) != 1 || only[0].Service != svcA {
				t.Fatalf("%s: servis süzgeci daraltmadı: %+v", w.name, only)
			}
			page, err := st.GetDBStatements(ctx, w.from, w.to, system, "orders", svcB, "", 50, 0, DefaultDBStatementsSort)
			if err != nil {
				t.Fatalf("%s: statements: %v", w.name, err)
			}
			if len(page.Rows) != 1 || page.Rows[0].Service != svcB {
				t.Fatalf("%s: statements servis süzgeci daraltmadı: %+v", w.name, page.Rows)
			}
		}
	})

	pick := func(rows []DBInstance) *DBInstance {
		for i := range rows {
			if rows[i].System == system && rows[i].Instance == inst {
				return &rows[i]
			}
		}
		return nil
	}
	near := func(a, b, tol float64) bool { return math.Abs(a-b) <= tol*math.Max(math.Abs(b), 1) }

	t.Run("D8 P50", func(t *testing.T) {
		ov, err := st.GetDatabases(ctx, DatabasesQuery{From: from, To: to})
		if err != nil {
			t.Fatalf("mv: %v", err)
		}
		r := pick(ov.Rows)
		if r == nil {
			t.Fatal("mv: satır yok")
		}
		if r.P50Ms < 1 || r.P50Ms > r.P99Ms || !near(r.P50Ms, 50.5, 0.06) {
			t.Errorf("mv: p50=%.2f p99=%.2f (1 ≤ p50 ≤ p99, p50 ≈ 50 beklendi)", r.P50Ms, r.P99Ms)
		}
		raw, err := st.GetDatabases(ctx, DatabasesQuery{From: from, To: to, Env: env1})
		if err != nil {
			t.Fatalf("raw: %v", err)
		}
		rr := pick(raw.Rows)
		if rr == nil || rr.P50Ms < 1 || rr.P50Ms > rr.P99Ms || !near(rr.P50Ms, 50.5, 0.06) {
			t.Errorf("raw env: satır %+v (p50 ≈ 50 beklendi)", rr)
		}
		t.Logf("mv p50=%.2f p95=%.2f p99=%.2f", r.P50Ms, r.P95Ms, r.P99Ms)
	})

	t.Run("D6 yarı açık üst sınır", func(t *testing.T) {
		at, err := st.GetDatabases(ctx, DatabasesQuery{From: from, To: edge, Env: env1})
		if err != nil {
			t.Fatal(err)
		}
		after, err := st.GetDatabases(ctx, DatabasesQuery{From: from, To: edge.Add(time.Second), Env: env1})
		if err != nil {
			t.Fatal(err)
		}
		a, b := pick(at.Rows), pick(after.Rows)
		if a == nil || b == nil || a.SpanCount != 100 || b.SpanCount != 101 {
			t.Fatalf("to=edge: %+v, to=edge+1s: %+v (100 / 101 beklendi)", a, b)
		}
	})

	t.Run("D6 ağırlık", func(t *testing.T) {
		read := func(env string) *DBInstance {
			ov, err := st.GetDatabases(ctx, DatabasesQuery{From: from, To: to, Env: env, IncludeCallers: true})
			if err != nil {
				t.Fatalf("%s: %v", env, err)
			}
			r := pick(ov.Rows)
			if r == nil {
				t.Fatalf("%s: satır yok", env)
			}
			if len(r.Callers) != 1 {
				t.Errorf("%s: çağıran turu: %v", env, r.Callers)
			}
			return r
		}
		off1, off3 := read(env1), read(env3)
		if !st.hasSampleWeightCol.Load() {
			t.Skip("sample_weight kolonu yok — ağırlıklı yol bu sunucuda kapalı")
		}
		prev := CurrentIngestSampling()
		t.Cleanup(func() { SetIngestSampling(prev) })
		on := prev
		on.Mode = SamplingModeOn
		SetIngestSampling(on)
		if !st.rawSpansWeighted() {
			t.Fatal("ağırlıklı ham okuma açılmadı")
		}
		on1, on3 := read(env1), read(env3)
		if on1.SpanCount != off1.SpanCount || on1.ErrorCount != off1.ErrorCount ||
			!near(on1.AvgMs, off1.AvgMs, 1e-9) || !near(on1.P50Ms, off1.P50Ms, 0.01) || !near(on1.P99Ms, off1.P99Ms, 0.01) {
			t.Errorf("ağırlık 1: ağırlıklı %+v ≠ ağırlıksız %+v", on1, off1)
		}
		if off3.SpanCount != 100 || on3.SpanCount != 3*off3.SpanCount {
			t.Errorf("ağırlık 3: ağırlıksız %d, ağırlıklı %d (üç katı beklendi)", off3.SpanCount, on3.SpanCount)
		}
		if !near(on3.AvgMs, off3.AvgMs, 1e-9) || !near(on3.P50Ms, off3.P50Ms, 0.06) {
			t.Errorf("ağırlık 3: tekdüze ağırlık ortalama/p50'yi değiştirmemeli: %+v vs %+v", on3, off3)
		}
		t.Logf("w1 off=%d on=%d · w3 off=%d on=%d · p50 w1 off=%.2f on=%.2f",
			off1.SpanCount, on1.SpanCount, off3.SpanCount, on3.SpanCount, off1.P50Ms, on1.P50Ms)
	})
}
