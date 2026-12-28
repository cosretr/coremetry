package chstore

// spans_contribution.go — "Fark nereden geliyor?" okuması (explore-ab S7,
// docs/frontend/explore-ab-plan.md madde 4). Beş hazır boyutun (cluster,
// namespace, servis, pod, endpoint) her birinde: A ile B farkına en çok katkı
// veren değerler; B yoksa yavaş isteklerin en çok yoğunlaştığı değerler.
//
//	Katkı(v) = pB(v) × (xB(v) − xA) − pA(v) × (xA(v) − xA)
//
// p: değerin o taraftaki istek payı, x(v): değerin ortalaması, xA: A'nın geneli.
// Bir boyutta katkıların toplamı xB − xA'dır; bu yüzden hiçbir değer atılmaz,
// listede olmayanlar "Diğer"de toplanır. Ölçü parçalanabilir olmalı: ortalama
// süre ya da eşik üstü istek payı (eşik = A'nın p95'i). p95'in kendisi parçalanmaz.
//
// OKUMA: önce (gerekiyorsa) eşik, sonra tek taramada GROUP BY GROUPING SETS.
// Satırın boyutunu grouping() söyler: boş değer gerçek bir değerdir. Sunucu bu
// biçimi reddederse beş ayrı sorguya düşülür. Yarım liste yok: süre ve bellek
// sınırı hata verir (comparePlan.settings).
//
// ÖRNEKLEME kapalıyken yalnız başarılı istekler okunur (operatör kararı 8):
// hataların tamamı saklanır, başarılıların bir bölümü; ikisi birlikte
// ortalamayı hatalıya doğru kaydırır. Yanıt bunu `population` ile söyler.

import (
	"context"
	"errors"
	"fmt"
	"log"
	"math"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2"
	"golang.org/x/sync/errgroup"
)

const (
	contributionTop       = 50
	contributionParallel  = 2                // yedek yolda eşzamanlı sorgu
	contributionFallbackT = 45 * time.Second // yedek yolun tamamı; istemci 60 sn bekler

	ContributionDuration = "duration" // ortalama süre, ms
	ContributionSlow     = "slow"     // eşik üstü istek payı, 0..1
	// Toplanabilir ölçüler, yalnız "hemen öncesi" kipinde: iki pencere aynı
	// uzunlukta olduğu için sayılar doğrudan çıkarılır, katkı(v) = mB(v) − mA(v).
	ContributionCount  = "count"  // istek sayısı
	ContributionErrors = "errors" // hatalı istek sayısı

	ContributionDiff          = "diff"
	ContributionConcentration = "concentration"
)

type SpansContributionQuery struct {
	SpansCompareQuery        // Keys kullanılmaz: boyutlar sabittir
	Measure           string // yalnız iki taraf varken; tek nüfusta hep ContributionSlow
}

// SpansContributionSide — bir değerin bir taraftaki payı ve ölçüsü.
type SpansContributionSide struct {
	Count     float64  `json:"count"`     // istek (düzeltme açıksa ağırlıklı)
	Effective float64  `json:"effective"` // etkin kayıt sayısı
	Share     float64  `json:"share"`     // tarafın isteklerindeki payı, 0..1
	Value     *float64 `json:"value"`     // ortalama süre (ms) ya da eşik üstü pay
}

type SpansContributionRow struct {
	Value string                 `json:"value"`
	A     *SpansContributionSide `json:"a,omitempty"` // yok = bu tarafta kayıt yok
	B     *SpansContributionSide `json:"b,omitempty"`
	// Contribution — diff: farka katkı (ölçünün biriminde, B − A yönünde).
	// concentration: yavaş isteklerdeki pay eksi bütün isteklerdeki pay.
	Contribution float64  `json:"contribution"`
	Own          *float64 `json:"own,omitempty"` // kendi ölçüsü değişti; iki tarafta da varsa
	Mix          *float64 `json:"mix,omitempty"` // istek payı değişti
	SlowShare    *float64 `json:"slowShare,omitempty"`
}

type SpansContributionOthers struct {
	Groups       uint64   `json:"groups"`
	Contribution float64  `json:"contribution"`
	SlowShare    *float64 `json:"slowShare,omitempty"`
}

type SpansContributionDim struct {
	Key    string                   `json:"key"`
	Groups uint64                   `json:"groups"`
	Common uint64                   `json:"common"` // iki tarafta da kaydı olan değer
	Rows   []SpansContributionRow   `json:"rows"`
	Others *SpansContributionOthers `json:"others,omitempty"`
}

type SpansContributionResult struct {
	Mode    string `json:"mode"`
	Measure string `json:"measure"`
	// Population — success: yalnız hatasız istekler (düzeltme kapalı).
	Population  string                 `json:"population"`
	ThresholdMs *float64               `json:"thresholdMs,omitempty"`
	A           SpansContributionSide  `json:"a"`
	B           *SpansContributionSide `json:"b,omitempty"`
	Difference  *float64               `json:"difference"` // xB − xA; null: taraf boş
	Dims        []SpansContributionDim `json:"dims"`
	MinSamples  int                    `json:"minSamples"`
	Weight      SpansCompareWeight     `json:"weight"`
}

// ContributionDims — boyutlar, operatörün öncelik sırasıyla. Endpoint: hazır
// sadeleştirilmiş ad (op_group) varsa o; ham ad kimlik taşıyıp listeyi böler.
func (s *Store) ContributionDims() []string { return contributionDims(s.hasOpGroupCol) }

func contributionDims(hasOpGroup bool) []string {
	endpoint := "name"
	if hasOpGroup {
		endpoint = "op_group"
	}
	return []string{ClusterRuleKey, "resource.k8s.namespace.name", "service.name", "resource.k8s.pod.name", endpoint}
}

// ── SQL ──────────────────────────────────────────────────────────────────────

type contributionDim struct {
	key, expr string
	args      []any
}

type contributionPlan struct {
	comparePlan
	measure   string
	threshold float64 // ns; yalnız ContributionSlow
	all       []contributionDim
	diff      bool
	additive  bool // ContributionCount / ContributionErrors
}

func buildContributionPlan(q SpansContributionQuery, hasOpGroup, weighted bool, memSetting string) (contributionPlan, error) {
	c := q.SpansCompareQuery
	c.Keys = nil
	p := contributionPlan{measure: q.Measure, diff: len(q.B) > 0 || q.Before}
	if !p.diff {
		p.measure = ContributionSlow
	}
	p.additive = q.Before && (p.measure == ContributionCount || p.measure == ContributionErrors)
	if p.measure != ContributionDuration && p.measure != ContributionSlow && !p.additive {
		return p, fmt.Errorf("%w: unknown measure %q", ErrSpansCompareInput, q.Measure)
	}
	var err error
	if p.comparePlan, err = buildComparePlan(c, hasOpGroup, weighted, memSetting); err != nil {
		return p, err
	}
	if p.population() == "success" {
		p.where = append(p.where, "status_code != 'error'")
	}
	// Boş değer bir değerdir; gruplanmayan kolon NULL'a dönmesin. toString()
	// anahtardan sökülmesin: parça grouping(toString(kolon))u bulamaz (kod 36).
	p.settings += ", group_by_use_nulls = 0, force_grouping_standard_compatibility = 1, optimize_injective_functions_in_group_by = 0"
	for _, k := range contributionDims(hasOpGroup) {
		expr, args := groupKeyExpr(k, hasOpGroup)
		p.all = append(p.all, contributionDim{k, expr, args})
	}
	return p, nil
}

func (p contributionPlan) population() string {
	if p.weighted || p.additive { // sayımda hatalılar da sayılır
		return "all"
	}
	return "success"
}

// thresholdSQL — SAF: A'nın p95'i (ns) ve kayıt sayısı.
func (p contributionPlan) thresholdSQL() (string, []any) {
	quant := "quantileTDigestIf(0.95)(duration, in_a)"
	if p.weighted {
		quant = "quantileTDigestWeightedIf(0.95)(duration, " + rawWeightUInt + ", in_a)"
	}
	return fmt.Sprintf(`
		WITH %s
		SELECT toFloat64(%s), countIf(in_a)
		FROM spans
		WHERE %s
		LIMIT 1
		%s`, strings.Join(p.with, ", "), quant, strings.Join(p.where, " AND "), p.settings),
		append(append([]any(nil), p.withArgs...), p.args...)
}

// Taraf başına kolonlar: n saklanan satır, m ölçü toplamı, (ağırlıkta) w istek
// ağırlığı ve q kareler toplamı.
func (p contributionPlan) contribMeasures() []string {
	if p.weighted {
		return []string{"n", "m", "w", "q"}
	}
	return []string{"n", "m"}
}

func (p contributionPlan) sumExpr(m, side string) string {
	if m != "m" {
		return p.measureExpr(m, side)
	}
	switch p.measure {
	case ContributionDuration:
		return p.measureExpr("t", side)
	case ContributionErrors:
		return p.measureExpr("e", side)
	case ContributionCount:
		if p.weighted {
			return p.measureExpr("w", side)
		}
		return p.measureExpr("n", side)
	}
	cond := "in_" + side + " AND duration > " + strconv.FormatFloat(p.threshold, 'f', -1, 64)
	if p.weighted {
		return "sumIf(" + rawWeight + ", " + cond + ")"
	}
	return "countIf(" + cond + ")"
}

func (p contributionPlan) contribCols() []string {
	var out []string
	for _, s := range p.sides {
		for _, m := range p.contribMeasures() {
			out = append(out, m+"_"+s)
		}
	}
	return out
}

// sql — SAF: verilen boyutlar tek taramada (tek boyutta düz GROUP BY).
func (p contributionPlan) sql(dims []int) (string, []any) {
	with, args := append([]string(nil), p.with...), append([]any(nil), p.withArgs...)
	names, sets, groupings := make([]string, len(dims)), make([]string, len(dims)), make([]string, len(dims))
	for i, d := range dims {
		names[i] = fmt.Sprintf("d%d", d)
		sets[i] = "(" + names[i] + ")"
		groupings[i] = "grouping(" + names[i] + ")"
		with = append(with, p.all[d].expr+" AS "+names[i])
		args = append(args, p.all[d].args...)
	}
	args = append(args, p.args...)
	inner := make([]string, 0, 12)
	var outer, totals []string
	for _, s := range p.sides {
		for _, m := range p.contribMeasures() {
			c := m + "_" + s
			inner = append(inner, p.sumExpr(m, s)+" AS "+c)
			totals = append(totals, "sum("+c+") OVER (PARTITION BY dim) AS s_"+c)
			outer = append(outer, "toFloat64("+c+"), toFloat64(s_"+c+")")
		}
	}
	// at: satırın ait olduğu boyut (0'dan); grouping() = 0 → bu kümede gruplandı.
	head := fmt.Sprintf("toUInt8(%d) AS dim, %s AS v", dims[0], names[0])
	group := names[0]
	if len(dims) > 1 {
		idx := make([]string, len(dims))
		for i, d := range dims {
			idx[i] = strconv.Itoa(d)
		}
		head = fmt.Sprintf("indexOf([%s], 0) AS at, toUInt8([%s][at]) AS dim, [%s][at] AS v",
			strings.Join(groupings, ", "), strings.Join(idx, ", "), strings.Join(names, ", "))
		group = "GROUPING SETS (" + strings.Join(sets, ", ") + ")"
	}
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
	low, common := fmt.Sprintf("%s < %d", eff("a"), spansCompareMinSamples), "toUInt64(0)"
	rank := "if(s_m_a = 0, 0, m_a / s_m_a) - " + cnt + "a / s_" + cnt + "a"
	if p.diff {
		low = fmt.Sprintf("greatest(%s, %s) < %d", eff("a"), eff("b"), spansCompareMinSamples)
		common = "countIf(n_a > 0 AND n_b > 0) OVER (PARTITION BY dim)"
		part := func(s string) string {
			return "if(s_" + cnt + s + " = 0, 0, (m_" + s + " - " + cnt + s + " * (s_m_a / s_" + cnt + "a)) / s_" + cnt + s + ")"
		}
		rank = "abs(" + part("b") + " - " + part("a") + ")"
		if p.additive {
			rank = "abs(toFloat64(m_b) - toFloat64(m_a))"
		}
	}
	return fmt.Sprintf(`
		SELECT dim, v, toUInt8(low), total_groups, common, %s
		FROM (
			SELECT *, %s AS low, %s AS r
			FROM (
				SELECT *, count() OVER (PARTITION BY dim) AS total_groups, %s AS common, %s
				FROM (
					WITH %s
					SELECT %s, %s
					FROM spans
					WHERE %s
					GROUP BY %s
				)
			)
		)
		ORDER BY dim, low, r DESC, v
		LIMIT %d BY dim
		LIMIT %d
		%s`,
		strings.Join(outer, ", "), low, rank, common, strings.Join(totals, ", "),
		strings.Join(with, ", "), head, strings.Join(inner, ", "), strings.Join(p.where, " AND "), group,
		contributionTop, contributionTop*len(dims), p.settings), args
}

// ── Hesap ────────────────────────────────────────────────────────────────────

type contributionRaw struct {
	dim            int
	value          string
	low            bool
	groups, common uint64
	sums, totals   map[string]float64
}

// scale — ölçü toplamının birimi: süre ns → ms, pay olduğu gibi.
func (p contributionPlan) scale() float64 {
	if p.measure == ContributionDuration {
		return 1e6
	}
	return 1
}

func (p contributionPlan) side(sums, totals map[string]float64, s string) *SpansContributionSide {
	n, w := sums["n_"+s], sums["n_"+s]
	eff, total := n, totals["n_"+s]
	if p.weighted {
		w, total = sums["w_"+s], totals["w_"+s]
		if q := sums["q_"+s]; q > 0 {
			eff = w * w / q
		}
	}
	if n <= 0 || w <= 0 || total <= 0 {
		return nil
	}
	value := sums["m_"+s] / w / p.scale()
	if p.additive {
		value = sums["m_"+s]
	}
	return &SpansContributionSide{Count: w, Effective: eff, Share: w / total, Value: finite(value)}
}

// contribution — SAF: toplamlardan katkı. Doğrusaldır, bu yüzden "Diğer" için
// toplamdan çıkarılmış değerlerle de aynı formüldür.
func (p contributionPlan) contribution(sums, totals map[string]float64) float64 {
	if p.additive {
		return sums["m_b"] - sums["m_a"]
	}
	w := "n_"
	if p.weighted {
		w = "w_"
	}
	if !p.diff {
		slow := 0.0
		if totals["m_a"] > 0 {
			slow = sums["m_a"] / totals["m_a"]
		}
		return slow - sums[w+"a"]/totals[w+"a"]
	}
	xa := totals["m_a"] / totals[w+"a"]
	part := func(s string) float64 { return (sums["m_"+s] - sums[w+s]*xa) / totals[w+s] }
	return (part("b") - part("a")) / p.scale()
}

func (p contributionPlan) slowShare(sums, totals map[string]float64) *float64 {
	if p.diff || totals["m_a"] <= 0 {
		return nil
	}
	return finite(math.Max(0, sums["m_a"]) / totals["m_a"])
}

func (p contributionPlan) assemble(res SpansContributionResult, raw []contributionRaw) SpansContributionResult {
	res.Mode, res.Measure, res.Population = ContributionConcentration, p.measure, p.population()
	if p.diff {
		res.Mode = ContributionDiff
	}
	if p.measure == ContributionSlow && p.threshold > 0 {
		res.ThresholdMs = finite(p.threshold / 1e6)
	}
	res.Dims = []SpansContributionDim{}
	if len(raw) == 0 {
		return res
	}
	totals := raw[0].totals
	a, b := p.side(totals, totals, "a"), (*SpansContributionSide)(nil)
	if a == nil && p.additive { // öncesinde hiç istek yok: sıfırdan artış
		a = &SpansContributionSide{Value: new(float64)}
	}
	if a != nil {
		res.A = *a
	}
	if p.diff {
		if b = p.side(totals, totals, "b"); b == nil && p.additive {
			b = &SpansContributionSide{Value: new(float64)}
		}
		if b != nil {
			res.B = b
		} else {
			res.B = &SpansContributionSide{}
		}
	}
	if a == nil || (p.diff && b == nil) { // bir taraf boş: ayrılacak fark yok
		return res
	}
	if p.diff && a.Value != nil && b.Value != nil {
		res.Difference = finite(*b.Value - *a.Value)
	}
	for i, d := range p.all {
		dim := SpansContributionDim{Key: d.key, Rows: []SpansContributionRow{}}
		rest := map[string]float64{}
		for _, r := range raw {
			if r.dim != i {
				continue
			}
			if dim.Groups == 0 {
				dim.Groups, dim.Common = r.groups, r.common
				for k, v := range r.totals {
					rest[k] = v
				}
			}
			if r.low {
				continue // Diğer'e gider
			}
			for k, v := range r.sums {
				rest[k] -= v
			}
			row := SpansContributionRow{
				Value: r.value, A: p.side(r.sums, r.totals, "a"), Contribution: p.contribution(r.sums, r.totals),
				SlowShare: p.slowShare(r.sums, r.totals),
			}
			if p.diff {
				row.B = p.side(r.sums, r.totals, "b")
			}
			if !p.additive && row.A != nil && row.B != nil && row.A.Value != nil && row.B.Value != nil {
				row.Own = finite(row.B.Share * (*row.B.Value - *row.A.Value))
				row.Mix = finite((row.B.Share - row.A.Share) * (*row.A.Value - *a.Value))
			}
			dim.Rows = append(dim.Rows, row)
		}
		if n := uint64(len(dim.Rows)); dim.Groups > n {
			dim.Others = &SpansContributionOthers{Groups: dim.Groups - n, Contribution: p.contribution(rest, totals), SlowShare: p.slowShare(rest, totals)}
		}
		res.Dims = append(res.Dims, dim)
	}
	return res
}

// ── Okuma ────────────────────────────────────────────────────────────────────

type contributionReader func(ctx context.Context, dims []int) ([]contributionRaw, error)

func (s *Store) contributionRead(p contributionPlan) contributionReader {
	return func(ctx context.Context, dims []int) ([]contributionRaw, error) {
		sql, args := p.sql(dims)
		rows, err := s.telemetryReadConn().Query(ctx, sql, args...)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		cols := p.contribCols()
		var out []contributionRaw
		for rows.Next() {
			r := contributionRaw{sums: map[string]float64{}, totals: map[string]float64{}}
			var dim, low uint8
			vals := make([]float64, 2*len(cols))
			dest := []any{&dim, &r.value, &low, &r.groups, &r.common}
			for i := range vals {
				dest = append(dest, &vals[i])
			}
			if err := rows.Scan(dest...); err != nil {
				return nil, err
			}
			if int(dim) >= len(p.all) {
				return nil, fmt.Errorf("spans contribution: unknown dimension %d", dim)
			}
			r.dim, r.low = int(dim), low == 1
			for i, c := range cols {
				r.sums[c], r.totals[c] = vals[2*i], vals[2*i+1]
			}
			out = append(out, r)
		}
		return out, rows.Err()
	}
}

// groupingSetsRefused — sunucu biçimi reddetti ve beş sorgu çalıştı: sonraki
// istekler aynı reddi beklemez. Süreç ömürlüdür.
var groupingSetsRefused atomic.Bool

// fallbackWorthy — yalnız sunucunun sorguyu REDDETMESİ. Bellek ve süre sınırı
// beş kat okumayla geçmez; bağlantı hatası biçimle ilgili değildir.
func fallbackWorthy(ctx context.Context, err error) bool {
	var ex *clickhouse.Exception
	if ctx.Err() != nil || !errors.As(err, &ex) {
		return false
	}
	switch ex.Code {
	case 241, 159, 160, 394: // bellek, süre, tahmini süre, iptal
		return false
	}
	return true
}

// readContribution — tek tarama; reddedilirse boyut başına bir sorgu. Birinin
// hatası bütün okumanın hatasıdır (yarım liste yok).
func readContribution(ctx context.Context, n int, read contributionReader, refused *atomic.Bool) ([]contributionRaw, error) {
	dims := make([]int, n)
	for i := range dims {
		dims[i] = i
	}
	known := refused.Load()
	if !known {
		out, err := read(ctx, dims)
		if err == nil || !fallbackWorthy(ctx, err) {
			return out, err
		}
		log.Printf("[explore] contribution: GROUPING SETS reddedildi, boyut başına sorgu: %v", err)
	}
	ctx, cancel := context.WithTimeout(ctx, contributionFallbackT)
	defer cancel()
	eg, ectx := errgroup.WithContext(ctx)
	eg.SetLimit(contributionParallel)
	parts := make([][]contributionRaw, n)
	for i := range dims {
		eg.Go(func() (err error) {
			parts[i], err = read(ectx, []int{i})
			return err
		})
	}
	if err := eg.Wait(); err != nil {
		return nil, err
	}
	refused.Store(true)
	var out []contributionRaw
	for _, p := range parts {
		out = append(out, p...)
	}
	return out, nil
}

// QuerySpansContribution — panelin okuması (dosya başı).
func (s *Store) QuerySpansContribution(ctx context.Context, q SpansContributionQuery) (SpansContributionResult, error) {
	res := SpansContributionResult{Dims: []SpansContributionDim{}, MinSamples: spansCompareMinSamples, Weight: s.SpansCompareWeightInfo(q.ReadFrom())}
	p, err := buildContributionPlan(q, s.hasOpGroupCol, res.Weight.Applied, s.queryMemSetting(spansCompareMemory))
	if err != nil {
		return res, err
	}
	if p.measure == ContributionSlow {
		sql, args := p.thresholdSQL()
		var n uint64
		if err := s.telemetryReadConn().QueryRow(ctx, sql, args...).Scan(&p.threshold, &n); err != nil {
			return res, fmt.Errorf("spans contribution (threshold): %w", err)
		}
		if n == 0 { // A boş: eşik yok, ayrılacak fark da yok
			p.threshold = 0
			if !p.diff {
				return p.assemble(res, nil), nil
			}
		}
	}
	raw, err := readContribution(ctx, len(p.all), s.contributionRead(p), &groupingSetsRefused)
	if err != nil {
		return res, fmt.Errorf("spans contribution: %w", err)
	}
	return p.assemble(res, raw), nil
}
