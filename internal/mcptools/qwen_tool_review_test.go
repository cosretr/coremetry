package mcptools

// Araç incelemesinin (2027-01-01) yanlış bilgi veren sonuçları.

import (
	"strings"
	"testing"

	"github.com/cilcenk/coremetry/internal/chstore"
)

func TestCorrelatedChangeRowsInPercent(t *testing.T) {
	in := []chstore.ChangedService{
		{Service: "a", Direction: chstore.ChangeWorse, BaselineErr: 0.05, CurrentErr: 0.0488123, RateDeltaPct: 80, P99DeltaPct: -33},
		{Service: "b", Direction: chstore.ChangeWorse, BaselineErr: 0.01, CurrentErr: 0.2},
		{Service: "c", Direction: chstore.ChangeBetter},
	}
	out := correlatedChangeRows(in, 2)
	if len(out) != 2 || out[0].CurrentErrorPct != 4.88 || out[0].Direction != "traffic_up" || out[1].Direction != chstore.ChangeWorse || out[1].CurrentErrorPct != 20 {
		t.Fatalf("%+v", out)
	}
}

func TestDeployDiffNeedsTwoSides(t *testing.T) {
	side := func(n uint64, e float64) chstore.DeployImpactStats {
		return chstore.DeployImpactStats{Count: n, ErrorRate: e}
	}
	out := deployDiffPayload(&chstore.DeployImpact{Before: side(0, 0), After: side(500, 0.0226), ErrorRateDeltaPct: 2.26})
	im := out["impact"].(map[string]any)
	if out["insufficient_baseline"] != true || im["error_rate_delta_points"] != nil || im["p99_delta_pct"] != nil {
		t.Errorf("öncesi boşken fark yazıldı: %+v", out)
	}
	out = deployDiffPayload(&chstore.DeployImpact{Before: side(400, 0.01), After: side(500, 0.02), ErrorRateDeltaPct: 1})
	im = out["impact"].(map[string]any)
	if out["insufficient_baseline"] != nil || im["error_rate_delta_points"] != 1.0 || im["after"].(map[string]any)["error_rate_pct"] != 2.0 {
		t.Errorf("%+v", out)
	}
}

func TestNoBaselineIsNotNewEdge(t *testing.T) {
	edge := func(cur, ref float64) dpEdge { return dpEdge{m: dpMeasure{Source: "vm", CurVol: cur, RefVol: ref}} }
	all := []dpEdge{edge(5, 0), edge(7, 0)}
	judgeAll(all, 3600)
	for _, e := range all {
		if len(e.Signals) != 1 || e.Signals[0] != "no_baseline" {
			t.Errorf("kıyas verisi yokken: %v", e.Signals)
		}
	}
	mixed := []dpEdge{edge(5, 0), edge(7, 7)}
	judgeAll(mixed, 3600)
	if mixed[0].Signals[0] != "new_edge" {
		t.Errorf("gerçekten yeni kenar: %v", mixed[0].Signals)
	}
	if dpNoBaseline(nil) {
		t.Error("kenar yokken no_baseline")
	}
}

func TestOpHealthFromOperations(t *testing.T) {
	ops := []chstore.OperationSummary{{Name: "x.A", SpanCount: 100, ErrorRate: 1, P99Ms: 900}, {Name: "x.B", SpanCount: 788, ErrorCount: 116, ErrorRate: 14.7, P99Ms: 300}}
	rows, cut := opHealthFromOperations(ops, "calls", 1, 60)
	if !cut || len(rows) != 1 || rows[0].Path != "x.B" || rows[0].Errors != 116 {
		t.Fatalf("%+v %v", rows, cut)
	}
	if rows, _ = opHealthFromOperations(ops, "p99", 5, 60); rows[0].Path != "x.A" {
		t.Errorf("p99 sırası: %+v", rows)
	}
}

func TestSpanPivotMetrics(t *testing.T) {
	pts := []chstore.SpanMetricPoint{{Time: 100, Value: 10}, {Time: 200, Value: 20}, {Time: 300, Value: 90.123456}, {Time: 400, Value: 30}}
	m := spanPivotMetrics([]chstore.SpanMetricSeries{{GroupKey: []string{"error_rate"}, Points: pts}}, 350)[0]
	if m.Unit != "percent" || *m.At != 90.12 || *m.Before != 15 || *m.After != 30 || len(m.Points) != 4 {
		t.Fatalf("%+v", m)
	}
	if e := spanPivotMetrics([]chstore.SpanMetricSeries{{GroupKey: []string{"p99"}}}, 1)[0]; e.At != nil || e.Before != nil || e.Unit != "ms" {
		t.Errorf("boş seri: %+v", e)
	}
}

func TestSummarizeSeries(t *testing.T) {
	id := func(v float64) float64 { return v }
	if s := summarizeSeries([]float64{2, 1, 3}, "cores", id); s.Min != 1 || s.Max != 3 || s.Avg != 2 || s.Last != 3 {
		t.Errorf("%+v", s)
	}
	if summarizeSeries(nil, "cores", id) != nil {
		t.Error("nokta yokken sıfır yazıldı")
	}
}

func containsAll(s string, subs ...string) bool {
	for _, x := range subs {
		if !strings.Contains(s, x) {
			return false
		}
	}
	return true
}

func TestLogPatternsNote(t *testing.T) {
	if n := logPatternsNote(3600, 1800, 0); !containsAll(n, "not the requested 3600", "No NEW or SPIKING") {
		t.Error(n)
	}
	if n := logPatternsNote(1800, 1800, 2); containsAll(n, "requested") || containsAll(n, "No NEW") {
		t.Error(n)
	}
}

func TestGuideLogQuestions(t *testing.T) {
	for q, want := range map[string]string{
		"Loglara nereden bakarım?": "logs_search", "log arama nasıl yapılır": "logs_search", "logları nasıl ararım": "logs_search",
		"bu trace'in loglarını nasıl görürüm": "trace_logs",
	} {
		if got := matchGuideTopicsIn(productGuide, q); len(got) == 0 || got[0].ID != want {
			t.Errorf("%q: %v", q, got)
		}
	}
}
