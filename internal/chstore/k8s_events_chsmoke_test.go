//go:build chsmoke

// k8s_events gerçek ClickHouse'ta: boot tabloyu kurar, INSERT / özet / saklama
// koşar.
//
//	CH_SMOKE_ADDR=localhost:19000 go test -tags=chsmoke ./internal/chstore/ -run TestCHSmokeK8sEvents
package chstore

import (
	"context"
	"testing"
	"time"
)

func TestCHSmokeK8sEvents(t *testing.T) {
	st := smokeStore(t)
	ctx := context.Background()
	if status, err := st.K8sEventsTableStatus(ctx); err != nil || !status.Ready {
		t.Fatalf("tablo durumu %+v, %v", status, err)
	}
	if err := st.k8sEventsReadWrite(ctx); err != nil {
		t.Fatalf("okuma / yazma denemesi: %v", err)
	}
	cluster, now := "smoke-"+time.Now().Format("150405.000"), time.Now().UTC()
	firstSeen := now.Add(-time.Hour).Truncate(time.Second)
	mk := func(uid, typ string, count uint32, ago time.Duration) *K8sEvent {
		ak, av := []string{}, []string{}
		if uid == "a" {
			ak, av = []string{K8sEventFirstAttr}, []string{firstSeen.Format(time.RFC3339Nano)}
		}
		return &K8sEvent{Cluster: cluster, Namespace: "shop", Kind: "Pod", Name: "checkout-1", Time: now.Add(-ago),
			Type: typ, Reason: "BackOff", Message: "Back-off restarting failed container", Count: count, EventUID: uid,
			AttrKeys: ak, AttrValues: av}
	}
	if err := st.InsertK8sEvents(ctx, []*K8sEvent{
		mk("a", "Warning", 1, 3*time.Minute), mk("a", "Warning", 9, time.Minute), mk("b", "Normal", 1, 2*time.Minute),
		mk("eski", "Warning", 1, 48*time.Hour),
	}); err != nil {
		t.Fatal(err)
	}
	// Yeniden listeleme aynı bildirimi ikinci kez yazar; özet onu bir sayar.
	if err := st.InsertK8sEvents(ctx, []*K8sEvent{mk("a", "Warning", 9, time.Minute)}); err != nil {
		t.Fatal(err)
	}
	stats, err := st.K8sEventClusterStats(ctx, now)
	if err != nil {
		t.Fatal(err)
	}
	var got *K8sEventClusterStat
	for i := range stats {
		if stats[i].Cluster == cluster {
			got = &stats[i]
		}
	}
	if got == nil || got.Rows != 3 || got.Warnings != 2 || got.LastAt.Sub(now.Add(-time.Minute)).Abs() > time.Millisecond {
		t.Fatalf("özet %+v", got)
	}
	newest, err := st.K8sEventsNewest(ctx, cluster, now.Add(-14*24*time.Hour), now)
	if err != nil || newest.Sub(now.Add(-time.Minute)).Abs() > time.Millisecond {
		t.Fatalf("en yeni kayıt %v, %v", newest, err)
	}
	if none, err := st.K8sEventsNewest(ctx, cluster+"-yok", now.Add(-time.Hour), now); err != nil || !none.IsZero() {
		t.Fatalf("kaydı olmayan küme %v, %v", none, err)
	}
	// Tekrar eden olay tek satır: en yüksek sayı, en yeni zaman, yeniden eskiye.
	evs, cut, err := st.K8sObjectEvents(ctx, cluster, "shop", "Pod", "checkout-1", now.Add(-24*time.Hour), now)
	if err != nil || cut || len(evs) != 2 || evs[0].Count != 9 || evs[0].Type != "Warning" || evs[1].Type != "Normal" ||
		!evs[0].First.Equal(firstSeen) || !evs[1].First.IsZero() {
		t.Fatalf("nesne olayları %+v, %v, %v", evs, cut, err)
	}
	if other, _, err := st.K8sObjectEvents(ctx, cluster, "shop", "Deployment", "checkout-1", now.Add(-24*time.Hour), now); err != nil || len(other) != 0 {
		t.Fatalf("başka tür karışmamalı: %+v, %v", other, err)
	}
	if err := st.SetRetention(ctx, RetentionSpec{K8sEvents: "30d"}, "smoke"); err != nil {
		t.Fatal(err)
	}
	if sp, err := st.GetRetention(ctx); err != nil || sp.K8sEvents != "30d" {
		t.Fatalf("retention %+v, %v", sp, err)
	}
	var create string
	if err := st.conn.QueryRow(ctx, "SELECT create_table_query FROM system.tables WHERE database = currentDatabase() AND name = ?", st.LocalTableName(K8sEventsTable)).Scan(&create); err != nil {
		t.Fatal(err)
	}
	if got := canonicalTTL(tableTTLFromCreate(create)); got != canonicalTTL("toDate(time) + INTERVAL 30 DAY") {
		t.Errorf("TTL %q", got)
	}
}
