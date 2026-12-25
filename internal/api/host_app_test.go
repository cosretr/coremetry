package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/entity"
)

func TestBuildHostAppUsage(t *testing.T) {
	to := time.Date(2026, 9, 5, 12, 0, 0, 0, time.UTC)
	const host, gib = "api-5c8c4bbdf8-vd4b7", 1 << 30
	at := to.Add(-16 * time.Minute)
	ser := func(v float64, key ...string) chstore.SpanMetricSeries {
		return chstore.SpanMetricSeries{GroupKey: key, Points: []chstore.SpanMetricPoint{pt(at, v)}}
	}
	src := &fakeHostSource{name: "vm", exists: map[string]bool{
		"jvm.cpu.recent_utilization": true, "jvm.memory.used": true, "jvm.memory.limit": true, "jvm.cpu.count": true,
		"k8s.pod.memory.limit": true, "dotnet.process.memory.working_set": true,
	}}
	src.queryFn = func(q chstore.MetricQueryFilter) ([]chstore.SpanMetricSeries, error) {
		if len(q.Filters) != 1 || q.Filters[0].Values[0] != host || q.To.Sub(q.From) != time.Hour {
			t.Errorf("tek host, son 1 saat: %+v", q)
		}
		switch q.Name {
		case "jvm.cpu.recent_utilization":
			return []chstore.SpanMetricSeries{ser(0.09, host, "api")}, nil
		case "jvm.cpu.count":
			return []chstore.SpanMetricSeries{ser(1, host, "api")}, nil
		case "jvm.memory.used":
			return []chstore.SpanMetricSeries{ser(1.2*gib, host, "api", "heap"), ser(0.2*gib, host, "api", "non_heap")}, nil
		case "jvm.memory.limit":
			return []chstore.SpanMetricSeries{ser(2*gib, host, "api", "heap"), ser(0.5*gib, host, "api", "non_heap")}, nil
		case "dotnet.process.memory.working_set":
			return []chstore.SpanMetricSeries{ser(0.3*gib, host, "worker")}, nil
		}
		t.Errorf("beklenmeyen okuma: %s", q.Name)
		return nil, nil
	}
	got, err := buildHostAppUsage(context.Background(), src, host, to)
	if err != nil || len(got.Services) != 2 {
		t.Fatalf("got %+v err=%v", got, err)
	}
	api, worker := got.Services[0], got.Services[1]
	near := func(p *float64, want float64) bool { return p != nil && *p-want < 1e-3*want && want-*p < 1e-3*want }
	if api.Runtime != "jvm" || !near(api.CPUPct, 9) || !near(api.CPUCount, 1) || !near(api.MemBytes, 1.4*gib) ||
		!near(api.HeapBytes, 1.2*gib) || !near(api.NonHeapBytes, 0.2*gib) || !near(api.HeapLimitBytes, 2*gib) || api.LastSeen != at.UnixNano() {
		t.Errorf("jvm satırı: %+v", api)
	}
	if worker.Runtime != "dotnet" || worker.CPUPct != nil || worker.HeapBytes != nil || !near(worker.MemBytes, 0.3*gib) {
		t.Errorf("dotnet satırı: %+v", worker)
	}
}

func TestBuildHostPlace(t *testing.T) {
	to := time.Date(2026, 9, 5, 12, 0, 0, 0, time.UTC)
	const deploy = "api-5c8c4bbdf8-vd4b7"
	clusters := []hostCluster{{ID: "c1", Name: "cluster-a"}, {ID: "c2", Name: "cluster-b"}}
	for _, c := range []struct {
		name     string
		host     string
		pods     map[string][]entity.ResolvedPod
		failC2   bool
		reported string // uygulamanın bildirdiği k8s.pod.name
		matches  int
		place    bool
		isPod    bool
	}{
		{name: "tek kesin eşleşme", host: deploy, matches: 1, place: true,
			pods: map[string][]entity.ResolvedPod{"c1": {resolved("c1", "shop", deploy, "node-1")}, "c2": {resolved("c2", "shop", "x-1", "")}}},
		{name: "öteki cluster okunamadı, ad rastgele ekli", host: deploy, matches: 1, place: true, failC2: true,
			pods: map[string][]entity.ResolvedPod{"c1": {resolved("c1", "shop", deploy, "node-1")}}},
		{name: "sıra numaralı ad, öteki cluster okunamadı", host: "queue-0", matches: 1, failC2: true,
			pods: map[string][]entity.ResolvedPod{"c1": {resolved("c1", "shop", "queue-0", "")}}},
		{name: "iki cluster'da aynı ad", host: "queue-0", matches: 2,
			pods: map[string][]entity.ResolvedPod{"c1": {resolved("c1", "shop", "queue-0", "")}, "c2": {resolved("c2", "shop", "queue-0", "")}}},
		{name: "envanterde yok, uygulama pod diyor", host: deploy, reported: deploy, isPod: true},
		{name: "sunucu", host: "vm-app-01"},
		{name: "sunucu, başka pod etiketi", host: "vm-app-01", reported: "collector-abcde"},
	} {
		t.Run(c.name, func(t *testing.T) {
			src := &fakeHostSource{name: metricSourceCH, exists: map[string]bool{"jvm.cpu.recent_utilization": true}}
			src.queryFn = func(q chstore.MetricQueryFilter) ([]chstore.SpanMetricSeries, error) {
				if c.reported == "" {
					return nil, nil
				}
				return []chstore.SpanMetricSeries{{GroupKey: []string{c.reported}, Points: []chstore.SpanMetricPoint{pt(to, 1)}}}, nil
			}
			d := hostKindsDeps{src: src, clusters: clusters, pods: func(_ context.Context, cid string) ([]entity.ResolvedPod, error) {
				if cid == "c2" && c.failC2 {
					return nil, errors.New("down")
				}
				return c.pods[cid], nil
			}}
			got, err := buildHostPlace(context.Background(), d, c.host, to)
			if err != nil || got.Matches != c.matches || (got.Pod != nil) != c.place || got.Reported != c.isPod {
				t.Fatalf("got %+v err=%v", got, err)
			}
			if got.Pod != nil && (got.Pod.Cluster != "cluster-a" || got.Pod.Namespace != "shop") {
				t.Fatalf("yer: %+v", got.Pod)
			}
		})
	}
}

func TestHostAppRejectsBadHost(t *testing.T) {
	mux := http.NewServeMux()
	(&Server{}).registerHostAppRoutes(mux)
	for _, path := range []string{"/api/hosts/app-usage", "/api/hosts/place?host="} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusBadRequest {
			t.Errorf("%s: code=%d", path, rec.Code)
		}
	}
}
