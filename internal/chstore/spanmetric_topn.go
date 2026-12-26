package chstore

// spanmetric_topn.go — sorgu güvenilirliği FAZ 1: doğru ilk-N.
//
// Faz 0 (docs/audit/query-reliability.md §2) gerçek CH'de gösterdi: span-metric
// okumaları `GROUP BY bucket, gk ORDER BY gk, bucket LIMIT 50000` ile önce
// ALFABETİK kesiyor, ilk-N sonra seçiliyordu. 60.000 tek-span grup + alfabede
// en sondaki en büyük grup → en büyük grup yanıtta yok, "Diğer" toplamı
// 49.950 (doğrusu 59.951). Batch ucunda kesme hiç işaretlenmiyordu.
//
// Tekil yol (/api/spans/metric + dashboard span panelleri), gruplu ve ayar
// açıkken İKİ AŞAMA:
//  1. Zaman kovası OLMADAN grup başı sıralama ölçütü (seçilen metriğin TÜM
//     penceredeki değeri: count → toplam, avg → ağırlıklı ort., pXX → pencere
//     yüzdeliği, error_rate → oran) + çağrı sayısı; ilk-N. Oran, ortalama,
//     yüzdelik ve uç değer ailesinde en az çağrı eşiği: eşiği geçemeyen grup
//     ilk-N'e GİREMEZ (grup sayısından bağımsız), "Diğer"e gider ve sayısı
//     yanıtta yazılır.
//  2. YALNIZ o grupların serisi + geri kalan HER ŞEYİN tek "Diğer" serisi
//     (boş grup anahtarı; gerçek anahtar groupBy uzunluğundadır, çakışmaz).
//     Diğer, aynı agregatla SQL'de hesaplanır: sayım doğru toplam, yüzdelik
//     Diğer'in kendi span'lerinin yüzdeliği (MV/rollup'ta TDigest state
//     birleşimi) — ortalamaların ortalaması YOK.
//
// Kaynak sırası bugünküyle aynı (servis MV → operasyon MV → dar rollup → ham);
// iki aşama aynı kaynağa gider, kaynak hata verirse sıradakine düşülür.
//
// Batch (/api/spans/metric-batch) çağıranları TÜM grupları ister (kendi
// sıralamalarını yaparlar). Sorgu bugünkü gibi koşar ama LIMIT tavan+1: tavan
// aşılmadıysa sonuç bugünküyle aynı, ek sorgu yok. Aşıldıysa çağrı sayısına
// göre ilk-K (K = tavan / kova) + Diğer, zarfta truncated/totalSeries.
//
// Kapatma anahtarı system_settings 'span_metric_topn' (Admin → ClickHouse →
// Query limits); kapalıyken her yol bugünkü davranış (spanmetric_topn_settings).

import (
	"context"
	"fmt"
	"log"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2/lib/driver"
)

// ── İkinci aşama seçimi ──────────────────────────────────────────────────────

// groupSel — iki aşamalı okumanın seri sorgusu seçimi. nil = bugünkü SQL.
type groupSel struct {
	keys   [][]string // kendi serisini alan gruplar (aşama-1 sırası)
	others bool       // keys dışı her şey tek "Diğer" serisi (boş gk)
	limit  int        // satır tavanı; 0 → SpanMetricRowCap
	rows   int        // çıktı: taranan satır
}

// gkExpr — SAF: grup anahtarı ifadesi. others iken keys dışı satırlar boş
// diziye katlanır. Üyelik `gk IN (…)` sabit kümesiyle (satır başı karma
// araması; `has(dizi, gk)` satır başı doğrusal tarardı — batch'te K yüzlerce).
// Kümenin başındaki boş dizi nöbetçidir: tek anahtarlı küme `(x)` demet değil
// parantezli ifade olurdu; gerçek gk groupBy uzunluğunda, boş diziye eşit
// olamaz. Bağ argümanları metin sırasıyla: gk, nöbetçi + keys, gk.
func (g *groupSel) gkExpr(gk string, gkArgs []any) (string, []any) {
	if g == nil || !g.others {
		return gk, gkArgs
	}
	if len(g.keys) == 0 {
		return "[]::Array(String)", nil
	}
	args := make([]any, 0, 2*len(gkArgs)+1+len(g.keys))
	args = append(args, gkArgs...)
	args = append(args, []string{})
	for _, k := range g.keys {
		args = append(args, k)
	}
	args = append(args, gkArgs...)
	ph := strings.Repeat(", ?", len(g.keys))
	return "if(" + gk + " IN (?" + ph + "), " + gk + ", []::Array(String))", args
}

// topNKeyBytesBudget — aşama-2 anahtar kümesinin metin bütçesi. Sürücü `?`
// bağlarını istemci tarafında literale açar; sunucu en çok max_query_size
// (varsayılan 256 KiB) ayrıştırır (repo.go trace-id listeleriyle aynı pay).
const topNKeyBytesBudget = 160 << 10

// capKeysByBytes — SAF: anahtar listesini literal bütçesine sığdırır (sıra
// korunur: en yüksek ölçütlüler kalır). Sığmayan anahtar Diğer'e gider.
func capKeysByBytes(keys [][]string, budget int) [][]string {
	used := 0
	for i, k := range keys {
		n := 4 // [ ] , boşluk
		for _, v := range k {
			n += len(v) + 4 // tırnaklar, ayırıcı, olası kaçış payı
		}
		if used+n > budget {
			return keys[:i]
		}
		used += n
	}
	return keys
}

func (g *groupSel) rowLimit() int {
	if g == nil || g.limit <= 0 {
		return SpanMetricRowCap
	}
	return g.limit
}

func (g *groupSel) countRow() {
	if g != nil {
		g.rows++
	}
}

// seriesMapKey — grup anahtarının harita kimliği: her değer uzunluğuyla yazılır,
// yani hiçbir değer (içinde `|` ya da ayırıcı olsa da) başka bir birleşimle
// çakışmaz (Y10: `a|b`+`c` ile `a`+`b|c` tek seriye düşüyordu). Boş gk
// ("Diğer") tek boş değerli gruptan ([""]) ayrıdır. Yalnız bellek içi kimlik;
// yanıtta groupKey dizisi gider.
func seriesMapKey(gk []string) string {
	n := 0
	for _, v := range gk {
		n += len(v) + 4
	}
	b := make([]byte, 0, n)
	for _, v := range gk {
		b = strconv.AppendInt(b, int64(len(v)), 10)
		b = append(b, ':')
		b = append(b, v...)
	}
	return string(b)
}

// ── Sıralama ─────────────────────────────────────────────────────────────────

// rankMinCalls — SAF: en az çağrı eşiği hangi agg'de uygulanır. Sayım ailesi
// (toplanabilir) eşiksiz: tek çağrılı grup zaten sona düşer. Oran/ortalama/
// yüzdelik/uç değer ailesinde tek çağrı %100 hata ya da en uç gecikme olur ve
// listeyi doldurur — eşik orada.
func rankMinCalls(agg string, minCalls int) int {
	if minCalls <= 0 {
		return 0
	}
	switch strings.ToLower(agg) {
	case "", "count", "rate", "per_min", "errors", "sum":
		return 0
	}
	return minCalls
}

// rankByLabel — yanıtta sıralama ölçütünün adı.
func rankByLabel(agg string) string {
	if a := strings.ToLower(agg); a != "" {
		return a
	}
	return "count"
}

// rankRow — aşama-1 satırı.
type rankRow struct {
	Key   []string
	Rank  *float64
	Calls uint64
}

// pickTopGroups — SAF: aşama-1 satırlarından (SQL zaten eşiği geçenleri önce,
// ölçüte göre azalan sıralar) ilk-N anahtarları. Eşik GRUP SAYISINDAN
// BAĞIMSIZ: eşiği geçemeyen grup, hepsi n'e sığsa bile ilk-N'e giremez,
// Diğer'e katlanır (Top-N bar paneli n=50 ister; ≤50 grupta tek çağrılı %100
// hatalı grup listenin başına geçiyordu). Hiçbiri geçmezse liste boş.
func pickTopGroups(rows []rankRow, n, minCalls int) [][]string {
	var keys [][]string
	for _, r := range rows {
		if len(keys) >= n {
			break
		}
		if minCalls > 0 && r.Calls < uint64(minCalls) {
			continue
		}
		keys = append(keys, r.Key)
	}
	return keys
}

// bucketCount — SAF: [from,to] penceresinin step kafesindeki kova sayısı.
// Pencere yoksa nokta bütçesi (clampSpanMetricStep varsayılanı).
func bucketCount(step int, from, to time.Time) int {
	if step <= 0 || from.IsZero() || to.IsZero() || !to.After(from) {
		return 2000
	}
	stepNs := int64(step) * 1e9
	start := from.UnixNano() / stepNs * stepNs
	return int((to.UnixNano()-start)/stepNs) + 1
}

// seriesRowLimit — SAF: aşama-2 satır tavanı (grup × kova, kenar payıyla).
func seriesRowLimit(groups, buckets int) int {
	if groups < 1 {
		groups = 1
	}
	return groups * (buckets + 1)
}

// batchTopKMax — batch kesmesinde kendi serisini alan grup tavanı. Kesme
// yalnız 50.000 satır aşılınca olur; o hacimde hiçbir batch tüketicisi binden
// fazla çizgi/satır göstermiyor ve anahtar kümesi sorgu metnine girer.
const batchTopKMax = 1000

// batchTopK — SAF: batch kesmesinde kendi serisini alan grup sayısı; Diğer
// serisine bir yer ayrılır. En az 1, en çok batchTopKMax.
func batchTopK(buckets int) int {
	k := SpanMetricRowCap/(buckets+1) - 1
	switch {
	case k < 1:
		return 1
	case k > batchTopKMax:
		return batchTopKMax
	}
	return k
}

// windowSeconds — aşama-1 ölçütünün pencere uzunluğu (rate bölümü için;
// sıralamayı değiştirmez).
func windowSeconds(from, to time.Time, step int) int {
	if from.IsZero() || to.IsZero() || !to.After(from) {
		if step > 0 {
			return step
		}
		return 1
	}
	if w := int(math.Ceil(to.Sub(from).Seconds())); w > 0 {
		return w
	}
	return 1
}

// splitOthers — SAF: boş gk'li "Diğer" serisini ayırır.
func splitOthers(series []SpanMetricSeries) ([]SpanMetricSeries, []SpanMetricPoint) {
	var others []SpanMetricPoint
	kept := make([]SpanMetricSeries, 0, len(series))
	for _, s := range series {
		if len(s.GroupKey) == 0 {
			others = append(others, s.Points...)
			continue
		}
		kept = append(kept, s)
	}
	return kept, others
}

// isPercentileAgg — SAF: yüzdelik ailesi (pNN / pNNN).
func isPercentileAgg(agg string) bool {
	a := strings.ToLower(agg)
	if len(a) < 2 || a[0] != 'p' {
		return false
	}
	for _, c := range a[1:] {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

// othersReason — SAF: Diğer serisi neden YOK (boş = Diğer doğru hesaplandı ya
// da gerek yok). Diğer her kaynakta aynı agregatla SQL'de hesaplanır (ham:
// tümleyenin kendi span'leri; MV/rollup: quantilesTDigestMerge/countMerge
// state birleşimi), dolayısıyla tek boşluk aşama-2'nin Diğer'e hiç satır
// döndürmemesi (aşamalar arasında veri kayması). O durumda değer UYDURULMAZ
// — özellikle yüzdelik, grup değerlerinden ortalanamaz; boş kalır ve neden
// yazılır.
func othersReason(agg string, othersGroups int, others []SpanMetricPoint) string {
	if othersGroups <= 0 || len(others) > 0 {
		return ""
	}
	if isPercentileAgg(agg) {
		return "percentile_no_rows"
	}
	return "no_rows"
}

// orderByKeys — SAF: serileri aşama-1 sırasına dizer; aşamalar arasında
// beliren (keys'te olmayan) seri sona, gk sırasıyla.
func orderByKeys(series []SpanMetricSeries, keys [][]string) []SpanMetricSeries {
	pos := make(map[string]int, len(keys))
	for i, k := range keys {
		pos[seriesMapKey(k)] = i
	}
	// nil değil: hiçbir grup eşiği geçmeyince liste boş ama zarfta `[]`.
	out := append(make([]SpanMetricSeries, 0, len(series)), series...)
	sort.SliceStable(out, func(i, j int) bool {
		pi, iok := pos[seriesMapKey(out[i].GroupKey)]
		pj, jok := pos[seriesMapKey(out[j].GroupKey)]
		switch {
		case iok && jok:
			return pi < pj
		case iok != jok:
			return iok
		}
		return false
	})
	return out
}

// ── Kaynak ───────────────────────────────────────────────────────────────────

// spanMetricSource — bir okuma kaynağının iki aşamada ortak parçaları.
type spanMetricSource struct {
	kind      string // service_summary_5m | operation_summary_5m | dar rollup tablosu | spans
	table     string
	timeCol   string
	where     []string
	args      []any
	gk        string
	gkArgs    []any
	calls     string                         // grup başı çağrı ifadesi
	agg       func(step int) (string, error) // değer ifadesi (toNullable(toFloat64(…)))
	step      int
	maxExec   int
	weigh     bool // MV: örnekleme ağırlığı yeniden yazımı (weighSQL)
	weighFrom time.Time
	rollupCon bool // dar rollup okuması ana bağlantıdan (bugünkü yolla aynı)
}

func (src spanMetricSource) whereSQL() string {
	if len(src.where) == 0 {
		return "1"
	}
	return strings.Join(src.where, " AND ")
}

// spanMetricRankSQL — SAF: aşama 1. Zaman kovası YOK; grup başı ölçüt (r) +
// çağrı (c), toplam grup ve eşik altı grup sayısı pencere fonksiyonuyla aynı
// sorguda. Sıra: eşiği geçen önce, ölçüt azalan, eşitlikte gk (belirlenimci).
func spanMetricRankSQL(src spanMetricSource, windowSec, minCalls, n int) (string, []any, error) {
	r, err := src.agg(windowSec)
	if err != nil {
		return "", nil, err
	}
	if n < 1 {
		n = 1
	}
	sql := fmt.Sprintf(`
		SELECT gk, r, c, total, below
		FROM (
			SELECT gk, r, c, count() OVER () AS total, countIf(c < %[1]d) OVER () AS below
			FROM (
				SELECT %[2]s AS gk, %[3]s AS r, %[4]s AS c
				FROM %[5]s
				WHERE %[6]s
				GROUP BY gk
			)
		)
		ORDER BY (c >= %[1]d) DESC, r DESC NULLS LAST, gk
		LIMIT %[7]d
		SETTINGS max_execution_time = %[8]d`,
		minCalls, src.gk, r, src.calls, src.table, src.whereSQL(), n, src.maxExec)
	args := make([]any, 0, len(src.gkArgs)+len(src.args))
	args = append(args, src.gkArgs...)
	args = append(args, src.args...)
	return sql, args, nil
}

// spanMetricSeriesSQL — SAF: aşama 2 (ve seçimsiz bugünkü şekil). sel'li
// iken yalnız ilk-N grupları kendi serisini alır, kalan her şey "Diğer".
func spanMetricSeriesSQL(src spanMetricSource, sel *groupSel) (string, []any, error) {
	v, err := src.agg(src.step)
	if err != nil {
		return "", nil, err
	}
	gk, gkArgs := sel.gkExpr(src.gk, src.gkArgs)
	sql := fmt.Sprintf(`
		SELECT
		    toUnixTimestamp(toStartOfInterval(%s, INTERVAL %d SECOND)) * 1000000000 AS bucket,
		    %s AS gk,
		    %s AS v
		FROM %s
		WHERE %s
		GROUP BY bucket, gk
		ORDER BY gk, bucket
		LIMIT %d
		SETTINGS max_execution_time = %d`,
		src.timeCol, src.step, gk, v, src.table, src.whereSQL(), sel.rowLimit(), src.maxExec)
	args := make([]any, 0, len(gkArgs)+len(src.args))
	args = append(args, gkArgs...)
	args = append(args, src.args...)
	return sql, args, nil
}

func mvAggFunc(agg string) func(int) (string, error) {
	return func(step int) (string, error) {
		e, ok := mvAggExpr(agg, step)
		if !ok {
			return "", fmt.Errorf("agg %q MV'den karşılanamaz", agg)
		}
		return e, nil
	}
}

// serviceMVSource — SAF: tryServiceMVFastPath ile aynı kapılar.
func serviceMVSource(f SpanMetricFilter) (spanMetricSource, bool) {
	step, ok := mvSpanMetricStep(f)
	if !ok {
		return spanMetricSource{}, false
	}
	svc, gk, ok := serviceMVGate(f)
	if !ok {
		return spanMetricSource{}, false
	}
	if _, ok := mvAggExpr(f.Aggregation, step); !ok {
		return spanMetricSource{}, false
	}
	// Üst sınır DIŞLAYICI (v0.9.1174) — bugünkü MV yoluyla aynı.
	where := []string{"time_bucket >= ?", "time_bucket < ?"}
	args := []any{f.From, f.To}
	if svc != "" {
		where = append(where, "service_name = ?")
		args = append(args, svc)
	}
	return spanMetricSource{
		kind: "service_summary_5m", table: "service_summary_5m", timeCol: "time_bucket",
		where: where, args: args, gk: gk, calls: "countMerge(span_count_state)",
		agg: mvAggFunc(f.Aggregation), step: step, maxExec: 25, weigh: true, weighFrom: f.From,
	}, true
}

// operationMVSource — SAF: tryOperationMVFastPath ile aynı kapılar.
func operationMVSource(f SpanMetricFilter) (spanMetricSource, bool) {
	step, ok := mvSpanMetricStep(f)
	if !ok {
		return spanMetricSource{}, false
	}
	plan, ok := operationMVGate(f.GroupBy, f.effectiveFastPathFilters())
	if !ok || (f.Field != "" && f.Field != "duration_ms") {
		return spanMetricSource{}, false
	}
	if _, ok := mvAggExpr(f.Aggregation, step); !ok {
		return spanMetricSource{}, false
	}
	where, args := operationMVWhere(plan, f.From, f.To)
	return spanMetricSource{
		kind: "operation_summary_5m", table: "operation_summary_5m", timeCol: "time_bucket",
		where: where, args: args, gk: plan.groupSelect, calls: "countMerge(span_count_state)",
		agg: mvAggFunc(f.Aggregation), step: step, maxExec: 25, weigh: true, weighFrom: f.From,
	}, true
}

func operationMVWhere(plan operationMVPlan, from, to time.Time) ([]string, []any) {
	where := []string{"time_bucket >= ?", "time_bucket < ?"}
	args := []any{from, to}
	if plan.serviceFilter != "" {
		where = append(where, "service_name = ?")
		args = append(args, plan.serviceFilter)
	}
	if plan.nameFilter != "" {
		where = append(where, "name = ?")
		args = append(args, plan.nameFilter)
	}
	return where, args
}

// narrowAggExpr — SAF: rollupAggValue'nun SQL karşılığı (aynı birim
// sözleşmesi: rate=count/step, error_rate yüzde, süreler ms). Diğer serisi
// ve aşama-1 ölçütü state birleşimiyle SQL'de hesaplanır.
func narrowAggExpr(agg string, step int) (string, error) {
	switch strings.ToLower(agg) {
	case "", "count":
		return "toNullable(toFloat64(sum(span_count)))", nil
	case "rate":
		return fmt.Sprintf("toNullable(toFloat64(sum(span_count)) / %d.0)", step), nil
	case "per_min":
		return fmt.Sprintf("toNullable(toFloat64(sum(span_count)) / %d.0 * 60.0)", step), nil
	case "errors":
		return "toNullable(toFloat64(sum(error_count)))", nil
	case "error_rate":
		return "toNullable(100.0 * toFloat64(sum(error_count)) / nullIf(toFloat64(sum(span_count)), 0))", nil
	case "avg":
		return "toNullable(toFloat64(sum(duration_sum)) / nullIf(toFloat64(sum(span_count)), 0) / 1e6)", nil
	case "sum":
		return "toNullable(toFloat64(sum(duration_sum)) / 1e6)", nil
	case "p50", "p95", "p99":
		i := map[string]int{"p50": 1, "p95": 2, "p99": 3}[strings.ToLower(agg)]
		return fmt.Sprintf("toNullable(toFloat64(arrayElement(quantilesTDigestMerge(0.5, 0.95, 0.99)(q_state), %d)) / 1e6)", i), nil
	}
	return "", fmt.Errorf("agg %q dar rollup'tan karşılanamaz", agg)
}

func narrowSourceFrom(table string, q narrowRollupQuery, from, to time.Time, step int, agg func(int) (string, error)) spanMetricSource {
	where := []string{"ts >= ?", "ts <= ?"}
	args := []any{from, to}
	cw, ca := narrowConjunctWhere(q)
	return spanMetricSource{
		kind: table, table: table, timeCol: "ts",
		where: append(where, cw...), args: append(args, ca...),
		gk: narrowGroupKey(q), calls: "sum(span_count)", agg: agg,
		step: step, maxExec: 15, rollupCon: true,
	}
}

// narrowSource — QuerySpanMetric'in dar rollup kapısıyla aynı (uygunluk,
// kademe, tablo varlığı, kapsama).
func (s *Store) narrowSource(ctx context.Context, f SpanMetricFilter, step int) (spanMetricSource, bool) {
	bf := SpanMetricBatchFilter{
		Filters: f.effectiveFastPathFilters(), GroupBy: f.GroupBy,
		From: f.From, To: f.To, StepSeconds: step,
		Aggs: []SpanMetricAggSpec{{Name: "v", Aggregation: f.Aggregation, Field: f.Field}},
	}
	tier, q, ok := s.narrowRollupPlan(ctx, bf, 0, 0)
	if !ok {
		return spanMetricSource{}, false
	}
	if _, err := narrowAggExpr(f.Aggregation, step); err != nil {
		return spanMetricSource{}, false
	}
	agg := f.Aggregation
	return narrowSourceFrom(tier.table, q, f.From, f.To, step, func(st int) (string, error) { return narrowAggExpr(agg, st) }), true
}

// rawSource — QuerySpanMetric ham yolunun parçaları (aynı WHERE, adım, agg).
func (s *Store) rawSource(f SpanMetricFilter) (spanMetricSource, error) {
	step := rawSpanMetricStep(f)
	field := f.Field
	if field == "" {
		field = "duration_ms"
	}
	fieldExpr := fieldToSQL(field)
	rawW := s.rawSpansWeighted()
	agg := f.Aggregation
	if _, err := aggToSQLW(agg, fieldExpr, step, rawW); err != nil {
		return spanMetricSource{}, err
	}
	wc := spanMetricRawWhere(f)
	gk, gkArgs := spanGroupKey(f.GroupBy, s.hasOpGroupCol)
	return spanMetricSource{
		kind: "spans", table: "spans", timeCol: "time",
		where: wc.conds, args: wc.args, gk: gk, gkArgs: gkArgs, calls: "count()",
		agg:  func(st int) (string, error) { return aggToSQLW(agg, fieldExpr, st, rawW) },
		step: step, maxExec: 25,
	}, nil
}

// spanMetricSources — bugünkü kaynak sırası: servis MV → operasyon MV → dar
// rollup → ham. Arama ya da OR grubu MV/rollup'ları kapatır (aynı kapı).
func (s *Store) spanMetricSources(ctx context.Context, f SpanMetricFilter) ([]spanMetricSource, error) {
	raw, err := s.rawSource(f)
	if err != nil {
		return nil, err
	}
	var out []spanMetricSource
	if f.Search == "" && f.FilterRoot.IsFlatAnd() {
		if src, ok := serviceMVSource(f); ok {
			out = append(out, src)
		}
		if src, ok := operationMVSource(f); ok {
			out = append(out, src)
		}
		if src, ok := s.narrowSource(ctx, f, raw.step); ok {
			out = append(out, src)
		}
	}
	return append(out, raw), nil
}

func (s *Store) sourceConn(src spanMetricSource) driver.Conn {
	if src.rollupCon {
		return s.conn
	}
	return s.telemetryReadConn()
}

func (s *Store) sourceSQL(src spanMetricSource, sql string) string {
	if src.weigh {
		return s.weighSQL(sql, src.weighFrom, src.table) // v0.10.2435 — sampling-weight Phase 2
	}
	return sql
}

// rankGroups — aşama 1'i koşar.
func (s *Store) rankGroups(ctx context.Context, src spanMetricSource, windowSec, minCalls, n int) ([]rankRow, int, int, error) {
	sql, args, err := spanMetricRankSQL(src, windowSec, minCalls, n)
	if err != nil {
		return nil, 0, 0, err
	}
	rows, err := s.sourceConn(src).Query(ctx, s.sourceSQL(src, sql), args...)
	if err != nil {
		return nil, 0, 0, err
	}
	defer rows.Close()
	var out []rankRow
	var total, below uint64
	for rows.Next() {
		var r rankRow
		if err := rows.Scan(&r.Key, &r.Rank, &r.Calls, &total, &below); err != nil {
			return nil, 0, 0, err
		}
		out = append(out, r)
	}
	return out, int(total), int(below), rows.Err()
}

// readSeries — aşama 2'yi koşar (QuerySpanMetric'in Scan sözleşmesi).
func (s *Store) readSeries(ctx context.Context, src spanMetricSource, sel *groupSel) ([]SpanMetricSeries, error) {
	sql, args, err := spanMetricSeriesSQL(src, sel)
	if err != nil {
		return nil, err
	}
	rows, err := s.sourceConn(src).Query(ctx, s.sourceSQL(src, sql), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	byKey := map[string]*SpanMetricSeries{}
	var order []string
	for rows.Next() {
		var bucket uint64
		var gk []string
		var val *float64
		if err := rows.Scan(&bucket, &gk, &val); err != nil {
			return nil, err
		}
		sel.countRow()
		key := seriesMapKey(gk)
		ser, ok := byKey[key]
		if !ok {
			ser = &SpanMetricSeries{GroupKey: gk}
			byKey[key] = ser
			order = append(order, key)
		}
		v := 0.0
		if val != nil {
			v = *val
		}
		ser.Points = append(ser.Points, SpanMetricPoint{Time: int64(bucket), Value: v})
	}
	out := make([]SpanMetricSeries, 0, len(order))
	for _, k := range order {
		out = append(out, *byKey[k])
	}
	return out, rows.Err()
}

// ── Tekil sonuç ──────────────────────────────────────────────────────────────

// SpanMetricTopN — tekil span-metric okumasının ilk-N sonucu.
type SpanMetricTopN struct {
	Series []SpanMetricSeries
	// Tail — eski yolun (ayar kapalı) kuyruk ön-toplamı; iki aşamada nil.
	Tail []TailPoint
	// Total — gerçek grup sayısı (kırpma öncesi).
	Total int
	// Capped — satır tavanı doldu (eski yolda alfabetik kesme işareti).
	Capped bool
	// Exact — iki aşama koştu (ilk-N seçilen metriğe göre, Diğer doğru).
	Exact bool
	// Others — ilk-N dışındaki HER ŞEYİN aynı agregatla zaman serisi; yalnız
	// kırpma olduysa. Yüzdelikte Diğer'in kendi span'lerinin yüzdeliği.
	Others []SpanMetricPoint
	// OthersGroups — Diğer'e giden grup sayısı.
	OthersGroups int
	// BelowMinCalls — en az çağrı eşiğini geçemeyip Diğer'e giden grup sayısı.
	BelowMinCalls int
	// MinCalls — bu sorguda uygulanan eşik (0 = sayım ailesi, eşik yok).
	MinCalls int
	// OthersReason — kırpma oldu ama Others boş: neden (othersReason).
	OthersReason string
	// RankBy — sıralama ölçütü (agg adı).
	RankBy string
	// Source — cevabı veren kaynak tablo.
	Source string
	// OthersWindow — Diğer'in bütün aralıktaki değeri (WindowValues istenince).
	OthersWindow *float64
}

// QuerySpanMetricTopNResult — tekil span-metric ilk-N okuması. Ayar kapalı,
// groupBy boş ya da n ≤ 0 → bugünkü yol (alan bazlı kırpma + kuyruk).
func (s *Store) QuerySpanMetricTopNResult(ctx context.Context, f SpanMetricFilter, n int) (SpanMetricTopN, error) {
	cfg := CurrentSpanMetricTopN()
	if !cfg.Exact || len(f.GroupBy) == 0 || n <= 0 {
		all, err := s.QuerySpanMetric(ctx, f)
		if err != nil {
			return SpanMetricTopN{}, err
		}
		// v0.9.458 (dürüstlük A1) — satır tavanı TRIM'den ÖNCE ölçülür.
		capped := SeriesRowsCapped(all)
		kept, tail, total, _ := topNWithTail(all, n)
		if f.WindowValues && len(f.GroupBy) == 0 {
			s.fillSeriesWindow(ctx, f, kept)
		}
		return SpanMetricTopN{Series: kept, Tail: tail, Total: total, Capped: capped}, nil
	}
	srcs, err := s.spanMetricSources(ctx, f)
	if err != nil {
		return SpanMetricTopN{}, err
	}
	minCalls := rankMinCalls(f.Aggregation, cfg.MinCalls)
	var lastErr error
	for _, src := range srcs {
		res, err := s.topNFromSource(ctx, f, src, n, minCalls)
		if err == nil {
			return res, nil
		}
		lastErr = err
		if ctx.Err() != nil {
			break
		}
		if src.kind != "spans" {
			// Bugünkü MV/rollup sözleşmesi: kaynak hatası sayfayı boşaltmaz,
			// sıradaki kaynağa düşülür.
			log.Printf("[spanmetric] ilk-N kaynağı %s düştü, sıradaki deneniyor: %v", src.kind, err)
		}
	}
	return SpanMetricTopN{}, fmt.Errorf("query span metric: %w", lastErr)
}

func (s *Store) topNFromSource(ctx context.Context, f SpanMetricFilter, src spanMetricSource, n, minCalls int) (SpanMetricTopN, error) {
	res := SpanMetricTopN{Exact: true, RankBy: rankByLabel(f.Aggregation), MinCalls: minCalls, Source: src.kind}
	rows, total, below, err := s.rankGroups(ctx, src, windowSeconds(f.From, f.To, src.step), minCalls, n)
	if err != nil {
		return res, fmt.Errorf("aşama 1 (%s): %w", src.kind, err)
	}
	if total == 0 {
		res.Series = []SpanMetricSeries{}
		return res, nil
	}
	keys := capKeysByBytes(pickTopGroups(rows, n, minCalls), topNKeyBytesBudget)
	trimmed := total > len(keys)
	sel := &groupSel{limit: seriesRowLimit(len(keys)+1, bucketCount(src.step, f.From, f.To))}
	if trimmed {
		sel.keys, sel.others = keys, true
	}
	series, err := s.readSeries(ctx, src, sel)
	if err != nil {
		return res, fmt.Errorf("aşama 2 (%s): %w", src.kind, err)
	}
	if trimmed {
		series, res.Others = splitOthers(series)
		res.OthersGroups = total - len(keys)
		res.BelowMinCalls = below
		res.OthersReason = othersReason(f.Aggregation, res.OthersGroups, res.Others)
	}
	res.Series = orderByKeys(series, keys)
	res.Total = total
	if len(res.Series) > total { // aşamalar arasında beliren grup
		res.Total = len(res.Series)
	}
	res.Capped = sel.rows >= sel.rowLimit()
	if f.WindowValues {
		s.fillTopNWindow(ctx, f, src, rows, sel, &res)
	}
	return res, nil
}

// ── Batch sonucu ─────────────────────────────────────────────────────────────

// SpanMetricBatchResult — batch okumasının zarfı.
type SpanMetricBatchResult struct {
	Series map[string][]SpanMetricSeries
	Step   int
	// Truncated — grup × kova satır tavanını aştı; seriler çağrı sayısına
	// göre ilk-K, kalan her şey Others'ta (agg başına doğru agregat).
	Truncated   bool
	TotalSeries int
	Others      map[string][]SpanMetricPoint
	RankBy      string
	Source      string
}

// QuerySpanMetricMultiResult — batch okuması + FAZ 1 kesme dürüstlüğü.
func (s *Store) QuerySpanMetricMultiResult(ctx context.Context, f SpanMetricBatchFilter) (SpanMetricBatchResult, error) {
	if len(f.Aggs) == 0 {
		return SpanMetricBatchResult{Series: map[string][]SpanMetricSeries{}}, nil
	}
	if !CurrentSpanMetricTopN().Exact || len(f.GroupBy) == 0 {
		out, step, _, err := s.querySpanMetricMultiSel(ctx, f, nil)
		return SpanMetricBatchResult{Series: out, Step: step}, err
	}
	probe := &groupSel{limit: SpanMetricRowCap + 1}
	out, step, path, err := s.querySpanMetricMultiSel(ctx, f, probe)
	if err != nil {
		return SpanMetricBatchResult{}, err
	}
	if probe.rows <= SpanMetricRowCap {
		return SpanMetricBatchResult{Series: out, Step: step, Source: path}, nil
	}
	// Kesme: alfabetik değil, çağrı sayısına göre ilk-K + Diğer.
	f.StepSeconds = step
	src, err := s.batchRankSource(f, path)
	if err != nil {
		return SpanMetricBatchResult{}, err
	}
	nb := bucketCount(step, f.From, f.To)
	k := batchTopK(nb)
	rows, total, _, err := s.rankGroups(ctx, src, windowSeconds(f.From, f.To, step), 0, k)
	if err != nil {
		return SpanMetricBatchResult{}, fmt.Errorf("span metric multi aşama 1 (%s): %w", path, err)
	}
	keys := capKeysByBytes(pickTopGroups(rows, k, 0), topNKeyBytesBudget)
	sel := &groupSel{keys: keys, others: true, limit: seriesRowLimit(len(keys)+1, nb)}
	out2, step2, path2, err := s.querySpanMetricMultiSel(ctx, f, sel)
	if err != nil {
		return SpanMetricBatchResult{}, err
	}
	res := SpanMetricBatchResult{
		Series: make(map[string][]SpanMetricSeries, len(out2)), Step: step2,
		Truncated: true, TotalSeries: total, Others: map[string][]SpanMetricPoint{},
		RankBy: "count", Source: path2,
	}
	for name, list := range out2 {
		kept, others := splitOthers(list)
		res.Series[name] = orderByKeys(kept, keys)
		if len(others) > 0 {
			res.Others[name] = others
		}
	}
	return res, nil
}

// batchRankSource — kesilen batch'in sıralama kaynağı: CEVABI VEREN yolla
// aynı tablo ve yüklem; ölçüt çağrı sayısı.
func (s *Store) batchRankSource(f SpanMetricBatchFilter, path string) (spanMetricSource, error) {
	switch path {
	case "operation_summary_5m":
		plan, ok := operationMVGate(f.GroupBy, f.Filters)
		if !ok {
			return spanMetricSource{}, fmt.Errorf("operasyon MV planı kurulamadı")
		}
		where, args := operationMVWhere(plan, f.From, f.To)
		calls := "countMerge(span_count_state)"
		return spanMetricSource{
			kind: path, table: path, timeCol: "time_bucket", where: where, args: args,
			gk: plan.groupSelect, calls: calls, agg: constAgg("toNullable(toFloat64(" + calls + "))"),
			step: f.StepSeconds, maxExec: 25, weigh: true, weighFrom: f.From,
		}, nil
	case "spans":
		if f.RootDef == "" {
			f.RootDef = s.TraceRootDef()
		}
		wc := spanMetricBatchWhere(f, 0, 0)
		gk, gkArgs := spanGroupKey(f.GroupBy, s.hasOpGroupCol)
		return spanMetricSource{
			kind: path, table: "spans", timeCol: "time", where: wc.conds, args: wc.args,
			gk: gk, gkArgs: gkArgs, calls: "count()", agg: constAgg("toNullable(toFloat64(count()))"),
			step: f.StepSeconds, maxExec: 25,
		}, nil
	}
	q, ok := narrowRollupEligible(f)
	if !ok {
		return spanMetricSource{}, fmt.Errorf("dar rollup planı kurulamadı")
	}
	return narrowSourceFrom(path, q, f.From, f.To, f.StepSeconds, constAgg("toNullable(toFloat64(sum(span_count)))")), nil
}

func constAgg(expr string) func(int) (string, error) {
	return func(int) (string, error) { return expr, nil }
}
