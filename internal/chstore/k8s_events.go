package chstore

// k8s_events.go — Kubernetes olayları için ayrı tablo: DDL, yazım, tablo
// yoklaması, küme özeti, pod okuması (docs/DECISIONS.md 2027-01-01,
// docs/operator/openshift-api.md). Yazan tek yer internal/k8sevents.
//
// Neden `logs` değil: `logs` ORDER BY (service_name, severity_num, time);
// olaylarda service.name yoktur, hepsi tek "unknown" servisine yığılırdı ve
// "bu pod'un olayları" sorusu bütün günü okurdu. Saklaması da ayrıdır.
//
// Satır = API sunucusundan gelen bir olay BİLDİRİMİ. Kubernetes tekrar eden
// olayı aynı event_uid ile günceller (count artar) ve her güncelleme ayrı satır
// olur: okuyan event_uid'e göre en yüksek count'u alır, satır saymaz.
// Tablo append-only kalır (Replacing olsaydı günlük partition'lar arasında
// kopyalar yine birleşmezdi, /clickhouse-schema kural P1).
//
// Burada STATE tablosu okunmaz (RoundRobin havuzları, conn_strategy_test.go).

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2/lib/driver"
)

// K8sEventsTable — çıplak tablo adı; kümede parçalar `_local`'dadır.
const K8sEventsTable = "k8s_events"

// K8sEventsDefaultDays — saklama varsayılanı (operatör kararı: 14 gün).
const K8sEventsDefaultDays = 14

// k8sEventsDDL — boot kataloğundaki CREATE. migrations/0019_k8s_events.sql
// bunun küme hâlidir (test eşitliği pinler).
//
// ORDER BY'da kind YOK: ad öneki okuması (`name LIKE 'checkout-%'`) Deployment,
// ReplicaSet ve Pod olaylarını tek aralıkta bulur.
var k8sEventsDDL = fmt.Sprintf(`CREATE TABLE IF NOT EXISTS k8s_events (
			cluster       LowCardinality(String) DEFAULT '',
			namespace     LowCardinality(String) DEFAULT '',
			kind          LowCardinality(String) DEFAULT '',
			name          String       DEFAULT '' CODEC(ZSTD(3)),
			time          DateTime64(9) CODEC(Delta, ZSTD(3)),
			type          LowCardinality(String) DEFAULT '',
			reason        LowCardinality(String) DEFAULT '',
			message       String       CODEC(ZSTD(3)),
			count         UInt32       DEFAULT 1 CODEC(T64, ZSTD(3)),
			event_uid     String       DEFAULT '' CODEC(ZSTD(3)),
			object_uid    String       DEFAULT '' CODEC(ZSTD(3)),
			node          LowCardinality(String) DEFAULT '',
			component     LowCardinality(String) DEFAULT '',
			attr_keys     Array(LowCardinality(String)),
			attr_values   Array(String) CODEC(ZSTD(3)),
			res_keys      Array(LowCardinality(String)),
			res_values    Array(String) CODEC(ZSTD(3))
		) ENGINE = MergeTree()
		PARTITION BY toDate(time)
		ORDER BY (cluster, namespace, name, time)
		TTL toDate(time) + INTERVAL %d DAY
		SETTINGS index_granularity = 8192, ttl_only_drop_parts = 1`, K8sEventsDefaultDays)

// isOptionalTableDDL — SAF: kurulamazsa boot'u düşürmeyen, dış Distributed +
// cluster_name boş kipinde operatörün elle kurduğu tablolar (0018, 0019).
func isOptionalTableDDL(q string) bool { return q == serverLogsDDL || q == k8sEventsDDL }

// isOptionalTable — aynı küme, ada göre (saklama ALTER'ı eksik tabloda durmaz).
func isOptionalTable(name string) bool { return name == ServerLogsTable || name == K8sEventsTable }

// K8sEvent — bir satır.
type K8sEvent struct {
	Cluster               string // kayıttaki değişmez kimlik (EffectiveID), ad değil
	Namespace, Kind, Name string
	Time                  time.Time
	Type, Reason, Message string
	Count                 uint32
	EventUID, ObjectUID   string
	Node, Component       string
	AttrKeys, AttrValues  []string
	ResKeys, ResValues    []string
}

// k8sEventsColumns — INSERT kolon listesi; sıra k8sEventAppendArgs ile AYNI
// (test DDL sırasıyla da karşılaştırır).
var k8sEventsColumns = []string{
	"cluster", "namespace", "kind", "name", "time",
	"type", "reason", "message", "count", "event_uid", "object_uid",
	"node", "component",
	"attr_keys", "attr_values", "res_keys", "res_values",
}

func k8sEventAppendArgs(e *K8sEvent) []any {
	return []any{
		e.Cluster, e.Namespace, e.Kind, e.Name, e.Time,
		e.Type, e.Reason, e.Message, e.Count, e.EventUID, e.ObjectUID,
		e.Node, e.Component,
		e.AttrKeys, e.AttrValues, e.ResKeys, e.ResValues,
	}
}

func (s *Store) prepareK8sEvents(ctx context.Context) (driver.Batch, error) {
	return s.ingestWriteConn().PrepareBatch(asyncInsertCtx(ctx),
		"INSERT INTO "+K8sEventsTable+" ("+strings.Join(k8sEventsColumns, ", ")+")")
}

// InsertK8sEvents — bir yığını yazar; yeniden deneme çağırandadır (internal/k8sevents).
func (s *Store) InsertK8sEvents(ctx context.Context, events []*K8sEvent) error {
	batch, err := s.prepareK8sEvents(ctx)
	if err != nil {
		return fmt.Errorf("prepare k8s_events: %w", err)
	}
	for _, e := range events {
		if err := batch.Append(k8sEventAppendArgs(e)...); err != nil {
			return fmt.Errorf("append k8s event: %w", err)
		}
	}
	return batch.Send()
}

// K8sEventsTableStatus — tablo kaç replikada kurulu (canlı yoklama).
func (s *Store) K8sEventsTableStatus(ctx context.Context) (ServerLogsTableStatus, error) {
	return s.optionalTableStatus(ctx, K8sEventsTable, false)
}

const k8sEventsReadProbeSQL = `
		SELECT count() FROM (
			SELECT 1 FROM k8s_events WHERE time >= now() - INTERVAL 1 HOUR LIMIT 1
		)
		LIMIT 1
		SETTINGS max_execution_time = 5`

// k8sEventsReadWrite — tablo normal bağlantılardan okunup yazılabiliyor mu. Yazım
// yalnız hazırlanır (sunucu tabloyu ve kolonları doğrular), satır gönderilmez.
func (s *Store) k8sEventsReadWrite(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, serverLogsProbeTimeout)
	defer cancel()
	var n uint64
	if err := s.telemetryReadConn().QueryRow(ctx, k8sEventsReadProbeSQL).Scan(&n); err != nil {
		return fmt.Errorf("k8s_events okuma denemesi: %w", err)
	}
	batch, err := s.prepareK8sEvents(ctx)
	if err != nil {
		return fmt.Errorf("k8s_events yazma denemesi: %w", err)
	}
	return batch.Abort()
}

// K8sEventClusterStat — bir kümeden son 24 saatte ne yazıldı.
type K8sEventClusterStat struct {
	Cluster  string    `json:"cluster"`
	Rows     uint64    `json:"rows"`
	Warnings uint64    `json:"warnings"`
	LastAt   time.Time `json:"lastAt"`
}

const k8sEventsClusterStatsSQL = `
		SELECT cluster, uniq(event_uid, count) AS n, uniqIf(event_uid, count, type = 'Warning'), max(time)
		FROM k8s_events
		WHERE time >= toDateTime64(?, 9, 'UTC')
		GROUP BY cluster
		ORDER BY n DESC, cluster
		LIMIT 100
		SETTINGS max_execution_time = 5`

// K8sEventClusterStats — son 24 saat, kümeye göre bildirim sayısı. Yeniden listelemede
// ikinci kez yazılan satır bir sayılır (uniq, yaklaşık). Birkaç küçük kolon okur; yalnız ayar kartı açılınca koşar.
func (s *Store) K8sEventClusterStats(ctx context.Context, now time.Time) ([]K8sEventClusterStat, error) {
	rows, err := s.telemetryReadConn().Query(ctx, k8sEventsClusterStatsSQL, chDateTime64Arg(now.Add(-24*time.Hour)))
	if err != nil {
		return nil, fmt.Errorf("k8s_events özeti: %w", err)
	}
	defer rows.Close()
	out := []K8sEventClusterStat{}
	for rows.Next() {
		var c K8sEventClusterStat
		if err := rows.Scan(&c.Cluster, &c.Rows, &c.Warnings, &c.LastAt); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

const k8sEventsNewestSQL = `
		SELECT count(), max(time)
		FROM k8s_events
		WHERE cluster = ?
		  AND time >= toDateTime64(?, 9, 'UTC') AND time <= toDateTime64(?, 9, 'UTC')
		LIMIT 1
		SETTINGS max_execution_time = 10`

// K8sEventsNewest — kümenin [from, to] içindeki en yeni kaydının zamanı; kayıt
// yoksa sıfır. Yalnız bir kümenin olayları (yeniden) listelenmeden önce okunur.
func (s *Store) K8sEventsNewest(ctx context.Context, cluster string, from, to time.Time) (time.Time, error) {
	var (
		n      uint64
		newest time.Time
	)
	if err := s.telemetryReadConn().QueryRow(ctx, k8sEventsNewestSQL, cluster,
		chDateTime64Arg(from), chDateTime64Arg(to)).Scan(&n, &newest); err != nil {
		return time.Time{}, fmt.Errorf("k8s_events en yeni kayıt: %w", err)
	}
	if n == 0 {
		return time.Time{}, nil
	}
	return newest.UTC(), nil
}

// K8sEventFirstAttr — attr_keys anahtarı: olayın İLK görüldüğü an (RFC3339).
// Kolon değil, çünkü yalnız ayrıntıda gösterilir.
const K8sEventFirstAttr = "first_time"

// K8sObjectEventsLimit — bir nesne için dönen en çok olay.
const K8sObjectEventsLimit = 200

// K8sObjectEvent — tekrarları toplanmış tek olay.
type K8sObjectEvent struct {
	Type, Reason, Message, Component string
	Count                            uint32
	// First — Kubernetes'in bildirdiği ilk an; bilinmiyorsa sıfır.
	First, Last time.Time
}

// Takma ad kolon adıyla çakışmaz (count / time gölgelenirdi).
const k8sObjectEventsSQL = `
		SELECT argMax(type, (count, time)), argMax(reason, (count, time)),
		       argMax(message, (count, time)), argMax(component, (count, time)),
		       argMax(attr_values[indexOf(attr_keys, '` + K8sEventFirstAttr + `')], (count, time)),
		       max(count), max(time) AS last_at
		FROM k8s_events
		WHERE cluster = ? AND namespace = ? AND name = ? AND kind = ?
		  AND time >= toDateTime64(?, 9, 'UTC') AND time <= toDateTime64(?, 9, 'UTC')
		GROUP BY event_uid
		ORDER BY last_at DESC, event_uid
		LIMIT ?
		SETTINGS max_execution_time = 5`

// K8sObjectEvents — bir nesnenin [from, to] içindeki olayları, yeniden eskiye;
// aynı event_uid tek satır (en yüksek sayı, en yeni zaman). Kesildiyse true.
func (s *Store) K8sObjectEvents(ctx context.Context, cluster, namespace, kind, name string, from, to time.Time) ([]K8sObjectEvent, bool, error) {
	rows, err := s.telemetryReadConn().Query(ctx, k8sObjectEventsSQL, cluster, namespace, name, kind,
		chDateTime64Arg(from), chDateTime64Arg(to), K8sObjectEventsLimit+1)
	if err != nil {
		return nil, false, fmt.Errorf("k8s_events okuması: %w", err)
	}
	defer rows.Close()
	out := []K8sObjectEvent{}
	for rows.Next() {
		var (
			e     K8sObjectEvent
			first string
		)
		if err := rows.Scan(&e.Type, &e.Reason, &e.Message, &e.Component, &first, &e.Count, &e.Last); err != nil {
			return nil, false, err
		}
		e.First, _ = time.Parse(time.RFC3339Nano, first) // boş ya da bozuk: bilinmiyor
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, false, err
	}
	if len(out) > K8sObjectEventsLimit {
		return out[:K8sObjectEventsLimit], true, nil
	}
	return out, false, nil
}
