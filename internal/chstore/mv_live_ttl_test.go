package chstore

import (
	"os"
	"strings"
	"testing"
)

// v1.0.33 — eksik replikayı kuran CREATE, kümedeki gerçek TTL'i taşımalı
// (kod 342, "differs in TTL").
func TestMVDDLWithTTL(t *testing.T) {
	const live = "toDate(time_bucket) + toIntervalDay(8)"
	const lit = "toDate(time_bucket) + INTERVAL 30 DAY"
	ddl := canonicalMVDDL("outbound_summary_5m")
	if !strings.Contains(ddl, "TTL "+lit) {
		t.Fatalf("kanonik TTL beklenen değil:\n%.400s", ddl)
	}
	changed := strings.Replace(ddl, lit, live, 1)
	cases := []struct {
		name     string
		observed []string
		want     string
	}{
		{"hiçbir host'ta yok", nil, ddl},
		{"tek değer", []string{live, live, live}, changed},
		{"iki yazım aynı değer", []string{live, "toDate(time_bucket) + INTERVAL 8 DAY"}, changed},
		{"zaten aynı", []string{"toDate(time_bucket) + toIntervalDay(30)"}, ddl},
		{"host'lar ayrışmış", []string{live, "toDate(time_bucket) + toIntervalDay(30)"}, ddl},
		{"TTL okunamadı", []string{""}, ddl},
	}
	for _, c := range cases {
		if got := mvDDLWithTTL(ddl, c.observed); got != c.want {
			t.Errorf("%s:\n%.500s", c.name, got)
		}
	}
}

// Düz motorlu iç tablo Keeper'da yoktur: TTL'i sayılmaz.
func TestReplicatedTTLs(t *testing.T) {
	repl := "CREATE TABLE d.x (`a` Int8) ENGINE = ReplicatedAggregatingMergeTree('/p', '{replica}') ORDER BY a TTL a + toIntervalDay(8) SETTINGS index_granularity = 8192"
	plain := "CREATE TABLE d.x (`a` Int8) ENGINE = AggregatingMergeTree ORDER BY a TTL a + toIntervalDay(30) SETTINGS index_granularity = 8192"
	got := replicatedTTLs([]string{plain, repl, repl})
	if len(got) != 2 || got[0] != "a + toIntervalDay(8)" || got[1] != got[0] {
		t.Errorf("got %q", got)
	}
}

// Katalogdaki TTL'li her MV'de yalnız TTL değişir, gövde değişmez.
func TestMVDDLWithTTLWholeCatalogue(t *testing.T) {
	const live = "toDate(time_bucket) + toIntervalDay(3)"
	n := 0
	for _, ddl := range weightMVs(canonicalMVs()) {
		got := mvDDLWithTTL(ddl, []string{live})
		if got == ddl {
			continue
		}
		n++
		if strings.Count(got, live) != 1 || mvNameFromDDL(got) != mvNameFromDDL(ddl) || mvSelectBody(got) != mvSelectBody(ddl) {
			t.Errorf("%s: TTL dışında bir şey değişti", mvNameFromDDL(ddl))
		}
	}
	if n < 20 {
		t.Errorf("yalnız %d MV'de TTL bulundu", n)
	}
	for _, mv := range spansRetentionMVs() {
		if d := canonicalMVDDL(mv); mvDDLWithTTL(d, []string{live}) == d {
			t.Errorf("%s: TTL bulunamadı", mv)
		}
	}
}

// İki kurma yolu da (açılış, "Yeniden kur") canlı TTL'den geçer.
func TestMVCreatePathsUseLiveTTL(t *testing.T) {
	for file, want := range map[string]string{
		"cluster.go":     "s.adaptDDL(s.mvDDLWithLiveTTL(ctx, sql))",
		"mv_coverage.go": "s.adaptDDL(s.mvDDLWithLiveTTL(ctx, s.liveMVDDL(name)))",
	} {
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(b), want) {
			t.Errorf("%s: %q yok", file, want)
		}
	}
}
