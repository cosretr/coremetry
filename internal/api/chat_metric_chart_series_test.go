package api

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/mcptools"
)

type fakeChartSpans struct{ fail string }

func (f fakeChartSpans) EnvSummaryCovers(context.Context, time.Time) bool { return false }
func (f fakeChartSpans) ServiceErrorBuckets5m(_ context.Context, svc, _ string, from, _ time.Time) ([]chstore.ErrorBucket, error) {
	if svc == f.fail {
		return nil, errors.New("timeout")
	}
	if svc == "silent-api" {
		return nil, nil
	}
	t := from.Unix()
	return []chstore.ErrorBucket{{T: t, Spans: 100, Errors: 1}, {T: t + 300, Spans: 100, Errors: 8}, {T: t + 600, Spans: 100, Errors: 3}}, nil
}
func (f fakeChartSpans) QuerySpanMetric(_ context.Context, q chstore.SpanMetricFilter) ([]chstore.SpanMetricSeries, error) {
	return []chstore.SpanMetricSeries{{Points: []chstore.SpanMetricPoint{{Time: q.From.UnixNano(), Value: 10}, {Time: q.To.UnixNano(), Value: 30}}}}, nil
}

func chartOf(t *testing.T, cp *lfRecorder) *mcptools.EvChartPayload {
	t.Helper()
	var out *mcptools.EvChartPayload
	for _, e := range cp.events {
		if b, ok := e.payload.(mcptools.EvidenceBlock); ok && e.kind == "ev_block" {
			p := b.Payload.(mcptools.EvChartPayload)
			if out != nil {
				t.Fatal("birden çok grafik")
			}
			out = &p
		}
	}
	return out
}

func TestLFMetricChartOneChartWithNumbers(t *testing.T) {
	old := chartSpanReaderFn
	t.Cleanup(func() { chartSpanReaderFn = old })
	to := time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)
	from := to.Add(-time.Hour)
	for _, c := range []struct {
		name, metric, fail string
		svcs               []string
		title              string
		series             int
		want, not          []string
	}{
		{"hata oranı", mcErrorRate, "", []string{"orders-api"}, "Hatalı span payı", 1, []string{"en yüksek", "8%", "ortalama", "son "}, []string{"5xx", "VictoriaMetrics", "rollup", "ClickHouse"}},
		{"5xx ölçülemiyor", mcHTTP5xx, "", []string{"orders-api"}, "Hatalı span payı", 1, []string{"HTTP 5xx oranı ölçülemiyor", "5xx değildir"}, []string{"VictoriaMetrics"}},
		{"aynı grafikte", mcErrorRate, "", []string{"orders-api", "billing-api", "gateway"}, "Hatalı span payı", 3, []string{"orders-api", "billing-api", "gateway"}, nil},
		{"biri okunamadı biri boş", mcErrorRate, "billing-api", []string{"orders-api", "billing-api", "silent-api"}, "Hatalı span payı", 1, []string{"billing-api: okunamadı", "silent-api: bu pencerede veri yok"}, nil},
		{"p99", mcHTTPP99, "", []string{"orders-api", "gateway"}, "p99", 2, []string{"30 ms"}, []string{"VictoriaMetrics"}},
	} {
		chartSpanReaderFn = func(*Server) chartSpanReader { return fakeChartSpans{c.fail} }
		a := mcptools.LFMetricChartArgs{Service: c.svcs[0], Others: c.svcs[1:], Metric: c.metric}
		call, err := lfPlanMetricChart(a)
		if err != nil || call.Answer != lfAnswerChart {
			t.Fatalf("%s: %+v %v", c.name, call, err)
		}
		cp := &lfRecorder{}
		if ok, err := (&Server{}).lfMetricChart(context.Background(), cp, &call.Route, call.ChartServices, from, to, 3600); !ok || err != nil {
			t.Fatalf("%s: %v %v", c.name, ok, err)
		}
		p := chartOf(t, cp)
		if p == nil || len(p.Series) != c.series || !strings.Contains(p.Title, c.title) {
			t.Fatalf("%s: grafik %+v\n%s", c.name, p, cp.text)
		}
		for _, w := range c.want {
			if !strings.Contains(cp.text, w) {
				t.Errorf("%s: %q yok\n%s", c.name, w, cp.text)
			}
		}
		for _, w := range c.not {
			if strings.Contains(cp.text, w) {
				t.Errorf("%s: %q olmamalı\n%s", c.name, w, cp.text)
			}
		}
	}
	if _, err := lfPlanMetricChart(mcptools.LFMetricChartArgs{Metric: mcErrorRate}); err == nil {
		t.Error("hata oranı servissiz çizilmez")
	}
}

func TestErrBucketSeriesStep(t *testing.T) {
	got := errBucketSeries([]chstore.ErrorBucket{{T: 0, Spans: 100, Errors: 10}, {T: 300, Spans: 300, Errors: 10}, {T: 600}}, 600)
	if len(got) != 1 || got[0][1] != 5 {
		t.Fatalf("kovalar toplamdan birleşir, span'siz kova düşer: %v", got)
	}
}

func TestChartAskCall(t *testing.T) {
	svcs := []string{"orders-api", "billing-api", "gateway"}
	for _, c := range []struct {
		q, metric string
		n         int
	}{
		{"orders-api hata oranını grafik olarak göster", mcErrorRate, 1},
		{"orders-api failure rate grafiği çiz", mcErrorRate, 1},
		{"orders-api, billing-api ve gateway hata oranlarını aynı grafikte karşılaştır", mcErrorRate, 3},
		{"orders-api 5xx grafiği", mcHTTP5xx, 1},
		{"orders-api CPU grafiği", mcCPU, 1},
		{"orders-api hata oranı nedir", "", 0},
		{"hata oranı grafiği çiz", "", 0},
		{"orders-api neden hata veriyor, grafik çiz", "", 0},
	} {
		a, ok := chartAskArgs(c.q, svcs, 3600)
		if ok != (c.metric != "") || a.Metric != c.metric || (ok && 1+len(a.Others) != c.n) {
			b, _ := json.Marshal(a)
			t.Errorf("%q → %s %v", c.q, b, ok)
		}
	}
}
