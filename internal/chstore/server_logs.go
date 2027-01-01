package chstore

// server_logs.go — sunucu ajanının logları için ayrı tablo: DDL, yazım, tablo
// yoklaması (docs/plans/server-logs-table-spec.md §2-§3, §6).
//
// Neden `logs` değil: `logs` ORDER BY (service_name, severity_num, time) ve
// saklaması retention.logs'a bağlı; "bu sunucunun son N satırı" sorusu orada
// ucuz değil. Kolonlar `logs` ile AYNI 13 kolon, aynı sıra: satır tipi (Log)
// ve okuma eşlemesi yeniden kullanılır.
//
// Yazım yolu yalnız anahtar açıkken (ingest.server_logs, server_logs_settings.go)
// ve tablo her host'ta varken kullanılır; aksi her durumda kayıt bugünkü yola,
// `logs` tablosuna gider. Burada STATE tablosu okunmaz (RoundRobin havuzu,
// conn_strategy_test.go).

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"sync/atomic"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2"
)

// ServerLogsTable — çıplak tablo adı; kümede parçalar `_local`'dadır.
const ServerLogsTable = "server_logs"

// ServerLogsDefaultDays — saklama varsayılanı (operatör kararı: 3 gün,
// retention.logs'tan bağımsız). DDL ve EnforceRetention aynı sabiti okur.
const ServerLogsDefaultDays = 3

// serverLogsDDL — boot kataloğundaki CREATE (canonicalTables).
// migrations/0018_server_logs.sql bunun küme hâlidir (test eşitliği pinler).
//
// ORDER BY'a severity_num KONMAZ: `host_name = ? ORDER BY time DESC LIMIT N`
// ancak zaman host'un hemen ardındayken anahtar sırasıyla erken durabilir.
// ttl_only_drop_parts: partition ve TTL günlük, süresi dolan parça yeniden
// yazılmadan düşer (kümede tek silme yolu CH'nin TTL'i).
var serverLogsDDL = fmt.Sprintf(`CREATE TABLE IF NOT EXISTS server_logs (
			trace_id      String       DEFAULT '',
			span_id       String       DEFAULT '',
			time          DateTime64(9) CODEC(Delta, ZSTD(3)),
			severity_num  UInt8        DEFAULT 0,
			severity_text LowCardinality(String) DEFAULT '',
			body          String       CODEC(ZSTD(3)),
			service_name  LowCardinality(String),
			host_name     LowCardinality(String) DEFAULT '',
			attr_keys     Array(LowCardinality(String)),
			attr_values   Array(String) CODEC(ZSTD(3)),
			res_keys      Array(LowCardinality(String)),
			res_values    Array(String) CODEC(ZSTD(3)),
			scope_name    LowCardinality(String) DEFAULT '',
			INDEX idx_srvlog_sev severity_num TYPE set(0) GRANULARITY 1,
			INDEX idx_srvlog_body body TYPE tokenbf_v1(32768, 3, 0) GRANULARITY 4,
			INDEX idx_srvlog_trace trace_id TYPE bloom_filter(0.01) GRANULARITY 4
		) ENGINE = MergeTree()
		PARTITION BY toDate(time)
		ORDER BY (host_name, time)
		TTL toDate(time) + INTERVAL %d DAY
		SETTINGS index_granularity = 8192, ttl_only_drop_parts = 1`, ServerLogsDefaultDays)

// withoutOptionalTableDDL — SAF: katalogdan server_logs ve k8s_events CREATE'lerini çıkarır.
// Yalnız dış Distributed + cluster_name boş kipinde kullanılır: orada CREATE
// olduğu gibi gider, bağlanılan tek düğümde yerel tablo doğar ve RoundRobin
// yazım öbür düğümlerde hata alır. O kurulumda tabloyu operatör
// migrations/0018_server_logs.sql ve 0019_k8s_events.sql ile kurar.
func withoutOptionalTableDDL(tables []string) []string {
	out := make([]string, 0, len(tables))
	for _, q := range tables {
		if !isOptionalTableDDL(q) {
			out = append(out, q)
		}
	}
	return out
}

// serverLogsColumns — INSERT kolon listesi; sıra serverLogAppendArgs ile AYNI
// (test DDL sırasıyla da karşılaştırır).
var serverLogsColumns = []string{
	"trace_id", "span_id", "time", "severity_num", "severity_text",
	"body", "service_name", "host_name",
	"attr_keys", "attr_values", "res_keys", "res_values", "scope_name",
}

func serverLogAppendArgs(l *Log) []any {
	return []any{
		l.TraceID, l.SpanID, l.Time, l.SeverityNum, l.SeverityText,
		l.Body, l.ServiceName, l.HostName,
		l.AttrKeys, l.AttrValues, l.ResKeys, l.ResValues, l.ScopeName,
	}
}

func serverLogsInsertSQL() string {
	return "INSERT INTO " + ServerLogsTable + " (" + strings.Join(serverLogsColumns, ", ") + ")"
}

// serverLogsFallbackRows — tablo yokken `logs`'a yazılan satırlar (pod-yerel).
var serverLogsFallbackRows atomic.Uint64

// ServerLogsFallbackRows — kabul edildikten sonra tablo hazır olmadığı için
// bugünkü yola (`logs`) yazılan satır sayısı.
func ServerLogsFallbackRows() uint64 { return serverLogsFallbackRows.Load() }

// isServerLogsTableAbsent — SAF: hata "tablo (bir shard'da) yok" mu? Kod 60:
// ad bağlanılan düğümde ya da ifadeyi koşan shard'da yok. Kod 279
// (ALL_CONNECTION_TRIES_FAILED): Distributed bağlantı kurarken tabloyu shard'ın
// hiçbir ulaşılan replikasında bulamadı; aynı kod salt ağ kesintisinde de
// gelir, ayıran metindir (CH 26.3'te gerçek kümede ölçüldü).
func isServerLogsTableAbsent(err error) bool {
	if isCHUnknownTable(err) {
		return true
	}
	var ex *clickhouse.Exception
	return errors.As(err, &ex) && ex.Code == 279 && strings.Contains(ex.Message, "There is no table")
}

// InsertServerLogs — server_logs tüketicisinin yazıcısı.
//
// Tablo YOKSA parti kaybolmaz: aynı parti `logs`'a yazılır ve yönlendirme bir
// sonraki başarılı yoklamaya kadar kapanır. Hata iki yerden gelir: çıplak ad
// bağlanılan düğümde yoksa PrepareBatch'ten (hiç satır gitmedi); bir shard'ın
// `_local`'ı eksikse Send'den. İkincide öbür shard'lar kendi paylarını yazmış
// olabilir, o satırlar iki tabloda da durur: kayıp yerine bu seçildi (yeniden
// deneme de aynı satırları yine yazardı). Başka hiçbir hatada yedek yazım YOK.
//
// Yönlendirme kapandığında kuyrukta kalan partiler server_logs denenmeden
// `logs`'a gider.
func (s *Store) InsertServerLogs(ctx context.Context, logs []*Log) error {
	if st := CurrentServerLogs(); !st.Settings.Enabled || st.TableReady {
		err := s.sendServerLogs(ctx, logs)
		if !isServerLogsTableAbsent(err) {
			return err // nil dahil
		}
		markServerLogsTableMissing(time.Now())
		log.Printf("[server-logs] tablo bulunamadı — %d kayıt logs tablosuna yazılıyor: %v", len(logs), err)
	}
	if err := s.InsertLogs(ctx, logs); err != nil {
		return err
	}
	serverLogsFallbackRows.Add(uint64(len(logs)))
	return nil
}

func (s *Store) sendServerLogs(ctx context.Context, logs []*Log) error {
	batch, err := s.ingestWriteConn().PrepareBatch(asyncInsertCtx(ctx), serverLogsInsertSQL())
	if err != nil {
		return fmt.Errorf("prepare server_logs: %w", err)
	}
	for _, l := range logs {
		if err := batch.Append(serverLogAppendArgs(l)...); err != nil {
			return fmt.Errorf("append server log: %w", err)
		}
	}
	return batch.Send()
}

// ServerLogsTableStatus — tablo kaç replikada kurulu.
type ServerLogsTableStatus struct {
	// Ready — yazıma hazır: tablo (kümede `_local` + sarmalayıcı) her
	// replikada var.
	Ready     bool   `json:"ready"`
	Replicas  uint64 `json:"replicas"`
	WithTable uint64 `json:"withTable"`
}

// optionalTableStatusSQL — SAF. skip_unavailable_shards = 0: cevap vermeyen
// replika "tablo yok" DEĞİL, hatadır (çağıran son bilinen değeri korur);
// reachableOnly (1) yalnız cevap verenleri sayar.
// Satır sayılır, hostName() DEĞİL: her replika bir ad için en çok bir satır
// döndürür ve aynı makinede birden çok ClickHouse çalışabilir. Küme adı
// tırnaklanır, kalıpla süzülmez (tire, nokta, baştaki rakam geçerlidir).
func optionalTableStatusSQL(table, cluster string, reachableOnly bool) string {
	skip := "0"
	if reachableOnly {
		skip = "1"
	}
	tables, one := "system.tables", "system.one"
	if cluster != "" {
		c := quoteCHIdent(cluster)
		tables = "clusterAllReplicas(" + c + ", system.tables)"
		one = "clusterAllReplicas(" + c + ", system.one)"
	}
	return `
		SELECT (SELECT count() FROM ` + one + `),
		       countIf(name = '` + table + `'),
		       countIf(name = '` + table + `_local')
		FROM ` + tables + `
		WHERE database = ? AND name IN ('` + table + `', '` + table + `_local')
		SETTINGS max_execution_time = 5, skip_unavailable_shards = ` + skip
}

// serverLogsStatusFrom — SAF: ham sayılar → durum. Kümede iki ad da her
// replikada olmalı: yalnız sarmalayıcı varsa yazım uzak parçada kaybolur.
func serverLogsStatusFrom(clustered bool, replicas, bare, local uint64) ServerLogsTableStatus {
	have := bare
	if clustered {
		have = min(bare, local)
	}
	return ServerLogsTableStatus{Ready: replicas > 0 && have >= replicas, Replicas: replicas, WithTable: have}
}

const serverLogsProbeTimeout = 6 * time.Second

// ServerLogsTableStatus — server_logs için canlı yoklama.
func (s *Store) ServerLogsTableStatus(ctx context.Context) (ServerLogsTableStatus, error) {
	return s.optionalTableStatus(ctx, ServerLogsTable, false)
}

// optionalTableStatus — canlı yoklama. Dış Distributed + cluster_name boş
// kipinde küme adı `spans` sarmalayıcısından okunur (discoverSpansCluster).
func (s *Store) optionalTableStatus(ctx context.Context, table string, reachableOnly bool) (ServerLogsTableStatus, error) {
	ctx, cancel := context.WithTimeout(ctx, serverLogsProbeTimeout)
	defer cancel()
	cluster := strings.TrimSpace(s.cfg.ClusterName)
	if cluster == "" && s.spansIsExternalDistributed(ctx) {
		if cluster = s.discoverSpansCluster(ctx); cluster == "" {
			return ServerLogsTableStatus{}, fmt.Errorf("%s: küme adı okunamadı", table)
		}
	}
	var replicas, bare, local uint64
	if err := s.conn.QueryRow(ctx, optionalTableStatusSQL(table, cluster, reachableOnly), s.cfg.Database).Scan(&replicas, &bare, &local); err != nil {
		return ServerLogsTableStatus{}, fmt.Errorf("%s yoklaması: %w", table, err)
	}
	return serverLogsStatusFrom(cluster != "", replicas, bare, local), nil
}
