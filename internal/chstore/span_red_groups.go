package chstore

// span_red_groups.go — trace'lerden istek, hata oranı ve p95: toplam çizgi ve
// en büyük ilk-N değerin çizgileri (Metrics › Keşif › Trace'lerden).
//
// YALNIZ hazır özetler okunur (spanmetrics_10s / spanmetrics_1m), ham span
// tablosuna düşülmez: ekran bütün servisleri birden çizer. Özet pencerenin
// başını kapsamıyorsa çizgi verinin başladığı yerden başlar ve Since bunu söyler.
//
// Giriş span'leri (server + consumer): servisin yaptığı çağrılar (DB, dış
// istek) istek sayılmaz (frontend lib/entrySpans.ts ile aynı tanım).
//
// p95 pahalıdır (satır başına digest birleştirir):
//   - toplam p95 yalnız tek serviste hesaplanır;
//   - p95'e göre sıralama en çok çağrı alan REDRankPool değer arasında yapılır.

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	// REDGroupsMax — çizilen değer sayısının üst sınırı.
	REDGroupsMax = 20
	// REDRankPool — p95 sıralamasına giren aday sayısı.
	REDRankPool = 200
)

// spanREDByCol — bölünebilen boyutlar → özet kolonu.
var spanREDByCol = map[string]string{"service": "service_name", "operation": "name", "route": "http_route"}

// SpanREDQuery — bir ekranın sorgusu.
type SpanREDQuery struct {
	Service  string
	By       string // service | operation | route
	Rank     string // rate | error_rate | p95
	From, To time.Time
	Step     int // sn; özetin tabanına yuvarlanır
	Limit    int
}

// Validate — bilinmeyen boyut ya da ölçü sessizce varsayılana dönmez.
func (q SpanREDQuery) Validate() error {
	if _, ok := spanREDByCol[q.By]; !ok {
		return fmt.Errorf("by must be service, operation or route (got %q)", q.By)
	}
	switch q.Rank {
	case "rate", "error_rate", "p95":
	default:
		return fmt.Errorf("rank must be rate, error_rate or p95 (got %q)", q.Rank)
	}
	if !q.To.After(q.From) {
		return fmt.Errorf("to must be after from")
	}
	return nil
}

// SpanREDLine — bir değerin üç çizgisi. Diziler Times ile hizalı; null = o
// adımda istek yok (hız 0'dır, oran ve p95 tanımsızdır).
type SpanREDLine struct {
	Key       string     `json:"key"`
	Calls     uint64     `json:"calls"`
	Rate      []float64  `json:"rate"`
	ErrorRate []*float64 `json:"errorRate"`
	P95Ms     []*float64 `json:"p95Ms,omitempty"`
}

type SpanREDResult struct {
	Tier        string        `json:"tier"`
	StepSeconds int           `json:"stepSeconds"`
	Times       []int64       `json:"times"` // unix ns
	Total       SpanREDLine   `json:"total"`
	Groups      []SpanREDLine `json:"groups"`
	// GroupsTotal — sıralamaya giren değer sayısı (çizilenden çok olabilir).
	GroupsTotal uint64 `json:"groupsTotal"`
	// RankPool — p95 sıralaması bu kadar aday arasında yapıldı (0 = hepsi).
	RankPool int `json:"rankPool,omitempty"`
	// MinCalls — oran ve p95 sıralamasında aranan en az istek.
	MinCalls int `json:"minCalls,omitempty"`
	// Since — özet pencerenin başını kapsamıyorsa verinin başladığı an (unix ns).
	Since int64 `json:"since,omitempty"`
}

// spanREDTier — SAF: adımı bölen en kaba özet; adım tabana yuvarlanır.
func spanREDTier(step int, from, now time.Time) (table, label string, outStep int) {
	if step < minMetricStepSec {
		step = minMetricStepSec
	}
	if step%60 == 0 || now.Sub(from) >= time.Duration(spanmetrics10sSafeAgeSec)*time.Second {
		return "spanmetrics_1m", "1m", (step + 59) / 60 * 60
	}
	return "spanmetrics_10s", "10s", (step + 9) / 10 * 10
}

// spanREDWhere — SAF: pencere, giriş span'leri, servis ve (route'ta) boş değer.
func spanREDWhere(q SpanREDQuery, from, to time.Time) (string, []any) {
	conds := []string{"time_bucket >= ?", "time_bucket < ?", "kind IN ('server', 'consumer')"}
	args := []any{from, to}
	if q.Service != "" {
		conds = append(conds, "service_name = ?")
		args = append(args, q.Service)
	}
	if q.By == "route" {
		conds = append(conds, "http_route != ''")
	}
	return strings.Join(conds, " AND "), args
}

const (
	spanREDCalls  = "countMerge(calls_state)"
	spanREDErrors = "countMerge(error_state)"
	spanREDP95    = "arrayElement(quantilesTDigestMerge(0.5, 0.9, 0.95, 0.99)(duration_q_state), 3) / 1e6"
)

// spanREDRankSQL — SAF: zaman kovasız sıralama okuması. p95 burada
// hesaplanmaz; aday havuzu çağrı sayısına göre seçilir.
func spanREDRankSQL(table, col, where, rank string) string {
	order, having := spanREDCalls+" DESC", ""
	switch rank {
	case "error_rate":
		order = spanREDErrors + " / " + spanREDCalls + " DESC, " + order
		having = "HAVING " + spanREDCalls + " >= ? AND " + spanREDErrors + " > 0"
	case "p95":
		having = "HAVING " + spanREDCalls + " >= ?"
	}
	return fmt.Sprintf(`
		SELECT %s AS k, count() OVER () AS total
		FROM %s
		WHERE %s
		GROUP BY k
		%s
		ORDER BY %s, k
		LIMIT ?
		SETTINGS max_execution_time = 15`, col, table, where, having, order)
}

// spanREDSeriesSQL — SAF: çizgi okuması. key "”" = tek toplam çizgi.
func spanREDSeriesSQL(table, key, where string, step int, withP95 bool) string {
	p95 := "toFloat64(0)"
	if withP95 {
		p95 = "toFloat64(" + spanREDP95 + ")"
	}
	return fmt.Sprintf(`
		SELECT toUnixTimestamp(toStartOfInterval(time_bucket, INTERVAL %d SECOND)) AS bucket,
		       toString(%s) AS k, toUInt64(%s) AS calls, toUInt64(%s) AS errs, %s AS p95
		FROM %s
		WHERE %s
		GROUP BY bucket, k
		SETTINGS max_execution_time = 15`, step, key, spanREDCalls, spanREDErrors, p95, table, where)
}

type spanREDCell struct {
	bucket      int64
	key         string
	calls, errs uint64
	p95         float64
}

// spanREDLines — SAF: hücreler → hizalı çizgiler, `keys` sırasıyla.
func spanREDLines(cells []spanREDCell, keys []string, times []int64, step int, withP95 bool) []SpanREDLine {
	at := make(map[int64]int, len(times))
	for i, t := range times {
		at[t] = i
	}
	out := make([]SpanREDLine, len(keys))
	idx := make(map[string]int, len(keys))
	for i, k := range keys {
		idx[k] = i
		out[i] = SpanREDLine{Key: k, Rate: make([]float64, len(times)), ErrorRate: make([]*float64, len(times))}
		if withP95 {
			out[i].P95Ms = make([]*float64, len(times))
		}
	}
	for _, c := range cells {
		i, ok := idx[c.key]
		j, okT := at[c.bucket*int64(time.Second)]
		if !ok || !okT || c.calls == 0 {
			continue
		}
		l := &out[i]
		l.Calls += c.calls
		l.Rate[j] = float64(c.calls) / float64(step)
		pct := 100 * float64(c.errs) / float64(c.calls)
		l.ErrorRate[j] = &pct
		if p := c.p95; withP95 && !math.IsNaN(p) && !math.IsInf(p, 0) {
			l.P95Ms[j] = &p
		}
	}
	return out
}

func (s *Store) spanREDCells(ctx context.Context, sql string, args []any) ([]spanREDCell, error) {
	rows, err := s.conn.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []spanREDCell
	for rows.Next() {
		var c spanREDCell
		var b uint32
		if err := rows.Scan(&b, &c.key, &c.calls, &c.errs, &c.p95); err != nil {
			return nil, err
		}
		c.bucket = int64(b)
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *Store) spanREDKeys(ctx context.Context, sql string, args []any) (keys []string, total uint64, err error) {
	rows, err := s.conn.Query(ctx, sql, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	for rows.Next() {
		var k string
		if err := rows.Scan(&k, &total); err != nil {
			return nil, 0, err
		}
		keys = append(keys, k)
	}
	return keys, total, rows.Err()
}

// SpanREDGroups — en çok 4 okuma: toplam, sıralama, (p95'te) adayların pencere
// p95'i, seçilenlerin çizgileri. İlk ikisi yan yana.
func (s *Store) SpanREDGroups(ctx context.Context, q SpanREDQuery) (SpanREDResult, error) {
	if err := q.Validate(); err != nil {
		return SpanREDResult{}, err
	}
	if q.Limit <= 0 || q.Limit > REDGroupsMax {
		q.Limit = REDGroupsMax
	}
	step := clampMetricStep(q.Step, q.From, q.To)
	table, label, step := spanREDTier(step, q.From, time.Now())
	// Uçlar adıma iner: yarım kalan son dilim düşük istek gibi çizilmez.
	st := time.Duration(step) * time.Second
	from, to := q.From.UTC().Truncate(st), q.To.UTC().Truncate(st)
	if !to.After(from) {
		to = from.Add(st)
	}
	res := SpanREDResult{Tier: label, StepSeconds: step, Times: []int64{}, Groups: []SpanREDLine{}}
	for t := from; t.Before(to); t = t.Add(st) {
		res.Times = append(res.Times, t.UnixNano())
	}
	if since := s.spanmetricsCoverageStart(ctx); since.After(from) {
		res.Since = since.UnixNano()
	}
	col, src := spanREDByCol[q.By], s.spanmetricsSourceFor(table)
	where, args := spanREDWhere(q, from, to)
	weigh := func(sql string) string { return s.weighSQL(sql, from, table) }

	rankArgs := append([]any{}, args...)
	limit := q.Limit
	if q.Rank != "rate" {
		res.MinCalls = CurrentSpanMetricTopN().MinCalls
		rankArgs = append(rankArgs, uint64(res.MinCalls))
	}
	if q.Rank == "p95" {
		limit = REDRankPool
	}
	rankArgs = append(rankArgs, uint64(limit))

	var wg sync.WaitGroup
	var totalErr, rankErr error
	var totalCells []spanREDCell
	var keys []string
	totalP95 := q.Service != ""
	wg.Add(2)
	go func() {
		defer wg.Done()
		totalWhere, totalArgs := spanREDWhere(SpanREDQuery{Service: q.Service}, from, to)
		totalCells, totalErr = s.spanREDCells(ctx, weigh(spanREDSeriesSQL(src, "''", totalWhere, step, totalP95)), totalArgs)
	}()
	go func() {
		defer wg.Done()
		keys, res.GroupsTotal, rankErr = s.spanREDKeys(ctx, weigh(spanREDRankSQL(src, col, where, q.Rank)), rankArgs)
	}()
	wg.Wait()
	if totalErr != nil {
		return SpanREDResult{}, fmt.Errorf("span red total: %w", totalErr)
	}
	if rankErr != nil {
		return SpanREDResult{}, fmt.Errorf("span red rank: %w", rankErr)
	}
	res.Total = spanREDLines(totalCells, []string{""}, res.Times, step, totalP95)[0]
	if len(keys) == 0 {
		return res, nil
	}
	inWhere, inArgs := where+" AND "+col+" IN (?)", append(append([]any{}, args...), keys)
	if q.Rank == "p95" {
		if res.GroupsTotal > REDRankPool {
			res.RankPool = REDRankPool
		}
		// Bütün pencere tek kova: adım pencerenin kendisinden büyük.
		sql := fmt.Sprintf(`
		SELECT toUInt32(0) AS bucket, toString(%s) AS k, toUInt64(%s) AS calls, toUInt64(%s) AS errs, toFloat64(%s) AS p95
		FROM %s WHERE %s GROUP BY k SETTINGS max_execution_time = 15`, col, spanREDCalls, spanREDErrors, spanREDP95, src, inWhere)
		cells, err := s.spanREDCells(ctx, weigh(sql), inArgs)
		if err != nil {
			return SpanREDResult{}, fmt.Errorf("span red p95 rank: %w", err)
		}
		sort.Slice(cells, func(i, j int) bool {
			if cells[i].p95 != cells[j].p95 {
				return cells[i].p95 > cells[j].p95
			}
			return cells[i].key < cells[j].key
		})
		keys = keys[:0]
		for _, c := range cells[:min(q.Limit, len(cells))] {
			keys = append(keys, c.key)
		}
		inArgs[len(inArgs)-1] = keys
	}
	cells, err := s.spanREDCells(ctx, weigh(spanREDSeriesSQL(src, col, inWhere, step, true)), inArgs)
	if err != nil {
		return SpanREDResult{}, fmt.Errorf("span red groups: %w", err)
	}
	res.Groups = spanREDLines(cells, keys, res.Times, step, true)
	return res, nil
}
