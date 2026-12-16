//go:build chsmoke

package chstore

// spanmetric_topn_chsmoke_test.go — sorgu güvenilirliği FAZ 1 (doğru ilk-N)
// kalıcı regresyonu. Faz 0 (docs/audit/query-reliability.md §2) alfabetik
// kesmeyi GERÇEK ClickHouse'ta gösterdi: 60.000 tek-span grup + alfabede en
// sondaki en büyük grup (`zzz-big`, 100.000 span). `ORDER BY gk, bucket
// LIMIT 50000` ilk-N seçiminden ÖNCE kestiği için en büyük grup yanıtta yoktu,
// "Diğer" toplamı 49.950 dönüyordu (doğrusu 59.951).
//
// Veri yalnız atılabilir duman CH'sine yazılır (smokeStore, CH_SMOKE_ADDR;
// scripts/chsmoke.sh local her koşuda yeni konteyner açar ve siler).

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"
)

// seedAlphaTrunc — Faz 0 §2 senaryosu: a00001..a60000 (1'er span) ve
// zzz-big (100.000 span, son saate yayılmış). Hepsi tenant.id=<tenant>; her
// test kendi kiracısıyla tohumlar (aynı veritabanı, birbirine karışmaz).
func seedAlphaTrunc(t *testing.T, ctx context.Context, st *Store, endUnix int64, tenant string) {
	t.Helper()
	for _, q := range []string{
		fmt.Sprintf(`INSERT INTO spans (trace_id, span_id, name, service_name, time, duration, attr_keys, attr_values, res_keys, res_values)
			SELECT hex(number), hex(number), 'op', concat('a', leftPad(toString(number + 1), 5, '0')),
			       toDateTime64(%d - 1800, 9, 'UTC'), 1000000, ['tenant.id'], ['%s'], [], []
			FROM numbers(60000)`, endUnix, tenant),
		fmt.Sprintf(`INSERT INTO spans (trace_id, span_id, name, service_name, time, duration, attr_keys, attr_values, res_keys, res_values)
			SELECT hex(number + 1000000), hex(number + 1000000), 'op', 'zzz-big',
			       toDateTime64(%d - 3540 + (number %% 3480), 9, 'UTC'), 1000000, ['tenant.id'], ['%s'], [], []
			FROM numbers(100000)`, endUnix, tenant),
	} {
		if err := st.conn.Exec(ctx, q); err != nil {
			t.Fatalf("tohum: %v", err)
		}
	}
}

func seriesSum(s SpanMetricSeries) float64 {
	var a float64
	for _, p := range s.Points {
		a += p.Value
	}
	return a
}

func findSeries(list []SpanMetricSeries, key string) (SpanMetricSeries, bool) {
	for _, s := range list {
		if strings.Join(s.GroupKey, "|") == key {
			return s, true
		}
	}
	return SpanMetricSeries{}, false
}

// TestCHSmokeSpanMetricTopNNoAlphabeticCut — /api/spans/metric çekirdeği
// (QuerySpanMetricTopNTail) ve /api/spans/metric-batch çekirdeği
// (QuerySpanMetricMulti): en büyük grup alfabede en sonda olsa da yanıtta,
// kırpma öncesi toplam gerçek grup sayısı. Yalnız FAZ 0'da da var olan
// imzaları çağırır: taban sürümde aynen koşar ve KIRMIZI düşer (rapor).
// Süzgeç tenant.id=t1: aynı duman koşusundaki öteki testlerin span'leri
// grup sayısına karışmasın.
func TestCHSmokeSpanMetricTopNNoAlphabeticCut(t *testing.T) {
	st := smokeStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	end := time.Now().UTC().Truncate(time.Minute)
	seedAlphaTrunc(t, ctx, st, end.Unix(), "t1")
	from, to := end.Add(-time.Hour), end
	t1 := []FilterExpr{{Key: "tenant.id", Op: "=", Values: []string{"t1"}}}

	f := SpanMetricFilter{Filters: t1, Aggregation: "count", GroupBy: []string{"service.name", "tenant.id"}, From: from, To: to}
	series, _, total, capped, err := st.QuerySpanMetricTopNTail(ctx, f, spanMetricTopN)
	if err != nil {
		t.Fatalf("spans/metric: %v", err)
	}
	big, ok := findSeries(series, "zzz-big|t1")
	if !ok {
		first, last := "", ""
		if len(series) > 0 {
			first, last = strings.Join(series[0].GroupKey, "|"), strings.Join(series[len(series)-1].GroupKey, "|")
		}
		t.Errorf("spans/metric: en büyük grup zzz-big|t1 yanıtta yok (seri=%d ilk=%s son=%s total=%d capped=%v)", len(series), first, last, total, capped)
	} else if got := seriesSum(big); got != 100000 {
		t.Errorf("spans/metric: zzz-big toplamı %v, beklenen 100000", got)
	}
	if total != 60001 {
		t.Errorf("spans/metric: kırpma öncesi grup sayısı %d, beklenen 60001", total)
	}
	if capped {
		t.Errorf("spans/metric: iki aşamalı okuma satır tavanına çarpmamalı")
	}

	m, _, err := st.QuerySpanMetricMulti(ctx, SpanMetricBatchFilter{
		Filters: t1, GroupBy: []string{"service.name", "tenant.id"}, From: from, To: to,
		Aggs: []SpanMetricAggSpec{{Name: "n", Aggregation: "count"}},
	})
	if err != nil {
		t.Fatalf("metric-batch: %v", err)
	}
	if b, ok := findSeries(m["n"], "zzz-big|t1"); !ok {
		t.Errorf("metric-batch: en büyük grup zzz-big|t1 yanıtta yok (seri=%d)", len(m["n"]))
	} else if got := seriesSum(b); got != 100000 {
		t.Errorf("metric-batch: zzz-big toplamı %v, beklenen 100000", got)
	}
}
