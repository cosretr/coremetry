package chstore

// retention_mv.go — v0.10.263 (perf profili §7 madde 7, S2 ⭐ + S5):
// MV depolarında partition düşürme — ŞEMA DEĞİŞİKLİĞİ YOK.
//
// S2 ⭐ ölçümü: spanmetrics_1s satır TTL'i 6 saat ama partition günlük;
// TTL merge'leri eski part'lara uğramadığından 397 saat tutulmuş. S5:
// trace_summary_5m / trace_service_index_5m TTL 90 gün, ham spans 30 gün
// (retention.spans ayarlanabilir) → MV'ler 3× uzun yaşıyor, id'leri
// çözülemeyen trace'lere işaret ediyor (disk + tarama).
//
// Audit reçetesi saatlik PARTITION + ttl_only_drop_parts idi = combined MV
// DROP+RECREATE (prod'da rolling-deploy okuma-hatası penceresi, migration).
// Bunun yerine mevcut saatlik retention enforcer'ı (StartRetentionEnforcer,
// v0.5.320: DROP PARTITION ile CH'nin merge-tabanlı TTL'ini beklemez) MV
// depolarına genişletiliyor: trace MV'leri retention.spans + 1 gün,
// spanmetrics_1s 1 gün, spanmetrics_10s 2 gün (row TTL'iyle aynı). Günlük
// partition'da "1 gün" = dün ve öncesi düşer, bugünkü part kalır (≤48 s
// yerine 397 s). Bir gün ilerisi saatlik partition istenirse migration.
//
// Combined MV'nin deposu `.inner_id.<uuid>`; ad host'lar arasında AYRIŞMIŞ
// olabilir (v0.9.620 dersi) → mvInnerTablesCluster küme genelinde çözer,
// her uuid için ayrı ALTER, hataları tek satır log. execDDL BİLEREK
// kullanılmıyor: adaptDDL tablo adına göre yeniden yazar ve MV'yi verirdi
// (applyExemplarColTTL emsali).

import (
	"context"
	"log"
	"strings"
	"time"
)

type mvRetentionTarget struct {
	mv   string
	days int
	// anySize — retention.spans'i izleyen depo: 50 GB sınırı aşılır (dropExpiredSQL).
	anySize bool
}

// mvRetentionTargets — SAF; testli. spansDays ≤ 0 → trace ve outbound MV'leri
// atlanır (retention kapalı/ayarsız), spanmetrics tabakaları, db_summary_10s,
// outbound_summary_10s ve db_statement_summary_10s sabit.
func mvRetentionTargets(spansDays int) []mvRetentionTarget {
	out := []mvRetentionTarget{
		{"spanmetrics_1s", 1, false},
		{"spanmetrics_10s", 2, false},
		// v0.10.2672 — db_summary_10s: satır TTL'i sabit 2 gün (spanmetrics_10s
		// emsali); günlük partition merge-tabanlı TTL'i beklemeden düşer.
		{dbTrendTable10s, 2, false},
		// v0.10.2673 — outbound_summary_10s: aynı sabit 2 gün (host düzeyi ikiz).
		{outboundTable10s, 2, false},
		// 2026-12-28 — db_statement_summary_10s: aynı sabit 2 gün.
		{dbStmtTrendTable10s, 2, false},
	}
	if spansDays > 0 {
		out = append(out,
			mvRetentionTarget{"trace_summary_5m", spansDays + 1, true},
			mvRetentionTarget{"trace_service_index_5m", spansDays + 1, true},
			mvRetentionTarget{traceIDTsMV, spansDays + 1, true},
		)
		// v0.10.2670 (External audit Dilim 2b, operatör kararı 2026-12-20) —
		// outbound_summary_5m/1m: yüksek hacimli span MV'leri, satır TTL'i
		// retention.spans (applyTraceMVTTL). Trace MV'leriyle aynı ufuk:
		// merge-tabanlı TTL'i beklemeden spans + 1 gün eski günlük partition
		// düşer.
		for _, mv := range outboundRetentionMVs {
			out = append(out, mvRetentionTarget{mv, spansDays + 1, true})
		}
	}
	return out
}

// mvDropPartitionSQL — SAF.
//
// v0.10.355 — Operator-reported (self-telemetri, coremetry-worker ERROR
// span'i): `ALTER TABLE .inner_id.<uuid> ON CLUSTER … DROP PARTITION
// 2026-08-16` → code 62 "Syntax error at position 13 (.)". İki sözleşme
// kırığı: (1) yorum "inner adı backtick'li gelir" diyordu, mvInnerTablesCluster
// ÇIPLAK ad döndürüyor (exemplar TTL yolu kendi backtick'ini basıyor) —
// isim sözleşme ilan etti, kimse zorlamadı; (2) partition DEĞERİ
// (`2026-08-16`) tırnaksız gömülüyordu — Date anahtarında geçersiz.
// Şimdi: ad burada backtick'lenir (zaten backtick'li gelirse çift olmaz),
// partition `partition_id` ile `DROP PARTITION ID '…'` — anahtar tipinden
// bağımsız. MV saklama temizliği v0.5.320'den beri bu şekilde hiç
// çalışmamıştı; MV'ler yalnız satır TTL'iyle (merge tabanlı, geç) küçülüyordu.
func mvDropPartitionSQL(inner, partitionID, onCluster string) string {
	name := "`" + strings.Trim(inner, "`") + "`"
	return "ALTER TABLE " + name + onCluster + " DROP PARTITION ID '" + strings.ReplaceAll(partitionID, "'", "") + "'"
}

// stripBackticks — system.parts.table backtick'siz saklar.
func stripBackticks(s string) string { return strings.Trim(s, "`") }

func (s *Store) enforceMVRetention(ctx context.Context, spansDays int) {
	for _, t := range mvRetentionTargets(spansDays) {
		name := s.mvStorageName(t.mv)
		inners := s.mvInnerTablesCluster(ctx, name)
		if len(inners) == 0 {
			continue // MV yok ya da TO-table — düşürülecek depo yok
		}
		cutoff := time.Now().AddDate(0, 0, -t.days)
		for _, inner := range inners {
			parts, err := s.oldPartitions(ctx, stripBackticks(inner), cutoff)
			if err != nil {
				log.Printf("[retention] %s (%s): parts: %v", t.mv, inner, err)
				continue
			}
			for _, p := range parts {
				stmt := dropExpiredSQL(inner, p.id, s.onCluster(), t.anySize)
				if err := s.conn.Exec(ctx, stmt); err != nil {
					// Ayrışmış uuid'de sahibi olmayan host code 60 verir — beklenen.
					log.Printf("[retention] %s DROP PARTITION %s: %v%s", t.mv, p.id, err, dropLimitHint(err))
					continue
				}
				log.Printf("[retention] dropped %s partition=%s (>%dd, %s)", t.mv, p.id, t.days, inner)
			}
		}
	}
}
