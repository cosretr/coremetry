//go:build chsmoke

// replica_health.go'nun gerçek ClickHouse duman testi: üç sorgu (küme tanımı,
// host kimliği, system.replicas toplamı) sunucuda koşar ve Scan tipleri tutar.
package chstore

import (
	"context"
	"testing"
)

func TestCHSmokeReplicaHealth(t *testing.T) {
	st := smokeStore(t)
	ctx := context.Background()

	// Tek düğüm: küme adı yok.
	if rh := st.ReplicaHealth(ctx); rh.State != ReplicaHealthSingleNode {
		t.Fatalf("küme adı yokken durum %q", rh.State)
	}

	// Sunucuda kendini gösteren tek host'lu bir küme tanımı varsa (resmi imajın
	// `default` kümesi) sorgular gerçek CH'de koşar. Duman şemasında Replicated
	// tablo yok: hiçbir host replika satırı bildirmez → yanlış alarm yok.
	var self string
	_ = st.conn.QueryRow(ctx, "SELECT cluster FROM system.clusters GROUP BY cluster HAVING count() = 1 AND min(is_local) = 1 ORDER BY cluster LIMIT 1").Scan(&self)
	if self == "" {
		t.Log("tek host'lu yerel küme tanımı yok — küme sorguları koşmadı")
		return
	}
	orig := st.cfg.ClusterName
	t.Cleanup(func() { st.cfg.ClusterName = orig })
	st.cfg.ClusterName = self
	rh := st.ReplicaHealth(ctx)
	if rh.State != ReplicaHealthOK || rh.Total != 1 || rh.Healthy != 1 || len(rh.Hosts) != 1 {
		t.Fatalf("%s kümesi: durum %q toplam %d sağlıklı %d host %d neden %q", self, rh.State, rh.Total, rh.Healthy, len(rh.Hosts), rh.Reason)
	}

	// Yerel deneme kümesi (bir host'u kapalı portta): o host "ulaşılamıyor"
	// çıkmalı, okuma bütünüyle düşmemeli. CI'da bu küme yok → atlanır.
	var dead uint64
	_ = st.conn.QueryRow(ctx, "SELECT count() FROM system.clusters WHERE cluster = 'withdead'").Scan(&dead)
	if dead == 0 {
		return
	}
	st.cfg.ClusterName = "withdead"
	rh = st.ReplicaHealth(ctx)
	if rh.State != ReplicaHealthAttention || rh.Total != 2 || rh.Healthy != 1 {
		t.Fatalf("withdead: durum %q toplam %d sağlıklı %d neden %q hosts %+v", rh.State, rh.Total, rh.Healthy, rh.Reason, rh.Hosts)
	}
}
