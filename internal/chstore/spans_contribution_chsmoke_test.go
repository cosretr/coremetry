//go:build chsmoke

package chstore

// spans_contribution_chsmoke_test.go — explore-ab S7: katkı okuması GERÇEK
// ClickHouse'ta. Koşu: scripts/chsmoke.sh.

import (
	"context"
	"fmt"
	"math"
	"testing"
	"time"
)

// seedContribution — iki cluster; "slow-svc" B'de yavaşlar ve payı artar.
// Pod'lar cluster'a özgüdür (ortak pod yok). pods: ek az kayıtlı pod sayısı.
func seedContribution(t *testing.T, ctx context.Context, st *Store, at time.Time, pods int) string {
	t.Helper()
	tenant := fmt.Sprintf("ctr-%d", time.Now().UnixNano())
	cols := "(trace_id, span_id, name, service_name, kind, status_code, time, duration, attr_keys, attr_values, res_keys, res_values"
	opCol, opVal := "", ""
	if st.hasOpGroupCol {
		opCol, opVal = ", op_group", ", 'GET /shape'"
	}
	ins := func(cluster, ns, svc, pod string, n, ms int, status string) {
		if err := st.conn.Exec(ctx, fmt.Sprintf(`INSERT INTO spans %s%s) SELECT hex(cityHash64('%[3]s%[4]s%[6]s%[10]s', number)), hex(number), concat('GET /', toString(number)), '%[6]s', 'server', '%[10]s',
			toDateTime64(%[11]d - (number %% 600), 9, 'UTC'), (%[9]d + number %% 20) * 1000000, ['tenant.id'], ['%[3]s'],
			['k8s.cluster.name', 'k8s.namespace.name', 'k8s.pod.name'], ['%[4]s', '%[5]s', %[7]s]%[12]s FROM numbers(%[8]d)`,
			cols, opCol, tenant, cluster, ns, svc, pod, n, ms, status, at.Unix(), opVal)); err != nil {
			t.Fatalf("tohum: %v", err)
		}
	}
	for _, c := range []struct {
		name       string
		slow, base int
		slowMs     int
	}{{"east-1", 600, 3000, 40}, {"west-2", 1500, 3000, 140}} {
		pod := func(s string) string { return "concat('" + c.name + "-" + s + "-', toString(number % 2))" }
		ins(c.name, "shop", "slow-svc", pod("slow"), c.slow, c.slowMs, "ok")
		ins(c.name, "core", "base-svc", pod("base"), c.base, 10, "ok")
		ins(c.name, "core", "base-svc", pod("base"), 50, 9000, "error") // kararı 8: katılmaz
		ins(c.name, "", "rare-svc", "'rare'", 30, 500, "ok")
	}
	ins("west-2", "jobs", "new-svc", "'new'", 400, 60, "ok")
	if pods > 0 {
		ins("west-2", "jobs", "many-pods", fmt.Sprintf("concat('m-', toString(number %% %d))", pods), pods*2, 30, "ok")
	}
	return tenant
}

func contributionRow(d SpansContributionDim, v string) *SpansContributionRow {
	for i := range d.Rows {
		if d.Rows[i].Value == v {
			return &d.Rows[i]
		}
	}
	return nil
}

func checkContributionSums(t *testing.T, name string, res SpansContributionResult) {
	t.Helper()
	want := 0.0
	if res.Mode == ContributionDiff {
		if res.Difference == nil {
			t.Fatalf("%s: fark yok: %+v", name, res)
		}
		want = *res.Difference
	}
	if len(res.Dims) != 5 {
		t.Fatalf("%s: %d boyut", name, len(res.Dims))
	}
	for _, d := range res.Dims {
		sum := 0.0
		for _, r := range d.Rows {
			sum += r.Contribution
		}
		if d.Others != nil {
			sum += d.Others.Contribution
		}
		if math.Abs(sum-want) > 1e-6*math.Max(1, math.Abs(want)) {
			t.Errorf("%s %s: katkı toplamı %v, beklenen %v", name, d.Key, sum, want)
		}
	}
}

// sameContribution — aynı değerler, aynı sıra, aynı katkı.
func sameContribution(t *testing.T, name string, want, got SpansContributionResult) {
	t.Helper()
	if len(want.Dims) != len(got.Dims) {
		t.Fatalf("%s: %d ve %d boyut", name, len(want.Dims), len(got.Dims))
	}
	for i, d := range got.Dims {
		w := want.Dims[i]
		if d.Key != w.Key || d.Groups != w.Groups || d.Common != w.Common || len(d.Rows) != len(w.Rows) || (d.Others == nil) != (w.Others == nil) {
			t.Fatalf("%s %s: %+v, beklenen %+v", name, w.Key, d, w)
		}
		for j, r := range d.Rows {
			if r.Value != w.Rows[j].Value || math.Abs(r.Contribution-w.Rows[j].Contribution) > 1e-9 {
				t.Errorf("%s %s[%d]: %+v, beklenen %+v", name, w.Key, j, r, w.Rows[j])
			}
		}
	}
}

func TestCHSmokeSpansContribution(t *testing.T) {
	st := smokeStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 180*time.Second)
	defer cancel()
	groupingSetsRefused.Store(false)
	at := time.Now().UTC().Truncate(time.Minute).Add(-5 * time.Minute)
	tenant := seedContribution(t, ctx, st, at, 4000)
	from, to := at.Add(-15*time.Minute), at.Add(time.Minute)
	q := SpansContributionQuery{Measure: ContributionDuration, SpansCompareQuery: SpansCompareQuery{
		Filters: []FilterExpr{eq("tenant.id", tenant)}, A: []FilterExpr{eq("cluster", "east-1")}, B: []FilterExpr{eq("cluster", "west-2")}, From: from, To: to}}

	res, err := st.QuerySpansContribution(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	if groupingSetsRefused.Load() {
		t.Fatal("GROUPING SETS bu sunucuda reddedildi")
	}
	checkContributionSums(t, "süre", res)
	// Taraf ortalamaları elle yazılmış ayrı sorguyla aynı (yalnız başarılılar).
	ref := func(expr, cluster string) (v float64) {
		t.Helper()
		if err := st.conn.QueryRow(ctx, `SELECT toFloat64(`+expr+`) FROM spans WHERE time >= ? AND time <= ? AND status_code != 'error'
			AND attr_values[indexOf(attr_keys, 'tenant.id')] = ? AND res_values[indexOf(res_keys, 'k8s.cluster.name')] = ?`, from, to, tenant, cluster).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	xa, xb := ref("avg(duration) / 1e6", "east-1"), ref("avg(duration) / 1e6", "west-2")
	if math.Abs(*res.A.Value-xa) > 1e-6 || math.Abs(*res.B.Value-xb) > 1e-6 || res.A.Count != ref("count()", "east-1") || res.Population != "success" {
		t.Errorf("taraflar: %+v %+v, beklenen %v %v", res.A, res.B, xa, xb)
	}
	cl, ns, svc, pod, ep := res.Dims[0], res.Dims[1], res.Dims[2], res.Dims[3], res.Dims[4]
	if cl.Common != 0 || cl.Groups != 2 || pod.Common != 1 {
		t.Errorf("cluster %+v, pod ortak %d", cl, pod.Common)
	}
	if svc.Rows[0].Value != "slow-svc" || svc.Rows[0].Contribution <= 0 || svc.Rows[0].Own == nil || math.Abs(*svc.Rows[0].Own+*svc.Rows[0].Mix-svc.Rows[0].Contribution) > 1e-6 {
		t.Errorf("servis: %+v", svc.Rows)
	}
	if r := contributionRow(svc, "new-svc"); r == nil || r.A != nil || r.B == nil || r.Own != nil {
		t.Errorf("tek taraflı servis: %+v", r)
	}
	// Az kayıtlı: servis "rare-svc" ve 4.000 pod satır olmaz, Diğer'de durur.
	if contributionRow(svc, "rare-svc") != nil || svc.Others == nil || svc.Others.Groups != 1 {
		t.Errorf("az kayıtlı servis: %+v", svc.Others)
	}
	if pod.Others == nil || pod.Others.Groups != 4001 || len(pod.Rows) != 9 {
		t.Errorf("pod: %d satır, diğer %+v", len(pod.Rows), pod.Others)
	}
	// Boş değer gerçek bir değerdir ve doğru boyuttadır (namespace'i olmayan 60 kayıt).
	if ns.Groups != 4 {
		t.Errorf("namespace: %+v", ns)
	}
	if want := "GET /shape"; st.hasOpGroupCol && (ep.Key != "op_group" || ep.Rows[0].Value != want || ep.Groups != 1 || math.Abs(ep.Rows[0].Contribution-*res.Difference) > 1e-6) {
		t.Errorf("endpoint: %+v", ep)
	}

	// 🔴 Beş ayrı sorgu tek taramayla aynı cevabı verir.
	p, err := buildContributionPlan(q, st.hasOpGroupCol, false, st.queryMemSetting(spansCompareMemory))
	if err != nil {
		t.Fatal(err)
	}
	read := st.contributionRead(p)
	var raw []contributionRaw
	for i := range p.all {
		part, err := read(ctx, []int{i})
		if err != nil {
			t.Fatalf("boyut %d: %v", i, err)
		}
		raw = append(raw, part...)
	}
	five := p.assemble(SpansContributionResult{MinSamples: res.MinSamples, Weight: res.Weight}, raw)
	sameContribution(t, "beş sorgu", res, five)

	// Eşik üstü pay: A'da ~%5, toplam yine fark.
	q.Measure = ContributionSlow
	slow, err := st.QuerySpansContribution(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	checkContributionSums(t, "eşik üstü", slow)
	if slow.ThresholdMs == nil || *slow.A.Value > 0.08 || *slow.B.Value < 0.1 {
		t.Errorf("eşik %v, A %v, B %v", *slow.ThresholdMs, *slow.A.Value, *slow.B.Value)
	}

	// A/B yok: yavaş isteklerin yoğunlaştığı değer; puanların toplamı 0.
	c := q
	c.A, c.B = nil, nil
	conc, err := st.QuerySpansContribution(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	checkContributionSums(t, "yoğunlaşma", conc)
	if r := conc.Dims[2].Rows[0]; conc.Mode != ContributionConcentration || r.Value != "slow-svc" || r.SlowShare == nil || *r.SlowShare <= r.A.Share {
		t.Errorf("yoğunlaşma: %+v", r)
	}

	// Boş taraf hata değil; bellek sınırı yarım sonuç değil hata.
	e := q
	e.A = []FilterExpr{eq("cluster", "none")}
	if empty, err := st.QuerySpansContribution(ctx, e); err != nil || empty.Difference != nil || len(empty.Dims) != 0 {
		t.Errorf("boş taraf: %v %+v", err, empty)
	}
	p.settings = "SETTINGS max_memory_usage = 1000000, max_untracked_memory = 1"
	if _, err := st.contributionRead(p)(ctx, []int{0, 1, 2, 3, 4}); !isMemoryLimitErr(err) {
		t.Errorf("bellek sınırı: %v", err)
	}
}

// Düzeltme açıkken (yalnız operatör açar) hatalı istekler de girer, sayılar ağırlıklıdır.
func TestCHSmokeSpansContributionWeighted(t *testing.T) {
	st := smokeStore(t)
	if !st.hasSampleWeightCol.Load() {
		t.Skip("sample_weight kolonu yok")
	}
	prev := CurrentIngestSampling()
	t.Cleanup(func() { SetIngestSampling(prev) })
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	at := time.Now().UTC().Truncate(time.Minute).Add(-5 * time.Minute)
	tenant := fmt.Sprintf("ctw-%d", time.Now().UnixNano())
	for _, c := range []struct {
		cluster   string
		errs, okN int
	}{{"east-1", 40, 400}, {"west-2", 400, 400}} {
		if err := st.conn.Exec(ctx, fmt.Sprintf(`INSERT INTO spans (trace_id, span_id, name, service_name, kind, status_code, time, duration, attr_keys, attr_values, res_keys, res_values, sample_weight)
			SELECT hex(cityHash64('%[1]s%[2]s', number)), hex(number), 'op', if(number %% 2 = 0, 's1', 's2'), 'server', if(number < %[3]d, 'error', 'ok'), toDateTime64(%[5]d, 9, 'UTC'),
				if(number < %[3]d, 2000, 40) * 1000000, ['tenant.id'], ['%[1]s'], ['k8s.cluster.name'], ['%[2]s'], if(number < %[3]d, 1, 20) FROM numbers(%[4]d)`,
			tenant, c.cluster, c.errs, c.errs+c.okN, at.Unix())); err != nil {
			t.Fatal(err)
		}
	}
	SetIngestSampling(IngestSampling{Mode: SamplingModeOn, OnSince: at.Add(-time.Hour)})
	for _, m := range []string{ContributionDuration, ContributionSlow} {
		res, err := st.QuerySpansContribution(ctx, SpansContributionQuery{Measure: m, SpansCompareQuery: SpansCompareQuery{
			Filters: []FilterExpr{eq("tenant.id", tenant)}, A: []FilterExpr{eq("cluster", "east-1")}, B: []FilterExpr{eq("cluster", "west-2")},
			From: at.Add(-time.Minute), To: at.Add(time.Minute)}})
		if err != nil {
			t.Fatal(err)
		}
		checkContributionSums(t, "ağırlıklı "+m, res)
		if res.Population != "all" || res.A.Count != 8040 || res.B.Count != 8400 {
			t.Errorf("%s: %s %+v %+v", m, res.Population, res.A, res.B)
		}
		if want := (40.0*2000 + 8000*40) / 8040; m == ContributionDuration && math.Abs(*res.A.Value-want) > 1e-6 {
			t.Errorf("A ortalaması %v, beklenen %v", *res.A.Value, want)
		}
	}
}

// Hemen öncesiyle karşılaştırma ve hata türü anahtarı GERÇEK ClickHouse'ta.
func TestCHSmokeSpansContributionBefore(t *testing.T) {
	st := smokeStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	cut := time.Now().UTC().Truncate(time.Minute).Add(-10 * time.Minute)
	tenant := fmt.Sprintf("bef-%d", time.Now().UnixNano())
	ins := func(svc string, start time.Time, n, ms int, status, events string) {
		t.Helper()
		if err := st.conn.Exec(ctx, fmt.Sprintf(`INSERT INTO spans (trace_id, span_id, name, service_name, kind, status_code, time, duration, attr_keys, attr_values, res_keys, res_values, events)
			SELECT hex(cityHash64('%[1]s%[2]s%[3]d%[6]s', number)), hex(number), 'GET /x', '%[2]s', 'server', '%[6]s', toDateTime64(%[3]d + number %% 280, 9, 'UTC'), %[5]d * 1000000,
			['tenant.id'], ['%[1]s'], ['k8s.cluster.name'], ['east-1'], '%[7]s' FROM numbers(%[4]d)`,
			tenant, svc, start.Unix(), n, ms, status, events)); err != nil {
			t.Fatalf("tohum: %v", err)
		}
	}
	before, after := cut.Add(-290*time.Second), cut.Add(5*time.Second)
	ins("slow-svc", before, 1000, 100, "ok", "[]")
	ins("slow-svc", after, 1000, 500, "ok", "[]")
	ins("base-svc", before, 3000, 20, "ok", "[]")
	ins("base-svc", after, 3000, 24, "ok", "[]")
	ins("base-svc", after, 400, 9000, "error", `[{"name":"exception","attributes":{"exception.type":"TimeoutException"}}]`)
	tf := eq("tenant.id", tenant)
	run := func(measure string) SpansContributionResult {
		t.Helper()
		res, err := st.QuerySpansContribution(ctx, SpansContributionQuery{Measure: measure, SpansCompareQuery: SpansCompareQuery{
			Before: true, Filters: []FilterExpr{tf}, From: cut, To: cut.Add(5 * time.Minute)}})
		if err != nil {
			t.Fatal(err)
		}
		checkContributionSums(t, measure, res)
		return res
	}
	if r := run(ContributionDuration); *r.A.Value != 40 || *r.B.Value != 143 || r.Dims[2].Rows[0].Value != "slow-svc" || math.Abs(r.Dims[2].Rows[0].Contribution-100) > 1e-6 {
		t.Errorf("süre: A %v, B %v, %+v", *r.A.Value, *r.B.Value, r.Dims[2].Rows)
	}
	if r := run(ContributionCount); *r.Difference != 400 || r.Dims[2].Rows[0].Value != "base-svc" || r.Dims[2].Rows[0].Contribution != 400 {
		t.Errorf("istek: %v %+v", *r.Difference, r.Dims[2].Rows)
	}
	if r := run(ContributionErrors); *r.Difference != 400 || *r.A.Value != 0 {
		t.Errorf("hata: %v %+v", *r.Difference, r.A)
	}
	cmp, err := st.QuerySpansCompare(ctx, SpansCompareQuery{Keys: []string{ExceptionTypeKey}, From: cut, To: cut.Add(5 * time.Minute),
		Filters: []FilterExpr{tf, {Key: ExceptionTypeKey, Op: "EXISTS"}}})
	if err != nil || len(cmp.Rows) != 1 || cmp.Rows[0].Key[0] != "TimeoutException" || cmp.Rows[0].A.Errors != 400 {
		t.Errorf("hata türü: %+v %v", cmp.Rows, err)
	}
}
