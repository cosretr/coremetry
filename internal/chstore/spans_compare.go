package chstore

// spans_compare.go — Explore'un boyut sütunlu tablosunun okuması (explore-ab
// S4, docs/frontend/explore-ab-plan.md "Sunucu"). En çok 3 bölme anahtarı, tek
// yanıtta bütün ölçüler (istek, hata, toplam ve ortalama süre, p50/p95/p99),
// isteğe bağlı B tarafı, "Diğer" ve genel toplam.
//
// Neden /api/spans/metric değil: orada her ölçü ayrı sorgudur (p95 + istek +
// hata = 6 ham okuma) ve A ile B'nin ayrı ilk-50 listeleri örtüşmeyebilir.
//
// İKİ OKUMA, ikisi de ham spans'ta:
//  1. Aday: yalnız toplanabilir ölçüler, iki taraf tek taramada. Yüzdelik
//     durumu taşımaz (grup başına bellek onda birine iner). Sıralama ve genel
//     toplam dış alt sorguda pencere işleviyle bulunur; Distributed tabloda
//     bugün de koşan biçim (spanMetricRankSQL).
//  2. Yüzdelik: yalnız listede kalan gruplar kendi satırını alır, kalan her
//     şey tek "Diğer" satırına katlanır; genel yüzdelik WITH TOTALS satırıdır.
//
// Liste her zaman ya tamdır ya da hata: bellek ve süre sınırı `throw`, erişilemeyen
// parça da hatadır. "Diğer" = genel toplam − listedekiler, yani satırlar +
// Diğer her zaman toplamı verir.
//
// ÖRNEKLEME: ağırlık yalnız operatör ingest örnekleme kipini açtıysa girer
// (rawSpansWeighted; varsayılan kapalı). Burası kipi DEĞİŞTİRMEZ, yalnız bildirir.

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
)

const (
	// SpansCompareMaxKeys — birlikte bölünebilen boyut sayısı.
	SpansCompareMaxKeys = 3
	// spansCompareTop — sınıf başına satır (iki taraflı / tek taraflı / az kayıt).
	spansCompareTop = 50
	// spansCompareKeyBytes — 2. okumanın anahtar kümesi bütçesi. Süzgeçler ve
	// cluster adı listesi aynı metne girer (sunucu 256 KiB ayrıştırır).
	spansCompareKeyBytes = 120 << 10
	// spansCompareMemory — okuma başına bellek isteği; operatörün daha düşük
	// tavanı geçerlidir (queryMemSetting).
	spansCompareMemory int64 = 4_000_000_000
	// spansCompareMinSamples — "yeterli kayıt" sınırı (p95). Etkin kayıt sayısıyla
	// kıyaslanır; diğer yüzdeliklerin sınırı yanıttadır (SpansCompareMinSamples).
	spansCompareMinSamples = 200
)

// Tek nüfusta listeye seçim ölçütü (SpansCompareQuery.Rank).
const (
	SpansRankCount  = "count"
	SpansRankErrors = "errors"
)

// Satır sınıfları (SpansCompareRow.Class).
const (
	SpansCompareEnough   = "enough"   // her tarafta yeterli kayıt
	SpansCompareOneSided = "oneSided" // yalnız bir tarafta var, o tarafta yeterli
	SpansCompareLow      = "low"      // en az bir tarafta az kayıt
)

var spansCompareClasses = [...]string{SpansCompareEnough, SpansCompareOneSided, SpansCompareLow}

// ErrSpansCompareInput — istek derlenemiyor (API 400 der).
var ErrSpansCompareInput = errors.New("spans compare")

// SpansCompareQuery — B boşsa tek nüfus. A ve B ortak süzgecin (Filters /
// FilterRoot) ÜSTÜNE eklenir; ortak olan ortak süzgeçte durmalı (budama orada).
type SpansCompareQuery struct {
	Keys       []string
	Filters    []FilterExpr
	FilterRoot *FilterGroup
	A, B       []FilterExpr
	From, To   time.Time
	// Before — taraflar süzgeç değil ZAMAN: B = [From, To], A = hemen öncesindeki
	// aynı uzunlukta aralık. A ve B süzgeçleriyle birlikte verilemez.
	Before bool
	// Rank — tek nüfusta listeye seçim: "" toplam süre, "count" istek sayısı,
	// "errors" hata sayısı. İki tarafta yok sayılır (seçim farka katkıdır).
	Rank string
}

// ReadFrom — SAF: okumanın başı. Before'da pencere geriye doğru iki katına çıkar.
func (q SpansCompareQuery) ReadFrom() time.Time {
	if q.Before {
		return q.From.Add(-q.To.Sub(q.From))
	}
	return q.From
}

// SpansCompareKeys — SAF: boyutların kanonik hâli (tekil, sıralı). Boyut sırası
// cevabı değiştirmez; satırların `key` dizisi BU sıradadır.
func SpansCompareKeys(keys []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(keys))
	for _, k := range keys {
		if k = strings.TrimSpace(k); k != "" && !seen[k] {
			seen[k] = true
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out
}

// SpansCompareSide — bir tarafın ölçüleri. Süreler ms.
type SpansCompareSide struct {
	Stored float64 `json:"stored"` // saklanan span
	// Count — istek sayısı. Düzeltme açıkken ağırlıklı, kapalıyken = Stored.
	Count float64 `json:"count"`
	// Effective — etkin kayıt sayısı (Σw)² / Σw²; kapalıyken = Stored.
	Effective  float64  `json:"effective"`
	Errors     float64  `json:"errors"`
	DurationMs float64  `json:"durationMs"`
	AvgMs      *float64 `json:"avgMs"` // null: kayıt yok
	P50Ms      *float64 `json:"p50Ms"`
	P95Ms      *float64 `json:"p95Ms"`
	P99Ms      *float64 `json:"p99Ms"`
}

type SpansCompareRow struct {
	Key   []string          `json:"key"` // SpansCompareResult.Keys sırasıyla
	Class string            `json:"class"`
	A     SpansCompareSide  `json:"a"`
	B     *SpansCompareSide `json:"b,omitempty"`
}

// SpansCompareTotal — genel toplam ya da "Diğer".
type SpansCompareTotal struct {
	Groups uint64            `json:"groups"`
	A      SpansCompareSide  `json:"a"`
	B      *SpansCompareSide `json:"b,omitempty"`
}

// SpansCompareWeight — örnekleme bilgisi (yalnız bildirim).
type SpansCompareWeight struct {
	Mode    string `json:"mode"`    // off | shadow | on
	Applied bool   `json:"applied"` // sayılar ağırlıklı mı
	// Rules — kayıtlı kural sayısı. 0 iken ağırlığı yalnız span'in kendi
	// taşıdığı değer belirler; o da yoksa her span 1 sayılır.
	Rules int `json:"rules"`
	// Since — kipin açıldığı an. Daha eski span'lerin ağırlığı 1'dir.
	Since *time.Time `json:"since,omitempty"`
	// CoversRange — aralığın tamamı kip açıkken yazılmış.
	CoversRange bool `json:"coversRange"`
}

type SpansCompareThresholds struct {
	P50 int `json:"p50"`
	P95 int `json:"p95"`
	P99 int `json:"p99"`
}

// SpansCompareMinSamples — taraf başına gereken etkin kayıt sayısı (plan, "Az
// kayıtla p95 oynar"). Satır sınıfı p95 sınırına göredir.
var SpansCompareMinSamples = SpansCompareThresholds{P50: 20, P95: spansCompareMinSamples, P99: 1000}

type SpansCompareResult struct {
	Keys []string          `json:"keys"`
	Rows []SpansCompareRow `json:"rows"`
	// Others — listede olmayan birleşimler; yoksa alan yok.
	Others *SpansCompareTotal `json:"others,omitempty"`
	Total  SpansCompareTotal  `json:"total"`
	// RankBy — "enough" satırlarının seçim ölçütü: contribution (ortalama süre
	// farkına katkının büyüklüğü) ya da duration (toplam süre).
	RankBy     string                 `json:"rankBy"`
	MinSamples SpansCompareThresholds `json:"minSamples"`
	Weight     SpansCompareWeight     `json:"weight"`
}

// SpansCompareWeightInfo — bu aralık için örnekleme durumu.
func (s *Store) SpansCompareWeightInfo(from time.Time) SpansCompareWeight {
	c := CurrentIngestSampling()
	out := SpansCompareWeight{Mode: c.Mode, Applied: s.rawSpansWeighted(), Rules: len(c.Rules)}
	if out.Mode == "" {
		out.Mode = SamplingModeOff
	}
	if !c.OnSince.IsZero() {
		t := c.OnSince.UTC()
		out.Since = &t
		out.CoversRange = out.Applied && !from.Before(t)
	}
	return out
}

// ── SQL ──────────────────────────────────────────────────────────────────────

// comparePlan — iki okumanın ortak parçaları. Taraf ve boyut ifadeleri WITH
// takma adıdır: bağ argümanları metinde BİR kez geçer (cluster adı listesi her
// kullanımda yeniden yazılsaydı metin sınırı aşılırdı).
type comparePlan struct {
	sides    []string // a, b
	with     []string
	withArgs []any
	where    []string
	args     []any
	dims     int
	weighted bool
	settings string
	rank     string
}

// compileCompareFilters — SAF: derlenemeyen yan tümce HATADIR. ApplyFilters onu
// loglayıp atlar; burada atlanan bir A/B süzgeci iki tarafı sessizce aynı yapardı.
func compileCompareFilters(fs []FilterExpr) ([]string, []any, error) {
	var conds []string
	var args []any
	for _, f := range fs {
		sql, a, err := f.SQLWithPromoted(promotedCols())
		if err == nil && sql == "" {
			err = errors.New("empty predicate")
		}
		if err != nil {
			return nil, nil, fmt.Errorf("%w: filter %q: %v", ErrSpansCompareInput, f.Key, err)
		}
		conds = append(conds, "("+sql+")")
		args = append(args, a...)
	}
	return conds, args, nil
}

func buildComparePlan(q SpansCompareQuery, hasOpGroup, weighted bool, memSetting string) (comparePlan, error) {
	p := comparePlan{sides: []string{"a"}, dims: len(q.Keys), weighted: weighted, rank: q.Rank}
	if q.Rank != "" && q.Rank != SpansRankCount && q.Rank != SpansRankErrors {
		return p, fmt.Errorf("%w: unknown rank %q", ErrSpansCompareInput, q.Rank)
	}
	if q.From.IsZero() || !q.To.After(q.From) {
		return p, fmt.Errorf("%w: a time range is required", ErrSpansCompareInput)
	}
	if len(q.Keys) > SpansCompareMaxKeys {
		return p, fmt.Errorf("%w: at most %d split keys", ErrSpansCompareInput, SpansCompareMaxKeys)
	}
	if len(q.B) > 0 && len(q.A) == 0 {
		return p, fmt.Errorf("%w: side B needs side A", ErrSpansCompareInput)
	}
	if q.Before && len(q.A)+len(q.B) > 0 {
		return p, fmt.Errorf("%w: the time before cannot be combined with sides", ErrSpansCompareInput)
	}
	common := q.Filters
	if q.FilterRoot != nil {
		if _, _, err := compileCompareFilters(q.FilterRoot.leaves()); err != nil {
			return p, err
		}
	}
	add := func(name, expr string, args []any) {
		p.with = append(p.with, expr+" AS "+name)
		p.withArgs = append(p.withArgs, args...)
	}
	if q.Before {
		// İki bitişik pencere, tek tarama: sınır tek zaman noktasıdır.
		p.sides = append(p.sides, "b")
		add("in_a", "(time < ?)", []any{q.From})
		add("in_b", "(time >= ?)", []any{q.From})
	} else if len(q.B) == 0 {
		// Tek nüfus: A ortak süzgeçtir, taraf bayrağı sabittir.
		common = append(append([]FilterExpr(nil), common...), q.A...)
		add("in_a", "1", nil)
	} else {
		p.sides = append(p.sides, "b")
		for i, fs := range [][]FilterExpr{q.A, q.B} {
			conds, args, err := compileCompareFilters(fs)
			if err != nil {
				return p, err
			}
			add("in_"+p.sides[i], "("+strings.Join(conds, " AND ")+")", args)
		}
	}
	for i, k := range q.Keys {
		expr, args := groupKeyExpr(k, hasOpGroup)
		add(fmt.Sprintf("d%d", i), expr, args)
	}
	p.where = []string{"time >= ?", "time <= ?"}
	p.args = []any{q.ReadFrom(), q.To}
	conds, args, err := compileCompareFilters(common)
	if err != nil {
		return p, err
	}
	p.where, p.args = append(p.where, conds...), append(p.args, args...)
	if q.FilterRoot != nil {
		var wc whereClause
		ApplyFilterGroup(&wc, *q.FilterRoot)
		p.where, p.args = append(p.where, wc.conds...), append(p.args, wc.args...)
	}
	if len(q.B) > 0 {
		p.where = append(p.where, "(in_a OR in_b)")
	}
	// Yarım liste yok: sınır aşılınca hata, erişilemeyen parça da hata.
	p.settings = "SETTINGS max_execution_time = 25, " + memSetting +
		", timeout_overflow_mode = 'throw', group_by_overflow_mode = 'throw', skip_unavailable_shards = 0"
	return p, nil
}

func (p comparePlan) dimNames() []string {
	out := make([]string, p.dims)
	for i := range out {
		out[i] = fmt.Sprintf("d%d", i)
	}
	return out
}

// measures — taraf başına toplanabilir kolonlar (önek + "_" + taraf). Ağırlık
// kapalıyken istek = saklanan satır, etkin kayıt = saklanan satır: kolon yok.
func (p comparePlan) measures() []string {
	if p.weighted {
		return []string{"n", "t", "e", "w", "q"}
	}
	return []string{"n", "t", "e"}
}

func (p comparePlan) measureExpr(m, side string) string {
	in := "in_" + side
	switch m {
	case "n":
		return "countIf(" + in + ")"
	case "t":
		if p.weighted {
			return "sumIf(duration * " + rawWeight + ", " + in + ")"
		}
		return "sumIf(duration, " + in + ")"
	case "e":
		if p.weighted {
			return "sumIf(" + rawWeight + ", " + in + " AND status_code = 'error')"
		}
		return "countIf(" + in + " AND status_code = 'error')"
	case "w":
		return "sumIf(" + rawWeight + ", " + in + ")"
	default: // q
		return "sumIf(" + rawWeight + " * " + rawWeight + ", " + in + ")"
	}
}

// cols — 1. okumanın ölçü kolonları, tarama sırasıyla.
func (p comparePlan) cols() []string {
	var out []string
	for _, s := range p.sides {
		for _, m := range p.measures() {
			out = append(out, m+"_"+s)
		}
	}
	return out
}

// candidateSQL — SAF: 1. okuma.
func (p comparePlan) candidateSQL() (string, []any) {
	dims := p.dimNames()
	inner := append([]string(nil), dims...)
	for _, s := range p.sides {
		for _, m := range p.measures() {
			inner = append(inner, p.measureExpr(m, s)+" AS "+m+"_"+s)
		}
	}
	var totals, outCols []string
	for _, c := range p.cols() {
		totals = append(totals, "sum("+c+") OVER () AS s_"+c)
		outCols = append(outCols, "toFloat64("+c+"), toFloat64(s_"+c+")")
	}
	// Etkin kayıt ve istek sayısı: ağırlık kapalıyken ikisi de saklanan satır.
	eff := func(s string) string {
		if p.weighted {
			return "if(n_" + s + " = 0, 0, w_" + s + " * w_" + s + " / q_" + s + ")"
		}
		return "n_" + s
	}
	cnt := "n_"
	if p.weighted {
		cnt = "w_"
	}
	enough := func(s string) string { return fmt.Sprintf("%s >= %d", eff(s), spansCompareMinSamples) }
	cls := "if(" + enough("a") + ", 0, 2)"
	first := map[string]string{"": "t_a", SpansRankCount: cnt + "a", SpansRankErrors: "e_a"}[p.rank]
	rank := "if(cls = 0, toFloat64(" + first + "), toFloat64(n_a))"
	if len(p.sides) == 2 {
		cls = "multiIf(" + enough("a") + " AND " + enough("b") + ", 0, (n_b = 0 AND " + enough("a") + ") OR (n_a = 0 AND " + enough("b") + "), 1, 2)"
		// Katkı(v) = pB(v)·(xB(v) − xA) − pA(v)·(xA(v) − xA), payda açılmış hâli.
		contrib := func(s string) string {
			return "(t_" + s + " - " + cnt + s + " * (s_t_a / s_" + cnt + "a)) / s_" + cnt + s
		}
		rank = "multiIf(cls = 0, abs(" + contrib("b") + " - " + contrib("a") + "), cls = 1, toFloat64(t_a + t_b), toFloat64(n_a + n_b))"
	}
	group := "GROUP BY " + strings.Join(dims, ", ")
	if p.dims == 0 {
		group = ""
	}
	key := "[]::Array(String)"
	order := "r DESC"
	if p.dims > 0 {
		key = "[" + strings.Join(dims, ", ") + "]"
		order += ", " + strings.Join(dims, ", ") // eşitlikte belirlenimci
	}
	sql := fmt.Sprintf(`
		SELECT %s AS gk, toUInt8(cls), total_groups, %s
		FROM (
			SELECT *, %s AS cls, %s AS r
			FROM (
				SELECT *, count() OVER () AS total_groups, %s
				FROM (
					WITH %s
					SELECT %s
					FROM spans
					WHERE %s
					%s
				)
			)
		)
		ORDER BY cls, %s
		LIMIT %d BY cls
		LIMIT %d
		%s`,
		key, strings.Join(outCols, ", "),
		cls, rank,
		strings.Join(totals, ", "),
		strings.Join(p.with, ", "), strings.Join(inner, ", "), strings.Join(p.where, " AND "), group,
		order, spansCompareTop, spansCompareTop*len(spansCompareClasses), p.settings)
	args := append(append([]any(nil), p.withArgs...), p.args...)
	return sql, args
}

func (p comparePlan) quantileExpr(side string) string {
	// Alan /api/spans/metric ile aynı (ms): aynı süzgeçte aynı değer.
	field := fieldToSQL("duration_ms")
	if p.weighted {
		return "quantilesTDigestWeightedIf(0.50, 0.95, 0.99)(" + field + ", " + rawWeightUInt + ", in_" + side + ")"
	}
	return "quantilesTDigestIf(0.50, 0.95, 0.99)(" + field + ", in_" + side + ")"
}

// percentileSQL — SAF: 2. okuma. listed = 0 satırı "Diğer", TOTALS genel.
func (p comparePlan) percentileSQL(keys [][]string) (string, []any) {
	dims := p.dimNames()
	with := append([]string(nil), p.with...)
	args := append([]any(nil), p.withArgs...)
	if p.dims == 0 || len(keys) == 0 {
		with = append(with, "0 AS listed")
		keys = nil
	} else {
		set := keys
		if len(set) == 1 { // tek demetli küme parantezli ifade sanılmasın
			set = [][]string{set[0], set[0]}
		}
		ph := make([]string, len(set))
		for i, k := range set {
			ph[i] = "(" + strings.TrimSuffix(strings.Repeat("?, ", p.dims), ", ") + ")"
			for _, v := range k {
				args = append(args, v)
			}
		}
		with = append(with, "(("+strings.Join(dims, ", ")+") IN ("+strings.Join(ph, ", ")+")) AS listed")
	}
	sel := []string{"toUInt8(listed) AS l"}
	group := []string{"l"}
	gk := make([]string, p.dims)
	for i, d := range dims {
		sel = append(sel, fmt.Sprintf("if(listed, %s, '') AS k%d", d, i))
		gk[i] = fmt.Sprintf("k%d", i)
		group = append(group, gk[i])
	}
	outer := []string{"l", "[]::Array(String)"}
	if p.dims > 0 {
		outer[1] = "[" + strings.Join(gk, ", ") + "]"
	}
	for _, s := range p.sides {
		sel = append(sel, "arrayMap(x -> toFloat64(x), "+p.quantileExpr(s)+") AS p_"+s)
		outer = append(outer, "p_"+s)
	}
	sql := fmt.Sprintf(`
		SELECT %s
		FROM (
			WITH %s
			SELECT %s
			FROM spans
			WHERE %s
			GROUP BY %s WITH TOTALS
		)
		LIMIT %d
		%s`,
		strings.Join(outer, ", "), strings.Join(with, ", "), strings.Join(sel, ", "),
		strings.Join(p.where, " AND "), strings.Join(group, ", "), len(keys)+1, p.settings)
	return sql, append(args, p.args...)
}

// ── Okuma ────────────────────────────────────────────────────────────────────

type compareCandidate struct {
	key    []string
	class  string
	groups uint64
	sums   map[string]float64
	totals map[string]float64
}

func (s *Store) compareCandidates(ctx context.Context, p comparePlan) ([]compareCandidate, error) {
	sql, args := p.candidateSQL()
	rows, err := s.telemetryReadConn().Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	cols := p.cols()
	var out []compareCandidate
	for rows.Next() {
		var c compareCandidate
		var cls uint8
		vals := make([]float64, 2*len(cols))
		dest := []any{&c.key, &cls, &c.groups}
		for i := range vals {
			dest = append(dest, &vals[i])
		}
		if err := rows.Scan(dest...); err != nil {
			return nil, err
		}
		if int(cls) >= len(spansCompareClasses) {
			return nil, fmt.Errorf("spans compare: unknown row class %d", cls)
		}
		c.class = spansCompareClasses[cls]
		c.sums, c.totals = map[string]float64{}, map[string]float64{}
		for i, name := range cols {
			c.sums[name], c.totals[name] = vals[2*i], vals[2*i+1]
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// comparePercentiles — anahtar kimliği → taraf → [p50, p95, p99]. "" Diğer.
type comparePercentiles struct {
	rows   map[string][][]float64
	others [][]float64
	total  [][]float64
}

func (s *Store) comparePercentiles(ctx context.Context, p comparePlan, keys [][]string) (comparePercentiles, error) {
	out := comparePercentiles{rows: map[string][][]float64{}}
	sql, args := p.percentileSQL(keys)
	rows, err := s.telemetryReadConn().Query(ctx, sql, args...)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	scan := func(read func(...any) error) (uint8, []string, [][]float64, error) {
		var listed uint8
		var gk []string
		ps := make([][]float64, len(p.sides))
		dest := []any{&listed, &gk}
		for i := range ps {
			dest = append(dest, &ps[i])
		}
		err := read(dest...)
		return listed, gk, ps, err
	}
	for rows.Next() {
		listed, gk, ps, err := scan(rows.Scan)
		if err != nil {
			return out, err
		}
		if listed == 1 {
			out.rows[seriesMapKey(gk)] = ps
		} else {
			out.others = ps
		}
	}
	if err := rows.Err(); err != nil {
		return out, err
	}
	if _, _, out.total, err = scan(rows.Totals); err != nil {
		return out, fmt.Errorf("totals: %w", err)
	}
	return out, nil
}

// compareSide — SAF: toplamlar + yüzdelikler → bir taraf.
func (p comparePlan) compareSide(sums map[string]float64, i int, ps [][]float64) SpansCompareSide {
	side := p.sides[i]
	get := func(m string) float64 { return math.Max(0, sums[m+"_"+side]) }
	out := SpansCompareSide{Stored: get("n"), Errors: get("e"), DurationMs: get("t") / 1e6}
	out.Count, out.Effective = out.Stored, out.Stored
	if p.weighted {
		out.Count, out.Effective = get("w"), 0
		if q := get("q"); q > 0 {
			out.Effective = out.Count * out.Count / q
		}
	}
	if out.Stored == 0 { // çıkarma artığı (ağırlıklı toplam) sıfır tarafı kirletmesin
		return SpansCompareSide{}
	}
	if out.Count > 0 {
		out.AvgMs = finite(out.DurationMs / out.Count)
	}
	if i < len(ps) && len(ps[i]) == 3 {
		out.P50Ms, out.P95Ms, out.P99Ms = finite(ps[i][0]), finite(ps[i][1]), finite(ps[i][2])
	}
	return out
}

func finite(v float64) *float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return nil
	}
	return &v
}

func (p comparePlan) total(groups uint64, sums map[string]float64, ps [][]float64) SpansCompareTotal {
	out := SpansCompareTotal{Groups: groups, A: p.compareSide(sums, 0, ps)}
	if len(p.sides) == 2 {
		b := p.compareSide(sums, 1, ps)
		out.B = &b
	}
	return out
}

// assemble — SAF: iki okumanın sonucu → yanıt. listed: listede kalan adaylar;
// "Diğer" genel toplamdan çıkarılarak bulunur.
func (p comparePlan) assemble(res SpansCompareResult, groups uint64, totals map[string]float64, listed []compareCandidate, pct comparePercentiles) SpansCompareResult {
	res.Rows = make([]SpansCompareRow, 0, len(listed))
	if p.dims == 0 {
		groups, listed = 0, nil
	}
	res.Total = p.total(groups, totals, pct.total)
	rest := make(map[string]float64, len(totals))
	for k, v := range totals {
		rest[k] = v
	}
	for _, c := range listed {
		t := p.total(1, c.sums, pct.rows[seriesMapKey(c.key)])
		res.Rows = append(res.Rows, SpansCompareRow{Key: c.key, Class: c.class, A: t.A, B: t.B})
		for k, v := range c.sums {
			rest[k] -= v
		}
	}
	if groups > uint64(len(listed)) {
		o := p.total(groups-uint64(len(listed)), rest, pct.others)
		res.Others = &o
	}
	return res
}

// QuerySpansCompare — tablo okuması (dosya başı).
func (s *Store) QuerySpansCompare(ctx context.Context, q SpansCompareQuery) (SpansCompareResult, error) {
	q.Keys = SpansCompareKeys(q.Keys)
	res := SpansCompareResult{
		Keys: q.Keys, RankBy: "duration", MinSamples: SpansCompareMinSamples,
		Weight: s.SpansCompareWeightInfo(q.From),
	}
	if len(q.B) > 0 {
		res.RankBy = "contribution"
	} else if q.Rank != "" {
		res.RankBy = q.Rank
	}
	p, err := buildComparePlan(q, s.hasOpGroupCol, res.Weight.Applied, s.queryMemSetting(spansCompareMemory))
	if err != nil {
		return res, err
	}
	cands, err := s.compareCandidates(ctx, p)
	if err != nil {
		return res, fmt.Errorf("spans compare (groups): %w", err)
	}
	if len(cands) == 0 {
		return p.assemble(res, 0, nil, nil, comparePercentiles{}), nil
	}
	keys := make([][]string, len(cands))
	for i, c := range cands {
		keys[i] = c.key
	}
	keys = capKeysByBytes(keys, spansCompareKeyBytes) // sığmayan satır Diğer'e gider
	pct, err := s.comparePercentiles(ctx, p, keys)
	if err != nil {
		return res, fmt.Errorf("spans compare (percentiles): %w", err)
	}
	return p.assemble(res, cands[0].groups, cands[0].totals, cands[:len(keys)], pct), nil
}
