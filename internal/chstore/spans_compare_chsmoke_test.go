//go:build chsmoke

package chstore

// spans_compare_chsmoke_test.go — explore-ab S4 gerçek ClickHouse'ta
// (docs/frontend/explore-ab-plan.md): karşılaştırma okuması iki ayrı
// /api/spans/metric sorgusuyla aynı değeri verir; tek taraflı ve az kayıtlı satır
// ayrı sınıfta kalır; satırlar + "Diğer" her zaman toplamı verir; sınır aşılınca
// yarım liste değil hata gelir.

import (
	"context"
	"fmt"
	"math"
	"strings"
	"testing"
	"time"
)

const compareCols = "(trace_id, span_id, name, service_name, kind, status_code, time, duration, attr_keys, attr_values, res_keys, res_values)"

// seedCompare — iki cluster, her biri kendi kiracısında. Süreler satır
// numarasından gelir; ortalama ve sayılar elle hesaplanabilir.
func seedCompare(t *testing.T, ctx context.Context, st *Store, at time.Time) string {
	t.Helper()
	tenant := fmt.Sprintf("cmp-%d", time.Now().UnixNano())
	ins := func(cluster, svc, op string, n, baseMs, errs int) {
		q := fmt.Sprintf(`INSERT INTO spans %s SELECT hex(cityHash64('%[2]s%[3]s%[4]s%[5]s', number)), hex(number), '%[5]s', '%[4]s', 'server',
			if(number < %[8]d, 'error', 'ok'), toDateTime64(%[9]d - (number %% 600), 9, 'UTC'), (%[7]d + number %% 50) * 1000000,
			['tenant.id'], ['%[2]s'], ['k8s.cluster.name'], ['%[3]s'] FROM numbers(%[6]d)`,
			compareCols, tenant, cluster, svc, op, n, baseMs, errs, at.Unix())
		if err := st.conn.Exec(ctx, q); err != nil {
			t.Fatalf("tohum: %v", err)
		}
	}
	ins("east-1", "api", "GET /a", 1000, 100, 10)
	ins("west-2", "api", "GET /a", 1000, 180, 40)
	ins("east-1", "api", "GET /b", 5000, 20, 0)
	ins("west-2", "api", "GET /b", 5000, 21, 5)
	ins("east-1", "old|x", "job", 300, 40, 1)  // yalnız A'da; değerinde ayırıcı
	ins("west-2", "new", "job", 400, 60, 2)    // yalnız B'de
	ins("east-1", "rare", "GET /r", 5, 900, 5) // iki tarafta da az kayıt
	ins("west-2", "rare", "GET /r", 7, 5, 0)
	ins("east-1", "half", "GET /h", 300, 10, 0) // bir tarafta yeterli, ötekinde az
	ins("west-2", "half", "GET /h", 3, 10, 0)
	return tenant
}

func eq(key, v string) FilterExpr { return FilterExpr{Key: key, Op: "=", Values: []string{v}} }

func compareRow(res SpansCompareResult, key ...string) *SpansCompareRow {
	for i := range res.Rows {
		if strings.Join(res.Rows[i].Key, "\x00") == strings.Join(key, "\x00") {
			return &res.Rows[i]
		}
	}
	return nil
}

// checkCompareSums — satırlar + Diğer = toplam (her toplanabilir ölçü).
func checkCompareSums(t *testing.T, name string, res SpansCompareResult) {
	t.Helper()
	sum := func(pick func(SpansCompareSide) float64) (a, b float64) {
		for _, r := range res.Rows {
			a += pick(r.A)
			if r.B != nil {
				b += pick(*r.B)
			}
		}
		if res.Others != nil {
			a += pick(res.Others.A)
			if res.Others.B != nil {
				b += pick(*res.Others.B)
			}
		}
		return a, b
	}
	for m, pick := range map[string]func(SpansCompareSide) float64{
		"stored": func(s SpansCompareSide) float64 { return s.Stored },
		"errors": func(s SpansCompareSide) float64 { return s.Errors },
		"süre":   func(s SpansCompareSide) float64 { return s.DurationMs },
	} {
		a, b := sum(pick)
		wantB := 0.0
		if res.Total.B != nil {
			wantB = pick(*res.Total.B)
		}
		if math.Abs(a-pick(res.Total.A)) > 1e-3 || math.Abs(b-wantB) > 1e-3 {
			t.Errorf("%s %s: satırlar + Diğer = %v / %v, toplam %v / %v", name, m, a, b, pick(res.Total.A), wantB)
		}
	}
	groups := uint64(len(res.Rows))
	if res.Others != nil {
		groups += res.Others.Groups
	}
	if groups != res.Total.Groups {
		t.Errorf("%s: %d grup, toplam %d", name, groups, res.Total.Groups)
	}
}

// oneMetric — bir tarafın değerini bugünkü /api/spans/metric yolundan okur:
// zaman kovası olmadan (1. aşama ölçütü), grup başına.
func oneMetric(t *testing.T, ctx context.Context, st *Store, agg string, fs []FilterExpr, keys []string, from, to time.Time) map[string]float64 {
	t.Helper()
	f := SpanMetricFilter{Filters: fs, Aggregation: agg, GroupBy: keys, From: from, To: to}
	src, err := st.rawSource(f)
	if err != nil {
		t.Fatal(err)
	}
	rows, _, _, err := st.rankGroups(ctx, src, 1, 0, 1000)
	if err != nil {
		t.Fatalf("ayrı sorgu %s: %v", agg, err)
	}
	out := map[string]float64{}
	for _, r := range rows {
		if r.Rank != nil {
			out[seriesMapKey(r.Key)] = *r.Rank
		}
	}
	return out
}

func TestCHSmokeSpansCompare(t *testing.T) {
	st := smokeStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 180*time.Second)
	defer cancel()
	at := time.Now().UTC().Truncate(time.Minute).Add(-5 * time.Minute)
	tenant := seedCompare(t, ctx, st, at)
	from, to := at.Add(-15*time.Minute), at.Add(time.Minute)
	base := []FilterExpr{eq("tenant.id", tenant)}
	a, b := eq("cluster", "east-1"), eq("cluster", "west-2")
	keys := []string{"service.name", "name"}
	q := SpansCompareQuery{Keys: keys, Filters: base, A: []FilterExpr{a}, B: []FilterExpr{b}, From: from, To: to}

	res, err := st.QuerySpansCompare(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(res.Keys, ",") != "name,service.name" || res.RankBy != "contribution" || res.Weight.Applied || res.Weight.Mode != "off" {
		t.Errorf("zarf: %+v", res)
	}
	checkCompareSums(t, "A/B", res)

	// Sıra: en büyük katkı önce; tek taraflı ve az kayıtlı satırlar kendi sınıfında.
	var order []string
	for _, r := range res.Rows {
		order = append(order, r.Class+":"+r.Key[1])
	}
	want := "enough:api enough:api oneSided:new oneSided:old|x low:half low:rare"
	if got := strings.Join(order, " "); got != want || res.Rows[0].Key[0] != "GET /a" {
		t.Errorf("sıra %q (ilk %v), beklenen %q", got, res.Rows[0].Key, want)
	}
	if r := compareRow(res, "job", "old|x"); r == nil || r.A.Stored != 300 || r.B == nil || r.B.Stored != 0 || r.B.AvgMs != nil || r.B.P95Ms != nil {
		t.Errorf("tek taraflı satır: %+v", r)
	}
	if r := compareRow(res, "GET /r", "rare"); r == nil || r.A.Stored != 5 || r.B.Stored != 7 || r.A.Errors != 5 || r.A.P95Ms == nil {
		t.Errorf("az kayıtlı satır: %+v", r)
	}

	// İki ayrı sorguyla aynı değer: her ölçü, her grup, iki taraf ve genel toplam.
	near := func(what string, got *float64, want float64, ok bool) {
		switch {
		case got == nil && !ok:
		case got == nil || !ok:
			t.Errorf("%s: %v, ayrı sorguda var=%v", what, got, ok)
		case math.Abs(*got-want) > 0.02*math.Abs(want)+1e-9:
			t.Errorf("%s: %v, ayrı sorgu %v", what, *got, want)
		}
	}
	for side, f := range map[string]FilterExpr{"A": a, "B": b} {
		fs := append(append([]FilterExpr(nil), base...), f)
		pick := func(r SpansCompareRow) SpansCompareSide {
			if side == "B" {
				return *r.B
			}
			return r.A
		}
		total := res.Total.A
		if side == "B" {
			total = *res.Total.B
		}
		for agg, get := range map[string]func(SpansCompareSide) *float64{
			"count":  func(s SpansCompareSide) *float64 { return present(s.Count) },
			"errors": func(s SpansCompareSide) *float64 { return ifStored(s, s.Errors) },
			"sum":    func(s SpansCompareSide) *float64 { return present(s.DurationMs) },
			"avg":    func(s SpansCompareSide) *float64 { return s.AvgMs },
			"p50":    func(s SpansCompareSide) *float64 { return s.P50Ms },
			"p95":    func(s SpansCompareSide) *float64 { return s.P95Ms },
			"p99":    func(s SpansCompareSide) *float64 { return s.P99Ms },
		} {
			sep := oneMetric(t, ctx, st, agg, fs, res.Keys, from, to)
			for _, r := range res.Rows {
				v, ok := sep[seriesMapKey(r.Key)]
				near(fmt.Sprintf("%s %s %v", side, agg, r.Key), get(pick(r)), v, ok)
			}
			tot := oneMetric(t, ctx, st, agg, fs, nil, from, to)
			v, ok := tot[seriesMapKey(nil)]
			near(side+" "+agg+" toplam", get(total), v, ok)
		}
	}

	// Boyut sırası cevabı değiştirmez.
	q.Keys = []string{"name", "service.name"}
	res2, err := st.QuerySpansCompare(ctx, q)
	if err != nil || fmt.Sprint(res2.Keys) != fmt.Sprint(res.Keys) || len(res2.Rows) != len(res.Rows) {
		t.Errorf("boyut sırası: %v %+v", err, res2)
	}

	// B yok: tek nüfus, toplam süreye göre; OR grubu ortak süzgeçte.
	one, err := st.QuerySpansCompare(ctx, SpansCompareQuery{Keys: keys, From: from, To: to, Filters: base,
		FilterRoot: &FilterGroup{Join: "OR", Filters: []FilterExpr{a, b}}})
	if err != nil {
		t.Fatal(err)
	}
	checkCompareSums(t, "tek nüfus", one)
	if one.RankBy != "duration" || one.Total.B != nil || one.Total.A.Stored != res.Total.A.Stored+res.Total.B.Stored ||
		one.Rows[0].Key[0] != "GET /b" || one.Rows[0].A.Stored != 10000 || one.Rows[len(one.Rows)-1].Class != SpansCompareLow {
		t.Errorf("tek nüfus: %+v", one)
	}

	// Bölme yok ve veri yok.
	none, err := st.QuerySpansCompare(ctx, SpansCompareQuery{Filters: base, A: []FilterExpr{a}, B: []FilterExpr{b}, From: from, To: to})
	if err != nil || len(none.Rows) != 0 || none.Others != nil || none.Total.A.Stored != res.Total.A.Stored || none.Total.B.P95Ms == nil {
		t.Errorf("bölmesiz: %v %+v", err, none)
	}
	empty, err := st.QuerySpansCompare(ctx, SpansCompareQuery{Keys: keys, Filters: []FilterExpr{eq("tenant.id", "yok")}, From: from, To: to})
	if err != nil || len(empty.Rows) != 0 || empty.Others != nil || empty.Total.A.P95Ms != nil {
		t.Errorf("boş: %v %+v", err, empty)
	}
}

// present — bugünkü yolda sayımı sıfır olan grup hiç dönmez.
func present(v float64) *float64 {
	if v == 0 {
		return nil
	}
	return &v
}

func ifStored(s SpansCompareSide, v float64) *float64 {
	if s.Stored == 0 {
		return nil
	}
	return &v
}

// Çok değerli alan: sınıf başına 50 satır, kalan "Diğer"; bellek sınırı aşılınca
// yarım liste değil hata.
func TestCHSmokeSpansCompareHighCardinality(t *testing.T) {
	st := smokeStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 180*time.Second)
	defer cancel()
	at := time.Now().UTC().Truncate(time.Minute).Add(-5 * time.Minute)
	tenant := fmt.Sprintf("card-%d", time.Now().UnixNano())
	seedCompareCardinality(t, ctx, st, tenant, 60_000, 20_000, at)
	q := SpansCompareQuery{Keys: []string{"request.key"}, Filters: []FilterExpr{eq("tenant.id", tenant)},
		A: []FilterExpr{eq("cluster", "east-1")}, B: []FilterExpr{eq("cluster", "west-2")}, From: at.Add(-15 * time.Minute), To: at.Add(time.Minute)}
	res, err := st.QuerySpansCompare(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	checkCompareSums(t, "çok değerli", res)
	if len(res.Rows) != 51 || res.Rows[0].Key[0] != "big" || res.Rows[0].Class != SpansCompareEnough || res.Others == nil || res.Others.A.P95Ms == nil {
		t.Errorf("%d satır, ilk %+v, diğer %+v", len(res.Rows), res.Rows[0], res.Others)
	}
	if res.Total.Groups != 20_001 {
		t.Errorf("grup sayısı %d", res.Total.Groups)
	}

	// max_untracked_memory: varsayılanda iş parçacığı başına ilk 4 MiB sayılmaz,
	// 3 MB sınırı aşılıp aşılmadığı iş parçacığı sayısına kalırdı.
	p, err := buildComparePlan(q, st.hasOpGroupCol, false, "max_memory_usage = 3000000, max_untracked_memory = 1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.compareCandidates(ctx, p); !isMemoryLimitErr(err) {
		t.Errorf("bellek sınırı: %v", err)
	}
}

// Örnekleme kipi açıkken (yalnız operatör açar) sayılar ağırlıklıdır ve bugünkü
// ağırlıklı yolla aynıdır; az kayıt sınırı etkin kayıtla ölçülür.
func TestCHSmokeSpansCompareWeighted(t *testing.T) {
	st := smokeStore(t)
	if !st.hasSampleWeightCol.Load() {
		t.Skip("sample_weight kolonu yok")
	}
	prev := CurrentIngestSampling()
	t.Cleanup(func() { SetIngestSampling(prev) })
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	at := time.Now().UTC().Truncate(time.Minute).Add(-5 * time.Minute)
	tenant := fmt.Sprintf("w-%d", time.Now().UnixNano())
	// 150 hata (ağırlık 1, 2 sn) + 150 başarı (ağırlık 20, 40 ms).
	if err := st.conn.Exec(ctx, fmt.Sprintf(`INSERT INTO spans (trace_id, span_id, name, service_name, kind, status_code, time, duration, attr_keys, attr_values, res_keys, res_values, sample_weight)
		SELECT hex(cityHash64('%[1]s', number)), hex(number), 'op', 'svc', 'server', if(number < 150, 'error', 'ok'), toDateTime64(%[2]d, 9, 'UTC'),
			if(number < 150, 2000, 40) * 1000000, ['tenant.id'], ['%[1]s'], [], [], if(number < 150, 1, 20) FROM numbers(300)`, tenant, at.Unix())); err != nil {
		t.Fatal(err)
	}
	q := SpansCompareQuery{Keys: []string{"service.name"}, Filters: []FilterExpr{eq("tenant.id", tenant)}, From: at.Add(-time.Minute), To: at.Add(time.Minute)}
	off, err := st.QuerySpansCompare(ctx, q)
	if err != nil || off.Rows[0].A.Count != 300 || off.Rows[0].Class != SpansCompareEnough || *off.Rows[0].A.P95Ms < 1900 {
		t.Fatalf("kapalı: %v %+v", err, off)
	}
	SetIngestSampling(IngestSampling{Mode: SamplingModeOn, OnSince: at.Add(-time.Hour)})
	on, err := st.QuerySpansCompare(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	a := on.Rows[0].A
	if !on.Weight.Applied || a.Stored != 300 || a.Count != 3150 || a.Errors != 150 || math.Round(a.Effective) != 165 || on.Rows[0].Class != SpansCompareLow {
		t.Errorf("açık: %+v %+v", on.Weight, on.Rows[0])
	}
	for agg, got := range map[string]*float64{"count": &a.Count, "errors": &a.Errors, "avg": a.AvgMs, "p50": a.P50Ms, "p95": a.P95Ms, "p99": a.P99Ms} {
		want := oneMetric(t, ctx, st, agg, q.Filters, q.Keys, q.From, q.To)[seriesMapKey([]string{"svc"})]
		if got == nil || math.Abs(*got-want) > 0.02*want {
			t.Errorf("%s: %v, ayrı sorgu %v", agg, got, want)
		}
	}
}

// seedCompareCardinality — keys farklı request.key değeri (hepsi az kayıtlı) ve
// iki tarafta 1.000'er kayıtlı "big". Bir değerin span'leri birkaç servise
// dağılır: kümede parça anahtarı service_name olduğu için grup iki parçada durur.
func seedCompareCardinality(t *testing.T, ctx context.Context, st *Store, tenant string, spans, keys int, at time.Time) {
	t.Helper()
	for _, src := range []string{
		fmt.Sprintf("SELECT number, toString(number %% %d) AS k FROM numbers(%d)", keys, spans),
		"SELECT number, 'big' AS k FROM numbers(2000)",
	} {
		if err := st.conn.Exec(ctx, fmt.Sprintf(`INSERT INTO spans %s SELECT hex(cityHash64(k, number)), hex(number), 'op', concat('svc-', toString(cityHash64(k, number %% 3) %% 40)), 'server', 'ok',
			toDateTime64(%d - (number %% 600), 9, 'UTC'), (1 + number %% 200) * 1000000, ['tenant.id', 'request.key'], ['%s', k],
			['k8s.cluster.name'], [if(cityHash64(number) %% 2 = 0, 'east-1', 'west-2')] FROM (%s)`, compareCols, at.Unix(), tenant, src)); err != nil {
			t.Fatalf("tohum: %v", err)
		}
	}
}
