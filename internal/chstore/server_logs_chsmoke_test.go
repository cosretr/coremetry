//go:build chsmoke

// server_logs gerçek ClickHouse'ta: boot tabloyu kurar, INSERT / okuma /
// saklama koşar, tablo düşünce kayıtlar `logs`'a iner.
//
//	CH_SMOKE_ADDR=localhost:19000 go test -tags=chsmoke ./internal/chstore/ -run TestCHSmokeServerLogs
package chstore

import (
	"context"
	"testing"
	"time"
)

func TestCHSmokeServerLogs(t *testing.T) {
	st := smokeStore(t)
	ctx := context.Background()
	prev := serverLogsCur.Load()
	t.Cleanup(func() { serverLogsCur.Store(prev) })

	status, err := st.ServerLogsTableStatus(ctx)
	if err != nil || !status.Ready {
		t.Fatalf("tablo durumu %+v, %v", status, err)
	}
	host := "smoke-host-" + time.Now().Format("150405.000")
	now := time.Now().UTC()
	mk := func(sev uint8, body string, ago time.Duration) *Log {
		return &Log{Time: now.Add(-ago), SeverityNum: sev, Body: body, ServiceName: host, HostName: host,
			AttrKeys: []string{"provider.name"}, AttrValues: []string{"smoke"},
			ResKeys: []string{"coremetry.agent.kind"}, ResValues: []string{"windows-agent"}}
	}
	if err := st.InsertServerLogs(ctx, []*Log{mk(17, "e1", time.Minute), mk(17, "e2", time.Second), mk(9, "info", 2*time.Second)}); err != nil {
		t.Fatal(err)
	}
	q := ServerLogQuery{Host: host, Service: host, From: now.Add(-time.Hour), To: now, SeverityMin: 17, Limit: 10}
	rows, err := st.ServerLogs(ctx, q)
	if err != nil || len(rows) != 2 || rows[0].Body != "e2" || rows[1].Body != "e1" {
		t.Fatalf("satırlar %+v, %v", rows, err)
	}
	if rows[0].ResourceAttributes["coremetry.agent.kind"] != "windows-agent" || rows[0].Attributes["provider.name"] != "smoke" {
		t.Errorf("öznitelikler verbatim değil: %+v", rows[0])
	}
	for h, want := range map[string]bool{host: true, host + "-yok": false} {
		first, ok, err := st.ServerLogsHostFirst(ctx, h, q.From, q.To)
		if err != nil || ok != want || (ok && first.Sub(now.Add(-time.Minute)).Abs() > time.Millisecond) {
			t.Errorf("ilk satır(%s) = %v %v, %v", h, first, ok, err)
		}
	}
	if err := st.SetRetention(ctx, RetentionSpec{ServerLogs: "30d"}, "smoke"); err != nil {
		t.Fatal(err)
	}
	sp, err := st.GetRetention(ctx)
	if err != nil || sp.ServerLogs != "30d" {
		t.Fatalf("retention %+v, %v", sp, err)
	}
	var create string
	if err := st.conn.QueryRow(ctx, "SELECT create_table_query FROM system.tables WHERE database = currentDatabase() AND name = ?", st.LocalTableName(ServerLogsTable)).Scan(&create); err != nil {
		t.Fatal(err)
	}
	if got := canonicalTTL(tableTTLFromCreate(create)); got != canonicalTTL("toDate(time) + INTERVAL 30 DAY") {
		t.Errorf("TTL %q", got)
	}

	if st.clusterMode() {
		return
	}
	SetServerLogs(ServerLogsState{Settings: ServerLogsSettings{Enabled: true}, TableReady: true})
	if err := st.conn.Exec(ctx, "DROP TABLE server_logs SYNC"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.conn.Exec(ctx, serverLogsDDL) })
	if err := st.InsertServerLogs(ctx, []*Log{mk(17, "yedek", 0)}); err != nil {
		t.Fatalf("tablo yokken parti kaybolmamalı: %v", err)
	}
	var n uint64
	if err := st.conn.QueryRow(ctx, "SELECT count() FROM logs WHERE host_name = ?", host).Scan(&n); err != nil || n != 1 {
		t.Errorf("logs'a düşen satır %d, %v", n, err)
	}
	if CurrentServerLogs().Routing() {
		t.Error("tablo yokken yönlendirme kapanmalı")
	}
	if _, err := st.ServerLogs(ctx, q); !IsServerLogsTableMissing(err) {
		t.Errorf("okuma hatası kod 60 olarak tanınmadı: %v", err)
	}
	if err := st.SetRetention(ctx, RetentionSpec{Logs: "7d", ServerLogs: "14d"}, "smoke"); err != nil {
		t.Errorf("tablo yokken saklama: %v", err)
	}
}
