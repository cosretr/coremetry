//go:build chsmoke

package chstore

import (
	"context"
	"fmt"
	"testing"
	"time"
)

// TestCHSmokeMessagingKindSplitWeighted — 2026-12-18 (Messaging tur 1, M1):
// üretici / tüketici ayrımı GERÇEK ClickHouse'ta. Ağırlık 3 ile tohumlanan
// bir topic'te örnekleme açıkken Produce + Consume, Calls ile aynı ağırlıklı
// toplamı verir (eskiden ham sayıydı, Calls'un üçte biri).
func TestCHSmokeMessagingKindSplitWeighted(t *testing.T) {
	st := smokeStore(t)
	if !st.hasSampleWeightCol.Load() {
		t.Skip("sample_weight kolonu yok")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	stamp := time.Now().UnixNano()
	system := fmt.Sprintf("smoke-msg-%d", stamp)
	dest := fmt.Sprintf("orders.created-%d", stamp)
	base := time.Now().UTC().Add(-30 * time.Minute).Truncate(time.Minute)
	// 60 producer + 40 consumer span, ağırlık 3.
	seed := func(svc, kind string, n, offset int) {
		t.Helper()
		q := fmt.Sprintf(`INSERT INTO spans (trace_id, span_id, name, service_name, kind, time, duration, status_code,
			msg_system, attr_keys, attr_values, sample_weight)
			SELECT concat('%[1]s', toString(number + %[2]d)), concat('%[1]s', toString(number + %[2]d)), 'publish', '%[1]s', '%[3]s',
			       toDateTime64(%[4]d + number, 9, 'UTC'), (number + 1) * 1000000, 'ok',
			       '%[5]s', ['messaging.destination.name'], ['%[6]s'], 3
			FROM numbers(%[7]d)`, svc, offset, kind, base.Unix(), system, dest, n)
		if err := st.conn.Exec(ctx, q); err != nil {
			t.Fatalf("tohum: %v", err)
		}
	}
	seed(fmt.Sprintf("orders-api-%d", stamp), "producer", 60, 0)
	seed(fmt.Sprintf("content-api-%d", stamp), "consumer", 40, 1000)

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

	from, to := base.Add(-10*time.Minute), base.Add(20*time.Minute)
	ov, err := st.GetMessaging(ctx, from, to)
	if err != nil {
		t.Fatalf("GetMessaging: %v", err)
	}
	var row *MessagingInstance
	for i := range ov.Rows {
		if ov.Rows[i].System == system && ov.Rows[i].Destination == dest {
			row = &ov.Rows[i]
		}
	}
	if row == nil {
		t.Fatalf("tohum topic'i listede yok (%d satır)", len(ov.Rows))
	}
	if row.SpanCount != 300 {
		t.Errorf("Calls ağırlıklı değil: %d, beklenen 300", row.SpanCount)
	}
	if row.ProduceCount != 180 || row.ConsumeCount != 120 {
		t.Errorf("ayrım ağırlıklı değil: produce %d consume %d, beklenen 180 / 120", row.ProduceCount, row.ConsumeCount)
	}
	if row.ProduceP95Ms <= 0 || row.ConsumeP95Ms <= 0 {
		t.Errorf("P95 boş: produce %.2f consume %.2f", row.ProduceP95Ms, row.ConsumeP95Ms)
	}
	t.Logf("calls=%d produce=%d consume=%d p95 %.1f / %.1f", row.SpanCount, row.ProduceCount, row.ConsumeCount, row.ProduceP95Ms, row.ConsumeP95Ms)
}
