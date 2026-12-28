package chstore

// spans_contribution_test.go — explore-ab S7: katkının saf yüzü. Gerçek
// ClickHouse'taki eşitlik: spans_contribution_chsmoke_test.go.

import (
	"context"
	"errors"
	"fmt"
	"math"
	"math/rand"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/ClickHouse/clickhouse-go/v2"
)

var (
	contribA = []FilterExpr{{Key: "cluster", Op: "=", Values: []string{"east-1"}}}
	contribB = []FilterExpr{{Key: "my.attr", Op: "IN", Values: []string{"x", "y"}}}
)

func mustContribution(t *testing.T, a, b []FilterExpr, measure string, weighted bool) contributionPlan {
	t.Helper()
	p, err := buildContributionPlan(SpansContributionQuery{Measure: measure, SpansCompareQuery: SpansCompareQuery{
		A: a, B: b, From: compareFrom, To: compareTo}}, true, weighted, "max_memory_usage = 1")
	if err != nil {
		t.Fatal(err)
	}
	p.threshold = 250e6
	return p
}

func TestSpansContributionSQLBounds(t *testing.T) {
	five := []int{0, 1, 2, 3, 4}
	for name, c := range map[string]struct {
		b        []FilterExpr
		measure  string
		weighted bool
		dims     []int
	}{
		"süre":           {contribB, ContributionDuration, false, five},
		"eşik üstü":      {contribB, ContributionSlow, false, five},
		"süre, ağırlık":  {contribB, ContributionDuration, true, five},
		"eşik, ağırlık":  {contribB, ContributionSlow, true, five},
		"yoğunlaşma":     {nil, "", false, five},
		"tek boyut yolu": {contribB, ContributionDuration, false, []int{3}},
	} {
		p := mustContribution(t, contribA, c.b, c.measure, c.weighted)
		sql, args := p.sql(c.dims)
		tsql, targs := p.thresholdSQL()
		for i, s := range []struct {
			sql  string
			args []any
		}{{sql, args}, {tsql, targs}} {
			if n := countPlaceholders(s.sql); n != len(s.args) {
				t.Errorf("%s %d: %d yer tutucu, %d bağ", name, i, n, len(s.args))
			}
			for _, must := range []string{"time >= ? AND time <= ?", "LIMIT ", "max_execution_time = 25", "max_memory_usage = 1",
				"timeout_overflow_mode = 'throw'", "group_by_overflow_mode = 'throw'", "skip_unavailable_shards = 0",
				// Bu olmadan iki parçalı kümede grouping() kod 36 ile reddedilir (yalnız chtwoshard görür).
				"optimize_injective_functions_in_group_by = 0"} {
				if !strings.Contains(s.sql, must) {
					t.Errorf("%s %d: %q yok", name, i, must)
				}
			}
			// Karar 8: düzeltme kapalıyken yalnız başarılı istekler.
			if got := strings.Contains(s.sql, "status_code != 'error'"); got == c.weighted {
				t.Errorf("%s %d: başarılı süzgeci=%v, ağırlık=%v", name, i, got, c.weighted)
			}
		}
		if strings.Contains(sql, "quantile") {
			t.Errorf("%s: ana okuma yüzdelik durumu taşıyor", name)
		}
		if got := strings.Contains(sql, "GROUPING SETS ((d0), (d1), (d2), (d3), (d4))"); got != (len(c.dims) > 1) {
			t.Errorf("%s: GROUPING SETS=%v", name, got)
		}
		if got := strings.Contains(sql, "duration > 250000000"); got != (p.measure == ContributionSlow) {
			t.Errorf("%s: eşik=%v", name, got)
		}
		if inner := sql[strings.Index(sql, "WITH "):strings.Index(sql, "ORDER BY dim")]; strings.Contains(inner, " OVER ") {
			t.Errorf("%s: pencere işlevi en iç sorguda", name)
		}
	}
	if _, err := buildContributionPlan(SpansContributionQuery{Measure: "p95", SpansCompareQuery: SpansCompareQuery{A: contribA, B: contribB, From: compareFrom, To: compareTo}}, true, false, ""); !errors.Is(err, ErrSpansCompareInput) {
		t.Errorf("bilinmeyen ölçü: %v", err)
	}
	if d := contributionDims(false); d[4] != "name" {
		t.Errorf("op_group kolonu yokken endpoint %q", d[4])
	}
}

// cell — bir değerin iki taraftaki istek sayısı ve toplam süresi (ns).
type cell struct {
	v              string
	na, ma, nb, mb float64
}

func rawOf(dim int, cells []cell) []contributionRaw {
	tot, common := map[string]float64{}, uint64(0)
	for _, c := range cells {
		tot["n_a"], tot["m_a"], tot["n_b"], tot["m_b"] = tot["n_a"]+c.na, tot["m_a"]+c.ma, tot["n_b"]+c.nb, tot["m_b"]+c.mb
		if c.na > 0 && c.nb > 0 {
			common++
		}
	}
	var out []contributionRaw
	for _, c := range cells {
		out = append(out, contributionRaw{dim: dim, value: c.v, low: math.Max(c.na, c.nb) < spansCompareMinSamples, groups: uint64(len(cells)), common: common,
			sums: map[string]float64{"n_a": c.na, "m_a": c.ma, "n_b": c.nb, "m_b": c.mb}, totals: tot})
	}
	return out
}

func dimSum(d SpansContributionDim) float64 {
	sum := 0.0
	for _, r := range d.Rows {
		sum += r.Contribution
	}
	if d.Others != nil {
		sum += d.Others.Contribution
	}
	return sum
}

// 🔴 Beş boyutun her birinde katkıların toplamı farkın kendisidir: kaç değer
// olduğundan, tek taraflı ve az kayıtlı değerlerden bağımsız.
func TestSpansContributionSumsToDifference(t *testing.T) {
	rng := rand.New(rand.NewSource(7))
	p := mustContribution(t, contribA, contribB, ContributionDuration, false)
	// Aynı 4.000 istek, beş ayrı bölünüşle: genel toplam her boyutta aynıdır.
	type req struct {
		b  bool
		ms float64
	}
	reqs := make([]req, 4000)
	for i := range reqs {
		reqs[i] = req{i%3 == 0, 5 + rng.Float64()*200}
		if reqs[i].b {
			reqs[i].ms += 40
		}
	}
	var raw []contributionRaw
	for d, n := range []int{1, 3, 9, 700, 40} { // 700: hepsi az kayıtlı
		cells := make([]cell, n)
		for i, r := range reqs {
			c := &cells[(i*7+d)%n]
			c.v = fmt.Sprint((i*7 + d) % n)
			if r.b {
				c.nb, c.mb = c.nb+1, c.mb+r.ms*1e6
			} else {
				c.na, c.ma = c.na+1, c.ma+r.ms*1e6
			}
		}
		raw = append(raw, rawOf(d, cells)...)
	}
	res := p.assemble(SpansContributionResult{}, raw)
	if res.Mode != ContributionDiff || res.Difference == nil || len(res.Dims) != 5 || res.Population != "success" {
		t.Fatalf("%+v", res)
	}
	for i, d := range res.Dims {
		if got := dimSum(d); math.Abs(got-*res.Difference) > 1e-6 {
			t.Errorf("boyut %d: katkı toplamı %v, fark %v", i, got, *res.Difference)
		}
		for _, r := range d.Rows {
			if r.Own != nil && math.Abs(*r.Own+*r.Mix-r.Contribution) > 1e-6 {
				t.Errorf("boyut %d %s: kendi %v + pay %v ≠ katkı %v", i, r.Value, *r.Own, *r.Mix, r.Contribution)
			}
		}
	}
	if d := res.Dims[3]; len(d.Rows) != 0 || d.Others == nil || d.Others.Groups != 700 {
		t.Errorf("az kayıtlı değerler tek Diğer'de değil: %d satır, %+v", len(d.Rows), d.Others)
	}
}

func TestSpansContributionCases(t *testing.T) {
	p := mustContribution(t, contribA, contribB, ContributionDuration, false)
	ms := func(n, avg float64) float64 { return n * avg * 1e6 }
	res := p.assemble(SpansContributionResult{}, append(rawOf(0, []cell{
		{"both", 800, ms(800, 10), 600, ms(600, 30)},
		{"onlyB", 0, 0, 400, ms(400, 100)},
		{"onlyA", 200, ms(200, 10), 0, 0},
		{"few", 5, ms(5, 9000), 7, ms(7, 1)},
	}), rawOf(3, []cell{{"p1", 1005, ms(200, 10) + ms(800, 10) + ms(5, 9000), 0, 0}, {"p2", 0, 0, 1007, ms(600, 30) + ms(400, 100) + ms(7, 1)}})...))
	d := res.Dims[0]
	if d.Common != 2 || d.Groups != 4 || len(d.Rows) != 3 || d.Others == nil || d.Others.Groups != 1 {
		t.Fatalf("%+v", d)
	}
	for _, r := range d.Rows {
		if (r.A == nil) != (r.Value == "onlyB") || (r.B == nil) != (r.Value == "onlyA") || (r.Own == nil) == (r.Value == "both") {
			t.Errorf("%s: a=%v b=%v own=%v", r.Value, r.A, r.B, r.Own)
		}
	}
	// Ortak değer yok: iki satır, common = 0; toplam yine fark.
	if pod := res.Dims[3]; pod.Common != 0 || len(pod.Rows) != 2 || math.Abs(dimSum(pod)-*res.Difference) > 1e-9 {
		t.Errorf("ortak değersiz: %+v", pod)
	}
	// Bir taraf boş: fark null, boyut listesi boş (null değil).
	if e := p.assemble(SpansContributionResult{}, rawOf(0, []cell{{"x", 500, 1, 0, 0}})); e.Difference != nil || e.Dims == nil || len(e.Dims) != 0 || e.A.Count != 500 || e.B == nil || e.B.Count != 0 {
		t.Errorf("boş taraf: %+v", e)
	}
	if e := p.assemble(SpansContributionResult{}, nil); e.Dims == nil || e.Difference != nil {
		t.Errorf("kayıt yok: %+v", e)
	}

	// Yoğunlaşma: m = eşik üstü istek. Puan = yavaş payı − genel pay; toplamı 0.
	c := mustContribution(t, contribA, nil, "", false)
	cr := c.assemble(SpansContributionResult{}, rawOf(2, []cell{{"slow", 300, 90, 0, 0}, {"fast", 700, 10, 0, 0}}))
	if cr.Mode != ContributionConcentration || cr.B != nil || *cr.Dims[2].Rows[0].SlowShare != 0.9 || math.Abs(cr.Dims[2].Rows[0].Contribution-0.6) > 1e-9 || math.Abs(dimSum(cr.Dims[2])) > 1e-9 {
		t.Errorf("%+v", cr.Dims[2])
	}
	if none := c.assemble(SpansContributionResult{}, rawOf(2, []cell{{"fast", 700, 0, 0, 0}})); none.Dims[2].Rows[0].SlowShare != nil {
		t.Error("eşik üstü istek yokken pay 0/0 olmamalı")
	}
}

// 🔴 Değer başına katkı, elle hesapla: toplam testi yanlış dağıtımı görmez.
// A: x 800×100 ms, y 200×300 ms → 140. B: x 500×100, y 500×400 → 250. Fark 110.
func TestSpansContributionPerValue(t *testing.T) {
	p := mustContribution(t, contribA, contribB, ContributionDuration, false)
	res := p.assemble(SpansContributionResult{}, rawOf(0, []cell{{"x", 800, 800 * 100e6, 500, 500 * 100e6}, {"y", 200, 200 * 300e6, 500, 500 * 400e6}}))
	want := map[string][3]float64{"x": {12, 0, 12}, "y": {98, 50, 48}} // katkı, kendi, pay
	for _, r := range res.Dims[0].Rows {
		for i, got := range []float64{r.Contribution, *r.Own, *r.Mix} {
			if math.Abs(got-want[r.Value][i]) > 1e-9 {
				t.Errorf("%s %d: %v, beklenen %v", r.Value, i, got, want[r.Value][i])
			}
		}
	}
}

// Düzeltme açıkken pay ve ortalama ağırlıklı, "az kayıt" etkin kayıttır.
func TestSpansContributionWeightedSide(t *testing.T) {
	p := mustContribution(t, contribA, contribB, ContributionDuration, true)
	s := p.side(map[string]float64{"n_a": 300, "m_a": 3150 * 5e6, "w_a": 3150, "q_a": 60150}, map[string]float64{"n_a": 600, "w_a": 6300}, "a")
	if s.Count != 3150 || s.Share != 0.5 || *s.Value != 5 || math.Round(s.Effective) != 165 {
		t.Errorf("%+v", s)
	}
}

// Sunucu GROUPING SETS'i reddederse boyut başına bir sorgu; sonuç aynı.
func TestSpansContributionFallback(t *testing.T) {
	full := func() (out []contributionRaw) {
		for d := 0; d < 5; d++ {
			out = append(out, rawOf(d, []cell{{"x", 500, 5, 500, 9}})...)
		}
		return out
	}()
	type fake struct {
		mu       sync.Mutex
		calls    [][]int
		running  int
		peak     int
		refuse   error
		failDim  int
		failWith error
	}
	reader := func(f *fake) contributionReader {
		return func(_ context.Context, dims []int) ([]contributionRaw, error) {
			f.mu.Lock()
			f.calls = append(f.calls, dims)
			f.running++
			f.peak = max(f.peak, f.running)
			f.mu.Unlock()
			defer func() { f.mu.Lock(); f.running--; f.mu.Unlock() }()
			if len(dims) > 1 {
				if f.refuse != nil {
					return nil, f.refuse
				}
				return full, nil
			}
			if f.failWith != nil && dims[0] == f.failDim {
				return nil, f.failWith
			}
			return full[dims[0] : dims[0]+1], nil
		}
	}
	ex := func(code int32) error {
		return fmt.Errorf("x: %w", &clickhouse.Exception{Code: code, Message: "m"})
	}

	var refused atomic.Bool
	f := &fake{refuse: ex(48)}
	out, err := readContribution(context.Background(), 5, reader(f), &refused)
	if err != nil || len(out) != 5 || len(f.calls) != 6 || f.peak > contributionParallel || !refused.Load() {
		t.Fatalf("yedek yol: %v, %d satır, %d çağrı, tepe %d, işaret %v", err, len(out), len(f.calls), f.peak, refused.Load())
	}
	for i, r := range out {
		if r.dim != i {
			t.Errorf("boyut sırası: %d. satır %d", i, r.dim)
		}
	}
	// İkinci istek reddi yeniden beklemez.
	f = &fake{refuse: ex(48)}
	if _, err := readContribution(context.Background(), 5, reader(f), &refused); err != nil || len(f.calls) != 5 {
		t.Errorf("reddi bilen istek: %v, %d çağrı", err, len(f.calls))
	}
	// Sağlıklı sunucuda tek okuma.
	refused.Store(false)
	f = &fake{}
	if _, err := readContribution(context.Background(), 5, reader(f), &refused); err != nil || len(f.calls) != 1 || refused.Load() {
		t.Errorf("tek tarama: %v, %d çağrı", err, len(f.calls))
	}
	// Bellek, süre, bağlantı: beş kat okumaya geçilmez.
	for _, e := range []error{ex(241), ex(159), ex(160), ex(394), errors.New("connection reset")} {
		f = &fake{refuse: e}
		if _, err := readContribution(context.Background(), 5, reader(f), &refused); !errors.Is(err, e) || len(f.calls) != 1 || refused.Load() {
			t.Errorf("%v: %v, %d çağrı", e, err, len(f.calls))
		}
	}
	// Beş sorgudan biri düşerse yarım sonuç yok, işaret konmaz.
	f = &fake{refuse: ex(48), failDim: 3, failWith: ex(241)}
	if out, err := readContribution(context.Background(), 5, reader(f), &refused); out != nil || !isMemoryLimitErr(err) || refused.Load() {
		t.Errorf("yarım sonuç: %v %v", out, err)
	}
}

func mustBefore(t *testing.T, measure string, weighted bool) contributionPlan {
	t.Helper()
	p, err := buildContributionPlan(SpansContributionQuery{Measure: measure, SpansCompareQuery: SpansCompareQuery{
		Before: true, From: compareFrom, To: compareTo}}, true, weighted, "max_memory_usage = 1")
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// "Hemen öncesi": iki bitişik eşit pencere tek taramada, sınır tek an.
func TestSpansContributionBefore(t *testing.T) {
	for measure, m := range map[string]string{
		ContributionDuration: "sumIf(duration, in_b) AS m_b",
		ContributionCount:    "countIf(in_b) AS m_b",
		ContributionErrors:   "countIf(in_b AND status_code = 'error') AS m_b",
	} {
		p := mustBefore(t, measure, false)
		sql, args := p.sql([]int{0, 1, 2, 3, 4})
		if n := countPlaceholders(sql); n != len(args) {
			t.Errorf("%s: %d yer tutucu, %d bağ", measure, n, len(args))
		}
		for _, must := range []string{"(time < ?) AS in_a", "(time >= ?) AS in_b", m, "time >= ? AND time <= ?", "max_execution_time = 25"} {
			if !strings.Contains(sql, must) {
				t.Errorf("%s: %q yok", measure, must)
			}
		}
		if strings.Contains(sql, "(in_a OR in_b)") {
			t.Errorf("%s: gereksiz taraf koşulu", measure)
		}
		// Hatalılar yalnız süre ortalamasında dışarıda kalır; sayımda sayılır.
		if got := strings.Contains(sql, "status_code != 'error'"); got != (measure == ContributionDuration) || (p.population() == "success") != got {
			t.Errorf("%s: başarılı süzgeci=%v, nüfus=%s", measure, got, p.population())
		}
		if from := p.args[0]; from != compareFrom.Add(-compareTo.Sub(compareFrom)) || p.args[1] != compareTo || args[0] != compareFrom || args[1] != compareFrom {
			t.Errorf("%s: pencere %v, sınır %v %v", measure, p.args[:2], args[0], args[1])
		}
	}
	if sql, _ := mustBefore(t, ContributionCount, true).sql([]int{0}); !strings.Contains(sql, "sumIf("+rawWeight+", in_b) AS m_b") {
		t.Error("düzeltme açıkken istek sayısı ağırlıklı değil")
	}
	for name, q := range map[string]SpansContributionQuery{
		"taraflarla":         {Measure: ContributionDuration, SpansCompareQuery: SpansCompareQuery{Before: true, A: contribA, From: compareFrom, To: compareTo}},
		"öncesi yokken adet": {Measure: ContributionCount, SpansCompareQuery: SpansCompareQuery{A: contribA, B: contribB, From: compareFrom, To: compareTo}},
	} {
		if _, err := buildContributionPlan(q, true, false, ""); !errors.Is(err, ErrSpansCompareInput) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// Sayımda katkı düz farktır; toplamı farkı verir, sıfırdan başlayan artış da ölçülür.
func TestSpansContributionAdditive(t *testing.T) {
	p := mustBefore(t, ContributionErrors, false)
	raw := []contributionRaw{}
	for d := range p.all {
		raw = append(raw, rawOf(d, []cell{{"x", 5000, 10, 5000, 910}, {"y", 3000, 20, 3000, 120}, {"az", 5, 0, 20, 3}})...)
	}
	res := p.assemble(SpansContributionResult{}, raw)
	if *res.A.Value != 30 || *res.B.Value != 1033 || *res.Difference != 1003 || res.Population != "all" {
		t.Fatalf("%+v %+v %v", res.A, res.B, *res.Difference)
	}
	for _, d := range res.Dims {
		if r := d.Rows[0]; r.Value != "x" || r.Contribution != 900 || r.Own != nil || dimSum(d) != 1003 {
			t.Errorf("%s: %+v, toplam %v", d.Key, r, dimSum(d))
		}
	}
	c := mustBefore(t, ContributionCount, false)
	zero := c.assemble(SpansContributionResult{}, rawOf(0, []cell{{"yeni", 0, 0, 900, 900}}))
	if zero.Difference == nil || *zero.Difference != 900 || *zero.A.Value != 0 || zero.Dims[0].Rows[0].A != nil {
		t.Errorf("sıfırdan artış: %+v", zero)
	}
}
