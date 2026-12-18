//go:build chsmoke

package chstore

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"
)

// TestCHSmokeMessagingTopOpsWeightedHalfOpen — 2026-12-19 (Messaging tur 2, M3):
// topic detayının Top operations okuması GERÇEK ClickHouse'ta. Ağırlık 3 ile
// tohumlanan 40 publish span'i örnekleme açıkken Count = 120 verir ve Calls
// (MV) ile aynıdır; tam `to` anındaki span yarı açık üst sınır yüzünden
// sayılmaz (eskiden `time <= ?` onu da alıyordu). Cluster server.address'ten.
func TestCHSmokeMessagingTopOpsWeightedHalfOpen(t *testing.T) {
	st := smokeStore(t)
	if !st.hasSampleWeightCol.Load() {
		t.Skip("sample_weight kolonu yok")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	stamp := time.Now().UnixNano()
	system := fmt.Sprintf("smoke-msg2-%d", stamp)
	dest := fmt.Sprintf("orders.created-%d", stamp)
	cluster := fmt.Sprintf("east-1-%d", stamp)
	svc := fmt.Sprintf("orders-api-%d", stamp)
	base := time.Now().UTC().Add(-40 * time.Minute).Truncate(5 * time.Minute)
	from, to := base, base.Add(20*time.Minute)
	seed := func(n, offset int, at time.Time) {
		t.Helper()
		q := fmt.Sprintf(`INSERT INTO spans (trace_id, span_id, name, service_name, kind, time, duration, status_code,
			msg_system, attr_keys, attr_values, sample_weight)
			SELECT concat('%[1]s', toString(number + %[2]d)), concat('%[1]s', toString(number + %[2]d)), 'publish orders', '%[1]s', 'producer',
			       toDateTime64(%[3]d + number, 9, 'UTC'), 2000000, 'ok',
			       '%[4]s', ['messaging.destination.name', 'server.address', 'messaging.operation.type'], ['%[5]s', '%[6]s', 'send'], 3
			FROM numbers(%[7]d)`, svc, offset, at.Unix(), system, dest, cluster, n)
		if err := st.conn.Exec(ctx, q); err != nil {
			t.Fatalf("tohum: %v", err)
		}
	}
	seed(40, 0, base.Add(time.Minute))
	seed(1, 1000, to) // tam üst sınırda: pencereye girmez

	prevMode := CurrentIngestSampling()
	prevMarkers := WeightedSinceMarkers()
	t.Cleanup(func() {
		SetIngestSampling(prevMode)
		setWeightedSince(prevMarkers)
	})
	on := prevMode
	on.Mode = SamplingModeOn
	SetIngestSampling(on)
	marker := base.Add(-2 * time.Hour)
	setWeightedSince(map[string]time.Time{"messaging_summary_5m": marker, "messaging_caller_summary_5m": marker})

	d, err := st.GetMessagingDetail(ctx, system, cluster, dest, from, to)
	if err != nil {
		t.Fatalf("GetMessagingDetail: %v", err)
	}
	if len(d.TopOps) != 1 {
		t.Fatalf("TopOps %d satır, beklenen 1: %+v", len(d.TopOps), d.TopOps)
	}
	op := d.TopOps[0]
	if op.Statement != "publish orders" || op.Operation != "send" {
		t.Errorf("satır kimliği: %+v", op)
	}
	if op.Count != 120 {
		t.Errorf("TopOps Count ağırlıklı / yarı açık değil: %d, beklenen 120 (40 × 3, `to` anındaki span hariç)", op.Count)
	}
	if d.SpanCount != op.Count {
		t.Errorf("Calls %d ile TopOps Count %d ayrışıyor", d.SpanCount, op.Count)
	}
	if op.AvgMs < 1.99 || op.AvgMs > 2.01 {
		t.Errorf("ağırlıklı ortalama: %.3f ms, beklenen 2", op.AvgMs)
	}
	t.Logf("calls=%d topops=%d avg=%.2fms", d.SpanCount, op.Count, op.AvgMs)
}

// TestCHSmokeMessagingClusterPivotExact — 2026-12-19 (Messaging tur 2, M7): topic
// sayfasının Traces geçişi cluster'ı tek seviye OR gruplarının AND'i (CNF) olarak
// taşır (frontend lib/pivotHref.ts msgClusterFilterGroups). Bu test aynı grubu
// /traces'in derleyicisinden (BuildFilterGroupSQL) geçirir ve GERÇEK ClickHouse'ta
// rollup'un zinciriyle (msgClusterExpr) aynı span kümesini seçtiğini doğrular:
// server.address / bootstrap.servers / cluster.name'in her biri {yok, boş değer, X, Y}
// — 64 bileşim; hem bloom (attr_kvh) hem dizi yolu.
func TestCHSmokeMessagingClusterPivotExact(t *testing.T) {
	st := smokeStore(t)
	restoreCompilerGlobals(t)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	stamp := time.Now().UnixNano()
	system := fmt.Sprintf("smoke-msg2c-%d", stamp)
	x, y := fmt.Sprintf("east-1-%d", stamp), fmt.Sprintf("west-2-%d", stamp)
	at := time.Now().UTC().Add(-20 * time.Minute)
	keys := []string{"server.address", "messaging.kafka.bootstrap.servers", "messaging.kafka.cluster.name"}
	type val struct {
		present bool
		v       string
	}
	vals := []val{{false, ""}, {true, ""}, {true, x}, {true, y}}
	var rows []string
	i := 0
	for _, a := range vals {
		for _, b := range vals {
			for _, c := range vals {
				ks := []string{"'messaging.destination.name'"}
				vs := []string{"'orders.created'"}
				for j, v := range []val{a, b, c} {
					if v.present {
						ks = append(ks, "'"+keys[j]+"'")
						vs = append(vs, "'"+v.v+"'")
					}
				}
				rows = append(rows, fmt.Sprintf("('t%[1]d-%[2]d', 's%[1]d', 'publish', 'orders-api', 'producer', toDateTime64(%[3]d, 9, 'UTC'), 1000, 'ok', '%[4]s', [%[5]s], [%[6]s])",
					stamp, i, at.Unix(), system, strings.Join(ks, ", "), strings.Join(vs, ", ")))
				i++
			}
		}
	}
	q := `INSERT INTO spans (trace_id, span_id, name, service_name, kind, time, duration, status_code, msg_system, attr_keys, attr_values) VALUES ` + strings.Join(rows, ", ")
	if err := st.conn.Exec(ctx, q); err != nil {
		t.Fatalf("tohum: %v", err)
	}

	eq := func(k string) FilterExpr { return FilterExpr{Key: k, Op: "=", Values: []string{x}} }
	empty := func(k string) []FilterExpr {
		return []FilterExpr{{Key: k, Op: "NOT EXISTS"}, {Key: k, Op: "=", Values: []string{""}}}
	}
	sa, bs, cn := keys[0], keys[1], keys[2]
	g := FilterGroup{Join: "AND", Groups: []FilterGroup{
		{Join: "OR", Filters: append([]FilterExpr{eq(sa)}, empty(sa)...)},
		{Join: "OR", Filters: append([]FilterExpr{eq(sa), eq(bs)}, empty(bs)...)},
		{Join: "OR", Filters: []FilterExpr{eq(sa), eq(bs), eq(cn)}},
	}}
	win := []any{at.Add(-time.Minute), at.Add(time.Minute), system}
	var want uint64
	if err := st.conn.QueryRow(ctx, `SELECT count() FROM spans WHERE time >= ? AND time < ? AND msg_system = ? AND `+msgClusterExpr+` = ?`,
		append(win, x)...).Scan(&want); err != nil {
		t.Fatalf("zincir sayımı: %v", err)
	}
	// sa = X: 16; sa boş (yok / '') ∧ bs = X: 2·4 = 8; sa, bs boş ∧ cn = X: 2·2 = 4.
	if want != 28 {
		t.Fatalf("zincirle X: %d span, beklenen 28", want)
	}
	for _, mode := range []int32{attrIndexMode.Load(), attrIndexNone} {
		attrIndexMode.Store(mode)
		frag, args := BuildFilterGroupSQL(g)
		var got uint64
		if err := st.conn.QueryRow(ctx, `SELECT count() FROM spans WHERE time >= ? AND time < ? AND msg_system = ? AND `+frag,
			append(append([]any{}, win...), args...)...).Scan(&got); err != nil {
			t.Fatalf("grup sayımı (kip %d): %v\n%s", mode, err, frag)
		}
		// Küme eşitliği: grup ⊆ zincir de denetlenir (aynı sayı farklı küme olmasın).
		var both uint64
		if err := st.conn.QueryRow(ctx, `SELECT count() FROM spans WHERE time >= ? AND time < ? AND msg_system = ? AND `+msgClusterExpr+` = ? AND `+frag,
			append(append(append([]any{}, win...), x), args...)...).Scan(&both); err != nil {
			t.Fatalf("kesişim (kip %d): %v", mode, err)
		}
		if got != want || both != want {
			t.Errorf("kip %d: grup %d, zincir %d, kesişim %d — küme aynı değil\n%s", mode, got, want, both, frag)
		}
		t.Logf("kip %d: zincir=%d grup=%d kesişim=%d", mode, want, got, both)
	}
}
