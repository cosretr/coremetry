package mcptools

// trace_read.go — 2026-12-17 (prod AI export 12-16): the trace page and ✨
// Explain read a trace Tempo first, ClickHouse second (api/trace_resolve.go),
// while every chat tool read ClickHouse only. A trace that sampling left out
// of ClickHouse was explained on screen and, in the same minute, "does not
// exist" in chat. All trace reads by id in this package go through readTrace;
// TestTraceReadsShareOneResolver guards it.

import (
	"context"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// TraceReader — the api's shared resolver (resolveTraceReadNear: Tempo →
// ClickHouse, single flight + 60 s memo). source is "tempo" | "clickhouse".
// The slice is the caller's own; attribute maps are shared and read-only.
type TraceReader func(ctx context.Context, traceID string) (spans []chstore.SpanRow, source string, err error)

const (
	traceReadCH    = "clickhouse"
	traceReadTempo = "tempo"
	// traceSpanWindowTimeout bounds the fallback below: a trace nobody has
	// must not hold the log pivot for the full span-store budget.
	traceSpanWindowTimeout = 5 * time.Second
)

// readTrace — d.ReadTrace, or the ClickHouse store when no resolver is wired.
func (d Deps) readTrace(ctx context.Context, id string) ([]chstore.SpanRow, string, error) {
	if d.ReadTrace != nil {
		return d.ReadTrace(ctx, id)
	}
	spans, err := d.Store.GetTrace(ctx, id)
	return spans, traceReadCH, err
}

// traceSpanWindow — the trace's own time taken from its spans, for a trace the
// ClickHouse summary does not know (Tempo only). ok=false: not readable.
func (d Deps) traceSpanWindow(ctx context.Context, id string) (lo, hi time.Time, ok bool) {
	if d.ReadTrace == nil {
		return lo, hi, false
	}
	c, cancel := context.WithTimeout(ctx, traceSpanWindowTimeout)
	defer cancel()
	spans, _, err := d.ReadTrace(c, id)
	if err != nil || len(spans) == 0 {
		return lo, hi, false
	}
	from, to := spans[0].StartTime, spans[0].EndTime
	for _, s := range spans[1:] {
		from, to = min(from, s.StartTime), max(to, s.EndTime)
	}
	return time.Unix(0, from), time.Unix(0, to), true
}

// traceWhereStore — trace_where's reader: trace by id through readTrace,
// the windowed search from the store.
type traceWhereStore struct{ d Deps }

func (s traceWhereStore) GetTrace(ctx context.Context, id string) ([]chstore.SpanRow, error) {
	spans, _, err := s.d.readTrace(ctx, id)
	return spans, err
}

func (s traceWhereStore) TraceWhere(ctx context.Context, q chstore.WhereQuery) (chstore.WhereResult, error) {
	return s.d.Store.TraceWhere(ctx, q)
}
