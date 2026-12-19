//go:build chsmoke

package chstore

import (
	"context"
	"fmt"
	"testing"
	"time"
)

// TestCHSmokeMessagingEnvScope — 2026-12-19 (Messaging tur 4, M12): aynı topic
// iki ortamda. Ortam seçiliyken her ortam yalnız kendi çağrılarını görür (ham
// yol, Source "raw"); ortamsız okuma ikisini birden MV yolundan görür.
func TestCHSmokeMessagingEnvScope(t *testing.T) {
	st := smokeStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	stamp := time.Now().UnixNano()
	system := fmt.Sprintf("smoke-msg4-%d", stamp)
	dest := fmt.Sprintf("orders.created-%d", stamp)
	envA, envB := fmt.Sprintf("east-1-%d", stamp), fmt.Sprintf("west-1-%d", stamp)
	base := time.Now().UTC().Add(-30 * time.Minute).Truncate(time.Minute)
	seed := func(env, svc, kind string, n, offset int) {
		t.Helper()
		q := fmt.Sprintf(`INSERT INTO spans (trace_id, span_id, name, service_name, kind, time, duration, status_code,
			msg_system, deploy_env, attr_keys, attr_values)
			SELECT concat('%[1]s', toString(number + %[2]d)), concat('%[1]s', toString(number + %[2]d)), 'publish', '%[1]s', '%[3]s',
			       toDateTime64(%[4]d + number, 9, 'UTC'), (number + 1) * 1000000, 'ok',
			       '%[5]s', '%[6]s', ['messaging.destination.name', 'server.address'], ['%[7]s', 'broker-east-1']
			FROM numbers(%[8]d)`, svc, offset, kind, base.Unix(), system, env, dest, n)
		if err := st.conn.Exec(ctx, q); err != nil {
			t.Fatalf("tohum: %v", err)
		}
	}
	seed(envA, fmt.Sprintf("orders-api-%d", stamp), "producer", 30, 0)
	seed(envB, fmt.Sprintf("content-api-%d", stamp), "consumer", 12, 1000)

	from, to := base.Add(-10*time.Minute), base.Add(20*time.Minute)
	find := func(ov *MessagingOverview) *MessagingInstance {
		for i := range ov.Rows {
			if ov.Rows[i].System == system && ov.Rows[i].Destination == dest {
				return &ov.Rows[i]
			}
		}
		return nil
	}
	for _, c := range []struct {
		env              string
		calls, prod, con uint64
	}{{envA, 30, 30, 0}, {envB, 12, 0, 12}} {
		ov, err := st.GetMessagingEnv(ctx, from, to, c.env)
		if err != nil {
			t.Fatalf("%s: %v", c.env, err)
		}
		if ov.Source != MessagingSourceRaw || ov.TimedOut {
			t.Fatalf("%s: source=%q timedOut=%v", c.env, ov.Source, ov.TimedOut)
		}
		r := find(ov)
		if r == nil {
			t.Fatalf("%s: satır yok", c.env)
		}
		if r.SpanCount != c.calls || r.ProduceCount != c.prod || r.ConsumeCount != c.con || r.Cluster != "broker-east-1" {
			t.Fatalf("%s: %+v", c.env, *r)
		}
		if len(r.Callers) != 1 {
			t.Fatalf("%s: çağıranlar %v", c.env, r.Callers)
		}
	}
	// Ortamsız: MV yolu, iki ortam birden (MV ekleme anında dolar).
	var all *MessagingInstance
	for i := 0; i < 20 && (all == nil || all.SpanCount < 42); i++ {
		ov, err := st.GetMessaging(ctx, from, to)
		if err != nil {
			t.Fatalf("GetMessaging: %v", err)
		}
		if ov.Source != "" {
			t.Fatalf("MV yolu source=%q", ov.Source)
		}
		all = find(ov)
		time.Sleep(250 * time.Millisecond)
	}
	if all == nil || all.SpanCount != 42 {
		t.Fatalf("ortamsız satır: %+v", all)
	}
	// M5 — olay → kuyruk öznesi okuması gerçek CH'de sözdizimi olarak geçer.
	if _, err := st.QueueSubjectsOfAnomalyEvents(ctx, []string{fmt.Sprintf("missing-%d", stamp)}); err != nil {
		t.Fatalf("QueueSubjectsOfAnomalyEvents: %v", err)
	}
}
