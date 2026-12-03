package runtimesig

// read_range_test.go — 2026-12-03: ReadRange (CoSRE query_metrics) — serbest
// pencere, adım tavanı, havuz etiketini toplamadan bölme; ReadPods'un
// varsayılan okuması değişmez.

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

func TestRangeStep(t *testing.T) {
	for _, c := range []struct {
		win             time.Duration
		max, step, mdps int
	}{
		{time.Hour, 118, 60, 120},
		{24 * time.Hour, 118, 733, 120},
		{7 * 24 * time.Hour, 118, 5126, 120},
		{time.Hour, 0, 60, 122},
	} {
		s, m := rangeStep(c.win, c.max)
		if s != c.step || m != c.mdps {
			t.Errorf("rangeStep(%v,%d) = %d,%d want %d,%d", c.win, c.max, s, m, c.step, c.mdps)
		}
	}
}

func TestReadRangeSplitGenAndWindow(t *testing.T) {
	to := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	from := to.Add(-24 * time.Hour)
	r := &fakeReader{series: map[string][]chstore.SpanMetricSeries{
		"hikaricp_connections_active": {
			toSMS([]string{"pod-1", "", "", "PoolA"}, []Point{{T: 1, V: 2}}),
			toSMS([]string{"pod-1", "", "", "PoolB"}, []Point{{T: 1, V: 3}}),
		},
	}}
	p := Profile{Signals: ResolveHikari([]string{"hikaricp_connections_active"})}
	pf, _ := HikariPodFilter([]string{"pod-1"})
	data, _, err := ReadRange(context.Background(), r, "svc-a", p, RangeOpts{Keys: []SignalKey{SigDBPoolActive},
		Filters: []chstore.FilterExpr{pf}, PodScoped: true, From: from, To: to, MaxPoints: 118, SplitGen: true})
	if err != nil {
		t.Fatal(err)
	}
	q := r.queries[0]
	if !q.From.Equal(from) || !q.To.Equal(to) || q.StepSeconds != 733 || q.MaxDataPoints != 120 || q.Service != "" ||
		strings.Join(q.GroupBy, ",") != "resource.host.name,resource.k8s.pod.name,resource.service.instance.id,pool" {
		t.Fatalf("query = %+v", q)
	}
	if len(data) != 2 || data[0].Group != "PoolA" || data[1].Group != "PoolB" || data[0].Series[SigDBPoolActive][0].V != 2 {
		t.Fatalf("split = %+v", data)
	}
	// Bölmeden: havuzlar pod başına toplanır (dedektör yolu bugünkü gibi).
	r.queries = nil
	data, _, _ = ReadRange(context.Background(), r, "svc-a", p, RangeOpts{Keys: []SignalKey{SigDBPoolActive},
		Filters: []chstore.FilterExpr{pf}, PodScoped: true, From: from, To: to, MaxPoints: 118})
	if len(data) != 1 || data[0].Group != "" || data[0].Series[SigDBPoolActive][0].V != 5 {
		t.Fatalf("summed = %+v", data)
	}
	// Varsayılan okuma (ReadPods / AnalyzeWith): pencere 60 dk, adım 60 s (değişmedi).
	r.queries = nil
	_, _, _ = ReadPods(context.Background(), r, "svc-a", Profile{Signals: p.Signals}, to)
	if len(r.queries) != 0 { // hikari sinyali dedektör listesinde değil → okunmaz
		t.Fatalf("ReadPods read non-detector signal: %+v", r.queries)
	}
	jp := Resolve(RuntimeJVM, []string{"jvm_thread_count"})
	r.series["jvm_thread_count"] = []chstore.SpanMetricSeries{toSMS([]string{"pod-1", "", ""}, []Point{{T: 1, V: 9}})}
	_, _, _ = readPodsWith(context.Background(), r, "svc-a", jp, to, readOpts{keys: []SignalKey{SigThreads}})
	if q := r.queries[0]; q.StepSeconds != 60 || !q.From.Equal(to.Add(-time.Duration(AnalysisWindowNs))) || q.MaxDataPoints != int(AnalysisWindowNs/60e9)+2 {
		t.Fatalf("ReadPods window changed: %+v", q)
	}
}
