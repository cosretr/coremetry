package chstore

import (
	"context"
	"log"
	"strings"
	"time"
)

// retention_querylog.go — ClickHouse'un kendi sorgu kaydı (system.query_log).
//
// Operator-reported (2027-01-01): saklama 21 güne indiği halde disk dolu kaldı;
// query_log aylardır birikmişti. Tabloyu ClickHouse yazar, saklama ayarları onu
// kapsamaz ve kendi varsayılanında süre yoktur. Operatör kararı: saatlik
// temizlik eski ayları siler, içinde bulunulan ay ile önceki ay kalır.
//
// Tablo kopyalanmaz (MergeTree): her sunucu kendi kaydını tutar, bu yüzden silme
// ON CLUSTER ile hepsine gider. Ayı hiç olmayan sunucuda komut etkisizdir.

// queryLogCutoff — SAF: önceki ayın ilk günü; bundan önce biten dönem silinir.
func queryLogCutoff(now time.Time) time.Time {
	n := now.UTC()
	return time.Date(n.Year(), n.Month()-1, 1, 0, 0, 0, 0, time.UTC)
}

// queryLogDropSQL — SAF. 50 GB sınırı aşılır: bir ay bundan büyük olabilir.
func queryLogDropSQL(partitionID, onCluster string) string {
	return "ALTER TABLE system.query_log" + onCluster + " DROP PARTITION ID '" +
		strings.ReplaceAll(partitionID, "'", "") + "' SETTINGS max_partition_size_to_drop = 0"
}

// queryLogHint — SAF: yetki hatasında verilecek izin.
func queryLogHint(err error) string {
	if err == nil || !strings.Contains(err.Error(), "ACCESS_DENIED") && !strings.Contains(err.Error(), "Not enough privileges") {
		return ""
	}
	return " (the Coremetry ClickHouse user needs: GRANT ALTER DELETE ON system.query_log)"
}

func (s *Store) enforceQueryLogRetention(ctx context.Context) {
	parts, err := s.oldPartitionsIn(ctx, "system", "query_log", queryLogCutoff(time.Now()))
	if err != nil {
		log.Printf("[retention] query_log: scan parts: %v", err)
		return
	}
	for _, p := range parts {
		if err := s.conn.Exec(ctx, queryLogDropSQL(p.id, s.onCluster())); err != nil {
			log.Printf("[retention] DROP PARTITION system.query_log/%s: %v%s", p.id, err, queryLogHint(err))
			continue
		}
		log.Printf("[retention] dropped system.query_log partition=%s rows=%d size=%s (all replicas)", p.id, p.rows, humanBytes(p.bytes))
	}
}
