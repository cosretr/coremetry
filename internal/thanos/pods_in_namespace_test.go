package thanos

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// v0.10.2192 — operator-reported (kprod/portal): "en az 0/180 pod
// çalışıyor", pod satırlarında Status / Node / CPU "—". OpenShift KSM
// etiket şekli (openshift-monitoring/k8s kazıması: namespace/pod KSM'nin
// kendi değerleri, honorLabels) — fazla etiketler (container, endpoint,
// instance, job, prometheus, service, uid) join'i bozmaz. Kök neden:
// cluster-geneli faz / node / limit sorguları 1000-seri tavanında
// kırpılıyor, portal'ın serileri kesilen kuyrukta kalıyordu.

func ksmSeries(ns, pod string, extra string, v string) string {
	return fmt.Sprintf(`{"metric":{"__name__":"x","container":"kube-rbac-proxy-main","endpoint":"https-main",`+
		`"instance":"10.128.2.14:8443","job":"kube-state-metrics","namespace":"%s","pod":"%s",`+
		`"prometheus":"openshift-monitoring/k8s","service":"kube-state-metrics","uid":"u-%s"%s},"value":[1784271068,"%s"]}`,
		ns, pod, pod, extra, v)
}

// clusterWideQuerier — ns-kapsamsız sorguya 1001 başka-namespace serisi +
// en sonda portal'ınkini döner (tavan portal'ı keser); kapsamlı sorguya
// yalnız portal'ı.
func clusterWideQuerier(t *testing.T, seen *[]string, mu *sync.Mutex) *httptest.Server {
	t.Helper()
	return podListQuerier(t, seen, mu, func(q string) (scoped, inUsage bool) {
		return strings.Contains(q, `namespace=~"portal"`), true
	})
}

// onePodQuerier — pod yalnız tam adıyla sorulunca döner; listede hiç yok.
func onePodQuerier(t *testing.T, pod string, seen *[]string, mu *sync.Mutex) *httptest.Server {
	t.Helper()
	return podListQuerier(t, seen, mu, func(q string) (scoped, inUsage bool) {
		return strings.Contains(q, `pod=~"`+pod+`"`), false
	})
}

func podListQuerier(t *testing.T, seen *[]string, mu *sync.Mutex, mode func(q string) (scoped, inUsage bool)) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query().Get("query")
		mu.Lock()
		*seen = append(*seen, q)
		mu.Unlock()
		scoped, inUsage := mode(q)
		var series []string
		add := func(ns, pod string) {
			switch {
			case strings.Contains(q, "container_cpu_usage_seconds_total"):
				series = append(series, ksmSeries(ns, pod, "", "0.2"))
			case strings.Contains(q, "container_memory_working_set_bytes"):
				series = append(series, ksmSeries(ns, pod, "", "1073741824"))
			case strings.Contains(q, `kube_pod_container_resource_limits{resource="cpu"`):
				series = append(series, ksmSeries(ns, pod, "", "1"))
			case strings.Contains(q, "kube_pod_status_phase"):
				series = append(series, ksmSeries(ns, pod, `,"phase":"Running"`, "1"))
			case strings.Contains(q, "kube_pod_info"):
				series = append(series, fmt.Sprintf(`{"metric":{"namespace":"%s","pod":"%s","node":"kprod-worker-3"},"value":[1784271068,"1"]}`, ns, pod))
			case strings.Contains(q, "kube_pod_container_status_restarts_total"):
				series = append(series, fmt.Sprintf(`{"metric":{"namespace":"%s","pod":"%s"},"value":[1784271068,"0"]}`, ns, pod))
			case strings.Contains(q, "count by (namespace, pod)") && strings.Contains(q, "kube_pod_container_status_ready"):
				series = append(series, fmt.Sprintf(`{"metric":{"namespace":"%s","pod":"%s"},"value":[1784271068,"2"]}`, ns, pod))
			case strings.Contains(q, "kube_pod_container_status_ready"):
				series = append(series, fmt.Sprintf(`{"metric":{"namespace":"%s","pod":"%s"},"value":[1784271068,"1"]}`, ns, pod))
			}
		}
		usage := strings.Contains(q, "container_")
		if usage && inUsage || scoped { // cpu/mem: portal topk'un başında (satır var)
			add("portal", "demo-portal-dashboard-prod-7d9f8c6b5-abcde")
		}
		if !scoped {
			for i := 0; i < 1001; i++ {
				add("aaa-other", fmt.Sprintf("p-%d", i))
			}
			if !usage && inUsage { // KSM: portal kuyrukta, tavan keser
				add("portal", "demo-portal-dashboard-prod-7d9f8c6b5-abcde")
			}
		}
		fmt.Fprint(w, vec(series...))
	}))
}

func TestPodMetricsInNamespaceJoinsPhaseNodeLimit(t *testing.T) {
	var seen []string
	var mu sync.Mutex
	srv := clusterWideQuerier(t, &seen, &mu)
	defer srv.Close()
	s := New()
	c := ClusterConfig{Name: "kprod", URL: srv.URL, Enabled: true}

	// Bug'ın yeniden üretimi: cluster-geneli envanterde portal satırı
	// cpu topk'ta var ama faz / node / limit / restart kesilmiş.
	all, _, err := s.PodMetrics(context.Background(), c, "")
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, r := range all {
		if r.Namespace == "portal" {
			found = true
			if r.Phase != "" || r.Node != "" {
				t.Fatalf("fixture no longer reproduces the cap: %+v", r)
			}
		}
	}
	if !found {
		t.Fatal("fixture: portal row missing from cluster-wide inventory")
	}
	// v0.10.2245 — Ready sorgusu cluster genelinde ASLA koşmaz (seri tavanı).
	for _, q := range seen {
		if strings.Contains(q, "kube_pod_container_status_ready") {
			t.Errorf("cluster-wide inventory ran a Ready query: %s", q)
		}
	}

	seen = nil
	rows, trunc, err := s.PodMetricsInNamespace(context.Background(), c, "portal")
	if err != nil {
		t.Fatal(err)
	}
	if trunc || len(rows) != 1 {
		t.Fatalf("want 1 untruncated row, got trunc=%v %+v", trunc, rows)
	}
	r := rows[0]
	if r.Phase != "Running" || r.Node != "kprod-worker-3" || r.CPUPct != 20 || r.RestartsUnknown {
		t.Fatalf("phase/node/cpu%%/restarts not joined: %+v", r)
	}
	if r.ReadyContainers != 1 || r.Containers != 2 {
		t.Fatalf("ready/total not joined: %+v", r)
	}
	for _, q := range seen {
		if !strings.Contains(q, `namespace=~"portal"`) {
			t.Errorf("unscoped query in namespace mode: %s", q)
		}
	}
}

func TestScopedNamespaceFilter(t *testing.T) {
	cases := []struct {
		filter, ns, want string
		ok               bool
	}{
		{"", "portal", "portal", true},
		{"portal|store", "portal", "portal", true},
		{"por.*", "portal", "portal", true},
		{"store", "portal", "", false}, // kalkan: filtre dışı
		{"por", "portal", "", false},   // tam-çapalı
		{"(", "portal", "", false},     // bozuk filtre gevşemez
		{"", "a.b", `a\.b`, true},      // regex meta kaçar
		{"", "", "", false},
	}
	for _, c := range cases {
		got, ok := scopedNamespaceFilter(c.filter, c.ns)
		if got != c.want || ok != c.ok {
			t.Errorf("scopedNamespaceFilter(%q,%q)=(%q,%v) want (%q,%v)", c.filter, c.ns, got, ok, c.want, c.ok)
		}
	}
}

// v0.10.2690 — joker namespace: her sorgu desenle daralır, cluster'ın
// NamespaceFilter kalkanı satırlarda durur, bozuk kalkan hiçbir şey açmaz.
func TestPodMetricsInNamespacePattern(t *testing.T) {
	var seen []string
	var mu sync.Mutex
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query().Get("query")
		mu.Lock()
		seen = append(seen, q)
		mu.Unlock()
		if strings.Contains(q, "container_cpu_usage_seconds_total") {
			fmt.Fprint(w, vec(ksmSeries("chat-bot", "bot-1", "", "0.2"), ksmSeries("chat-sre", "sre-1", "", "0.1")))
			return
		}
		fmt.Fprint(w, vec())
	}))
	defer srv.Close()
	for filter, want := range map[string]int{"": 2, "chat-b.*": 1, "(": 0} {
		seen = nil
		c := ClusterConfig{Name: "prod-a", URL: srv.URL, Enabled: true, NamespaceFilter: filter}
		rows, _, err := New().PodMetricsInNamespace(context.Background(), c, "*chat*")
		if err != nil || len(rows) != want {
			t.Fatalf("filter %q: err=%v rows=%+v", filter, err, rows)
		}
		for _, q := range seen {
			if !strings.Contains(q, `namespace=~".*chat.*"`) {
				t.Errorf("unscoped query in pattern mode: %s", q)
			}
		}
	}
}
