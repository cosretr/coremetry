package chstore

// operation_red_series.go — operasyonun / rotanın zaman dilimli RED serisi.
// CoSRE'nin "ne zamandan beri?" cevabı: ön-getirme yalnız iki toplam (pencere
// ve önceki eşit pencere) taşıyordu, başlangıç zamanı bunlardan çıkmaz (prod
// dışa aktarımı 2026-12-16). Aynı MV'ler, aynı süzgeçler; kova büyütmek durum
// BİRLEŞTİRİR, nokta seçmez.

import (
	"context"
	"fmt"
	"time"
)

// opREDSeriesLimit — kova tavanı (çağıran adımı ≤ 56 kovaya göre seçer).
const opREDSeriesLimit = 200

// OpREDPoint — tek dilim.
type OpREDPoint struct {
	Start         time.Time
	Calls, Errors uint64
	P50Ms, P95Ms  float64
	P99Ms         float64
}

// ErrorRate — SAF: 0..1.
func (p OpREDPoint) ErrorRate() float64 {
	return OpRED{Calls: p.Calls, Errors: p.Errors}.ErrorRate()
}

// opREDSeriesQuery — SAF: route boşsa span adı (operation_summary_5m), doluysa
// http_route (spanmetrics_1m; kind yüklemi routeREDQuery ile aynı).
func opREDSeriesQuery(service, name, route string, from, to time.Time, stepS int) (q, mv string, args []any) {
	mv = "operation_summary_5m"
	calls, errs, quant := "span_count_state", "error_count_state", "0.5, 0.95, 0.99"
	where, args := "name = ?", []any{name}
	if route != "" {
		mv = "spanmetrics_1m"
		calls, errs, quant = "calls_state", "error_state", "0.5, 0.9, 0.95, 0.99"
		where, args = "http_route = ? AND kind NOT IN ('client', 'producer')", []any{route}
	}
	if service != "" {
		where += " AND service_name = ?"
		args = append(args, service)
	}
	q = fmt.Sprintf(`SELECT toInt64(toUnixTimestamp(toStartOfInterval(time_bucket, INTERVAL %d SECOND))) AS tb,
	             countMerge(%s), countMerge(%s),
	             arrayMap(x -> toFloat64(x / 1e6), quantilesTDigestMerge(%s)(duration_q_state))
	      FROM %s
	      WHERE %s AND time_bucket >= ? AND time_bucket < ?
	      GROUP BY tb
	      ORDER BY tb
	      LIMIT %d
	      SETTINGS max_execution_time = 5, %s`, stepS, calls, errs, quant, mv, where, opREDSeriesLimit, mvQuantileMemSettings)
	return q, mv, append(args, from, to)
}

// OperationREDSeries — dilim başına RED; boş dilim dönmez. stepS 300'ün katı
// olmalı (operation_summary_5m kovası).
func (s *Store) OperationREDSeries(ctx context.Context, service, name, route string, from, to time.Time, stepS int) ([]OpREDPoint, error) {
	if stepS < 300 || stepS%300 != 0 {
		return nil, fmt.Errorf("operation series: adım %d s 300'ün katı değil", stepS)
	}
	q, mv, args := opREDSeriesQuery(service, name, route, from, to, stepS)
	rows, err := s.conn.Query(ctx, s.weighSQL(q, from, mv), args...)
	if err != nil {
		return nil, fmt.Errorf("operation series (%s): %w", mv, err)
	}
	defer rows.Close()
	var out []OpREDPoint
	for rows.Next() {
		var p OpREDPoint
		var ts int64
		var qs []float64
		if err := rows.Scan(&ts, &p.Calls, &p.Errors, &qs); err != nil {
			return nil, err
		}
		p.Start = time.Unix(ts, 0).UTC()
		if n := len(qs); n >= 3 { // p50 ilk, p95 ve p99 son iki eleman
			p.P50Ms, p.P95Ms, p.P99Ms = safeF(&qs[0]), safeF(&qs[n-2]), safeF(&qs[n-1])
		}
		out = append(out, p)
	}
	return out, rows.Err()
}
