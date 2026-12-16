//go:build chsmoke

package chstore

// spanmetric_topn_exact_chsmoke_test.go — sorgu güvenilirliği FAZ 1 zarfı
// gerçek CH'de: Diğer = ilk-N dışındaki HER ŞEYİN doğru toplamı, batch kesme
// işareti, kapatma anahtarı (kapalıyken bugünkü alfabetik yol aynen), oran ve
// yüzdelikte en az çağrı eşiği, yüzdelik Diğer'in kendi span'lerinin
// yüzdeliği. Veri yalnız atılabilir duman CH'sine yazılır (smokeStore).

import (
	"context"
	"fmt"
	"math"
	"strings"
	"testing"
	"time"
)

// TestCHSmokeSpanMetricTopNExactEnvelope — kesme senaryosunda zarf alanları
// ve kapatma anahtarı. Kiracı t4 (kesme testinin t1'inden ayrı).
func TestCHSmokeSpanMetricTopNExactEnvelope(t *testing.T) {
	st := smokeStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	end := time.Now().UTC().Truncate(time.Minute)
	seedAlphaTrunc(t, ctx, st, end.Unix(), "t4")
	from, to := end.Add(-time.Hour), end
	t4 := []FilterExpr{{Key: "tenant.id", Op: "=", Values: []string{"t4"}}}
	f := SpanMetricFilter{Filters: t4, Aggregation: "count", GroupBy: []string{"service.name", "tenant.id"}, From: from, To: to}

	// Diğer = ilk-N dışındaki HER ŞEYİN doğru toplamı.
	r, err := st.QuerySpanMetricTopNResult(ctx, f, spanMetricTopN)
	if err != nil {
		t.Fatalf("spans/metric result: %v", err)
	}
	var othersSum float64
	for _, p := range r.Others {
		othersSum += p.Value
	}
	if !r.Exact || r.RankBy != "count" || r.OthersGroups != 59951 || othersSum != 59951 || r.BelowMinCalls != 0 || r.OthersReason != "" {
		t.Errorf("spans/metric zarfı: exact=%v rankBy=%q othersGroups=%d Σothers=%v below=%d reason=%q (beklenen true count 59951 59951 0 \"\")",
			r.Exact, r.RankBy, r.OthersGroups, othersSum, r.BelowMinCalls, r.OthersReason)
	}
	if len(r.Series) != spanMetricTopN || strings.Join(r.Series[0].GroupKey, "|") != "zzz-big|t4" {
		t.Errorf("ilk seri zzz-big|t4 ve %d seri olmalı: %d", spanMetricTopN, len(r.Series))
	}

	br, err := st.QuerySpanMetricMultiResult(ctx, SpanMetricBatchFilter{
		Filters: t4, GroupBy: []string{"service.name", "tenant.id"}, From: from, To: to,
		Aggs: []SpanMetricAggSpec{{Name: "n", Aggregation: "count"}},
	})
	if err != nil {
		t.Fatalf("metric-batch result: %v", err)
	}
	var shown, rest float64
	for _, s := range br.Series["n"] {
		shown += seriesSum(s)
	}
	for _, p := range br.Others["n"] {
		rest += p.Value
	}
	if !br.Truncated || br.TotalSeries != 60001 || shown+rest != 160000 || br.RankBy != "count" {
		t.Errorf("metric-batch zarfı: truncated=%v total=%d gösterilen+Diğer=%v rankBy=%q (beklenen true 60001 160000 count)",
			br.Truncated, br.TotalSeries, shown+rest, br.RankBy)
	}
	if b, ok := findSeries(br.Series["n"], "zzz-big|t4"); !ok || seriesSum(b) != 100000 {
		t.Errorf("metric-batch: zzz-big|t4 ilk-K'da tam toplamla olmalı")
	}

	// Kapatma anahtarı: kapalıyken bugünkü yol (alfabetik kesme dahil) aynen.
	prev := CurrentSpanMetricTopN()
	SetSpanMetricTopN(SpanMetricTopNSettings{Exact: false, MinCalls: prev.MinCalls})
	defer SetSpanMetricTopN(prev)
	old, _, oldTotal, oldCapped, err := st.QuerySpanMetricTopNTail(ctx, f, spanMetricTopN)
	if err != nil {
		t.Fatalf("eski yol: %v", err)
	}
	if _, ok := findSeries(old, "zzz-big|t4"); ok || oldTotal != 50000 || !oldCapped {
		t.Errorf("anahtar kapalıyken eski davranış beklenir (zzz-big yok, total 50000, capped): total=%d capped=%v", oldTotal, oldCapped)
	}
	ob, err := st.QuerySpanMetricMultiResult(ctx, SpanMetricBatchFilter{
		Filters: t4, GroupBy: []string{"service.name", "tenant.id"}, From: from, To: to,
		Aggs: []SpanMetricAggSpec{{Name: "n", Aggregation: "count"}},
	})
	if err != nil {
		t.Fatalf("eski batch: %v", err)
	}
	if ob.Truncated || len(ob.Series["n"]) != 50000 {
		t.Errorf("anahtar kapalıyken batch eski yol (50000 seri, işaretsiz): truncated=%v seri=%d", ob.Truncated, len(ob.Series["n"]))
	}
}

// TestCHSmokeSpanMetricTopNThresholdAndPercentileOthers — hata oranı ve p95
// sıralamasında en az çağrı eşiği; yüzdelik Diğer'in kendi span'lerinin
// yüzdeliği (grup yüzdeliklerinin ortalaması DEĞİL), bağımsız SQL ile.
func TestCHSmokeSpanMetricTopNThresholdAndPercentileOthers(t *testing.T) {
	st := smokeStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	end := time.Now().UTC().Truncate(time.Minute)
	at := end.Unix() - 1800 // tek kova
	ins := func(svc, tenant string, n int, durMs int, errs int) {
		t.Helper()
		q := fmt.Sprintf(`INSERT INTO spans (trace_id, span_id, name, service_name, time, duration, status_code, attr_keys, attr_values, res_keys, res_values)
			SELECT concat('%[1]s', toString(number)), concat('%[1]s', toString(number)), 'op', '%[1]s',
			       toDateTime64(%[2]d, 9, 'UTC'), %[3]d * 1000000, if(number < %[4]d, 'error', 'ok'),
			       ['tenant.id'], ['%[5]s'], [], []
			FROM numbers(%[6]d)`, svc, at, durMs, errs, tenant, n)
		if err := st.conn.Exec(ctx, q); err != nil {
			t.Fatalf("tohum %s: %v", svc, err)
		}
	}
	// Hata oranı (t2): tek çağrılı %100 grup listeyi dolduramaz.
	ins("e-hi", "t2", 100, 5, 50) // %50
	ins("e-low", "t2", 200, 5, 2) // %1
	ins("e-solo", "t2", 1, 5, 1)  // %100, tek çağrı
	for i := 0; i < 60; i++ {
		ins(fmt.Sprintf("e-noise-%02d", i), "t2", 1, 5, 0)
	}
	// p95 (t3): Diğer = p-a (25×10 ms) + p-b (25×50 ms) + p-solo (1×5000 ms).
	ins("p-big", "t3", 30, 100, 0)
	ins("p-b", "t3", 25, 50, 0)
	ins("p-a", "t3", 25, 10, 0)
	ins("p-solo", "t3", 1, 5000, 0)

	from, to := end.Add(-time.Hour), end
	tenant := func(v string) []FilterExpr { return []FilterExpr{{Key: "tenant.id", Op: "=", Values: []string{v}}} }

	er, err := st.QuerySpanMetricTopNResult(ctx, SpanMetricFilter{
		Filters: tenant("t2"), Aggregation: "error_rate", GroupBy: []string{"service.name"}, From: from, To: to,
	}, 2)
	if err != nil {
		t.Fatalf("error_rate: %v", err)
	}
	var keys []string
	for _, s := range er.Series {
		keys = append(keys, strings.Join(s.GroupKey, "|"))
	}
	if strings.Join(keys, ",") != "e-hi,e-low" || er.MinCalls != DefaultTopNMinCalls || er.BelowMinCalls != 61 || er.OthersGroups != 61 || er.Total != 63 {
		t.Errorf("error_rate ilk-2: %v minCalls=%d below=%d othersGroups=%d total=%d (beklenen e-hi,e-low 20 61 61 63)",
			keys, er.MinCalls, er.BelowMinCalls, er.OthersGroups, er.Total)
	}
	if len(er.Others) != 1 || math.Abs(er.Others[0].Value-100.0/61.0) > 1e-9 {
		t.Errorf("error_rate Diğer = 100·1/61 (Diğer'in kendi oranı): %v", er.Others)
	}

	pr, err := st.QuerySpanMetricTopNResult(ctx, SpanMetricFilter{
		Filters: tenant("t3"), Aggregation: "p95", GroupBy: []string{"service.name"}, From: from, To: to,
	}, 1)
	if err != nil {
		t.Fatalf("p95: %v", err)
	}
	if len(pr.Series) != 1 || pr.Series[0].GroupKey[0] != "p-big" || pr.BelowMinCalls != 1 || pr.OthersGroups != 3 {
		t.Fatalf("p95 ilk-1 p-big olmalı (p-solo eşik altı): %+v", pr)
	}
	var direct float64
	if err := st.conn.QueryRow(ctx, `SELECT toFloat64(quantileTDigest(0.95)(duration / 1e6)) FROM spans
		WHERE attr_values[indexOf(attr_keys, 'tenant.id')] = 't3' AND service_name != 'p-big'`).Scan(&direct); err != nil {
		t.Fatalf("bağımsız p95: %v", err)
	}
	if len(pr.Others) != 1 || math.Abs(pr.Others[0].Value-direct) > 0.01*direct || math.Abs(pr.Others[0].Value-50) > 1 {
		t.Errorf("p95 Diğer bağımsız hesapla aynı olmalı (≈50 ms; grup p95 ortalaması 1686 olurdu): Diğer=%v bağımsız=%v", pr.Others, direct)
	}
}

// TestCHSmokeSpanMetricTopNThresholdWithoutTrim — en az çağrı eşiği GRUP
// SAYISINDAN BAĞIMSIZ. Top-N bar paneli ?top göndermez (n=50); 15 grupta
// kırpma yok ama 10 tek çağrılı %100 hatalı grup yine ilk-N'e giremez,
// Diğer'e katlanır, sayısı belowMinCalls'ta. Hiçbiri eşiği geçmezse liste
// boş, Diğer dolu. Settings'te minCalls=0 eşiği kapatır. Kiracı t6/t7.
func TestCHSmokeSpanMetricTopNThresholdWithoutTrim(t *testing.T) {
	st := smokeStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	end := time.Now().UTC().Truncate(time.Minute)
	at := end.Unix() - 1800
	ins := func(svc, tenant string, n, errs int) {
		t.Helper()
		q := fmt.Sprintf(`INSERT INTO spans (trace_id, span_id, name, service_name, time, duration, status_code, attr_keys, attr_values, res_keys, res_values)
			SELECT concat('%[1]s', toString(number)), concat('%[1]s', toString(number)), 'op', '%[1]s',
			       toDateTime64(%[2]d, 9, 'UTC'), 5000000, if(number < %[3]d, 'error', 'ok'),
			       ['tenant.id'], ['%[4]s'], [], []
			FROM numbers(%[5]d)`, svc, at, errs, tenant, n)
		if err := st.conn.Exec(ctx, q); err != nil {
			t.Fatalf("tohum %s: %v", svc, err)
		}
	}
	for i := 0; i < 5; i++ {
		ins(fmt.Sprintf("w-norm-%d", i), "t6", 30, i+1) // 30 çağrı, %3–%17
	}
	for i := 0; i < 10; i++ {
		ins(fmt.Sprintf("w-solo-%d", i), "t6", 1, 1) // tek çağrı, %100
	}
	for i := 0; i < 3; i++ {
		ins(fmt.Sprintf("x-solo-%d", i), "t7", 1, 1) // kiracının hiçbir grubu eşiği geçmez
	}
	from, to := end.Add(-time.Hour), end
	q := func(tenant string) SpanMetricFilter {
		return SpanMetricFilter{Filters: []FilterExpr{{Key: "tenant.id", Op: "=", Values: []string{tenant}}},
			Aggregation: "error_rate", GroupBy: []string{"service.name"}, From: from, To: to}
	}
	prev := CurrentSpanMetricTopN()
	defer SetSpanMetricTopN(prev)
	SetSpanMetricTopN(SpanMetricTopNSettings{Exact: true, MinCalls: DefaultTopNMinCalls})

	r, err := st.QuerySpanMetricTopNResult(ctx, q("t6"), spanMetricTopN)
	if err != nil {
		t.Fatalf("t6 error_rate: %v", err)
	}
	var keys []string
	for _, s := range r.Series {
		keys = append(keys, s.GroupKey[0])
	}
	if strings.Join(keys, ",") != "w-norm-4,w-norm-3,w-norm-2,w-norm-1,w-norm-0" ||
		r.BelowMinCalls != 10 || r.OthersGroups != 10 || r.Total != 15 || r.MinCalls != DefaultTopNMinCalls {
		t.Errorf("15 grup ≤ n=50: eşik altı ilk-N'de olmamalı: seri=%v below=%d othersGroups=%d total=%d minCalls=%d (beklenen 5 w-norm, 10 10 15 20)",
			keys, r.BelowMinCalls, r.OthersGroups, r.Total, r.MinCalls)
	}
	if len(r.Others) != 1 || math.Abs(r.Others[0].Value-100) > 1e-9 || r.OthersReason != "" {
		t.Errorf("Diğer = 10 tek çağrılı grubun kendi oranı (%%100): %v reason=%q", r.Others, r.OthersReason)
	}

	all, err := st.QuerySpanMetricTopNResult(ctx, q("t7"), spanMetricTopN)
	if err != nil {
		t.Fatalf("t7 error_rate: %v", err)
	}
	if all.Series == nil || len(all.Series) != 0 || all.BelowMinCalls != 3 || all.OthersGroups != 3 || all.Total != 3 || len(all.Others) != 1 {
		t.Errorf("hiçbiri eşiği geçmiyor: liste boş (nil değil), Diğer dolu: seri=%v below=%d othersGroups=%d total=%d others=%v",
			all.Series, all.BelowMinCalls, all.OthersGroups, all.Total, all.Others)
	}

	// Settings'te minCalls=0: eşik kapalı, 15 grup aynen (tek çağrılılar dahil).
	SetSpanMetricTopN(SpanMetricTopNSettings{Exact: true, MinCalls: 0})
	off, err := st.QuerySpanMetricTopNResult(ctx, q("t6"), spanMetricTopN)
	if err != nil {
		t.Fatalf("t6 eşik kapalı: %v", err)
	}
	if len(off.Series) != 15 || off.BelowMinCalls != 0 || off.OthersGroups != 0 || off.MinCalls != 0 || off.Series[0].GroupKey[0] != "w-solo-0" {
		t.Errorf("minCalls=0: 15 seri, ilk w-solo-0 (%%100), eşik altı yok: seri=%d below=%d othersGroups=%d minCalls=%d",
			len(off.Series), off.BelowMinCalls, off.OthersGroups, off.MinCalls)
	}
}

// TestCHSmokeSpanMetricTopNMVSource — 7 gün + servis kırılımı servis MV'sine
// gider; iki aşama da oraya: ilk-1 + Diğer = MV'nin pencere toplamı (sayım),
// yüzdelikte Diğer state birleşiminden gelir (boş değil, nedensiz).
func TestCHSmokeSpanMetricTopNMVSource(t *testing.T) {
	st := smokeStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	end := time.Now().UTC().Truncate(time.Minute)
	seedAlphaTrunc(t, ctx, st, end.Unix(), "t5")
	from, to := end.Add(-7*24*time.Hour), end
	f := SpanMetricFilter{Aggregation: "count", GroupBy: []string{"service.name"}, From: from, To: to}
	r, err := st.QuerySpanMetricTopNResult(ctx, f, 1)
	if err != nil {
		t.Fatalf("MV ilk-N: %v", err)
	}
	var mvTotal uint64
	var groups uint64
	if err := st.conn.QueryRow(ctx, `SELECT countMerge(span_count_state), uniqExact(service_name) FROM service_summary_5m
		WHERE time_bucket >= ? AND time_bucket < ?`, from, to).Scan(&mvTotal, &groups); err != nil {
		t.Fatalf("MV toplamı: %v", err)
	}
	var shown, others float64
	for _, s := range r.Series {
		shown += seriesSum(s)
	}
	for _, p := range r.Others {
		others += p.Value
	}
	if r.Source != "service_summary_5m" || len(r.Series) != 1 || r.Series[0].GroupKey[0] != "zzz-big" ||
		shown+others != float64(mvTotal) || r.OthersGroups != int(groups)-1 {
		t.Errorf("MV kaynağı: source=%s seri=%d gösterilen+Diğer=%v MV=%d othersGroups=%d grup=%d", r.Source, len(r.Series), shown+others, mvTotal, r.OthersGroups, groups)
	}
	p, err := st.QuerySpanMetricTopNResult(ctx, SpanMetricFilter{Aggregation: "p95", GroupBy: []string{"service.name"}, From: from, To: to}, 1)
	if err != nil {
		t.Fatalf("MV p95: %v", err)
	}
	if p.Source != "service_summary_5m" || len(p.Others) == 0 || p.OthersReason != "" || p.MinCalls != DefaultTopNMinCalls {
		t.Errorf("MV p95 Diğer state birleşiminden: source=%s others=%d reason=%q minCalls=%d", p.Source, len(p.Others), p.OthersReason, p.MinCalls)
	}
}
