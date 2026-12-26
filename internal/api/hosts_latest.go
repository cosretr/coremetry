package api

// hosts_latest.go — v0.10.2720: seam's optional "current value" capability.
// Only VictoriaMetrics has it; ClickHouse answers /hosts with its own SQL.

import (
	"context"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/vmetrics"
)

// hostsLatestSeriesCap — series of one instant answer. A series is one point
// here, so the 8 MiB body limit is normally met first; past either limit the
// read is split by host, never cut (vmetrics/latest.go).
const hostsLatestSeriesCap = 60_000

type latestSource interface {
	// Series together with an error: some hosts are missing, the others whole.
	QueryMetricLatest(ctx context.Context, q vmetrics.LatestQuery) ([]chstore.SpanMetricSeries, error)
	MetricLastSeen(ctx context.Context, q vmetrics.LastSeenQuery) ([]chstore.SpanMetricSeries, error)
}

var _ latestSource = vmMetricSource{}

func (v vmMetricSource) QueryMetricLatest(ctx context.Context, q vmetrics.LatestQuery) ([]chstore.SpanMetricSeries, error) {
	q.Filter = v.excluded(q.Filter)
	out, err := v.svc.QueryMetricLatest(ctx, q)
	return out, upstream(err)
}

// MetricLastSeen — route exclusions do not apply: it only says when a host was
// last heard from.
func (v vmMetricSource) MetricLastSeen(ctx context.Context, q vmetrics.LastSeenQuery) ([]chstore.SpanMetricSeries, error) {
	out, err := v.svc.MetricLastSeen(ctx, q)
	return out, upstream(err)
}
