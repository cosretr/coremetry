package vmetrics

// latest.go — v0.10.2720: "the current value of every host" as an INSTANT read.
//
// /hosts asked for a range matrix and used only its last point; with thousands
// of pods the body passed promapi.MaxBodyBytes and the page stayed empty. Here
// a series costs one point. An answer that is still too large is asked again in
// disjoint parts of GroupBy[0] (the host label), never otherwise.
//
// The value of a group is the newest one of the window [From, To]:
//
//	last → max by (…) (last_over_time(sel[5m]))
//	sum  → sum by (…) (last_over_time(sel[90s])) or sum by (…) (last_over_time(sel[window]))
//
// Why two arms: a restarted process leaves its old series (another
// service.instance.id) in the window, and a sum over the whole window would
// count both. The short arm holds only what is reporting now; the long arm
// fills the groups that went quiet inside the window.

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/promapi"
)

const (
	latestFreshSum  = 90 // s; one export a minute plus delay
	latestFreshLast = 300
)

// ErrPartial — the backend itself says that a part of its storage did not
// answer. The series that did come are returned with it.
var ErrPartial = errors.New("the metrics backend answered in part")

// LatestQuery — Filter.From..To is the window; Filter.GroupBy[0] is the label an
// oversized answer is split on, so one host is always whole in one part.
type LatestQuery struct {
	Filter chstore.MetricQueryFilter
	// StoppedAt set: only groups (by StoppedBy) without a sample after it.
	StoppedAt time.Time
	StoppedBy []string
}

// LastSeenQuery — the time of the newest sample of any of Names, per group.
type LastSeenQuery struct {
	Names     []string
	GroupBy   []string
	From, To  time.Time
	StoppedAt time.Time // set: only groups without a sample after it
	MaxSeries int
}

// QueryMetricLatest — one point per group (Time = To, NOT the sample's time:
// that is MetricLastSeen). Series AND an error together mean that some hosts
// could not be read; the returned hosts are complete, except after ErrPartial.
func (s *Service) QueryMetricLatest(ctx context.Context, q LatestQuery) ([]chstore.SpanMetricSeries, error) {
	if _, err := buildLatest(q, ""); err != nil {
		return nil, err
	}
	return s.vectorInParts(ctx, q.Filter.GroupBy, q.Filter.MaxSeries, q.Filter.To, func(part string) string {
		expr, _ := buildLatest(q, part) // checked above; part adds one matcher
		return expr
	})
}

// MetricLastSeen — one point per group: Time = the newest sample's own time.
func (s *Service) MetricLastSeen(ctx context.Context, q LastSeenQuery) ([]chstore.SpanMetricSeries, error) {
	if len(q.Names) == 0 {
		return nil, nil
	}
	out, err := s.vectorInParts(ctx, q.GroupBy, q.MaxSeries, q.To, func(part string) string { return buildLastSeen(q, part) })
	for i := range out {
		p := &out[i].Points[0]
		p.Time = unixSec(p.Value).UnixNano()
	}
	return out, err
}

func windowSec(from, to time.Time) int { return max(int(to.Sub(from)/time.Second), 1) }

func overWindow(rollup, sel string, sec int) string {
	return rollup + "(" + sel + "[" + strconv.Itoa(sec) + "s])"
}

func atOrBefore(expr string, t time.Time) string { return expr + " <= " + promTime(t) }

// buildLatest — SAF. part: extra matcher of a split ("" = whole).
func buildLatest(q LatestQuery, part string) (string, error) {
	f := q.Filter
	name := strings.TrimSpace(f.Name)
	if name == "" {
		return "", fmt.Errorf("metric name required")
	}
	agg, err := promAggregator(f.Aggregation)
	if err != nil {
		return "", err
	}
	if agg.Quantile > 0 || agg.Rollup != "" && agg.Rollup != rollupLast {
		return "", fmt.Errorf("latest value of %q is %w", f.Aggregation, ErrUnsupported)
	}
	extra, err := selectorMatchers(f)
	if err != nil {
		return "", err
	}
	if part != "" {
		extra = append(extra, part)
	}
	sel := promSelector(plainNameCandidates(name), extra)
	labels := groupByLabels(f.GroupBy)
	fresh := latestFreshSum
	if agg.Rollup == rollupLast {
		fresh = latestFreshLast
	}
	window := windowSec(f.From, f.To)
	arm := func(sec int) string { return aggregateExpr(agg.Op, labels, overWindow(rollupLast, sel, sec)) }
	expr := arm(window)
	if window > fresh && q.StoppedAt.IsZero() { // a stopped group has nothing in the short arm
		expr = arm(fresh) + " or " + expr
	}
	if !q.StoppedAt.IsZero() {
		by := groupByLabels(q.StoppedBy)
		expr = "(" + expr + ") and on (" + strings.Join(by, ", ") + ") (" +
			atOrBefore(aggregateExpr("max", by, overWindow("tlast_over_time", sel, window)), q.StoppedAt) + ")"
	}
	return expr, nil
}

// buildLastSeen — SAF.
func buildLastSeen(q LastSeenQuery, part string) string {
	var cands []string
	for _, n := range q.Names {
		cands = append(cands, plainNameCandidates(n)...)
	}
	var extra []string
	if part != "" {
		extra = []string{part}
	}
	expr := aggregateExpr("max", groupByLabels(q.GroupBy), overWindow("tlast_over_time", promSelector(cands, extra), windowSec(q.From, q.To)))
	if !q.StoppedAt.IsZero() {
		expr = atOrBefore(expr, q.StoppedAt)
	}
	return expr
}

// splitEnds — last characters of a host name. A pod name ends in Kubernetes'
// random suffix (bcdfghjklmnpqrstvwxz2456789), so the parts come out about even;
// digits and everything else are the fourth part.
var splitEnds = []string{"bcdfghj", "klmnpqr", "stvwxzaeiouy"}

// Numbered names (web-0417, container ids) all fall into the fourth part, so a part
// that is still too large is split once more, by the character before the last.
var splitEndsAgain = []string{"012bcdfgh", "3456jklmn", "789pqrstv"}

const splitDepth = 2

// splitMatchers — SAF: matchers that are disjoint and together match every
// value, the empty one too. before = how many characters follow the one split on.
func splitMatchers(label string, before int) []string {
	sets := splitEnds
	if before > 0 {
		sets = splitEndsAgain
	}
	tail := strings.Repeat(".", before)
	out := make([]string, 0, len(sets)+1)
	for _, set := range sets {
		out = append(out, label+"=~"+quotePromString(".*["+set+"]"+tail))
	}
	return append(out, label+"!~"+quotePromString(".*["+strings.Join(sets, "")+"]"+tail))
}

func (s *Service) vectorInParts(ctx context.Context, groupBy []string, maxSeries int, at time.Time, expr func(part string) string) ([]chstore.SpanMetricSeries, error) {
	cfg, err := s.ready()
	if err != nil {
		return nil, err
	}
	labels := groupByLabels(groupBy)
	var read func(part string, depth int) ([]chstore.SpanMetricSeries, error)
	read = func(part string, depth int) ([]chstore.SpanMetricSeries, error) {
		out, err := s.vectorWhole(ctx, cfg, expr(part), groupBy, maxSeries, at)
		if !errors.Is(err, promapi.ErrTooLarge) || len(labels) == 0 || depth == splitDepth {
			return out, err
		}
		var first error
		for _, m := range splitMatchers(labels[0], depth) {
			if part != "" {
				m = part + ", " + m
			}
			rows, err := read(m, depth+1)
			if err != nil && first == nil {
				first = err
			}
			out = append(out, rows...)
			if ctx.Err() != nil {
				break // the parts left were not read: first says so
			}
		}
		return out, first
	}
	return read("", 0)
}

// vectorWhole — one instant query, complete or an error: a set cut at the series
// limit could hold half of a host's parts.
func (s *Service) vectorWhole(ctx context.Context, cfg Settings, q string, groupBy []string, maxSeries int, at time.Time) ([]chstore.SpanMetricSeries, error) {
	recordQuery(ctx, q)
	req := s.requestCtx(ctx, "/api/v1/query", url.Values{"query": {q}, "time": {promTime(at)}}, cfg)
	req.MaxSeries = maxSeries
	res, err := promapi.QuerySeriesMeta(ctx, req)
	if err != nil {
		return nil, err
	}
	recordResult(ctx, ResultRecord{Kind: ResultInstant, Query: q, Total: res.Total, Truncated: res.Truncated, Partial: res.IsPartial})
	if res.Truncated {
		return nil, promapi.TooManySeries(req.Label, max(maxSeries, promapi.MaxSeriesParsed))
	}
	out := make([]chstore.SpanMetricSeries, 0, len(res.Series))
	for _, sr := range res.Series {
		if _, v, ok := promapi.Sample(sr.Value); ok { // non-finite: no reading
			out = append(out, chstore.SpanMetricSeries{GroupKey: seriesGroupKey(groupBy, sr.Metric),
				Points: []chstore.SpanMetricPoint{{Time: at.UnixNano(), Value: v}}})
		}
	}
	if res.IsPartial {
		return out, fmt.Errorf("%s: %w", req.Label, ErrPartial)
	}
	return out, nil
}
