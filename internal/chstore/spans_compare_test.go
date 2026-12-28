package chstore

// spans_compare_test.go — explore-ab S4: karşılaştırma okumasının saf yüzü.
// Gerçek ClickHouse'taki eşitlik ve sıra: spans_compare_chsmoke_test.go; iki
// parçalı küme: spans_compare_twoshard_test.go.

import (
	"errors"
	"math"
	"reflect"
	"strings"
	"testing"
	"time"
)

var (
	compareFrom = time.Date(2026, 1, 2, 3, 0, 0, 0, time.UTC)
	compareTo   = compareFrom.Add(time.Hour)
)

func mustPlan(t *testing.T, q SpansCompareQuery, weighted bool) comparePlan {
	t.Helper()
	q.From, q.To = compareFrom, compareTo
	p, err := buildComparePlan(q, true, weighted, "max_memory_usage = 1")
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestSpansCompareKeysCanonical(t *testing.T) {
	want := []string{"cluster", "name", "service.name"}
	for _, in := range [][]string{
		{"service.name", "cluster", "name"}, {"name", " cluster", "service.name", "name"}, {"cluster", "", "name", "service.name"},
	} {
		if got := SpansCompareKeys(in); !reflect.DeepEqual(got, want) {
			t.Errorf("%v → %v", in, got)
		}
	}
	if got := SpansCompareKeys(nil); got == nil || len(got) != 0 {
		t.Errorf("boş liste JSON'da [] olmalı: %#v", got)
	}
}

// Her okuma: zaman sınırı, LIMIT, süre ve bellek sınırı, yarım sonuç yasağı;
// bağ sayısı yer tutucuya eşit; pencere işlevi yalnız dış alt sorguda.
func TestSpansCompareSQLBounds(t *testing.T) {
	a, b := FilterExpr{Key: "cluster", Op: "=", Values: []string{"east-1"}}, FilterExpr{Key: "my.attr", Op: "IN", Values: []string{"x", "y"}}
	root := &FilterGroup{Join: "OR", Filters: []FilterExpr{a, b}}
	common := []FilterExpr{{Key: "kind", Op: "=", Values: []string{"server"}}}
	for name, c := range map[string]struct {
		q        SpansCompareQuery
		weighted bool
	}{
		"iki taraf":    {SpansCompareQuery{Keys: []string{"name", "other.attr", "service.name"}, Filters: common, A: []FilterExpr{a}, B: []FilterExpr{b}}, false},
		"tek nüfus":    {SpansCompareQuery{Keys: []string{"service.name"}, Filters: common, A: []FilterExpr{b}, FilterRoot: root}, false},
		"bölmesiz":     {SpansCompareQuery{A: []FilterExpr{a}, B: []FilterExpr{b}}, false},
		"ağırlık açık": {SpansCompareQuery{Keys: []string{"name", "service.name"}, A: []FilterExpr{a}, B: []FilterExpr{b}}, true},
	} {
		p := mustPlan(t, c.q, c.weighted)
		sql1, args1 := p.candidateSQL()
		key := make([]string, len(c.q.Keys))
		sql2, args2 := p.percentileSQL([][]string{key})
		for i, s := range []struct {
			sql  string
			args []any
		}{{sql1, args1}, {sql2, args2}} {
			if n := countPlaceholders(s.sql); n != len(s.args) {
				t.Errorf("%s okuma %d: %d yer tutucu, %d bağ", name, i+1, n, len(s.args))
			}
			for _, must := range []string{"time >= ? AND time <= ?", "LIMIT ", "max_execution_time = 25", "max_memory_usage = 1",
				"timeout_overflow_mode = 'throw'", "group_by_overflow_mode = 'throw'", "skip_unavailable_shards = 0"} {
				if !strings.Contains(s.sql, must) {
					t.Errorf("%s okuma %d: %q yok", name, i+1, must)
				}
			}
			if got := strings.Contains(s.sql, "sample_weight"); got != c.weighted {
				t.Errorf("%s okuma %d: sample_weight=%v, kip açık=%v", name, i+1, got, c.weighted)
			}
		}
		if inner := sql1[strings.Index(sql1, "WITH "):strings.Index(sql1, "ORDER BY cls")]; strings.Contains(inner, " OVER ") {
			t.Errorf("%s: pencere işlevi en iç sorguda", name)
		}
		if strings.Contains(sql1, "quantile") {
			t.Errorf("%s: aday okuması yüzdelik durumu taşıyor", name)
		}
		if strings.Count(sql1, "'other.attr'") > 0 {
			t.Errorf("%s: anahtar metne gömülü", name)
		}
	}
}

func TestBuildComparePlanRejects(t *testing.T) {
	ok := FilterExpr{Key: "cluster", Op: "=", Values: []string{"x"}}
	// `=` iki değerle: sınır doğrulaması geçirir, derleme düşer. ApplyFilters
	// bunu atlardı; iki taraf sessizce aynı olurdu.
	bad := FilterExpr{Key: "cluster", Op: "=", Values: []string{"x", "y"}}
	for name, q := range map[string]SpansCompareQuery{
		"dört boyut":     {Keys: []string{"a", "b", "c", "d"}},
		"A'sız B":        {B: []FilterExpr{ok}},
		"bozuk A":        {A: []FilterExpr{bad}, B: []FilterExpr{ok}},
		"bozuk B":        {A: []FilterExpr{ok}, B: []FilterExpr{bad}},
		"bozuk ortak":    {Filters: []FilterExpr{bad}},
		"bozuk grup":     {FilterRoot: &FilterGroup{Join: "OR", Filters: []FilterExpr{ok, bad}}},
		"bozuk alt grup": {FilterRoot: &FilterGroup{Join: "AND", Groups: []FilterGroup{{Join: "OR", Filters: []FilterExpr{bad}}}}},
	} {
		q.From, q.To = compareFrom, compareTo
		if _, err := buildComparePlan(q, true, false, ""); !errors.Is(err, ErrSpansCompareInput) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := buildComparePlan(SpansCompareQuery{}, true, false, ""); !errors.Is(err, ErrSpansCompareInput) {
		t.Errorf("aralıksız: %v", err)
	}
}

// Cluster adı listesi metne taraf ve boyut başına BİR kez girer: 200 uzun adla
// bile sorgu 256 KiB ayrıştırma sınırının altında kalır.
func TestSpansCompareClusterRuleTextBounded(t *testing.T) {
	prev := knownClusters.Load()
	t.Cleanup(func() { knownClusters.Store(prev) })
	var names []string
	for i := 0; i < maxKnownClusters; i++ {
		names = append(names, strings.Repeat("c", 26)+string(rune('a'+i%26))+string(rune('a'+i/26)))
	}
	SetKnownClusters(names)
	side := func(v string) []FilterExpr {
		return []FilterExpr{{Key: ClusterRuleKey, Op: "=", Values: []string{v}}}
	}
	p := mustPlan(t, SpansCompareQuery{Keys: []string{ClusterRuleKey, "name"}, Filters: side("z"), A: side("x"), B: side("y")}, false)
	keys := capKeysByBytes(func() (out [][]string) {
		for i := 0; i < 150; i++ {
			out = append(out, []string{"c", strings.Repeat("n", 2000)})
		}
		return out
	}(), spansCompareKeyBytes)
	sql, args := p.percentileSQL(keys)
	size := len(sql)
	for _, a := range args {
		switch v := a.(type) {
		case string:
			size += len(v) + 2
		case []string:
			for _, s := range v {
				size += len(s) + 4
			}
		}
	}
	if size > 240<<10 {
		t.Errorf("sorgu metni %d bayt", size)
	}
}

func TestSpansCompareAssemble(t *testing.T) {
	p := mustPlan(t, SpansCompareQuery{Keys: []string{"k"}, A: []FilterExpr{{Key: "a", Op: "=", Values: []string{"1"}}}, B: []FilterExpr{{Key: "a", Op: "=", Values: []string{"2"}}}}, false)
	totals := map[string]float64{"n_a": 1000, "t_a": 5e9, "e_a": 7, "n_b": 500, "t_b": 1e9, "e_b": 0}
	listed := []compareCandidate{
		{key: []string{"x"}, class: SpansCompareEnough, sums: map[string]float64{"n_a": 600, "t_a": 3e9, "e_a": 2, "n_b": 500, "t_b": 1e9}},
		{key: []string{"y"}, class: SpansCompareOneSided, sums: map[string]float64{"n_a": 300, "t_a": 1e9, "e_a": 5}},
	}
	nan := math.NaN()
	pct := comparePercentiles{
		rows:   map[string][][]float64{seriesMapKey([]string{"x"}): {{1, 2, 3}, {4, 5, 6}}, seriesMapKey([]string{"y"}): {{7, 8, 9}, {nan, nan, nan}}},
		others: [][]float64{{10, 11, 12}, {nan, nan, nan}}, total: [][]float64{{13, 14, 15}, {16, 17, 18}},
	}
	res := p.assemble(SpansCompareResult{}, 5, totals, listed, pct)
	if len(res.Rows) != 2 || *res.Rows[0].A.P95Ms != 2 || *res.Rows[0].B.P99Ms != 6 || *res.Rows[0].A.AvgMs != 5 {
		t.Errorf("satır: %+v", res.Rows)
	}
	if y := res.Rows[1]; !reflect.DeepEqual(*y.B, SpansCompareSide{}) || *y.A.P95Ms != 8 {
		t.Errorf("tek taraflı satırda B boş taraf olmalı: %+v", y.B)
	}
	o := res.Others
	if o == nil || o.Groups != 3 || o.A.Stored != 100 || o.A.Errors != 0 || o.A.DurationMs != 1000 || *o.A.P95Ms != 11 || !reflect.DeepEqual(*o.B, SpansCompareSide{}) {
		t.Errorf("diğer: %+v", o)
	}
	if res.Total.Groups != 5 || res.Total.A.Errors != 7 || *res.Total.B.P50Ms != 16 {
		t.Errorf("toplam: %+v", res.Total)
	}
	if res := p.assemble(SpansCompareResult{}, 2, totals, listed, pct); res.Others != nil {
		t.Error("bütün gruplar listedeyken Diğer yok")
	}
}

// Ağırlık açıkken etkin kayıt sayısı (Σw)²/Σw²: 150 hata (w 1) + 50 başarı
// (w 20) 200 saklanan ama 66 etkin kayıttır (plan).
func TestSpansCompareEffective(t *testing.T) {
	p := mustPlan(t, SpansCompareQuery{Keys: []string{"k"}}, true)
	s := p.compareSide(map[string]float64{"n_a": 200, "w_a": 1150, "q_a": 150 + 50*400, "t_a": 1150e6, "e_a": 150}, 0, nil)
	if s.Stored != 200 || s.Count != 1150 || math.Round(s.Effective) != 66 || *s.AvgMs != 1 || s.P95Ms != nil {
		t.Errorf("%+v", s)
	}
	plain := mustPlan(t, SpansCompareQuery{Keys: []string{"k"}}, false)
	if s := plain.compareSide(map[string]float64{"n_a": 200, "t_a": 200e6}, 0, nil); s.Count != 200 || s.Effective != 200 {
		t.Errorf("kip kapalı: %+v", s)
	}
}

func TestSpansCompareWeightInfo(t *testing.T) {
	prev := CurrentIngestSampling()
	t.Cleanup(func() { SetIngestSampling(prev) })
	st := &Store{}
	st.hasSampleWeightCol.Store(true)
	on := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	SetIngestSampling(IngestSampling{Mode: SamplingModeOff})
	if w := st.SpansCompareWeightInfo(on); w.Applied || w.CoversRange || w.Mode != "off" || w.Since != nil {
		t.Errorf("kapalı: %+v", w)
	}
	SetIngestSampling(IngestSampling{Mode: SamplingModeOn, OnSince: on, Rules: []SamplingRule{{Name: "errors", Status: "error", Weight: 1}}})
	if w := st.SpansCompareWeightInfo(on.Add(time.Hour)); !w.Applied || !w.CoversRange || w.Rules != 1 {
		t.Errorf("açık: %+v", w)
	}
	if w := st.SpansCompareWeightInfo(on.Add(-time.Hour)); w.CoversRange {
		t.Errorf("aralık açılıştan önce başlıyor: %+v", w)
	}
}

// Listeye seçim ölçütü: en yoğun istek kısa sürdüğü için listeden düşmesin.
func TestSpansCompareRank(t *testing.T) {
	for rank, want := range map[string]string{"": "toFloat64(t_a)", SpansRankCount: "toFloat64(n_a)", SpansRankErrors: "toFloat64(e_a)"} {
		p, err := buildComparePlan(SpansCompareQuery{Keys: []string{"name"}, Rank: rank, From: compareFrom, To: compareTo}, true, false, "x = 1")
		if err != nil {
			t.Fatal(err)
		}
		if sql, _ := p.candidateSQL(); !strings.Contains(sql, "if(cls = 0, "+want+", toFloat64(n_a))") {
			t.Errorf("%q: %q yok", rank, want)
		}
	}
	if _, err := buildComparePlan(SpansCompareQuery{Rank: "p95", From: compareFrom, To: compareTo}, true, false, ""); err == nil {
		t.Error("bilinmeyen ölçüt kabul edildi")
	}
}
