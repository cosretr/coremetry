-- 0018_server_logs.sql — sunucu ajanı logları için ayrı tablo (dış Distributed prod).
-- Tasarım: docs/plans/server-logs-table-spec.md §3.
--
-- KİM KOŞAR: yalnız OPERATÖR, elle, ve yalnız cluster_name BOŞ iken
-- (COREMETRY_CH_ALLOW_UNSET_CLUSTER=true). O kipte Coremetry bu tabloyu
-- boot'ta KURMAZ: küme adı bilinmediğinden CREATE tek düğümde yerel bir tablo
-- bırakırdı. cluster_name doluysa ya da tek düğümde bu dosyaya GEREK YOK —
-- boot aynı tabloyu kurar (internal/chstore/server_logs.go).
--
-- İki ifade boot'un küme kipinde ürettiğiyle aynıdır
-- (server_logs_test.go TestServerLogsMigrationMatchesBoot): birini
-- değiştiren ötekini de değiştirir.
--
-- ÖN KOŞUL: `uptrace_all` yerine gerçek küme adı —
--   SELECT engine_full FROM system.tables WHERE name = 'spans';
-- ilk Distributed argümanı.
--
-- SONRA: Settings'teki sunucu logları anahtarı açılana dek tabloya yazılmaz;
-- anahtar tablo her replikada görünmeden açılmaz.
--
-- SAKLAMA: bu kipte Settings → Data retention değeri kaydedilir ama ALTER
-- uygulanamaz (sarmalayıcı TTL taşımaz). Gün sayısı elle:
--   ALTER TABLE server_logs_local ON CLUSTER uptrace_all
--     MODIFY TTL toDate(time) + INTERVAL <gün> DAY;
--
-- GERİ ALMA: önce anahtarı kapat, sonra 0018_server_logs_rollback.sql.

CREATE TABLE IF NOT EXISTS server_logs_local ON CLUSTER uptrace_all (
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
) ENGINE = ReplicatedMergeTree('/clickhouse/tables/{shard}/server_logs', '{replica}')
PARTITION BY toDate(time)
ORDER BY (host_name, time)
TTL toDate(time) + INTERVAL 14 DAY
SETTINGS index_granularity = 8192, ttl_only_drop_parts = 1;

CREATE TABLE IF NOT EXISTS server_logs ON CLUSTER uptrace_all AS server_logs_local
ENGINE = Distributed(uptrace_all, currentDatabase(), server_logs_local, cityHash64(host_name));
