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
		"cluster.go":     "s.adaptDDL(s.mvDDLLikePeers(ctx, sql))",
		"mv_coverage.go": "s.adaptDDL(s.mvDDLLikePeers(ctx, s.liveMVDDL(name)))",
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

// v1.0.34 — kod 122: CREATE eşin kolon listesini (CODEC + kolon TTL'i) taşır.
func TestMVPeerColumnList(t *testing.T) {
	const list = "`t` DateTime, `q` AggregateFunction(quantilesTDigest(0.5, 0.9), Int64) CODEC(ZSTD(3)), " +
		"`d` DateTime64(9, 'U)T,C'), `ex` AggregateFunction(any, String) CODEC(ZSTD(3)) TTL toDate(t) + toIntervalDay(4)"
	create := func(l string) string {
		return "CREATE TABLE d.`.inner_id.x` (" + l + ") ENGINE = ReplicatedAggregatingMergeTree('/p', '{replica}') ORDER BY t"
	}
	if got := commonColumnList([]string{create(list), create(list)}); got != list {
		t.Errorf("ortak liste: %s", got)
	}
	if got := commonColumnList([]string{create(list), create("`t` DateTime")}); got != "" {
		t.Errorf("ayrışmış eşler: %s", got)
	}
	cols := parseMVColumns(list)
	want := []mvColumn{
		{"t", "DateTime", ""},
		{"q", "AggregateFunction(quantilesTDigest(0.5, 0.9), Int64)", "CODEC(ZSTD(3))"},
		{"d", "DateTime64(9, 'U)T,C')", ""},
		{"ex", "AggregateFunction(any, String)", "CODEC(ZSTD(3)) TTL toDate(t) + toIntervalDay(4)"},
	}
	if len(cols) != len(want) {
		t.Fatalf("%d kolon: %+v", len(cols), cols)
	}
	for i := range want {
		if cols[i] != want[i] {
			t.Errorf("%d: %+v", i, cols[i])
		}
	}
	// Ingest kapısı: fazla, eksik ya da başka tipli durum kolonu geçmez.
	if err := mvColumnsMatch(want, cols); err != nil {
		t.Errorf("aynı kolonlar: %v", err)
	}
	if mvColumnsMatch(want[:3], cols) == nil || mvColumnsMatch(want, cols[:3]) == nil {
		t.Error("eksik/fazla kolon kapıdan geçti")
	}
	other := append([]mvColumn{}, want...)
	other[3].Type = "AggregateFunction(anyLast, String)"
	if mvColumnsMatch(other, cols) == nil {
		t.Error("farklı durum tipi kapıdan geçti")
	}
	if mvColumnsInferred(want, cols) || !mvColumnsInferred(cols[:1], cols[:1]) {
		t.Error("CODEC/TTL taşıyan liste SELECT'ten çıkarılamaz")
	}
	// Açık listesi olmayan (outbound) ve olan (spanmetrics) MV.
	for _, mv := range []string{"outbound_summary_5m", "spanmetrics_1m"} {
		ddl := canonicalMVDDL(mv)
		got := mvDDLWithColumnList(ddl, list)
		if mvNameFromDDL(got) != mv || strings.Count(got, list) != 1 || mvSelectBody(got) != mvSelectBody(ddl) ||
			got[strings.Index(got, "ENGINE"):] != ddl[strings.Index(ddl, "ENGINE"):] {
			t.Errorf("%s:\n%.600s", mv, got)
		}
		if again := mvDDLWithColumnList(got, list); again != got {
			t.Errorf("%s: ikinci uygulama metni değiştirdi", mv)
		}
	}
}
