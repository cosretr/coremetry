package chstore

// spanmetric_topn_test.go — sorgu güvenilirliği FAZ 1 (doğru ilk-N) saf
// sözleşmesi. Faz 0: `ORDER BY gk, bucket LIMIT 50000` ilk-N seçiminden ÖNCE
// alfabetik kesiyordu (docs/audit/query-reliability.md §2). Yeni yol iki
// aşama: (1) zaman kovası OLMADAN grup başı sıralama ölçütü + çağrı sayısı,
// ilk-N; (2) yalnız o grupların serisi + geri kalan HER ŞEYİN tek "Diğer"
// serisi (boş grup anahtarı), aynı agregatla SQL'de hesaplanır — yüzdelik
// dahil, ortalamaların ortalaması yok.

import (
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestRankMinCalls(t *testing.T) {
	cases := []struct {
		agg  string
		set  int
		want int
	}{
		{"count", 20, 0}, {"", 20, 0}, {"rate", 20, 0}, {"per_min", 20, 0},
		{"errors", 20, 0}, {"sum", 20, 0},
		{"error_rate", 20, 20}, {"p95", 20, 20}, {"P99", 20, 20}, {"p50", 20, 20},
		{"p90", 20, 20}, {"p999", 20, 20}, {"avg", 20, 20}, {"apdex", 20, 20},
		{"min", 20, 20}, {"max", 20, 20},
		{"p95", 0, 0}, {"error_rate", -5, 0},
	}
	for _, c := range cases {
		if got := rankMinCalls(c.agg, c.set); got != c.want {
			t.Errorf("rankMinCalls(%q, %d) = %d, want %d", c.agg, c.set, got, c.want)
		}
	}
}

func rr(key string, calls uint64) rankRow {
	return rankRow{Key: strings.Split(key, "|"), Calls: calls}
}

func TestPickTopGroups(t *testing.T) {
	rows := []rankRow{rr("a|1", 500), rr("b|1", 30), rr("c|1", 1), rr("d|1", 2)}
	keysOf := func(k [][]string) []string {
		var out []string
		for _, x := range k {
			out = append(out, strings.Join(x, "|"))
		}
		return out
	}
	// Hepsi sığıyor (total ≤ n): eşik GRUP SAYISINDAN BAĞIMSIZ — eşik altı
	// grup yine ilk-N'e giremez, Diğer'e gider (Top-N bar paneli n=50 ister,
	// ≤50 grupta tek çağrılı %100 hatalı grup listenin başına geçiyordu).
	if got := keysOf(pickTopGroups(rows, 50, 20)); !reflect.DeepEqual(got, []string{"a|1", "b|1"}) {
		t.Errorf("sığan küme, eşik altı ilk-N'de olmamalı: %v", got)
	}
	// Sığan kümede hiçbiri eşiği geçmiyor: ilk-N boş, her şey Diğer'de.
	if got := pickTopGroups([]rankRow{rr("x|1", 1), rr("y|1", 3)}, 50, 20); len(got) != 0 {
		t.Errorf("sığan küme, eşiği geçen yokken ilk-N boş olmalı: %v", got)
	}
	// Eşik 0 (Settings'te kapalı): sığan kümede her grup aynen.
	if got := keysOf(pickTopGroups(rows, 50, 0)); !reflect.DeepEqual(got, []string{"a|1", "b|1", "c|1", "d|1"}) {
		t.Errorf("eşik kapalıyken sığan küme aynen: %v", got)
	}
	// Kırpma var (total > n): eşik altı gruplar ilk-N'e GİREMEZ, Diğer'e gider.
	if got := keysOf(pickTopGroups(rows, 4, 20)); !reflect.DeepEqual(got, []string{"a|1", "b|1"}) {
		t.Errorf("eşikli kırpma: %v", got)
	}
	// Eşiği geçen yok: ilk-N boş, her şey Diğer'de.
	if got := pickTopGroups([]rankRow{rr("x|1", 1)}, 1, 20); len(got) != 0 {
		t.Errorf("eşiği geçen yokken ilk-N boş olmalı: %v", got)
	}
	// Eşik kapalı (sayım ailesi): ilk n satır aynen.
	if got := keysOf(pickTopGroups(rows[:2], 2, 0)); !reflect.DeepEqual(got, []string{"a|1", "b|1"}) {
		t.Errorf("eşiksiz: %v", got)
	}
}

func rawTestSource() spanMetricSource {
	return spanMetricSource{
		kind: "spans", table: "spans", timeCol: "time",
		where:   []string{"time >= ?", "time <= ?"},
		args:    []any{"F", "T"},
		gk:      "[toString(service_name), toString(attr_values[indexOf(attr_keys, ?)])]",
		gkArgs:  []any{"tenant.id"},
		calls:   "count()",
		agg:     func(step int) (string, error) { return aggToSQLW("p95", fieldToSQL("duration_ms"), step, false) },
		step:    30,
		maxExec: 25,
	}
}

func TestSpanMetricRankSQL_NoBucketMetricOrderThreshold(t *testing.T) {
	sql, args, err := spanMetricRankSQL(rawTestSource(), 3600, 20, 50)
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range []string{
		"GROUP BY gk", "quantileTDigest(0.95)", "count() AS c",
		"count() OVER () AS total", "countIf(c < 20) OVER () AS below",
		"ORDER BY (c >= 20) DESC, r DESC NULLS LAST, gk", "LIMIT 50",
		"SETTINGS max_execution_time = 25", "FROM spans",
	} {
		if !strings.Contains(sql, w) {
			t.Errorf("aşama-1 SQL %q taşımalı:\n%s", w, sql)
		}
	}
	if strings.Contains(sql, "toStartOfInterval") || strings.Contains(sql, "bucket") {
		t.Errorf("aşama-1 zaman kovası TAŞIMAZ:\n%s", sql)
	}
	if want := []any{"tenant.id", "F", "T"}; !reflect.DeepEqual(args, want) {
		t.Errorf("args = %v, want %v", args, want)
	}
}

func TestSpanMetricSeriesSQL_OnlyKeysPlusOthers(t *testing.T) {
	keys := [][]string{{"zzz-big", "t1"}, {"a00001", "t1"}}
	sel := &groupSel{keys: keys, others: true, limit: 363}
	sql, args, err := spanMetricSeriesSQL(rawTestSource(), sel)
	if err != nil {
		t.Fatal(err)
	}
	g := "[toString(service_name), toString(attr_values[indexOf(attr_keys, ?)])]"
	for _, w := range []string{
		"if(" + g + " IN (?, ?, ?), " + g + ", []::Array(String)) AS gk",
		"INTERVAL 30 SECOND", "GROUP BY bucket, gk", "LIMIT 363", "SETTINGS max_execution_time = 25",
	} {
		if !strings.Contains(sql, w) {
			t.Errorf("aşama-2 SQL %q taşımalı:\n%s", w, sql)
		}
	}
	if strings.Contains(sql, "LIMIT 50000") {
		t.Errorf("aşama-2 sabit alfabetik tavanı taşımaz:\n%s", sql)
	}
	// Bağlar metin sırasıyla: gk'nın ?'i, nöbetçi boş dizi + anahtarlar, gk'nın ?'i, WHERE.
	want := []any{"tenant.id", []string{}, keys[0], keys[1], "tenant.id", "F", "T"}
	if !reflect.DeepEqual(args, want) {
		t.Errorf("args = %#v, want %#v", args, want)
	}
	// Seçim yok → bugünkü gk ifadesi, satır tavanı varsayılan.
	sql0, args0, _ := spanMetricSeriesSQL(rawTestSource(), nil)
	if !strings.Contains(sql0, g+" AS gk") || !strings.Contains(sql0, "LIMIT 50000") {
		t.Errorf("seçimsiz aşama-2 bugünkü şekil olmalı:\n%s", sql0)
	}
	if !reflect.DeepEqual(args0, []any{"tenant.id", "F", "T"}) {
		t.Errorf("seçimsiz args = %v", args0)
	}
}

func TestGroupSelEmptyKeysAllOthers(t *testing.T) {
	sel := &groupSel{others: true, limit: 10}
	expr, args := sel.gkExpr("[toString(service_name)]", nil)
	if expr != "[]::Array(String)" || len(args) != 0 {
		t.Errorf("ilk-N boşken tüm satırlar Diğer: %q %v", expr, args)
	}
	var nilSel *groupSel
	expr, args = nilSel.gkExpr("[toString(attr_values[indexOf(attr_keys, ?)])]", []any{"k"})
	if expr != "[toString(attr_values[indexOf(attr_keys, ?)])]" || !reflect.DeepEqual(args, []any{"k"}) {
		t.Errorf("nil seçim ifadeyi değiştirmez: %q %v", expr, args)
	}
}

func TestSplitOthersAndRankOrder(t *testing.T) {
	in := []SpanMetricSeries{
		{GroupKey: []string{}, Points: []SpanMetricPoint{{Time: 1, Value: 7}}},
		{GroupKey: []string{"a", "t1"}, Points: []SpanMetricPoint{{Time: 1, Value: 1}}},
		{GroupKey: []string{"zzz", "t1"}, Points: []SpanMetricPoint{{Time: 1, Value: 9}}},
	}
	kept, others := splitOthers(in)
	if len(kept) != 2 || !reflect.DeepEqual(others, []SpanMetricPoint{{Time: 1, Value: 7}}) {
		t.Fatalf("splitOthers: kept=%v others=%v", kept, others)
	}
	ordered := orderByKeys(kept, [][]string{{"zzz", "t1"}, {"a", "t1"}})
	if strings.Join(ordered[0].GroupKey, "|") != "zzz|t1" || strings.Join(ordered[1].GroupKey, "|") != "a|t1" {
		t.Errorf("seriler aşama-1 sırasıyla dönmeli: %v", ordered)
	}
}

func TestBucketCountAndRowLimit(t *testing.T) {
	from := time.Unix(1000, 0)
	to := from.Add(time.Hour)
	if got := bucketCount(30, from, to); got != 121 {
		t.Errorf("bucketCount(30s, 1h) = %d, want 121", got)
	}
	if got := bucketCount(30, time.Time{}, to); got != 2000 {
		t.Errorf("pencere yokken nokta bütçesi: %d", got)
	}
	if got := seriesRowLimit(51, 121); got != 51*122 {
		t.Errorf("seriesRowLimit = %d", got)
	}
	if got := batchTopK(121); got != SpanMetricRowCap/122-1 {
		t.Errorf("batchTopK = %d", got)
	}
	if got := batchTopK(10_000_000); got != 1 {
		t.Errorf("batchTopK alt sınır 1: %d", got)
	}
	if got := batchTopK(1); got != batchTopKMax {
		t.Errorf("batchTopK üst sınır %d: %d", batchTopKMax, got)
	}
}

// Anahtar kümesi sorgu metnine literal olarak girer (max_query_size 256 KiB):
// bütçeyi aşan kuyruk Diğer'e gider, sıra korunur.
func TestCapKeysByBytes(t *testing.T) {
	long := strings.Repeat("x", 1000)
	keys := [][]string{{"a"}, {long}, {"b"}}
	if got := capKeysByBytes(keys, 1<<20); len(got) != 3 {
		t.Errorf("bütçe içi tümü kalır: %d", len(got))
	}
	if got := capKeysByBytes(keys, 100); len(got) != 1 || got[0][0] != "a" {
		t.Errorf("bütçeyi aşan ve sonrası kesilir: %v", got)
	}
	var many [][]string
	for i := 0; i < batchTopKMax; i++ {
		many = append(many, []string{strings.Repeat("u", 400)})
	}
	if got := capKeysByBytes(many, topNKeyBytesBudget); len(got) >= batchTopKMax || len(got) == 0 {
		t.Errorf("1000 × 400 bayt 160 KiB'e sığmaz, kırpılmalı: %d", len(got))
	}
}

func TestOthersReasonAndPercentile(t *testing.T) {
	for _, c := range []struct {
		agg  string
		want bool
	}{{"p95", true}, {"P99", true}, {"p999", true}, {"p", false}, {"per_min", false}, {"count", false}, {"error_rate", false}} {
		if got := isPercentileAgg(c.agg); got != c.want {
			t.Errorf("isPercentileAgg(%q) = %v", c.agg, got)
		}
	}
	pts := []SpanMetricPoint{{Time: 1, Value: 3}}
	if r := othersReason("p95", 4, pts); r != "" {
		t.Errorf("Diğer hesaplandıysa neden yok: %q", r)
	}
	if r := othersReason("p95", 0, nil); r != "" {
		t.Errorf("kırpma yoksa neden yok: %q", r)
	}
	if r := othersReason("p95", 4, nil); r != "percentile_no_rows" {
		t.Errorf("yüzdelik Diğer boş + neden: %q", r)
	}
	if r := othersReason("count", 4, nil); r != "no_rows" {
		t.Errorf("sayım Diğer boş + neden: %q", r)
	}
}

func TestSpanMetricTopNSettings(t *testing.T) {
	d := DefaultSpanMetricTopNSettings()
	if !d.Exact || d.MinCalls != DefaultTopNMinCalls || DefaultTopNMinCalls != 20 {
		t.Errorf("varsayılan açık + 20 çağrı: %+v", d)
	}
	if got := NormalizeSpanMetricTopNSettings(SpanMetricTopNSettings{Exact: true, MinCalls: -3}); got.MinCalls != 0 {
		t.Errorf("negatif eşik 0'a: %+v", got)
	}
	if got := NormalizeSpanMetricTopNSettings(SpanMetricTopNSettings{MinCalls: 1 << 30}); got.MinCalls != TopNMinCallsMax {
		t.Errorf("üst kelepçe: %+v", got)
	}
	if tag := SpanMetricTopNKeyTag(SpanMetricTopNSettings{Exact: false, MinCalls: 20}); tag != "" {
		t.Errorf("kapalıyken anahtar eski (boş etiket): %q", tag)
	}
	if a, b := SpanMetricTopNKeyTag(SpanMetricTopNSettings{Exact: true, MinCalls: 20}),
		SpanMetricTopNKeyTag(SpanMetricTopNSettings{Exact: true, MinCalls: 5}); a == "" || a == b {
		t.Errorf("açık etiket eşiği taşımalı: %q %q", a, b)
	}
}

// MV kaynağı: servis özetinde grup başı çağrı countMerge ile, değer mvAggExpr
// ile; üst sınır DIŞLAYICI (legacy tryServiceMVFastPath ile aynı).
func TestServiceMVSourceShape(t *testing.T) {
	from := time.Unix(0, 0)
	f := SpanMetricFilter{Aggregation: "p95", GroupBy: []string{"service.name"}, From: from, To: from.Add(7 * 24 * time.Hour)}
	src, ok := serviceMVSource(f)
	if !ok {
		t.Fatal("7 gün + servis kırılımı servis MV'sine uygun")
	}
	if src.table != "service_summary_5m" || src.calls != "countMerge(span_count_state)" || src.step != 1800 {
		t.Errorf("kaynak: %+v", src)
	}
	if !reflect.DeepEqual(src.where, []string{"time_bucket >= ?", "time_bucket < ?"}) {
		t.Errorf("where: %v", src.where)
	}
	if e, _ := src.agg(1800); !strings.Contains(e, "quantilesTDigestMerge") {
		t.Errorf("yüzdelik birleştirilebilir state'ten: %s", e)
	}
	if _, ok := serviceMVSource(SpanMetricFilter{Aggregation: "p95", GroupBy: []string{"tenant.id"}, From: from, To: from.Add(7 * 24 * time.Hour)}); ok {
		t.Error("öznitelik kırılımı servis MV'sine giremez")
	}
}

func TestNarrowSourceAggExprMatchesRollupValue(t *testing.T) {
	for agg, want := range map[string]string{
		"count":      "sum(span_count)",
		"error_rate": "100.0 * toFloat64(sum(error_count)) / nullIf(toFloat64(sum(span_count)), 0)",
		"avg":        "toFloat64(sum(duration_sum)) / nullIf(toFloat64(sum(span_count)), 0) / 1e6",
		"p95":        "arrayElement(quantilesTDigestMerge(0.5, 0.95, 0.99)(q_state), 2)",
	} {
		got, err := narrowAggExpr(agg, 30)
		if err != nil || !strings.Contains(got, want) {
			t.Errorf("narrowAggExpr(%q) = %q (%v), %q taşımalı", agg, got, err, want)
		}
	}
	if _, err := narrowAggExpr("p90", 30); err == nil {
		t.Error("dar state'te olmayan agg hata vermeli (uygunluk kapısı zaten eler)")
	}
}
