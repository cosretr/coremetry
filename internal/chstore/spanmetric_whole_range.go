package chstore

// spanmetric_whole_range.go — bütün aralığın değeri (explore-ab S4, bulgu Y2).
//
// Klasik Explore tablosunun "Ort" ve "Δ %" sütunları zaman dilimi p95'lerinin
// AĞIRLIKSIZ ortalamasıydı: 8 sakin ve 4 yoğun dilimde 116 ms yazarken bütün
// aralığın p95'i 290 ms. Ortalamaların ortalaması istemcide düzeltilemez;
// değer burada, aynı kaynaktan zaman kovası olmadan okunur.
//
// Yalnız istenince (?window=1) ve en az ek okumayla:
//   - iki aşamalı ilk-N: grup değeri 1. aşamanın ölçütüdür, ek okuma YOK;
//   - toplanabilir ölçülerde noktalardan çıkar, ek okuma yok;
//   - kalan (bölünmemiş ya da "Diğer" p95 / ortalama / oran): kovasız tek okuma.
//
// İlk-N ayarı kapalıyken (bugünkü alan bazlı yol) bölünmüş serilerde değer
// yoktur: alan boş kalır, uydurulmaz.

import (
	"context"
	"fmt"
	"log"
	"math"
	"strings"
)

// windowFromPoints — SAF: bütün aralığın değeri noktalardan kesin çıkıyorsa.
// step ≤ 0 (bilinmiyor) iken hız ailesi çıkmaz.
func windowFromPoints(agg string, pts []SpanMetricPoint, step, windowSec int) (*float64, bool) {
	if len(pts) == 0 {
		return nil, false
	}
	var sum float64
	lo, hi := math.Inf(1), math.Inf(-1)
	for _, p := range pts {
		sum += p.Value
		lo, hi = math.Min(lo, p.Value), math.Max(hi, p.Value)
	}
	switch strings.ToLower(agg) {
	case "", "count", "errors", "sum":
		return finite(sum), true
	case "rate", "per_min":
		if step <= 0 || windowSec <= 0 {
			return nil, false
		}
		return finite(sum * float64(step) / float64(windowSec)), true
	}
	return nil, false
}

// windowSQL — SAF: kovasız okuma. sel "Diğer" katlamasını taşır; nil = katlama yok.
func windowSQL(src spanMetricSource, windowSec int, sel *groupSel, limit int) (string, []any, error) {
	v, err := src.agg(windowSec)
	if err != nil {
		return "", nil, err
	}
	gk, gkArgs := sel.gkExpr(src.gk, src.gkArgs)
	sql := fmt.Sprintf(`
		SELECT %s AS gk, %s AS v
		FROM %s
		WHERE %s
		GROUP BY gk
		LIMIT %d
		SETTINGS max_execution_time = %d`,
		gk, v, src.table, src.whereSQL(), limit, src.maxExec)
	args := make([]any, 0, len(gkArgs)+len(src.args))
	args = append(args, gkArgs...)
	return sql, append(args, src.args...), nil
}

func (s *Store) readWindow(ctx context.Context, src spanMetricSource, windowSec int, sel *groupSel, limit int) (map[string]*float64, error) {
	sql, args, err := windowSQL(src, windowSec, sel, limit)
	if err != nil {
		return nil, err
	}
	rows, err := s.sourceConn(src).Query(ctx, s.sourceSQL(src, sql), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]*float64{}
	for rows.Next() {
		var gk []string
		var v *float64
		if err := rows.Scan(&gk, &v); err != nil {
			return nil, err
		}
		if v != nil {
			v = finite(*v)
		}
		out[seriesMapKey(gk)] = v
	}
	return out, rows.Err()
}

// logWindowErr — değer süs değil ama serinin kendisi de değil: okuma düşerse
// grafik boşalmaz, alan boş kalır ve log söyler.
func logWindowErr(ctx context.Context, err error) {
	if err != nil && ctx.Err() == nil {
		log.Printf("[spanmetric] bütün aralık değeri okunamadı, alan boş: %v", err)
	}
}

// fillTopNWindow — iki aşamalı yol: grup değeri 1. aşamadan, Diğer noktalardan
// ya da tek okumadan.
func (s *Store) fillTopNWindow(ctx context.Context, f SpanMetricFilter, src spanMetricSource, ranked []rankRow, sel *groupSel, res *SpanMetricTopN) {
	byKey := make(map[string]*float64, len(ranked))
	calls := make(map[string]uint64, len(ranked))
	for _, r := range ranked {
		calls[seriesMapKey(r.Key)] = r.Calls
		if r.Rank != nil {
			byKey[seriesMapKey(r.Key)] = finite(*r.Rank)
		}
	}
	assignWindow(res.Series, byKey)
	for i := range res.Series {
		res.Series[i].Calls = calls[seriesMapKey(res.Series[i].GroupKey)]
	}
	if len(res.Others) == 0 {
		return
	}
	win := windowSeconds(f.From, f.To, src.step)
	if v, ok := windowFromPoints(f.Aggregation, res.Others, src.step, win); ok {
		res.OthersWindow = v
		return
	}
	m, err := s.readWindow(ctx, src, win, sel, len(sel.keys)+1)
	logWindowErr(ctx, err)
	res.OthersWindow = m[seriesMapKey(nil)]
}

// fillSeriesWindow — QuerySpanMetric'in döndürdüğü seriler: değer aynı kaynak
// sırasıyla okunur. Adım bilinmez (MV yolu kelepçelemez), hız da okunur.
func (s *Store) fillSeriesWindow(ctx context.Context, f SpanMetricFilter, series []SpanMetricSeries) {
	if fillWindowFromPoints(f.Aggregation, series, 0, 0) {
		return
	}
	srcs, err := s.spanMetricSources(ctx, f)
	for _, src := range srcs {
		var m map[string]*float64
		if m, err = s.readWindow(ctx, src, windowSeconds(f.From, f.To, src.step), nil, SpanMetricRowCap); err == nil {
			assignWindow(series, m)
			return
		}
		if ctx.Err() != nil {
			return
		}
	}
	logWindowErr(ctx, err)
}

// fillTierWindow — spanmetrics kademesi (ResolveMetricQuery): serilerle aynı
// tablo ve yüklem, kovasız.
func (s *Store) fillTierWindow(ctx context.Context, q MetricResolveQuery, step int, table, gk string, where []string, args []any, series []SpanMetricSeries) {
	win := windowSeconds(q.From, q.To, step)
	if fillWindowFromPoints(q.Agg, series, step, win) {
		return
	}
	m, err := s.readWindow(ctx, spanMetricSource{
		kind: table, table: table, where: where, args: args, gk: gk,
		agg:     func(st int) (string, error) { return spanmetricStateAgg(q.Agg, st) },
		maxExec: 25, weigh: true, weighFrom: q.From, rollupCon: true,
	}, win, nil, SpanMetricRowCap)
	logWindowErr(ctx, err)
	assignWindow(series, m)
}

// fillWindowFromPoints — bütün seriler noktalardan çıkıyorsa (ya da seri yoksa)
// doldurur.
func fillWindowFromPoints(agg string, series []SpanMetricSeries, step, windowSec int) bool {
	for i := range series {
		v, ok := windowFromPoints(agg, series[i].Points, step, windowSec)
		if !ok {
			return false
		}
		series[i].Window = v
	}
	return true
}

func assignWindow(series []SpanMetricSeries, m map[string]*float64) {
	for i := range series {
		series[i].Window = m[seriesMapKey(series[i].GroupKey)]
	}
}
