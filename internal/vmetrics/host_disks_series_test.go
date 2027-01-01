package vmetrics

import (
	"testing"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// Yalnız iki ölçüsü de olan anlar; eksik an sıfır ya da %100 değildir.
func TestDiskUsedPct(t *testing.T) {
	p := func(t int64, v float64) chstore.SpanMetricPoint { return chstore.SpanMetricPoint{Time: t, Value: v} }
	got := diskUsedPct([]chstore.SpanMetricSeries{
		{GroupKey: []string{"used"}, Points: []chstore.SpanMetricPoint{p(1, 75), p(2, 80), p(3, 0)}},
		{GroupKey: []string{"free"}, Points: []chstore.SpanMetricPoint{p(1, 25), p(3, 0), p(4, 10)}},
		{GroupKey: nil, Points: []chstore.SpanMetricPoint{p(2, 5)}},
	})
	if len(got) != 1 || got[0].Time != 1 || got[0].Value != 75 {
		t.Errorf("%+v", got)
	}
}
