package chstore

import (
	"context"
	"strings"
	"testing"
	"time"
)

// db_detail_trend_test.go — v0.10.1095 — /database detay grafiklerinin
// kaynak seçimi (db_summary_1m ≤ 3 sa, aksi 5m), kapsama probu düşüşü,
// SQL golden (üç sınır) ve kova genişliğine göre hız.
// v0.10.2672 — üçüncü kademe db_summary_10s (başı son 24 sa; ≤ 1 sa idi,
// 2026-12-28'de ≤ 3 sa — trend_density_test.go seyreklik kuralı).

func TestDBTrendGrainForTable(t *testing.T) {
	// v0.10.2672 — üç kademe: 10s (≤ 3 sa, başı son 24 sa, 10s kapsıyor),
	// 1m (≤ 3 sa, 1m kapsıyor), aksi 5m. `ago` = pencere SONUNUN now'a uzaklığı.
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	ten := DBTrendGrain{Table: "db_summary_10s", BucketSec: 10}
	fine := DBTrendGrain{Table: "db_summary_1m", BucketSec: 60}
	coarse := DBTrendGrain{Table: "db_summary_5m", BucketSec: 300}
	cases := []struct {
		name              string
		window, ago       time.Duration
		covers10s, covers bool
		want              DBTrendGrain
	}{
		// 10s dalı
		{"15 dk canlı, ikisi kapsıyor", 15 * time.Minute, 0, true, true, ten},
		{"tam 1 sa canlı", time.Hour, 0, true, true, ten},
		{"1 sa, 1m kapsamıyor ama 10s kapsıyor", time.Hour, 0, true, false, ten},
		{"1 sa, başı tam 24 sa geride (dahil)", time.Hour, 23 * time.Hour, true, true, ten},
		{"gelecekte biten pencere (saat kayması)", 30 * time.Minute, -5 * time.Minute, true, true, ten},
		// 10s → 1m düşüşleri
		{"1 sa + 1 sn canlı → 1m", time.Hour + time.Second, 0, true, true, fine},
		{"tam 3 sa (dahil) canlı → 1m", 3 * time.Hour, 0, true, true, fine},
		{"3 sa, 10s yok → 1m", 3 * time.Hour, 0, false, true, fine},
		{"3 sa, başı 24 sa + 1 sn geride → 1m", 3 * time.Hour, 21*time.Hour + time.Second, true, true, fine},
		{"1 sa, başı 24 sa + 1 sn geride → 1m", time.Hour, 23*time.Hour + time.Second, true, true, fine},
		{"30 dk, 3 gün önceki olay → 1m", 30 * time.Minute, 72 * time.Hour, true, true, fine},
		{"1 sa, 10s yok/boş/geç başlıyor → 1m", time.Hour, 0, false, true, fine},
		// 5m
		{"3 sa + 1 sn", 3*time.Hour + time.Second, 0, true, true, coarse},
		{"6 sa", 6 * time.Hour, 0, true, true, coarse},
		{"24 sa", 24 * time.Hour, 0, true, true, coarse},
		{"7 gün", 7 * 24 * time.Hour, 0, true, true, coarse},
		{"1 sa, ikisi de kapsamıyor", time.Hour, 0, false, false, coarse},
		{"eski 1 sa, 1m de kapsamıyor (10s bayrağı yok sayılır)", time.Hour, 72 * time.Hour, true, false, coarse},
		{"sıfır pencere", 0, 0, true, true, coarse},
		{"ters pencere", -time.Hour, 0, true, true, coarse},
	}
	for _, c := range cases {
		to := now.Add(-c.ago)
		if got := dbTrendGrainFor(to.Add(-c.window), to, now, c.covers10s, c.covers); got != c.want {
			t.Errorf("%s: %+v, beklenen %+v", c.name, got, c.want)
		}
	}
}

// Kova genişliği tek kaynaktan: her tablo kendi grenliğini taşır, tanınmayan
// tablo 5m'e döner (SQL'e girmez).
func TestDBTrendGrainOfSingleSource(t *testing.T) {
	for table, sec := range map[string]int{"db_summary_10s": 10, "db_summary_1m": 60, "db_summary_5m": 300} {
		if g := dbTrendGrainOf(table); g.Table != table || g.BucketSec != sec {
			t.Errorf("%s: %+v", table, g)
		}
	}
	if g := dbTrendGrainOf("spans"); g.Table != "db_summary_5m" || g.BucketSec != 300 {
		t.Errorf("tanınmayan tablo 5m'e düşmeli: %+v", g)
	}
	// BucketSec → tablo birebir (önbellek anahtarı yalnız BucketSec taşır).
	seen := map[int]string{}
	for table, sec := range dbTrendGrains {
		if prev, dup := seen[sec]; dup {
			t.Errorf("%s ve %s aynı kova genişliği (%d) — anahtar kaynağı ayırt edemez", prev, table, sec)
		}
		seen[sec] = table
	}
}

// Probe → seçici kablosu. Probe önbelleği elle doldurulur (bağlantısız
// Store): uzun pencerede prob HİÇ koşmamalı (conn nil → koşsa panik).
func TestDBDetailTrendGrainProbeFallback(t *testing.T) {
	ctx := context.Background()
	to := time.Date(2026, 10, 4, 12, 0, 0, 0, time.UTC)
	now := to // canlı pencere
	from := to.Add(-time.Hour)
	seed := func(first time.Time, ok bool) *Store {
		s := &Store{}
		p := &s.priorCoverage[priorSrcDBSummary1m]
		p.at, p.min, p.ok = time.Now(), first, ok
		// 10s tablo yok (küme kipinde DDL ertelendi / henüz kurulmadı).
		q := &s.priorCoverage[priorSrcDBSummary10s]
		q.at, q.ok = time.Now(), false
		return s
	}
	if g := (*Store)(nil).DBDetailTrendGrain(ctx, from, to); g.Table != "db_summary_5m" {
		t.Errorf("nil Store → 5m, %+v", g)
	}
	if g := seed(time.Time{}, false).dbDetailTrendGrainAt(ctx, from, to, now); g.Table != "db_summary_5m" {
		t.Errorf("prob başarısız (tablo yok / DDL ertelendi) → 5m, %+v", g)
	}
	if g := seed(from.Add(10*time.Minute), true).dbDetailTrendGrainAt(ctx, from, to, now); g.Table != "db_summary_5m" {
		t.Errorf("ilk kova pencere başından SONRA (geriye dolmaz) → 5m, %+v", g)
	}
	if g := seed(from, true).dbDetailTrendGrainAt(ctx, from, to, now); g.Table != "db_summary_5m" {
		t.Errorf("ilk kova pencere başına EŞİT (yarım kova olabilir) → 5m, %+v", g)
	}
	if g := seed(from.Add(-24*time.Hour), true).dbDetailTrendGrainAt(ctx, from, to, now); g.Table != "db_summary_1m" || g.BucketSec != 60 {
		t.Errorf("10s yok + 1m kapsıyor + ≤3 sa → 1m, %+v", g)
	}
	// v0.10.2672 — 10s kademesi.
	seed10 := func(first time.Time) *Store {
		s := seed(from.Add(-24*time.Hour), true)
		q := &s.priorCoverage[priorSrcDBSummary10s]
		q.at, q.min, q.ok = time.Now(), first, true
		return s
	}
	if g := seed10(from.Add(-time.Hour)).dbDetailTrendGrainAt(ctx, from, to, now); g.Table != "db_summary_10s" || g.BucketSec != 10 {
		t.Errorf("10s kapsıyor + ≤1 sa + canlı → 10s, %+v", g)
	}
	if g := seed10(from.Add(time.Minute)).dbDetailTrendGrainAt(ctx, from, to, now); g.Table != "db_summary_1m" {
		t.Errorf("10s ilk kovası pencere başından sonra → 1m, %+v", g)
	}
	// Eski pencere: 10s probu koşmaz, prob önbelleği ne derse desin 1m.
	if g := seed10(from.Add(-time.Hour)).dbDetailTrendGrainAt(ctx, from, to, now.Add(48*time.Hour)); g.Table != "db_summary_1m" {
		t.Errorf("başı 24 sa'ten eski → 1m, %+v", g)
	}
	// 1 sa'ten uzun pencere 1m okur; 10s probu koşmaz (conn nil Store'da prob
	// koşsa panik).
	if g := seed10(to.Add(-5*time.Hour)).dbDetailTrendGrainAt(ctx, to.Add(-3*time.Hour), to, to); g.Table != "db_summary_1m" {
		t.Errorf("3 sa canlı → 1m, %+v", g)
	}
	s := &Store{}
	p := &s.priorCoverage[priorSrcDBSummary1m]
	p.at, p.min, p.ok = time.Now(), to.Add(-48*time.Hour), true
	if g := s.dbDetailTrendGrainAt(ctx, to.Add(-2*time.Hour), to, now.Add(48*time.Hour)); g.Table != "db_summary_1m" {
		t.Errorf("eski 2 sa → 1m (10s probu koşmadan), %+v", g)
	}
	if g := (&Store{}).DBDetailTrendGrain(ctx, to.Add(-24*time.Hour), to); g.Table != "db_summary_5m" {
		t.Errorf("uzun pencere prob koşmadan 5m, %+v", g)
	}
}

func TestDBDetailTrendSQLGolden(t *testing.T) {
	nameSQL, _ := dbDetailNameFilter("db_name", "APP")
	got := strings.Join(strings.Fields(dbDetailTrendSQL("db_summary_1m", nameSQL)), " ")
	const want = "SELECT toUnixTimestamp64Nano(toDateTime64(time_bucket, 9)) AS bucket_ns, " +
		"countMerge(span_count_state) AS span_count, countIfMerge(error_count_state) AS error_count, " +
		"arrayElement(quantilesTDigestMerge(0.5, 0.95, 0.99)(duration_q_state), 3) / 1e6 AS p99_ms, " +
		"sumMerge(duration_sum_state) / nullIf(countMerge(span_count_state), 0) / 1e6 AS avg_ms, " +
		"arrayElement(quantilesTDigestMerge(0.5, 0.95, 0.99)(duration_q_state), 1) / 1e6 AS p50_ms " +
		"FROM db_summary_1m WHERE db_system = ? AND instance = ? AND db_name = ? " +
		"AND time_bucket >= ? AND time_bucket < ? GROUP BY time_bucket ORDER BY time_bucket " +
		"LIMIT 30000 SETTINGS max_execution_time = 10"
	if got != want {
		t.Fatalf("SQL golden'dan saptı:\n got: %s\nwant: %s", got, want)
	}
	// Boş dbName → yüklem yok (karolarla aynı "tüm veritabanları" kapsamı).
	if q := dbDetailTrendSQL("db_summary_5m", ""); strings.Contains(q, "db_name = ?") || !strings.Contains(q, "FROM db_summary_5m") {
		t.Errorf("boş dbName / 5m SQL'i yanlış: %s", q)
	}
	// Tanınmayan tablo adı SQL'e GİRMEZ — 5m'e düşer.
	if q := dbDetailTrendSQL("spans; DROP TABLE x", ""); !strings.Contains(q, "FROM db_summary_5m") || strings.Contains(q, "DROP") {
		t.Errorf("tablo adı beyaz liste dışı kabul edildi: %s", q)
	}
	if q := dbDetailTrendSQL("db_summary_10s", ""); !strings.Contains(q, "FROM db_summary_10s") {
		t.Errorf("10s tablosu beyaz listede olmalı: %s", q)
	}
	// Üst sınır `<` (v0.9.823 sözleşmesi).
	if op := upperBoundOp(t, "dbDetailTrendSQL", dbDetailTrendSQL("db_summary_1m", "")); op != "<" {
		t.Errorf("üst sınır %q — `<` olmalı", op)
	}
}

func TestDBTrendPointOfUsesBucketWidth(t *testing.T) {
	p99 := 12.5
	fine := dbTrendPointOf(1, 600, 30, &p99, 60)
	coarse := dbTrendPointOf(1, 600, 30, &p99, 300)
	if fine.Rps != 10 || coarse.Rps != 2 {
		t.Errorf("hız kova genişliğine bölünmeli: 1m %v (10), 5m %v (2)", fine.Rps, coarse.Rps)
	}
	if ten := dbTrendPointOf(1, 600, 30, &p99, 10); ten.Rps != 60 {
		t.Errorf("10s kova: 600 çağrı / 10 sn = 60/s, %v", ten.Rps)
	}
	if fine.ErrorRate != 5 || fine.P99Ms != 12.5 {
		t.Errorf("hata %% / p99: %+v", fine)
	}
	if z := dbTrendPointOf(1, 0, 0, nil, 0); z.Rps != 0 || z.ErrorRate != 0 || z.P99Ms != 0 {
		t.Errorf("boş kova sıfır olmalı: %+v", z)
	}
}

// Kaynak tablo SQL'e yalnız sabitten girer; GetDBDetailTrend tanınmayan
// grenliği 5m'e çevirir (sistem boşken sorgu koşmaz — bağlantısız Store).
func TestGetDBDetailTrendNormalisesGrain(t *testing.T) {
	out, err := (&Store{}).GetDBDetailTrend(context.Background(), DBTrendGrain{Table: "spans", BucketSec: 1}, "", "", "", time.Now().Add(-time.Hour), time.Now())
	if err != nil || out.Source != "db_summary_5m" || out.BucketSec != 300 || out.Points == nil {
		t.Fatalf("tanınmayan grenlik 5m'e düşmeli, boş sistem boş seri: %+v %v", out, err)
	}
}
