-- 0019_k8s_events.sql — Kubernetes olayları için ayrı tablo (dış Distributed prod).
-- Tasarım: docs/DECISIONS.md 2027-01-01, docs/operator/openshift-api.md.
--
-- KİM KOŞAR: yalnız OPERATÖR, elle, ve yalnız cluster_name BOŞ iken
-- (COREMETRY_CH_ALLOW_UNSET_CLUSTER=true). cluster_name doluysa ya da tek
-- düğümde bu dosyaya GEREK YOK: boot aynı tabloyu kurar
-- (internal/chstore/k8s_events.go). Gerekçe 0018_server_logs.sql ile aynı.
--
-- İki ifade boot'un küme kipinde ürettiğiyle aynıdır
-- (k8s_events_test.go TestK8sEventsMigrationMatchesBoot).
--
-- ÖN KOŞUL: `uptrace_all` yerine gerçek küme adı —
--   SELECT engine_full FROM system.tables WHERE name = 'spans';
-- ilk Distributed argümanı.
--
-- SONRA: tablo her replikada görününce (en geç 30 sn) olaylar buraya yazılır.
--
-- SAKLAMA: bu kipte Settings → Data retention değeri kaydedilir ama ALTER
-- uygulanamaz. Gün sayısı elle:
--   ALTER TABLE k8s_events_local ON CLUSTER uptrace_all
--     MODIFY TTL toDate(time) + INTERVAL <gün> DAY;
--
-- GERİ ALMA: 0019_k8s_events_rollback.sql.

CREATE TABLE IF NOT EXISTS k8s_events_local ON CLUSTER uptrace_all (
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
) ENGINE = ReplicatedMergeTree('/clickhouse/tables/{shard}/k8s_events', '{replica}')
PARTITION BY toDate(time)
ORDER BY (cluster, namespace, name, time)
TTL toDate(time) + INTERVAL 14 DAY
SETTINGS index_granularity = 8192, ttl_only_drop_parts = 1;

CREATE TABLE IF NOT EXISTS k8s_events ON CLUSTER uptrace_all AS k8s_events_local
ENGINE = Distributed(uptrace_all, currentDatabase(), k8s_events_local, cityHash64(cluster, namespace));
