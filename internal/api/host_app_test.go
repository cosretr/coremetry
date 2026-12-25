package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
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
			return []chstore.SpanMetricSeries{ser(1.2*gib, host, "api", "", "", "heap"), ser(0.2*gib, host, "api", "", "", "non_heap")}, nil
		case "jvm.memory.limit":
			return []chstore.SpanMetricSeries{ser(2*gib, host, "api", "", "", "heap"), ser(0.5*gib, host, "api", "", "", "non_heap")}, nil
		case "dotnet.process.memory.working_set":
			return []chstore.SpanMetricSeries{ser(0.3*gib, host, "worker")}, nil
		}
		t.Errorf("beklenmeyen okuma: %s", q.Name)
		return nil, nil
	}
	got, err := buildHostAppUsage(context.Background(), src, host, hostAppPlace{}, to)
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
		unread   int
		matches  int
		place    bool
		isPod    bool
	}{
		{name: "tek kesin eşleşme", host: deploy, matches: 1, place: true,
			pods: map[string][]entity.ResolvedPod{"c1": {resolved("c1", "shop", deploy, "node-1")}, "c2": {resolved("c2", "shop", "x-1", "")}}},
		{name: "öteki cluster okunamadı, ad rastgele ekli", host: deploy, matches: 1, place: true, failC2: true, unread: 1,
			pods: map[string][]entity.ResolvedPod{"c1": {resolved("c1", "shop", deploy, "node-1")}}},
		{name: "sıra numaralı ad, öteki cluster okunamadı", host: "queue-0", matches: 1, failC2: true, unread: 1,
			pods: map[string][]entity.ResolvedPod{"c1": {resolved("c1", "shop", "queue-0", "")}}},
		{name: "sıra numaralı ad, öteki cluster'da yok", host: "queue-0", matches: 1, place: true,
			pods: map[string][]entity.ResolvedPod{"c1": {resolved("c1", "shop", "queue-0", "")}}},
		{name: "okunamayan cluster eşleşme yok demez", host: deploy, failC2: true, unread: 1},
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
			d := hostKindsDeps{src: src, clusters: clusters, oneName: true, pods: func(_ context.Context, cid string) ([]entity.ResolvedPod, error) {
				if cid == "c2" && c.failC2 {
					return nil, errors.New("down")
				}
				return c.pods[cid], nil
			}}
			got, err := buildHostPlace(context.Background(), d, c.host, to)
			if err != nil || got.Matches != c.matches || (got.Pod != nil) != c.place || got.Reported != c.isPod || len(got.Unread) != c.unread {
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

type fakePodNamer struct {
	named, all []entity.ResolvedPod
	has        bool
	scans      int
}

func (f *fakePodNamer) PodsNamed(_ context.Context, pod string, _ []string, _ time.Time) (out []entity.ResolvedPod, _ error) {
	for _, p := range f.named {
		if p.Name == pod {
			out = append(out, p)
		}
	}
	return out, nil
}
func (f *fakePodNamer) Pods(context.Context, string, entity.PodQuery, time.Time) ([]entity.ResolvedPod, error) {
	f.scans++
	return f.all, nil
}
func (f *fakePodNamer) HasPods(context.Context, string, time.Time) bool { return f.has }

// Tek ad için filonun dizini okunmaz; yalnız 63 karakterde kesilmiş ad taranır.
func TestPodsForHostAsksByName(t *testing.T) {
	long := strings.Repeat("a", 60) + "-5c8c4bbdf8-vd4b7"
	for _, c := range []struct {
		name, host  string
		has         bool
		rows, scans int
		err         error
	}{
		{"kısa ad", "queue-0", true, 1, 0, nil},
		{"kısa ad yok", "vm-app-01", true, 0, 0, nil},
		{"envanter yok", "vm-app-01", false, 0, 0, errNoPods},
		{"kesilmiş ad", podHostname(long), true, 1, 1, nil},
	} {
		f := &fakePodNamer{has: c.has, named: []entity.ResolvedPod{{Name: "queue-0"}}, all: []entity.ResolvedPod{{Name: long}, {Name: "queue-0"}}}
		rows, err := podsForHost(f, c.host, time.Time{})(context.Background(), "c1")
		if len(rows) != c.rows || f.scans != c.scans || !errors.Is(err, c.err) {
			t.Errorf("%s: rows=%d scans=%d err=%v", c.name, len(rows), f.scans, err)
		}
	}
}

// İki cluster'da aynı adlı pod: bellekleri toplanmaz.
func TestBuildHostAppUsageSameNameTwice(t *testing.T) {
	to := time.Date(2026, 9, 5, 12, 0, 0, 0, time.UTC)
	const host, gib = "orders-0", float64(1 << 30)
	a, b := [2]string{"shop", "alpha"}, [2]string{"shop", "beta"}
	none := [2]string{}
	pod := func(cid, ns string) entity.ResolvedPod {
		return entity.ResolvedPod{ClusterID: cid, Namespace: ns, Name: host}
	}
	inA := hostAppPlace{namespace: "shop", clusters: []string{"alpha"}, clusterID: "c1"}
	for _, c := range []struct {
		name      string
		series    [][2]string // her biri 1, 2, 4 … GiB heap
		want      hostAppPlace
		pods      []entity.ResolvedPod
		podErr    error
		mem       float64 // GiB; 0 = satır yok
		places    int
		ambiguous bool
	}{
		{name: "etiket cluster'ı ayırıyor", series: [][2]string{a, b}, want: inA, mem: 1, places: 2},
		{name: "yer bilinmiyor", series: [][2]string{a, b}, places: 2, ambiguous: true},
		{name: "etiket yok, ad iki cluster'da", series: [][2]string{none}, want: inA, pods: []entity.ResolvedPod{pod("c1", "shop"), pod("c2", "shop")}, places: 2, ambiguous: true},
		{name: "etiket yok, ad tek", series: [][2]string{none}, want: inA, pods: []entity.ResolvedPod{pod("c1", "shop")}, mem: 1},
		{name: "namespace etiketi yeter", series: [][2]string{{"shop", ""}}, want: inA, pods: []entity.ResolvedPod{pod("c1", "shop"), pod("c1", "jobs")}, mem: 1, places: 2},
		{name: "namespace aynı, cluster etiketi yok", series: [][2]string{{"shop", ""}}, want: inA, pods: []entity.ResolvedPod{pod("c1", "shop"), pod("c2", "shop")}, places: 2, ambiguous: true},
		{name: "ad aranamadı", series: [][2]string{none}, want: inA, podErr: errors.New("down"), mem: 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			src := &fakeHostSource{name: "vm", exists: map[string]bool{"jvm.memory.used": true}}
			src.queryFn = func(q chstore.MetricQueryFilter) ([]chstore.SpanMetricSeries, error) {
				var out []chstore.SpanMetricSeries
				if !slices.Contains(q.GroupBy, "k8s.cluster.name") { // bölünmeyen okuma: toplam
					return []chstore.SpanMetricSeries{{GroupKey: []string{host, "orders", "heap"}, Points: []chstore.SpanMetricPoint{pt(to, 3*gib)}}}, nil
				}
				for i, p := range c.series {
					out = append(out, chstore.SpanMetricSeries{GroupKey: []string{host, "orders", p[0], p[1], "heap"}, Points: []chstore.SpanMetricPoint{pt(to, float64(int(1)<<i)*gib)}})
				}
				return out, nil
			}
			if c.pods != nil || c.podErr != nil {
				c.want.pods = func(context.Context) ([]entity.ResolvedPod, error) { return c.pods, c.podErr }
			}
			got, err := buildHostAppUsage(context.Background(), src, host, c.want, to)
			if err != nil || got.Places != c.places || got.Ambiguous != c.ambiguous || (len(got.Services) == 1) != (c.mem > 0) || (len(got.Failed) > 0) != (c.podErr != nil) {
				t.Fatalf("got %+v err=%v", got, err)
			}
			if c.mem > 0 && (*got.Services[0].MemBytes != c.mem*gib || *got.Services[0].HeapBytes != c.mem*gib) {
				t.Fatalf("bellek %v", *got.Services[0].MemBytes/gib)
			}
		})
	}
}

func TestBuildHostAppUsagePartial(t *testing.T) {
	to := time.Date(2026, 9, 5, 12, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		bad    string
		failed string
		err    bool
	}{{"jvm.memory.limit", "limits", false}, {"jvm.cpu.count", "cores", false}, {"jvm.memory.used", "memory", false}, {"", "", true}} {
		src := &fakeHostSource{name: "vm", exists: map[string]bool{"jvm.cpu.recent_utilization": true, "jvm.memory.used": true, "jvm.memory.limit": true, "jvm.cpu.count": true}}
		src.queryFn = func(q chstore.MetricQueryFilter) ([]chstore.SpanMetricSeries, error) {
			if c.bad == "" || q.Name == c.bad {
				return nil, errors.New("timeout")
			}
			return []chstore.SpanMetricSeries{{GroupKey: []string{"h", "api", "", "", "heap"}, Points: []chstore.SpanMetricPoint{pt(to, 0.5)}}}, nil
		}
		got, err := buildHostAppUsage(context.Background(), src, "h", hostAppPlace{}, to)
		if c.err {
			if err == nil {
				t.Errorf("CPU da bellek de okunamadı: hata bekleniyordu, %+v", got)
			}
			continue
		}
		if err != nil || len(got.Services) != 1 || strings.Join(got.Failed, ",") != c.failed || got.Services[0].CPUPct == nil {
			t.Errorf("%s: %+v err=%v", c.bad, got, err)
		}
	}
}
