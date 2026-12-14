// ready_seconds_test.go — v0.10.2622: pod hazır olma süresi
// (kube_pod_status_ready_time − kube_pod_start_time), yalnız doğrudan metrik.
// v0.10.2633 — başlangıç kube_pod_start_time (kube_pod_created değil).
package thanos

import (
	"context"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPodReadySecondsQuery(t *testing.T) {
	cases := []struct{ ns, podRe, want string }{
		{"", "",
			`max by (namespace, pod) (kube_pod_status_ready_time{pod!=""}) - on (namespace, pod) max by (namespace, pod) (kube_pod_start_time{pod!=""})`},
		{"shop", "^(api-1|api-2)$",
			`max by (namespace, pod) (kube_pod_status_ready_time{pod=~"^(api-1|api-2)$",namespace=~"shop"}) - on (namespace, pod) max by (namespace, pod) (kube_pod_start_time{pod=~"^(api-1|api-2)$",namespace=~"shop"})`},
	}
	for _, c := range cases {
		if got := podReadySecondsQuery(c.ns, c.podRe); got != c.want {
			t.Errorf("podReadySecondsQuery(%q,%q)=\n%s\nwant\n%s", c.ns, c.podRe, got, c.want)
		}
	}
}

func TestReadySecondsValue(t *testing.T) {
	cases := []struct {
		name     string
		v        float64
		restarts int
		known    bool
		want     float64
		ok       bool
	}{
		{"normal", 42, 0, true, 42, true},
		{"exactly 24h", 86400, 0, true, 86400, true},
		{"over 24h", 86401, 0, true, 0, false},
		{"zero", 0, 0, true, 0, false},
		{"negative", -5, 0, true, 0, false},
		{"NaN", math.NaN(), 0, true, 0, false},
		{"Inf", math.Inf(1), 0, true, 0, false},
		{"restarted", 42, 1, true, 0, false},
		{"restarts unknown", 42, 0, false, 0, false},
	}
	for _, c := range cases {
		got, ok := readySecondsValue(c.v, c.restarts, c.known)
		if got != c.want || ok != c.ok {
			t.Errorf("%s: got (%v,%v) want (%v,%v)", c.name, got, ok, c.want, c.ok)
		}
	}
}

// readyFake — cpu/mem her pod için; restart: api-2 = 3; hazır olma süresi
// api-1 = 42, api-2 = 30 (restart → düşmeli), api-3 = -5, api-4 = 90000.
// readyErr: hazır olma sorgusu HTTP 500 döner.
func readyFake(t *testing.T, readyErr bool) *httptest.Server {
	t.Helper()
	pods := []string{"api-1", "api-2", "api-3", "api-4"}
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query().Get("query")
		var out []string
		switch {
		case strings.Contains(q, MetricPodStatusReadyTime):
			if readyErr {
				http.Error(w, "boom", http.StatusInternalServerError)
				return
			}
			out = append(out, sample("shop", "api-1", "42"), sample("shop", "api-2", "30"),
				sample("shop", "api-3", "-5"), sample("shop", "api-4", "90000"))
		case strings.Contains(q, "container_cpu_usage_seconds_total"),
			strings.Contains(q, "container_memory_working_set_bytes"):
			for _, p := range pods {
				out = append(out, sample("shop", p, "1"))
			}
		case strings.Contains(q, MetricContainerRestarts):
			for _, p := range pods {
				v := "0"
				if p == "api-2" {
					v = "3"
				}
				out = append(out, sample("shop", p, v))
			}
		}
		_, _ = w.Write([]byte(vec(out...)))
	}))
}

func TestPodMetricsReadySeconds(t *testing.T) {
	srv := readyFake(t, false)
	defer srv.Close()
	rows, _, err := New().PodMetrics(context.Background(), ClusterConfig{Name: "c1", URL: srv.URL, Enabled: true}, "")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]float64{"api-1": 42, "api-2": 0, "api-3": 0, "api-4": 0}
	if len(rows) != len(want) {
		t.Fatalf("want %d rows, got %+v", len(want), rows)
	}
	for _, r := range rows {
		if r.ReadySeconds != want[r.Pod] {
			t.Errorf("%s: readySeconds=%v want %v", r.Pod, r.ReadySeconds, want[r.Pod])
		}
	}
}

func TestPodMetricsReadySecondsQueryErrorIsBestEffort(t *testing.T) {
	srv := readyFake(t, true)
	defer srv.Close()
	rows, _, err := New().PodMetrics(context.Background(), ClusterConfig{Name: "c1", URL: srv.URL, Enabled: true}, "")
	if err != nil {
		t.Fatalf("ready-time query failure must not fail the pods read: %v", err)
	}
	if len(rows) != 4 {
		t.Fatalf("want 4 rows, got %d", len(rows))
	}
	for _, r := range rows {
		if r.ReadySeconds != 0 {
			t.Errorf("%s: readySeconds=%v want 0", r.Pod, r.ReadySeconds)
		}
	}
}
