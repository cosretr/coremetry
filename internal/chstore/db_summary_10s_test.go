package chstore

import (
	"regexp"
	"strings"
	"testing"

	"github.com/cilcenk/coremetry/internal/config"
)

// db_summary_10s_test.go — v0.10.2672 (operatör kararı 2026-12-20, "grafikler
// daha güzel gözüksün"): db_summary_1m'in 10 saniyelik ikizi. Pinlenen
// sözleşme (db_summary_1m_test.go emsali):
//
//  1. katalogda ve dilimin SONUNDA (konumsal pinler);
//  2. DDL golden — tek düğüm metni birebir;
//  3. 1m ikizinden TÜRETİLEBİLİR: yalnız ad / kova / TTL değişir — instance /
//     db_name zinciri, WHERE, dört state kolonu ayrışırsa grafik karolarla
//     ve 1m / 5m serisiyle çelişir;
//  4. küme kipi: `_local` + Replicated + FROM spans_local + Distributed
//     sarmalayıcı, kardeşle aynı shard anahtarı;
//  5. purge listesi + örnekleme ağırlığı kaydı + kapsama probu;
//  6. TTL sabit 2 gün ve saatlik partition enforcer'ı 2 gün (spans
//     retention'ı izlemez — spansRetentionMVs'te YOK).

const dbSummary10sGolden = `CREATE MATERIALIZED VIEW IF NOT EXISTS db_summary_10s ENGINE = AggregatingMergeTree ` +
	`PARTITION BY toDate(time_bucket) ORDER BY (db_system, instance, db_name, time_bucket) ` +
	`TTL toDate(time_bucket) + INTERVAL 2 DAY SETTINGS index_granularity = 8192 AS SELECT db_system, ` +
	`coalesce( nullIf(peer_service, ''), nullIf(attr_values[indexOf(attr_keys, 'server.address')], ''), ` +
	`nullIf(attr_values[indexOf(attr_keys, 'net.peer.name')], ''), nullIf(attr_values[indexOf(attr_keys, 'db.host')], ''), ` +
	`nullIf(attr_values[indexOf(attr_keys, 'db.name')], ''), nullIf(service_name, ''), 'unknown' ) AS instance, ` +
	`coalesce(nullIf(attr_values[indexOf(attr_keys, 'db.name')], ''), 'default') AS db_name, ` +
	`toStartOfInterval(time, INTERVAL 10 SECOND) AS time_bucket, countState() AS span_count_state, ` +
	`countIfState(status_code = 'error') AS error_count_state, sumState(duration) AS duration_sum_state, ` +
	`quantilesTDigestState(0.5, 0.95, 0.99)(duration) AS duration_q_state FROM spans WHERE db_system != '' ` +
	`GROUP BY db_system, instance, db_name, time_bucket`

func TestDBSummary10sCatalogueLast(t *testing.T) {
	names := canonicalMVNames()
	// v0.10.2673 — ardına outbound_summary_10s (pini outbound_summary_10s_test.go).
	// 2026-12-28 — ardına db_statement_summary_10s (pini dbstmt_trend_10s_test.go).
	if names[len(names)-3] != "db_summary_10s" {
		t.Fatalf("db_summary_10s outbound_summary_10s'ten hemen önce olmalı: %v", names[len(names)-4:])
	}
	// mvDDLByName ön-ek tuzağı: 1m adı 10s'i, 10s adı 1m'i bulmamalı.
	if strings.Contains(canonicalMVDDL("db_summary_1m"), "INTERVAL 10 SECOND") ||
		strings.Contains(canonicalMVDDL("db_summary_10s"), "INTERVAL 1 MINUTE") {
		t.Fatal("db_summary_1m / db_summary_10s ad çözümü çakıştı")
	}
}

func TestDBSummary10sDDLGolden(t *testing.T) {
	got := sqlNormalize(canonicalMVDDL("db_summary_10s"))
	if got != dbSummary10sGolden {
		t.Fatalf("DDL golden'dan saptı:\n got: %s\nwant: %s", got, dbSummary10sGolden)
	}
	if strings.Contains(got, "quantilesState(") {
		t.Fatal("rezervuar quantilesState yasak — quantilesTDigestState")
	}
}

func TestDBSummary10sDerivesFrom1m(t *testing.T) {
	sib := sqlNormalize(canonicalMVDDL("db_summary_1m"))
	derived := strings.NewReplacer(
		"db_summary_1m", "db_summary_10s",
		"INTERVAL 1 MINUTE", "INTERVAL 10 SECOND",
		"INTERVAL 7 DAY", "INTERVAL 2 DAY",
	).Replace(sib)
	if got := sqlNormalize(canonicalMVDDL("db_summary_10s")); derived != got {
		t.Fatalf("db_summary_10s 1m ikizinden yalnız ad/kova/TTL ile ayrışmalı:\n1m→10s: %s\n    10s: %s", derived, got)
	}
	states := regexp.MustCompile(`AS ([a-z_]+_state)`)
	if a, b := states.FindAllStringSubmatch(sib, -1), states.FindAllStringSubmatch(canonicalMVDDL("db_summary_10s"), -1); len(a) != 4 || len(b) != 4 {
		t.Fatalf("state kolon sayısı %d vs %d", len(a), len(b))
	}
}

func TestDBSummary10sClusterDDL(t *testing.T) {
	if !highVolumeTables["db_summary_10s"] || !tablesWithoutTraceID["db_summary_10s"] ||
		defaultShardPolicy["db_summary_10s"] != defaultShardPolicy["db_summary_1m"] {
		t.Fatal("üç kayıt (highVolumeTables / tablesWithoutTraceID / shard anahtarı) kardeşle aynı olmalı")
	}
	s := &Store{cfg: config.CHConfig{ClusterName: "c", ReplicaPath: "/p"}}
	got := s.adaptDDL(canonicalMVDDL("db_summary_10s"))
	if len(got) != 2 {
		t.Fatalf("küme kipi: _local MV + Distributed sarmalayıcı beklenir, %d ifade", len(got))
	}
	local := sqlNormalize(got[0])
	for _, want := range []string{
		"CREATE MATERIALIZED VIEW IF NOT EXISTS db_summary_10s_local ON CLUSTER `c` ",
		"ENGINE = ReplicatedAggregatingMergeTree('/p/{shard}/db_summary_10s', '{replica}')",
		"FROM spans_local WHERE db_system != ''",
		"TTL toDate(time_bucket) + INTERVAL 2 DAY",
	} {
		if !strings.Contains(local, want) {
			t.Errorf("_local DDL %q taşımıyor:\n%s", want, local)
		}
	}
	const wrap = "CREATE TABLE IF NOT EXISTS db_summary_10s ON CLUSTER `c` AS db_summary_10s_local " +
		"ENGINE = Distributed(`c`, currentDatabase(), db_summary_10s_local, cityHash64(db_system))"
	if got[1] != wrap {
		t.Errorf("Distributed sarmalayıcı golden'dan saptı:\n got: %s\nwant: %s", got[1], wrap)
	}
}

func TestDBSummary10sRegistrations(t *testing.T) {
	purged := false
	for _, n := range telemetryPurgeTables {
		purged = purged || n == "db_summary_10s"
	}
	if !purged {
		t.Error("db_summary_10s telemetri purge listesinde yok")
	}
	if len(weightedMVs["db_summary_10s"]) != len(weightedMVs["db_summary_1m"]) || len(weightedMVs["db_summary_10s"]) == 0 {
		t.Error("weightedMVs kaydı 1m ikiziyle aynı olmalı (wRED)")
	}
	if !strings.Contains(priorSourceProbeSQL[priorSrcDBSummary10s], "FROM db_summary_10s ") {
		t.Errorf("kapsama probu yanlış tablo: %s", priorSourceProbeSQL[priorSrcDBSummary10s])
	}
	// Sabit 2 gün: spans retention'ı izlemez, enforcer'da her iki durumda 2.
	for _, spansDays := range []int{0, 30} {
		found := false
		for _, tg := range mvRetentionTargets(spansDays) {
			if tg.mv == "db_summary_10s" {
				found = tg.days == 2
			}
		}
		if !found {
			t.Errorf("spansDays=%d: enforcer hedefi db_summary_10s 2 gün değil", spansDays)
		}
	}
	for _, mv := range spansRetentionMVs() {
		if mv == "db_summary_10s" {
			t.Error("db_summary_10s spansRetentionMVs'te olmamalı (TTL sabit 2 gün)")
		}
	}
}
