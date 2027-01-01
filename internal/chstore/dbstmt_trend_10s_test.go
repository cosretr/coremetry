package chstore

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/config"
)

// dbstmt_trend_10s_test.go — db_statement_summary_1m'in 10 saniyelik ikizi
// (operatör kararı 2026-12-27). Pinlenen sözleşme (db_summary_10s emsali):
// katalogun SONUNDA, 1m ile yalnız kova + TTL farkı, küme kipi ve gün-bir
// kayıtlar, kolon kapısı, seçici (≤ 3 sa VE başı son 24 sa VE kapsıyor).

func TestDBStmtSummary10sCatalogueLast(t *testing.T) {
	names := canonicalMVNames()
	if names[len(names)-1] != dbStmtTrendTable10s {
		t.Fatalf("db_statement_summary_10s dilimin sonunda olmalı: %v", names[len(names)-3:])
	}
	// 1m golden'ından kova + TTL + parça ayarı dışında harfiyen aynı.
	want := strings.NewReplacer("db_statement_summary_1m", dbStmtTrendTable10s, "INTERVAL 1 MINUTE", "INTERVAL 10 SECOND",
		"INTERVAL 7 DAY", "INTERVAL 2 DAY", "index_granularity = 8192", "index_granularity = 8192, ttl_only_drop_parts = 1").
		Replace(dbStmtSummary1mGolden)
	if got := sqlNormalize(canonicalMVDDL(dbStmtTrendTable10s)); got != want {
		t.Fatalf("DDL 1m ikizinden saptı:\n got: %s\nwant: %s", got, want)
	}
}

func TestDBStmtSummary10sRegistrations(t *testing.T) {
	off, on := &Store{hasDBStmtHashCol: false}, &Store{hasDBStmtHashCol: true}
	if !off.mvGuardedOff(dbStmtTrendTable10s) || on.mvGuardedOff(dbStmtTrendTable10s) {
		t.Fatal("10s ikiz db_stmt_hash kapısıyla kardeşleriyle AYNI kararı vermeli (kod 16 ingest bloğu sınıfı)")
	}
	if !highVolumeTables[dbStmtTrendTable10s] || !tablesWithoutTraceID[dbStmtTrendTable10s] ||
		defaultShardPolicy[dbStmtTrendTable10s] != defaultShardPolicy[dbStmtTrendTableFine] {
		t.Fatal("üç kayıt (highVolumeTables / tablesWithoutTraceID / shard anahtarı) kardeşle aynı olmalı")
	}
	got := (&Store{cfg: config.CHConfig{ClusterName: "c", ReplicaPath: "/p"}}).adaptDDL(canonicalMVDDL(dbStmtTrendTable10s))
	if len(got) != 2 {
		t.Fatalf("küme kipi: _local MV + Distributed sarmalayıcı beklenir, %d ifade", len(got))
	}
	for _, want := range []string{"db_statement_summary_10s_local ON CLUSTER `c` ",
		"ReplicatedAggregatingMergeTree('/p/{shard}/db_statement_summary_10s', '{replica}')", "FROM spans_local WHERE db_stmt_hash != 0"} {
		if local := sqlNormalize(got[0]); !strings.Contains(local, want) {
			t.Errorf("_local DDL %q taşımıyor:\n%s", want, local)
		}
	}
	if !strings.Contains(got[1], "Distributed(`c`, currentDatabase(), db_statement_summary_10s_local, cityHash64(toString(stmt_hash)))") {
		t.Errorf("Distributed sarmalayıcı: %s", got[1])
	}
	purged := false
	for _, n := range telemetryPurgeTables {
		purged = purged || n == dbStmtTrendTable10s
	}
	if !purged {
		t.Error("telemetri purge listesinde yok")
	}
	if w := weightedMVs[dbStmtTrendTable10s]; len(w) == 0 || len(w) != len(weightedMVs[dbStmtTrendTableFine]) {
		t.Error("weightedMVs kaydı 1m ikiziyle aynı olmalı")
	}
	if !strings.Contains(priorSourceProbeSQL[priorSrcDBStmtSummary10s], "FROM db_statement_summary_10s ") {
		t.Errorf("kapsama probu yanlış tablo: %s", priorSourceProbeSQL[priorSrcDBStmtSummary10s])
	}
}

func TestDBStmtTrendGrain10s(t *testing.T) {
	ctx, now := context.Background(), time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	ten := DBStmtTrendGrain{Table: dbStmtTrendTable10s, GrainSec: 10, BucketSec: 10}
	fine := DBStmtTrendGrain{Table: dbStmtTrendTableFine, GrainSec: 60, BucketSec: 60}
	seed := func(first10, first1 time.Time) *Store {
		s := &Store{hasDBStmtHashCol: true}
		for src, first := range map[int]time.Time{int(priorSrcDBStmtSummary10s): first10, int(priorSrcDBStmtSummary1m): first1} {
			p := &s.priorCoverage[src]
			p.at, p.min, p.ok = time.Now(), first, !first.IsZero()
		}
		return s
	}
	old := now.Add(-72 * time.Hour)
	for _, c := range []struct {
		name        string
		first10     time.Time
		window, ago time.Duration
		want        DBStmtTrendGrain
	}{
		{"15 dk canlı", old, 15 * time.Minute, 0, ten},
		{"tam 1 sa (dahil)", old, time.Hour, 0, ten},
		{"1 sa + 1 sn → 1m", old, time.Hour + time.Second, 0, fine},
		{"3 sa → 1m", old, 3 * time.Hour, 0, fine},
		{"başı 24 sa'ten eski → 1m", old, time.Hour, 24 * time.Hour, fine},
		{"10s yok (DDL ertelendi) → 1m", time.Time{}, time.Hour, 0, fine},
		{"10s pencereden geç başlıyor → 1m", now.Add(-30 * time.Minute), time.Hour, 0, fine},
	} {
		to := now.Add(-c.ago)
		if g := seed(c.first10, old).dbStmtTrendGrainAt(ctx, to.Add(-c.window), to, now); g != c.want {
			t.Errorf("%s: %+v, beklenen %+v", c.name, g, c.want)
		}
	}
	// 1 sa = 360 kova (+1 hizalama payı) LIMIT'in altında.
	if n := int(trend10sMaxWindow/(10*time.Second)) + 1; n >= 1200 || !strings.Contains(dbStmtTrendSQLFrom(dbStmtTrendTable10s, ""), "LIMIT 1200") {
		t.Fatalf("10s yolu %d kova — LIMIT 1200 kesebilir", n)
	}
	for _, sql := range []string{dbStmtTrendSQLFrom(dbStmtTrendTable10s, ""), dbStmtSummaryFineSQL(dbStmtTrendTable10s, "")} {
		if !strings.Contains(sql, "FROM db_statement_summary_10s ") {
			t.Errorf("10s tablo beyaz listede olmalı:\n%s", sql)
		}
	}
}
