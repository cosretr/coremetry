package chstore

import (
	"strings"
	"testing"
	"time"
)

// 2026-12-18 (Databases tur 2, madde 6) — liste trend sütunu: kova adımı
// pencereden türer, tavan sessizce kesmez.

func TestDBListTrendStepSec(t *testing.T) {
	base := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	cases := []struct {
		w    time.Duration
		want int
	}{
		{15 * time.Minute, 300},
		{time.Hour, 300},
		{5 * time.Hour, 300}, // 60 nokta: bugünkü 5 dk kova
		{6 * time.Hour, 600},
		{24 * time.Hour, 1800},
		{7 * 24 * time.Hour, 10800},
		{30 * 24 * time.Hour, 43200},
		{90 * 24 * time.Hour, 86400},
	}
	for _, c := range cases {
		got := dbListTrendStepSec(base.Add(-c.w), base)
		if got != c.want {
			t.Errorf("pencere %v: adım %d, beklenen %d", c.w, got, c.want)
		}
		if pts := c.w.Seconds() / float64(got); got < 86400 && pts > dbListTrendTargetPoints {
			t.Errorf("pencere %v: %v nokta > %d", c.w, pts, dbListTrendTargetPoints)
		}
		if 86400%got != 0 {
			t.Errorf("adım %d günü bölmüyor — kova sınırı Go Truncate ile ayrışır", got)
		}
	}
}

func TestDBTrendsSQLStepAndBounds(t *testing.T) {
	sql := dbTrendsSQL(10800)
	for _, want := range []string{
		"toUInt64(intDiv(toUnixTimestamp(time_bucket), 10800) * 10800)",
		"GROUP BY db_system, instance, db_name, bucket_s",
		"FROM db_summary_5m",
		"time_bucket >= ? AND time_bucket < ?",
		"LIMIT 200001",
		"max_execution_time",
		"countIfMerge(error_count_state)",
	} {
		if !strings.Contains(sql, want) {
			t.Errorf("SQL %q içermiyor:\n%s", want, sql)
		}
	}
	// Basamak dışı adım SQL'e girmez: 300'e düşer.
	if bad := dbTrendsSQL(777); !strings.Contains(bad, "intDiv(toUnixTimestamp(time_bucket), 300) * 300") || strings.Contains(bad, "777") {
		t.Errorf("basamak dışı adım düşmedi:\n%s", bad)
	}
}

func TestFoldDBTrendRowsCapDropsPartialSeries(t *testing.T) {
	row := func(sys, inst string, b int64, n uint64) dbTrendRow {
		p := 12.0
		return dbTrendRow{system: sys, instance: inst, dbName: "orders", bucketSec: b, spanCount: n, errorCount: 1, p99Ms: &p}
	}
	rows := []dbTrendRow{
		row("oracle", "orders-db", 0, 600), row("oracle", "orders-db", 1800, 1200),
		row("postgresql", "content-db", 0, 60), row("postgresql", "content-db", 1800, 60),
	}
	// Tavan altı: iki seri, capped yok, hız kovanın kendi adımıyla.
	out, capped := foldDBTrendRows(rows, 4, 1800)
	if capped || len(out) != 2 {
		t.Fatalf("tavan altı: capped=%v seri=%d", capped, len(out))
	}
	if out[0].BucketSec != 1800 || out[0].Points[1].Rps != 1200.0/1800 || out[0].Points[1].T != 1800*1e9 {
		t.Errorf("nokta/adım yanlış: %+v", out[0])
	}
	// Tavan aşıldı (sorgu tavan+1 satır döndü): son kimlik yarım olabilir → atılır, bayrak kalkar.
	out, capped = foldDBTrendRows(rows, 3, 1800)
	if !capped || len(out) != 1 || out[0].DbSystem != "oracle" || len(out[0].Points) != 2 {
		t.Fatalf("tavan: capped=%v seri=%+v", capped, out)
	}
}

// İnceleme (2026-12-18): adım > 5 dk iken sağlık çipi seri noktasından
// okunmaz; son TAM 5 dk kovası ayrı okumadan gelir.
func TestDBTrendCurrent5mSQL(t *testing.T) {
	sql := dbTrendCurrent5mSQL()
	for _, want := range []string{
		"FROM db_summary_5m",
		"time_bucket >= ? AND time_bucket < ?",
		"GROUP BY db_system, instance, db_name, time_bucket",
		"(toUnixTimestamp(time_bucket) + 300 <= ?) DESC, time_bucket DESC",
		"LIMIT 1 BY db_system, instance, db_name",
		"LIMIT 200000",
		"max_execution_time",
		"countIfMerge(error_count_state)",
	} {
		if !strings.Contains(sql, want) {
			t.Errorf("SQL %q içermiyor:\n%s", want, sql)
		}
	}
	if strings.Contains(sql, "intDiv") {
		t.Errorf("çip okuması adımla yeniden gruplanmamalı:\n%s", sql)
	}
}

func TestApplyDBTrendCurrent5mUsesFiveMinuteRow(t *testing.T) {
	now := int64(1_800_000_000)
	// 12 sa adımlı seri: son nokta hatasız (saatlerin ortalaması).
	out := []DBTrend{{
		DbSystem: "oracle", Instance: "orders-db", DbName: "ORDERS", BucketSec: 43200,
		Points: []DBTrendPoint{{T: (now - 50000) * 1e9, Rps: 1, ErrorRate: 0.1, P99Ms: 40}},
	}, {
		DbSystem: "postgresql", Instance: "content-db", DbName: "content", BucketSec: 43200,
		Points: []DBTrendPoint{{T: (now - 50000) * 1e9, Rps: 1}},
	}}
	p := 900.0
	cur := []dbTrendRow{{system: "oracle", instance: "orders-db", dbName: "ORDERS",
		bucketSec: now - 600, spanCount: 300, errorCount: 150, p99Ms: &p}}
	applyDBTrendCurrent5m(out, cur, now)
	o := out[0]
	if o.CurErrorRate != 50 || o.CurP99Ms != 900 || o.CurRps != 1 || o.CurFromPartial || o.CurBucketSec != 300 {
		t.Errorf("Cur* son 5 dk kovadan gelmeli: %+v", o)
	}
	// 5 dk satırı olmayan seri: Cur* dokunulmaz (adım noktasından okunmaz).
	if out[1].CurRps != 0 || out[1].CurBucketSec != 300 {
		t.Errorf("satırsız seri: %+v", out[1])
	}
	// Dolan kova: partial ilan edilir.
	out[0].CurFromPartial = false
	cur[0].bucketSec = now - 100
	applyDBTrendCurrent5m(out, cur, now)
	if !out[0].CurFromPartial {
		t.Errorf("dolan kova partial ilan edilmeli")
	}
}
