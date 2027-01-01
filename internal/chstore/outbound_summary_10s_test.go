package chstore

import (
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/config"
)

// outbound_summary_10s_test.go — v0.10.2673 (operatör kararı 2026-12-20,
// "grafikler daha güzel gözüksün, metrik kadar iyi"): outbound_summary_1m'in
// host düzeyi 10 saniyelik ikizi. Pinlenen sözleşme (db_summary_10s_test.go
// emsali):
//
//  1. katalogda, ardında yalnız db_statement_summary_10s (konumsal pinler);
//  2. DDL golden — host ifadesi tek düğüm metni birebir;
//  3. 1m ikiziyle AYNI host ifadesi, popülasyon ve dört state; yol / metot /
//     durum / servis boyutu YOK (kardinalite = host × ortam × kova);
//  4. küme kipi: `_local` + Replicated + FROM spans_local + Distributed,
//     kardeşle aynı shard anahtarı;
//  5. purge + örnekleme ağırlığı + kapsama probu + sabit 2 gün enforcer;
//  6. seçici: ≤ 3 sa (2026-12-28; önce 1 sa) VE başı son 24 sa içinde VE kapsıyor VE plan MV →
//     10 sn; aksi planın kovası. Trend dışı okumalar 10s tabloya GİREMEZ.

func outboundSummary10sGolden() string {
	return "CREATE MATERIALIZED VIEW IF NOT EXISTS outbound_summary_10s ENGINE = AggregatingMergeTree " +
		"PARTITION BY toDate(time_bucket) ORDER BY (host, deploy_env, time_bucket) " +
		"TTL toDate(time_bucket) + INTERVAL 2 DAY SETTINGS index_granularity = 8192, ttl_only_drop_parts = 1 " +
		"AS SELECT deploy_env, CAST(" + sqlNormalize(outboundHostSQL()) + " AS String) AS host, " +
		"toStartOfInterval(time, INTERVAL 10 SECOND) AS time_bucket, countState() AS span_count_state, " +
		"countIfState(status_code = 'error') AS error_count_state, sumState(duration) AS duration_sum_state, " +
		"quantilesTDigestState(0.5, 0.95, 0.99)(duration) AS duration_q_state FROM spans WHERE " +
		sqlNormalize(outboundSourceWhereSQL) + " GROUP BY deploy_env, host, time_bucket"
}

func TestOutboundSummary10sCatalogueLast(t *testing.T) {
	names := canonicalMVNames()
	// 2026-12-28 — ardına db_statement_summary_10s (pini dbstmt_trend_10s_test.go).
	if names[len(names)-2] != outboundTable10s {
		t.Fatalf("outbound_summary_10s, db_statement_summary_10s'ten hemen önce olmalı: %v", names[len(names)-3:])
	}
	if strings.Contains(canonicalMVDDL("outbound_summary_1m"), "INTERVAL 10 SECOND") ||
		strings.Contains(canonicalMVDDL(outboundTable10s), "INTERVAL 1 MINUTE") {
		t.Fatal("outbound_summary_1m / outbound_summary_10s ad çözümü çakıştı")
	}
}

func TestOutboundSummary10sDDLGolden(t *testing.T) {
	got := sqlNormalize(canonicalMVDDL(outboundTable10s))
	if want := outboundSummary10sGolden(); got != want {
		t.Fatalf("DDL golden'dan saptı:\n got: %s\nwant: %s", got, want)
	}
	// Host ifadesinin kendisi de sabit metin (gateway dönüşümü + peer zinciri).
	for _, must := range []string{"extractGroups(coalesce(nullIf(attr_values[indexOf(attr_keys, 'url.full')], '')",
		"coalesce(nullIf(peer_service, ''), nullIf(attr_values[indexOf(attr_keys, 'server.address')], '')"} {
		if !strings.Contains(got, must) {
			t.Errorf("host ifadesi %q taşımıyor", must)
		}
	}
}

// 1m ikiziyle aynı host / popülasyon / state; boyutlar yalnız host + ortam.
func TestOutboundSummary10sMatches1m(t *testing.T) {
	fine := sqlNormalize(canonicalMVDDL(outboundTableFine))
	ten := sqlNormalize(canonicalMVDDL(outboundTable10s))
	for _, shared := range []string{
		"CAST(" + sqlNormalize(outboundHostSQL()) + " AS String) AS host",
		"FROM spans WHERE " + sqlNormalize(outboundSourceWhereSQL) + " GROUP BY",
		"countState() AS span_count_state",
		"countIfState(status_code = 'error') AS error_count_state",
		"sumState(duration) AS duration_sum_state",
		"quantilesTDigestState(0.5, 0.95, 0.99)(duration) AS duration_q_state",
		"PARTITION BY toDate(time_bucket)",
	} {
		if !strings.Contains(fine, shared) || !strings.Contains(ten, shared) {
			t.Errorf("1m ile 10s %q üzerinde ayrıştı", shared)
		}
	}
	for _, dropped := range []string{"AS path", "AS method", "AS status_class", "service_name,", "LowCardinality"} {
		if strings.Contains(ten, dropped) {
			t.Errorf("10s tablo %q taşımamalı (host düzeyi, sınırlı kardinalite)", dropped)
		}
	}
	if strings.Contains(ten, "POPULATE") || strings.Contains(ten, "quantilesState(") || strings.Contains(ten, "?") {
		t.Fatal("POPULATE / rezervuar quantilesState / '?' yasak")
	}
}

func TestOutboundSummary10sClusterDDL(t *testing.T) {
	if !highVolumeTables[outboundTable10s] || !tablesWithoutTraceID[outboundTable10s] ||
		defaultShardPolicy[outboundTable10s] != defaultShardPolicy[outboundTableFine] {
		t.Fatal("üç kayıt (highVolumeTables / tablesWithoutTraceID / shard anahtarı) kardeşle aynı olmalı")
	}
	s := &Store{cfg: config.CHConfig{ClusterName: "c", ReplicaPath: "/p"}}
	got := s.adaptDDL(canonicalMVDDL(outboundTable10s))
	if len(got) != 2 {
		t.Fatalf("küme kipi: _local MV + Distributed sarmalayıcı beklenir, %d ifade", len(got))
	}
	local := sqlNormalize(got[0])
	for _, want := range []string{
		"CREATE MATERIALIZED VIEW IF NOT EXISTS outbound_summary_10s_local ON CLUSTER `c` ",
		"ENGINE = ReplicatedAggregatingMergeTree('/p/{shard}/outbound_summary_10s', '{replica}')",
		"FROM spans_local WHERE kind = 'client'",
		"TTL toDate(time_bucket) + INTERVAL 2 DAY",
	} {
		if !strings.Contains(local, want) {
			t.Errorf("_local DDL %q taşımıyor:\n%s", want, local)
		}
	}
	const wrap = "CREATE TABLE IF NOT EXISTS outbound_summary_10s ON CLUSTER `c` AS outbound_summary_10s_local " +
		"ENGINE = Distributed(`c`, currentDatabase(), outbound_summary_10s_local, cityHash64(host))"
	if got[1] != wrap {
		t.Errorf("Distributed sarmalayıcı golden'dan saptı:\n got: %s\nwant: %s", got[1], wrap)
	}
}

func TestOutboundSummary10sRegistrations(t *testing.T) {
	purged := false
	for _, n := range telemetryPurgeTables {
		purged = purged || n == outboundTable10s
	}
	if !purged {
		t.Error("outbound_summary_10s telemetri purge listesinde yok")
	}
	if w := weightedMVs[outboundTable10s]; len(w) == 0 || len(w) != len(weightedMVs[outboundTableFine]) {
		t.Error("weightedMVs kaydı 1m ikiziyle aynı olmalı (wRED)")
	}
	if !strings.Contains(priorSourceProbeSQL[priorSrcOutboundSummary10s], "FROM outbound_summary_10s ") {
		t.Errorf("kapsama probu yanlış tablo: %s", priorSourceProbeSQL[priorSrcOutboundSummary10s])
	}
	for _, spansDays := range []int{0, 30} {
		found := false
		for _, tg := range mvRetentionTargets(spansDays) {
			if tg.mv == outboundTable10s {
				found = tg.days == 2
			}
		}
		if !found {
			t.Errorf("spansDays=%d: enforcer hedefi outbound_summary_10s 2 gün değil", spansDays)
		}
	}
	for _, mv := range append(spansRetentionMVs(), outboundRetentionMVs...) {
		if mv == outboundTable10s {
			t.Error("outbound_summary_10s retention.spans'i izlememeli (TTL sabit 2 gün)")
		}
	}
}

func TestOutboundTrendGrainFor(t *testing.T) {
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	fine := OutboundPlan{OutboundGrain: OutboundGrain{Table: outboundTableFine, BucketSec: 60}, MV: true}
	coarse := OutboundPlan{OutboundGrain: OutboundGrain{Table: outboundTableCoarse, BucketSec: 300}, MV: true}
	legacy := OutboundPlan{OutboundGrain: OutboundGrain{Table: outboundTableCoarse, BucketSec: 300}}
	cases := []struct {
		name     string
		plan     OutboundPlan
		from, to time.Time
		covers   bool
		table    string
		sec      int
	}{
		{"canlı 15 dk, kapsıyor", fine, now.Add(-15 * time.Minute), now, true, outboundTable10s, 10},
		{"canlı tam 1 sa dahil", fine, now.Add(-time.Hour), now, true, outboundTable10s, 10},
		{"1 sa + 1 sn → 1m", fine, now.Add(-time.Hour - time.Second), now, true, outboundTableFine, 60},
		{"3 sa → 1m", fine, now.Add(-3 * time.Hour), now, true, outboundTableFine, 60},
		{"kapsamıyor → 1m", fine, now.Add(-15 * time.Minute), now, false, outboundTableFine, 60},
		{"başı tam 24 sa önce dahil", fine, now.Add(-24 * time.Hour), now.Add(-23 * time.Hour), true, outboundTable10s, 10},
		{"başı 24 sa + 1 sn önce → 1m", fine, now.Add(-24*time.Hour - time.Second), now.Add(-23 * time.Hour), true, outboundTableFine, 60},
		{"plan 5m (1m kapsamıyor), 10s kapsıyor", coarse, now.Add(-30 * time.Minute), now, true, outboundTable10s, 10},
		{"eski okuma (MV yok) → plan", legacy, now.Add(-15 * time.Minute), now, true, outboundTableCoarse, 300},
		{"sıfır pencere", fine, now, now, true, outboundTableFine, 60},
		{"ters pencere", fine, now, now.Add(-time.Minute), true, outboundTableFine, 60},
		{"gelecekteki başlangıç yakın sayılır", fine, now.Add(time.Minute), now.Add(10 * time.Minute), true, outboundTable10s, 10},
	}
	for _, c := range cases {
		g := outboundTrendGrainFor(c.plan, c.from, c.to, now, c.covers)
		if g.Table != c.table || g.BucketSec != c.sec {
			t.Errorf("%s: got %s/%d, want %s/%d", c.name, g.Table, g.BucketSec, c.table, c.sec)
		}
	}
	// Boş Trend → planın kendi grenliği (liste / yol planları).
	if g := fine.TrendGrain(); g != fine.OutboundGrain {
		t.Errorf("boş Trend plan grenliğine düşmeli: %+v", g)
	}
	// nil Store: prob yok → eski okuma, trend de plan.
	var s *Store
	if p := s.OutboundHostPlan(t.Context(), now.Add(-time.Hour), now); p.MV || p.TrendGrain().Table == outboundTable10s {
		t.Errorf("nil store 10s / MV planı döndü: %+v", p)
	}
}

// 10s tablo YALNIZ yolsuz + metotsuz host trendine girer; özet, çağıranlar,
// yollar, liste ve sparkline beyaz listesinde yok.
func TestOutbound10sTableWhitelist(t *testing.T) {
	to := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	from := to.Add(-time.Hour)
	host := outboundTrendSQL(outboundTable10s, false, false, true)
	if !strings.Contains(host, "FROM outbound_summary_10s\n") || !strings.Contains(host, "WHERE host = ?") ||
		!strings.Contains(host, "AND deploy_env = ?") || !strings.Contains(host, "LIMIT ") ||
		!strings.Contains(host, "max_execution_time = ") || !strings.Contains(host, "time_bucket >= ? AND time_bucket < ?") {
		t.Fatalf("10s host trendi:\n%s", host)
	}
	if n, want := strings.Count(host, "?"), len(outboundArgs("h", nil, "", from, to, "e", "")); n != want {
		t.Errorf("10s trend: %d bind, arg kurucusu %d", n, want)
	}
	for name, sql := range map[string]string{
		"odak trend":       outboundTrendSQL(outboundTable10s, true, false, false),
		"odak trend metot": outboundTrendSQL(outboundTable10s, true, true, false),
		"özet":             outboundSummarySQL(outboundTable10s, false),
		"çağıranlar":       outboundCallersSQL(outboundTable10s, false),
		"yollar":           outboundPathsSQL(outboundTable10s, OutboundPathsSort{Key: "calls"}, false, false, false),
		"liste":            outboundHostsSQL(outboundTable10s, false, false, ""),
		"spark":            outboundSparkSQL(outboundTable10s, 60, false),
	} {
		if strings.Contains(sql, outboundTable10s) {
			t.Errorf("%s 10s tabloya girdi (yol / servis boyutu yok)", name)
		}
	}
	cov := weightCov{since: time.Unix(1, 0), full: true}
	if w := weighSQLWith(cov, host); !strings.Contains(w, "w_span_count_state") {
		t.Error("10s trendi ağırlıklı ikizlere dönüşmüyor")
	}
}
