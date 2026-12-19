package api

// mcp_service_pods_healthcheck_test.go — v0.10.2042 (servis sağlık kontrolü
// dilim 2). Pod adaptörünün ek okumaları SAHTE Thanos'a karşı (httptest;
// canlı çağrı yok): replika / node Ready / ALERTS ayrıştırması, sorgu sayısı
// (cluster başına sabit) ve bir sorgu düşünce yalnız o alanın "okunamadı"
// kalması.

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/mcptools"
	"github.com/cilcenk/coremetry/internal/thanos"
)

type hcFakeThanos struct {
	mu      sync.Mutex
	queries []string
	fail    string // bu alt dizeyi taşıyan sorgu 500 döner
	// dsPrefix — v0.10.2043: keşifte dönen DS aile öneki ("" = DS metriği yok).
	dsPrefix string
}

func (f *hcFakeThanos) handler(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	q := r.Form.Get("query")
	f.mu.Lock()
	f.queries = append(f.queries, q)
	fail := f.fail
	f.mu.Unlock()
	if fail != "" && strings.Contains(q, fail) {
		http.Error(w, "boom", http.StatusInternalServerError)
		return
	}
	type res struct {
		Metric map[string]string `json:"metric"`
		Value  []any             `json:"value"`
	}
	now := float64(time.Now().Unix())
	pod := map[string]string{"namespace": "shop", "pod": "orders-api-7c9d8f6b5d-x2kqz"}
	var out []res
	dsp := f.dsPrefix
	switch {
	case strings.HasPrefix(q, "count by (__name__)") && strings.Contains(q, "datasources"):
		if dsp != "" {
			for _, n := range []string{"in_use_count", "available_count", "wait_count", "max_used_count"} {
				out = append(out, res{map[string]string{"__name__": dsp + n}, []any{now, "2"}})
			}
		}
	case strings.Contains(q, "datasources_pool"):
		wait := "12"
		if strings.Contains(q, "offset") {
			wait = "10"
		}
		ds := func(n, v string) res {
			return res{map[string]string{"__name__": dsp + n, "pod": "orders-api-7c9d8f6b5d-x2kqz", "data_source": "ORDERS_DS"}, []any{now, v}}
		}
		out = []res{ds("in_use_count", "19"), ds("available_count", "1"), ds("wait_count", wait)}
	case strings.Contains(q, "kube_deployment_spec_replicas"):
		out = []res{
			{map[string]string{"__name__": "kube_deployment_spec_replicas", "namespace": "shop", "deployment": "orders-api"}, []any{now, "3"}},
			{map[string]string{"__name__": "kube_deployment_status_replicas_ready", "namespace": "shop", "deployment": "orders-api"}, []any{now, "2"}},
		}
	case strings.Contains(q, "kube_node_status_condition"):
		out = []res{{map[string]string{"status": "true"}, []any{now, "5"}}, {map[string]string{"status": "false"}, []any{now, "1"}}}
	case strings.Contains(q, "ALERTS"):
		out = []res{{map[string]string{"alertname": "KubePodCrashLooping", "severity": "critical", "namespace": "shop"}, []any{now, "1"}}}
	case strings.Contains(q, "container_cpu_usage_seconds_total"), strings.Contains(q, "container_memory_working_set_bytes"):
		out = []res{{pod, []any{now, "0.5"}}}
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"status": "success", "data": map[string]any{"resultType": "vector", "result": out}})
}

func newHCFakeServer(t *testing.T, f *hcFakeThanos) *Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(f.handler))
	t.Cleanup(srv.Close)
	svc := thanos.New()
	svc.Configure(thanos.Settings{Clusters: []thanos.ClusterConfig{{Name: "cluster-a", URL: srv.URL, Enabled: true}}})
	s := &Server{thanos: svc, cache: newMemCache()}
	// v0.10.2239 (S4): pod kümesi resolver'ın canlı dizininden.
	seedLivePods(t, s, "shop", "orders-api", "orders-api-7c9d8f6b5d-x2kqz")
	return s
}

func TestMCPServicePodsHealthcheckExtras(t *testing.T) {
	f := &hcFakeThanos{}
	s := newHCFakeServer(t, f)
	to := time.Now()
	opt := mcptools.ServicePodsOpts{WaitingReasons: true, Replicas: true, ClusterHealth: true}
	res, err := s.mcpServicePods(context.Background(), "orders-api", nil, to.Add(-15*time.Minute), to, opt)
	if err != nil || len(res.Clusters) != 1 {
		t.Fatalf("err=%v clusters=%d", err, len(res.Clusters))
	}
	cl := res.Clusters[0]
	if len(cl.Rows) != 1 {
		t.Fatalf("pod satırı: %+v", cl.Rows)
	}
	if !cl.WorkloadsOK || len(cl.Workloads) != 1 || cl.Workloads[0].Desired != 3 || cl.Workloads[0].Ready != 2 || cl.Workloads[0].Kind != "Deployment" {
		t.Fatalf("replika: %+v (err %q)", cl.Workloads, cl.WorkloadsErr)
	}
	if !cl.NodeReadyOK || cl.NodesReady != 5 || cl.NodesNotReady != 1 {
		t.Fatalf("node: ok=%v %d/%d", cl.NodeReadyOK, cl.NodesReady, cl.NodesNotReady)
	}
	if !cl.AlertsOK || len(cl.Alerts) != 1 || cl.Alerts[0].Name != "KubePodCrashLooping" {
		t.Fatalf("alert: %+v", cl.Alerts)
	}
	// Cluster başına sorgu sayısı: PodMetrics 14 (v0.10.2176 Clusters S8: + pod node; v0.10.2182 S13: + unschedulable; v0.10.2622: + hazır olma süresi) + restart artışı 1 + bekleme
	// sebebi 1 + replika 1 + node 1 + alert 1 = 19 (sabit, pod sayısından bağımsız).
	if n := len(f.queries); n != 19 {
		t.Fatalf("cluster başına 19 sorgu beklenir, got %d:\n%s", n, strings.Join(f.queries, "\n"))
	}
	// Seçenekler kapalıyken (tarama) ek sorgu YOK: 16 (v0.10.2622: + hazır olma süresi).
	f.queries = nil
	if _, err := s.mcpServicePods(context.Background(), "orders-api", nil, to.Add(-15*time.Minute), to, mcptools.ServicePodsOpts{WaitingReasons: true}); err != nil {
		t.Fatal(err)
	}
	if n := len(f.queries); n != 16 {
		t.Fatalf("tarama yolu değişmemeli (16 sorgu), got %d", n)
	}
}

func TestMCPServicePodsHealthcheckPartialFailure(t *testing.T) {
	f := &hcFakeThanos{fail: "ALERTS"}
	s := newHCFakeServer(t, f)
	to := time.Now()
	res, err := s.mcpServicePods(context.Background(), "orders-api", nil, to.Add(-15*time.Minute), to,
		mcptools.ServicePodsOpts{WaitingReasons: true, Replicas: true, ClusterHealth: true})
	if err != nil {
		t.Fatal(err)
	}
	cl := res.Clusters[0]
	if cl.AlertsOK || !cl.NodeReadyOK || !cl.WorkloadsOK {
		t.Fatalf("yalnız alert okunamadı olmalı: alerts=%v node=%v wl=%v", cl.AlertsOK, cl.NodeReadyOK, cl.WorkloadsOK)
	}
}

// TestMCPServicePodsJBossDS — v0.10.2043 (dilim 3): canlı ad keşfi iki önek
// varyantında (jboss_ / wildfly_) çalışır, keşif önbellekte (ikinci koşu
// keşif sorgusu atmaz), ad yoksa değer sorgusu HİÇ atılmaz.
func TestMCPServicePodsJBossDS(t *testing.T) {
	opt := mcptools.ServicePodsOpts{WaitingReasons: true, JBossDS: true}
	count := func(f *hcFakeThanos, sub string) int {
		n := 0
		for _, q := range f.queries {
			if strings.Contains(q, sub) {
				n++
			}
		}
		return n
	}
	for _, prefix := range []string{"jboss_datasources_pool_", "wildfly_datasources_pool_"} {
		t.Run(prefix, func(t *testing.T) {
			jbossDSDiscovery.m = map[string]dsDiscoveryEntry{}
			f := &hcFakeThanos{dsPrefix: prefix}
			s := newHCFakeServer(t, f)
			to := time.Now()
			res, err := s.mcpServicePods(context.Background(), "orders-api", nil, to.Add(-15*time.Minute), to, opt)
			if err != nil {
				t.Fatal(err)
			}
			cl := res.Clusters[0]
			if !cl.DSDiscoveryOK || len(cl.DSNames) != 3 || cl.DSErr != "" {
				t.Fatalf("keşif: ok=%v names=%v err=%q", cl.DSDiscoveryOK, cl.DSNames, cl.DSErr)
			}
			if len(cl.DS) != 1 || cl.DS[0].Name != "ORDERS_DS" || cl.DS[0].UtilPct == nil || *cl.DS[0].UtilPct != 95 ||
				cl.DS[0].WaitInc == nil || *cl.DS[0].WaitInc != 2 {
				t.Fatalf("havuz: %+v", cl.DS)
			}
			// 16 (pod; v0.10.2622: + hazır olma süresi) + keşif 1 + değer 2 = 19.
			if n := len(f.queries); n != 19 {
				t.Fatalf("sorgu sayısı %d, want 19", n)
			}
			f.queries = nil
			if _, err := s.mcpServicePods(context.Background(), "orders-api", nil, to.Add(-15*time.Minute), to, opt); err != nil {
				t.Fatal(err)
			}
			if d := count(f, "count by (__name__)"); d != 0 || len(f.queries) != 18 {
				t.Fatalf("ikinci koşuda keşif önbellekten gelmeli: keşif=%d toplam=%d", d, len(f.queries))
			}
		})
	}
	t.Run("ad yok", func(t *testing.T) {
		jbossDSDiscovery.m = map[string]dsDiscoveryEntry{}
		f := &hcFakeThanos{}
		s := newHCFakeServer(t, f)
		to := time.Now()
		res, err := s.mcpServicePods(context.Background(), "orders-api", nil, to.Add(-15*time.Minute), to, opt)
		if err != nil {
			t.Fatal(err)
		}
		cl := res.Clusters[0]
		if !cl.DSDiscoveryOK || len(cl.DSNames) != 0 || len(cl.DS) != 0 {
			t.Fatalf("ad yokken: %+v", cl)
		}
		if n := count(f, "sum by (__name__, pod, data_source"); n != 0 {
			t.Fatalf("ad yokken değer sorgusu atılmamalı, %d atıldı", n)
		}
	})
}

// Sağlık kontrolünün replika satırı iş yükünü entity modelinden alır: pod adı
// iş yükü adını taşımayan serviste (mbff-prod-1-r1816 → Deployment mobile-bff)
// pod adından tahmin "bulunamadı" (Ölçülemedi) veriyordu.
func TestServiceWorkloadTargets(t *testing.T) {
	got := serviceWorkloadTargets([]string{
		"wl:c-1/channels/Derived/mbff-prod-1",
		"wl:c-1/channels/Deployment/mobile-bff",
		"wl:c-1/channels/Deployment/mobile-bff",
		"wl:c-1/batch/StatefulSet/mobile-bff-worker",
		"wl:c-2/channels/DaemonSet/agent",
		"wl:c-3/channels/Deployment/mobile-bff",
		"svc:mobile-bff",
		"bozuk",
	}, 10)
	want := map[string]workloadTarget{
		"c-1": {Namespaces: []string{"batch", "channels"}, Names: []string{"mobile-bff", "mobile-bff-worker"}},
		"c-3": {Namespaces: []string{"channels"}, Names: []string{"mobile-bff"}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
	if capped := serviceWorkloadTargets([]string{"wl:c/n/Deployment/a", "wl:c/n/Deployment/b", "wl:c/n/Deployment/c"}, 2); len(capped["c"].Names) != 2 {
		t.Fatalf("ad tavanı uygulanmadı: %+v", capped)
	}
	if len(serviceWorkloadTargets(nil, 10)) != 0 {
		t.Fatal("boş girdi boş harita vermeli")
	}
}
