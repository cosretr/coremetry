package chstore

// trace_span.go — 2026-12-31: trace'in TEK span'i ("Kod yeri", api
// code_origin.go). Bütün trace okunmaz: büyük trace'te kısmi okuma aranan span'i
// taşımayabilir. Zaman penceresi TraceWindow'dan (trace_id_ts nokta araması).

import (
	"context"
	"time"
)

const traceSpanSQL = `
		SELECT ` + traceSpanCols + `
		FROM spans
		WHERE trace_id = ? AND span_id = ?
		  AND time >= toDateTime64(?, 9, 'UTC') AND time <= toDateTime64(?, 9, 'UTC')
		LIMIT 1
		SETTINGS max_execution_time = 8`

// GetTraceSpan — span; penceresi bulunamadıysa ya da satır yoksa nil.
func (s *Store) GetTraceSpan(ctx context.Context, traceID, spanID string) (*SpanRow, error) {
	lo, hi, ok := s.TraceWindow(ctx, traceID)
	if !ok {
		return nil, nil
	}
	return s.traceSpanIn(ctx, traceID, spanID, lo, hi)
}

func (s *Store) traceSpanIn(ctx context.Context, traceID, spanID string, lo, hi time.Time) (*SpanRow, error) {
	rows, err := s.telemetryReadConn().Query(ctx, traceSpanSQL, traceID, spanID, chDateTime64Arg(lo), chDateTime64Arg(hi))
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	spans, err := scanSpanRows(rows)
	if err != nil || len(spans) == 0 {
		return nil, err
	}
	return &spans[0], nil
}
