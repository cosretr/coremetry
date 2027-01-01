package chstore

import (
	"context"
	"fmt"
	"log"
	"strconv"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/cache"
)

// Proactive retention enforcement — v0.5.320. Operator-reported:
// retention TTL on the schema is respected by ClickHouse only on
// background merges, and `merge_with_ttl_timeout` defaults to 4
// hours. At high ingest pressure a partition that meets the TTL
// can sit on disk for a full TTL period before CH gets around to
// dropping it. ALTER TABLE MODIFY TTL alone is fire-and-forget;
// it does not actively reclaim old partitions.
//
// EnforceRetention walks every retention-managed table, queries
// system.parts for the oldest day-bound partition, and DROP'ies
// partitions older than the configured horizon. DROP PARTITION is
// a metadata-only operation — instant, no merge required, frees
// disk immediately.
//
// Source of truth for retention days: same system_settings keys
// as RetentionSpec (retention.spans, retention.logs, etc.). Falls
// back to the table's CREATE-time TTL when no override is set,
// derived from the schema config the Store was constructed with.

type retentionTable struct {
	tableName   string
	settingsKey string // system_settings key for the override
	defaultDays int
}

// EnforceRetention drops every active partition older than the
// configured retention horizon on each retention-managed table.
// Idempotent: re-running on a clean state is a no-op. Logs every
// drop with size so the operator can audit storage reclaim from
// the server log.
func (s *Store) EnforceRetention(ctx context.Context) error {
	tables := []retentionTable{
		{"spans", "retention.spans", s.ret.SpansDays},
		{"logs", "retention.logs", s.ret.LogsDays},
		{"metric_points", "retention.metrics", s.ret.MetricsDays},
		{"profiles", "retention.profiles", s.ret.SpansDays}, // profiles share spans default
		// v0.8.328 — exemplars ride the SPANS horizon (key AND default): an
		// exemplar outliving its trace is a dead link. Mirrors the
		// SetRetention plan entry.
		{"exemplars", "retention.spans", s.ret.SpansDays},
		// v0.8.329 — span links (both directions) ride the SPANS horizon
		// too: a link outliving its spans is a dead edge either way it's
		// traversed. Mirrors the SetRetention plan entries.
		{"span_links", "retention.spans", s.ret.SpansDays},
		{"span_links_reverse", "retention.spans", s.ret.SpansDays},
		{ServerLogsTable, ServerLogsRetentionKey, ServerLogsDefaultDays},
		{K8sEventsTable, K8sEventsRetentionKey, K8sEventsDefaultDays},
	}
	overrides, err := s.GetRetention(ctx)
	if err != nil {
		// Ayar okunamadı: varsayılan günlerle silmek operatörün seçtiği süreden
		// erken silebilir. Bu tur atlanır, saat başı yeniden denenir.
		return fmt.Errorf("retention settings unreadable, nothing dropped: %w", err)
	}
	overrideMap := map[string]string{
		"retention.spans":      overrides.Spans,
		"retention.logs":       overrides.Logs,
		"retention.metrics":    overrides.Metrics,
		"retention.profiles":   overrides.Profiles,
		ServerLogsRetentionKey: overrides.ServerLogs,
		K8sEventsRetentionKey:  overrides.K8sEvents,
	}
	spansDays := 0
	for _, t := range tables {
		days, err := retentionDaysFor(overrideMap[t.settingsKey], t.defaultDays)
		if err != nil {
			log.Printf("[retention] %s: %v — skipped, nothing dropped", t.tableName, err)
			continue
		}
		if t.tableName == "spans" {
			spansDays = days
		}
		if days <= 0 {
			continue // retention disabled / unconfigured
		}
		if err := s.dropOldPartitions(ctx, t.tableName, days, t.settingsKey == "retention.spans"); err != nil {
			log.Printf("[retention] %s: %v", t.tableName, err)
			continue
		}
	}
	// v0.10.263 — MV depoları (retention_mv.go): trace MV'leri spans+1 gün,
	// spanmetrics_1s/10s 1/2 gün; TTL merge'lerini beklemeden partition düşer.
	// v0.10.2670 — outbound_summary_5m/1m da spans+1 gün.
	s.enforceMVRetention(ctx, spansDays)
	return nil
}

// dropOldPartitions — ufkun altında kalan günlük partition'ları düşürür.
//
// v0.10.2717 — iki kırık birden vardı, temizlik hiçbir kurulumda çalışmıyordu:
//  1. Küme kipinde veri `<tablo>_local`de durur, tarama çıplak adı (Distributed
//     sarmalayıcı, part'ı yok) yalnız bağlı düğümde arıyordu → hep boş liste.
//  2. Partition DEĞERİ (`2026-08-16`) tırnaksız gömülüyordu → code 62.
//
// Şimdi MV yoluyla aynı parçalar: depo adı, bütün replikalar, DROP PARTITION ID.
// anySize: 50 GB sınırı aşılır (dropExpiredSQL). execDDL kullanılmaz (adaptDDL adı yeniden yazardı; ad burada zaten çözülmüş).
func (s *Store) dropOldPartitions(ctx context.Context, table string, days int, anySize bool) error {
	storage, err := s.resolvedStorageName(ctx, table)
	if err != nil {
		return err // şekli okunamayan tabloda silme yapılmaz
	}
	parts, err := s.oldPartitions(ctx, storage, time.Now().AddDate(0, 0, -days))
	if err != nil {
		return fmt.Errorf("scan parts: %w", err)
	}
	dropped, rowsTotal, bytesTotal := 0, uint64(0), uint64(0)
	for _, p := range parts {
		if err := s.conn.Exec(ctx, dropExpiredSQL(storage, p.id, s.onCluster(), anySize)); err != nil {
			log.Printf("[retention] DROP PARTITION %s/%s: %v%s", storage, p.id, err, dropLimitHint(err))
			continue
		}
		dropped++
		rowsTotal += p.rows
		bytesTotal += p.bytes
		log.Printf("[retention] dropped %s partition=%s rows=%d bytes=%d", storage, p.id, p.rows, p.bytes)
	}
	if dropped > 0 {
		log.Printf("[retention] %s: dropped %d partitions older than %dd — reclaimed %d rows / %s (all replicas)",
			storage, dropped, days, rowsTotal, humanBytes(bytesTotal))
	}
	return nil
}

// dropLimitHint — SAF. ClickHouse tek seferde max_partition_size_to_drop'tan
// (varsayılan 50 GB) büyük partition'ı düşürmez. Trace verisi dışındaki
// tablolarda bu koruma aşılmaz: veri satır TTL'iyle, merge sırasında silinir.
func dropLimitHint(err error) string {
	if err == nil || !strings.Contains(err.Error(), "max_partition_size_to_drop") &&
		!strings.Contains(err.Error(), "TABLE_SIZE_EXCEEDS_MAX_DROP_SIZE_LIMIT") {
		return ""
	}
	return " (partition is larger than ClickHouse max_partition_size_to_drop; it will go with the table TTL instead)"
}

// dropExpiredSQL — SAF. anySize: süresi dolmuş gün boyutuna bakılmadan silinir
// (operatör onayı 2027-01-01: saklama 31 → 21 güne indi, 65–168 GiB'lık günler
// sınır yüzünden kaldı, disk boşalmadı). Yalnız retention.spans'i izleyen depolar.
func dropExpiredSQL(storage, partitionID, onCluster string, anySize bool) string {
	stmt := mvDropPartitionSQL(storage, partitionID, onCluster)
	if anySize {
		stmt += " SETTINGS max_partition_size_to_drop = 0"
	}
	return stmt
}

// oldPartition — düşürülecek partition; satır/bayt bütün replikaların toplamı.
type oldPartition struct {
	id          string
	rows, bytes uint64
}

// oldPartitions — max_time'ı cutoff'un altında kalan partition'lar; küme
// kipinde bütün replikalar taranır (yalnız birinde kalan part da sayılır).
// Sonuç ayrıca partitionExpired'dan geçer: silme iki bağımsız kanıt ister.
func (s *Store) oldPartitions(ctx context.Context, table string, cutoff time.Time) ([]oldPartition, error) {
	// Veritabanı adı AÇIK geçer: uzak host currentDatabase()'i kendi bağlamında
	// çözer ve küme taraması boş dönebilirdi (v0.10.826).
	db, err := s.currentDatabaseName(ctx)
	if err != nil {
		return nil, err
	}
	return s.oldPartitionsIn(ctx, db, table, cutoff)
}

func (s *Store) oldPartitionsIn(ctx context.Context, db, table string, cutoff time.Time) ([]oldPartition, error) {
	// v0.10.355 — partition_id (`20260816`), partition değeri (`2026-08-16`) değil:
	// DROP PARTITION ID '…' her anahtar tipinde geçerli.
	rows, err := s.conn.Query(ctx, `
		SELECT partition_id,
		       sum(rows)          AS row_count,
		       sum(bytes_on_disk) AS bytes
		FROM `+s.clusterSystemSource("parts")+`
		WHERE database = ? AND table = ? AND active = 1
		GROUP BY partition_id
		HAVING toUnixTimestamp64Nano(toDateTime64(max(max_time), 9)) < ?
		ORDER BY partition_id ASC
		LIMIT 400
		SETTINGS max_execution_time = 5`, db, table, cutoff.UnixNano())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []oldPartition
	for rows.Next() {
		var p oldPartition
		if err := rows.Scan(&p.id, &p.rows, &p.bytes); err != nil {
			return nil, err
		}
		if !partitionExpired(p.id, cutoff) {
			log.Printf("[retention] %s partition=%s kept: its id does not prove it is older than %s",
				table, p.id, cutoff.UTC().Format("2006-01-02"))
			continue
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// partitionExpired — SAF. Partition adının kendisi de eski olduğunu söylüyor mu?
// max_time tek kanıt olamaz: bazı ClickHouse sürümlerinde part'ın zaman üst
// verisi 1970 kalır ve bugünün verisi "çok eski" görünür. Günlük (yyyymmdd) ve
// aylık (yyyymm) anahtar tanınır, dönemin SONU cutoff'tan önce olmalı; başka
// biçim silinmez.
func partitionExpired(id string, cutoff time.Time) bool {
	var end time.Time
	switch len(id) {
	case 8:
		d, err := time.Parse("20060102", id)
		if err != nil {
			return false
		}
		end = d.AddDate(0, 0, 1)
	case 6:
		m, err := time.Parse("200601", id)
		if err != nil {
			return false
		}
		end = m.AddDate(0, 1, 0)
	default:
		return false
	}
	// Bozuk saatli kayıtların 1970 gününe düşen partition'ı da eskidir; gün adı
	// bunu açıkça söylüyorsa silinir (TTL de aynısını yapar).
	return !end.After(cutoff)
}

// retentionDaysFor — SAF. Kayıtlı ayar varsa o, yoksa varsayılan. Okunamayan
// ayar varsayılana DÖNMEZ: operatör daha uzun bir süre seçmiş olabilir ve
// varsayılan onun verisini erken silerdi.
func retentionDaysFor(override string, def int) (int, error) {
	if strings.TrimSpace(override) == "" {
		return def, nil
	}
	return parseRetentionDays(override)
}

// retentionLockKey is the Redis key for the distributed lock
// that gates retention enforcement. Single key across the
// cluster — whichever replica wins the SETNX runs DROP
// PARTITION, the rest skip. Pre-v0.5.341 all replicas ran the
// enforcement concurrently; CH serialised the DDL but the
// duplicate work + log noise + brief CH metadata-lock fight
// added up at scale.
const retentionLockKey = "coremetry:lock:retention-enforce"

// StartRetentionEnforcer runs EnforceRetention immediately, then
// every `interval` until ctx cancellation. Default interval is
// 1 hour when ≤ 0. Goroutine-friendly — caller is expected to
// invoke as `go s.StartRetentionEnforcer(ctx, 0, lock)`.
//
// Singleton-by-Redis-lock: each tick acquires retentionLockKey
// with a short 5-minute TTL (the enforcement itself runs in
// seconds; 5 min is generous headroom for a slow CH metadata
// op). Lock released after the tick. If a holder crashes
// mid-tick, the lease expires within 5 min and the next
// replica picks up the work — no manual recovery needed.
func (s *Store) StartRetentionEnforcer(ctx context.Context, interval time.Duration, lock cache.Lock) {
	if interval <= 0 {
		interval = time.Hour
	}
	// v0.5.429 — long-lived LeaderHolder. Hourly tick × old
	// 3*interval rule would lease for 3h (way too long for
	// failover); LeaderTTL clamps to 10min cap, refreshes at
	// ~3min. One pod owns the sweep, others sit idle.
	leader := cache.NewLeaderHolder(lock, retentionLockKey, cache.LeaderTTL(interval))
	leader.Start(ctx)
	runOnce := func() {
		if !leader.IsLeader() {
			return
		}
		if err := s.EnforceRetention(ctx); err != nil {
			log.Printf("[retention] sweep: %v", err)
		}
		s.enforceQueryLogRetention(ctx)
	}
	runOnce() // immediate first sweep so a fresh deploy reclaims disk within seconds, not an hour
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			runOnce()
		}
	}
}

// parseRetentionDays is a smaller cousin of parseRetention that
// returns the day-count only. "30d" → 30; "48h" → 2; otherwise
// error. Hours rounded up to one day so we don't drop a part
// whose age sits between 23h and 47h.
func parseRetentionDays(s string) (int, error) {
	s = strings.TrimSpace(strings.ToLower(s))
	m := retentionRe.FindStringSubmatch(s)
	if m == nil {
		return 0, fmt.Errorf("expected <n>h or <n>d, got %q", s)
	}
	n, _ := strconv.Atoi(m[1])
	if m[2] == "h" {
		// Round hours up to whole days. Below-1d retentions are
		// a power-user case; the enforcer drops at day granularity
		// because that's what the partition layout exposes.
		days := (n + 23) / 24
		if days == 0 {
			days = 1
		}
		return days, nil
	}
	return n, nil
}

// humanBytes — short human-readable size string for log lines.
// 1024 base; truncates to the first non-zero decimal so "1.2 GB"
// reads more naturally than "1234567890 B".
func humanBytes(b uint64) string {
	const k = 1024
	if b < k {
		return fmt.Sprintf("%d B", b)
	}
	div, exp := uint64(k), 0
	for n := b / k; n >= k; n /= k {
		div *= k
		exp++
	}
	return fmt.Sprintf("%.1f %ciB",
		float64(b)/float64(div), "KMGTPE"[exp])
}
