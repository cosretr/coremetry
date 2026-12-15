//go:build chsmoke

// OpAMP dilim 1a — dört tablo gerçek ClickHouse'ta boot DDL'iyle kuruluyor
// ve probe onları görüyor; olay tablosunun TTL'i sabitten geliyor.
package chstore

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestCHSmokeOpampTables(t *testing.T) {
	st := smokeStore(t)
	ctx := context.Background()
	ok, err := st.OpampTablesReady(ctx)
	if err != nil || !ok {
		t.Fatalf("OpampTablesReady = %v, %v", ok, err)
	}
	var ddl string
	if err := st.conn.QueryRow(ctx, "SHOW CREATE TABLE opamp_agent_events").Scan(&ddl); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(ddl, fmt.Sprintf("toIntervalDay(%d)", OpampEventRetentionDays)) {
		t.Fatalf("TTL sabitten gelmedi:\n%s", ddl)
	}
}

// TestCHSmokeOpampRows — dilim 1b: tam satır yaz/oku, token okuması ve
// süpürücünün `SELECT * REPLACE` yeniden yazımı gerçek CH'de. Süpürme anında
// başka pod'a geçip daha yeni satır yazmış ajan EZİLMEZ (version+1 kuralı).
func TestCHSmokeOpampRows(t *testing.T) {
	st := smokeStore(t)
	ctx := context.Background()
	for _, tb := range []string{"opamp_agents", "opamp_agent_events", "opamp_agent_tokens"} {
		if err := st.conn.Exec(ctx, "TRUNCATE TABLE "+tb); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now().UTC().Truncate(time.Millisecond)
	base := OpampAgentRow{ServiceName: "otelcol-contrib", Env: "test-env", AgentKind: "collector", Health: 1,
		FirstSeen: now.Add(-time.Hour), LastSeen: now, Connected: true, Transport: "ws", TokenID: "tok1",
		DescriptionJSON: `{"identifying":{},"non_identifying":{}}`}
	a, b, c, h := base, base, base, base
	a.InstanceUID, a.Pod = "00000000-0000-7000-8000-00000000000a", "pod-dead"
	b.InstanceUID, b.Pod = "00000000-0000-7000-8000-00000000000b", "pod-dead"
	c.InstanceUID, c.Pod = "00000000-0000-7000-8000-00000000000c", "pod-live"
	h.InstanceUID, h.Pod, h.Transport, h.LastSeen = "00000000-0000-7000-8000-00000000000d", "pod-x", "http", now.Add(-time.Hour)
	if err := st.InsertOpampAgents(ctx, []OpampAgentRow{a, b, c, h}); err != nil {
		t.Fatal(err)
	}
	// b başka pod'a geçti: daha yeni satır.
	b2 := b
	b2.Pod = "pod-live"
	time.Sleep(2 * time.Millisecond)
	if err := st.InsertOpampAgents(ctx, []OpampAgentRow{b2}); err != nil {
		t.Fatal(err)
	}
	got, ok, err := st.LoadOpampAgent(ctx, a.InstanceUID)
	if err != nil || !ok || got.Env != "test-env" || !got.Connected || !got.FirstSeen.Equal(a.FirstSeen) || got.Health != 1 {
		t.Fatalf("LoadOpampAgent = %+v %v %v", got, ok, err)
	}
	if _, ok, err := st.LoadOpampAgent(ctx, "00000000-0000-7000-8000-0000000000ff"); ok || err != nil {
		t.Fatalf("olmayan UID: %v %v", ok, err)
	}
	pods, err := st.OpampConnectedPods(ctx)
	if err != nil || len(pods) != 2 {
		t.Fatalf("OpampConnectedPods = %v %v", pods, err)
	}
	n, err := st.OpampMarkOffline(ctx, []string{"pod-dead"}, now.Add(-10*time.Minute), "pod_lease_expired")
	if err != nil || n != 2 { // a (ws, pod-dead) + d (http, eski)
		t.Fatalf("OpampMarkOffline = %d %v", n, err)
	}
	for uid, want := range map[string]bool{a.InstanceUID: false, b.InstanceUID: true, c.InstanceUID: true, h.InstanceUID: false} {
		r, _, err := st.LoadOpampAgent(ctx, uid)
		if err != nil || r.Connected != want {
			t.Errorf("%s connected=%v, beklenen %v (%v)", uid, r.Connected, want, err)
		}
		if uid == a.InstanceUID && (r.FirstSeen.IsZero() || r.ServiceName != "otelcol-contrib" || r.TokenID != "tok1") {
			t.Errorf("tam satır taşınmadı: %+v", r)
		}
	}
	var evs uint64
	if err := st.conn.QueryRow(ctx, "SELECT count() FROM opamp_agent_events WHERE kind = 'disconnected'").Scan(&evs); err != nil || evs != 2 {
		t.Fatalf("disconnected olayı = %d %v", evs, err)
	}
	if err := st.conn.Exec(ctx, `INSERT INTO opamp_agent_tokens (id, name, prefix, token_hash, scope_env, created_by, created_at, revoked)
		VALUES ('t1','a','cma_','h1','test-env','x',now64(9),0), ('t2','b','cma_','h2','test-env','x',now64(9),1)`); err != nil {
		t.Fatal(err)
	}
	toks, err := st.ActiveOpampTokens(ctx)
	if err != nil || len(toks) != 1 || toks[0].ID != "t1" || !toks[0].ExpiresAt.IsZero() {
		t.Fatalf("ActiveOpampTokens = %+v %v", toks, err)
	}
}
