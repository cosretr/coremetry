package thanos

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func limSample(ns, pod, res, v string) string {
	return fmt.Sprintf(`{"metric":{"namespace":"%s","pod":"%s","resource":"%s"},"value":[1784271068,"%s"]}`, ns, pod, res, v)
}

func podNames(t NodeTopPods) []string {
	var out []string
	for _, p := range t.Pods {
		out = append(out, p.Pod)
	}
	return out
}

func TestTopNodePodsUnion(t *testing.T) {
	cpu, mem := map[nsPod]float64{}, map[nsPod]float64{}
	for i := range 8 {
		p := nsPod{"shop", fmt.Sprintf("p%d", i)}
		cpu[p], mem[p] = float64(10-i), float64(i)
	}
	got := topNodePods(cpu, mem, 2)
	want := []nsPod{{"shop", "p0"}, {"shop", "p1"}, {"shop", "p6"}, {"shop", "p7"}}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("%v, want %v", got, want)
	}
}

// Dışlanan namespace, en çok kullanan pod onda olsa da görünmez: Thanos süzgeci
// yok saysa bile (sahte sunucu saymıyor) satırlar elenir.
func TestNodeTopPodsHidesExcludedNamespaces(t *testing.T) {
	var queries []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query().Get("query")
		queries = append(queries, q)
		switch {
		case strings.Contains(q, "container_cpu_usage"):
			fmt.Fprint(w, vec(sample("hidden-ns", "secret-0", "9"), sample("shop", "cart-0", "0.5"), sample("shop-hidden", "x-0", "8")))
		case strings.Contains(q, "working_set"):
			fmt.Fprint(w, vec(sample("hidden-ns", "secret-0", "9e9"), sample("shop", "cart-0", "1e9")))
		default:
			fmt.Fprint(w, vec(limSample("shop", "cart-0", "cpu", "1"), limSample("shop", "cart-0", "memory", "2e9")))
		}
	}))
	defer srv.Close()
	got, err := New().NodeTopPods(context.Background(), ClusterConfig{Name: "c", URL: srv.URL, Enabled: true, NamespaceFilter: "shop|jobs"}, "worker-1", 5)
	if err != nil {
		t.Fatal(err)
	}
	if n := podNames(got); len(n) != 1 || n[0] != "cart-0" || got.Measured != 1 {
		t.Fatalf("pod'lar %v, ölçülen %d", n, got.Measured)
	}
	if p := got.Pods[0]; *p.CPUCores != 0.5 || *p.CPULimitCores != 1 || *p.MemLimitBytes != 2e9 {
		t.Errorf("%+v", p)
	}
	if len(queries) != 3 {
		t.Fatalf("%d sorgu, 3 olmalı", len(queries))
	}
	for i, q := range queries {
		if !strings.Contains(q, `namespace=~"shop|jobs"`) {
			t.Errorf("namespace süzgeci yok: %s", q)
		}
		if i < 2 && !strings.Contains(q, `node="worker-1"`) {
			t.Errorf("node süzgeci yok: %s", q)
		}
	}
}

func TestNodeTopPodsPartial(t *testing.T) {
	bad := `{"status":"error","errorType":"execution","error":"nope"}`
	cpu := vec(sample("shop", "a", "1"))
	for _, tc := range []struct {
		name                string
		m                   map[string]string
		pods                int
		cpuF, memF, limF, e bool
	}{
		{"bellek düştü", map[string]string{"container_cpu_usage": cpu, "working_set": bad}, 1, false, true, false, false},
		{"sınır düştü", map[string]string{"container_cpu_usage": cpu, "working_set": vec(), "resource_limits": bad}, 1, false, false, true, false},
		{"ikisi de düştü", map[string]string{"container_cpu_usage": bad, "working_set": bad}, 0, false, false, false, true},
		{"node etiketi yok: boş", map[string]string{}, 0, false, false, false, false},
	} {
		srv := fakeQuerier(t, "", tc.m)
		got, err := New().NodeTopPods(context.Background(), ClusterConfig{Name: "c", URL: srv.URL, Enabled: true}, "worker-1", 5)
		srv.Close()
		if (err != nil) != tc.e {
			t.Errorf("%s: err %v", tc.name, err)
			continue
		}
		if tc.e {
			continue
		}
		if len(got.Pods) != tc.pods || got.CPUFailed != tc.cpuF || got.MemFailed != tc.memF || got.LimitsFailed != tc.limF {
			t.Errorf("%s: %+v", tc.name, got)
		}
		if tc.memF && got.Pods[0].MemBytes != nil {
			t.Errorf("%s: bellek uydurulmuş", tc.name)
		}
	}
}

func TestNodePageQueriesEscape(t *testing.T) {
	for _, q := range []string{nodePodsCPUQuery(`w"} or up{a="`, ""), nodePodsMemQuery(`w"} or up{a="`, "")} {
		if !strings.Contains(q, `node="w\"} or up{a=\""`) {
			t.Errorf("kaçışsız: %s", q)
		}
	}
	if q := nodeDiskPctQuery("10.0.1.5"); !strings.Contains(q, `instance=~"^10\\.0\\.1\\.5(:\\d+)?$"`) {
		t.Errorf("instance: %s", q)
	}
	for _, q := range []string{nodePodsCPUQuery("w", "a"), nodePodsMemQuery("w", "a"), nodePodLimitsQuery("p", "a"), nodeDiskPctQuery("h"), nodeDiskBytesQuery("size", "h")} {
		if n := bareSelectorCount(q); n != 0 {
			t.Errorf("seçicisiz metrik: %s", q)
		}
	}
}

func TestFullerMount(t *testing.T) {
	for _, tc := range []struct {
		name        string
		size, avail map[string]float64
		sz, free    float64
	}{
		{"dolu olan", map[string]float64{"/": 100, "/sysroot": 200}, map[string]float64{"/": 50, "/sysroot": 20}, 200, 20},
		{"boş alanı gelmeyen atlanır", map[string]float64{"/": 100, "/sysroot": 200}, map[string]float64{"/": 50}, 100, 50},
		{"hiç yok", nil, nil, 0, 0},
	} {
		if sz, free := fullerMount(tc.size, tc.avail); sz != tc.sz || free != tc.free {
			t.Errorf("%s: %v %v", tc.name, sz, free)
		}
	}
}

func TestNodeRootDisk(t *testing.T) {
	now := time.Unix(1784271000, 0)
	mount := func(v string) string {
		return `{"status":"success","data":{"resultType":"vector","result":[{"metric":{"mountpoint":"/"},"value":[1784271068,"` + v + `"]}]}}`
	}
	matrix := `{"status":"success","data":{"resultType":"matrix","result":[{"metric":{},"values":[[1784270400,"80"],[1784270700,"88"]]}]}}`
	srv := fakeQuerier(t, "", map[string]string{"100 * max(": matrix, "(node_filesystem_size_bytes": mount("120"), "(node_filesystem_avail_bytes": mount("14")})
	defer srv.Close()
	c := ClusterConfig{Name: "c", URL: srv.URL, Enabled: true}
	got, err := New().NodeRootDisk(context.Background(), c, "10.0.1.5", now.Add(-time.Hour), now, now)
	if err != nil || got.SizeBytes != 120 || got.FreeBytes != 14 || len(got.Recent) != 2 || got.Recent[1].Value != 88 || got.Partial() {
		t.Fatalf("%+v %v", got, err)
	}
	srv2 := fakeQuerier(t, "", map[string]string{"node_filesystem": `{"status":"error","errorType":"execution","error":"nope"}`})
	defer srv2.Close()
	c.URL = srv2.URL
	if _, err := New().NodeRootDisk(context.Background(), c, "10.0.1.5", now.Add(-time.Hour), now, now); err == nil {
		t.Error("hepsi düştü: hata bekleniyordu")
	}
}
