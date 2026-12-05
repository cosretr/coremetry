package thanos

// v0.10.2182 (Clusters S13) — probe'lu ekler: taint / yaş / disk (node),
// unschedulable (pod), restart işaretleri. SÖZLEŞME: seri yoksa alan boş,
// hata yok; disk `/` ve `/sysroot`un dolu olanı.

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestProbeExtraQueries(t *testing.T) {
	if q := nodeDiskUsedQuery(); !strings.Contains(q, `mountpoint=~"/|/sysroot"`) || !strings.HasPrefix(q, "max by (instance)") {
		t.Fatalf("disk: %s", q)
	}
	if q := podRestartChangesQuery(`n"s`, "p-1", 60); q != `sum(changes(kube_pod_container_status_restarts_total{namespace="n\"s",pod="p-1"}[60s]))` {
		t.Fatalf("restart: %s", q)
	}
	if q := podUnschedulableQuery("", ""); q != `max by (namespace, pod) (kube_pod_status_unschedulable{pod!=""} == 1)` {
		t.Fatalf("unsched: %s", q)
	}
}

func TestNodeTaintsPure(t *testing.T) {
	got := nodeTaints([]promSeries{
		{Metric: map[string]string{"node": "w1", "key": "dedicated", "value": "infra", "effect": "NoSchedule"}},
		{Metric: map[string]string{"node": "w1", "key": "node.kubernetes.io/unschedulable", "effect": "NoSchedule"}},
		{Metric: map[string]string{"node": "w1", "key": "dedicated", "value": "infra", "effect": "NoSchedule"}},
		{Metric: map[string]string{"node": "", "key": "x"}},
	})
	want := map[string][]string{"w1": {"dedicated=infra:NoSchedule", "node.kubernetes.io/unschedulable:NoSchedule"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("taints: %+v", got)
	}
}

func TestNodeMetricsProbeFields(t *testing.T) {
	m := nodeCapFixture()
	m["node_filesystem_avail_bytes"] = vec(nodeSample("10.0.1.5:9100", "0.83"))
	m["kube_node_spec_taint"] = vec(`{"metric":{"node":"worker-1","key":"dedicated","value":"infra","effect":"NoSchedule"},"value":[1784271068,"1"]}`)
	m["kube_node_created"] = vec(`{"metric":{"node":"worker-1"},"value":[1784271068,"1780000000"]}`)
	r := oneNodeRow(t, m)
	if r.DiskUsedPct != 83 || !reflect.DeepEqual(r.Taints, []string{"dedicated=infra:NoSchedule"}) || r.CreatedUnix != 1780000000 {
		t.Fatalf("probe alanları: disk=%v taints=%v created=%v", r.DiskUsedPct, r.Taints, r.CreatedUnix)
	}
	bare := oneNodeRow(t, nodeCapFixture())
	if bare.DiskUsedPct != 0 || bare.Taints != nil || bare.CreatedUnix != 0 {
		t.Fatalf("seri yokken boş olmalı: %+v", bare)
	}
}

func TestPodMetricsUnschedulable(t *testing.T) {
	srv := fakeQuerier(t, "", map[string]string{
		"container_cpu_usage_seconds_total":  vec(sample("orders", "api-1", "0.5"), sample("orders", "api-2", "0.2")),
		"container_memory_working_set_bytes": vec(sample("orders", "api-1", "100"), sample("orders", "api-2", "50")),
		"kube_pod_status_unschedulable":      vec(sample("orders", "api-2", "1")),
	})
	defer srv.Close()
	rows, _, err := New().PodMetrics(context.Background(), ClusterConfig{Name: "c", URL: srv.URL, Enabled: true}, "")
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, r := range rows {
		got[r.Pod] = r.Unschedulable
	}
	if got["api-1"] || !got["api-2"] {
		t.Fatalf("unschedulable: %+v", got)
	}
}

func TestPodRestartMarkers(t *testing.T) {
	srv := fakeQuerier(t, "", map[string]string{
		"changes(kube_pod_container_status_restarts_total": `{"status":"success","data":{"resultType":"matrix","result":[
			{"metric":{},"values":[[1784270000,"0"],[1784270060,"1"],[1784270120,"0"],[1784270180,"2"]]}]}}`,
	})
	defer srv.Close()
	to := time.Unix(1784270200, 0)
	got, err := New().PodRestartMarkers(context.Background(), ClusterConfig{Name: "c", URL: srv.URL, Enabled: true}, "orders", "api-1", to.Add(-time.Hour), to)
	if err != nil || !reflect.DeepEqual(got, []int64{1784270060, 1784270180}) {
		t.Fatalf("markers: %v err=%v", got, err)
	}
}

// v0.10.2567 — cordon: kube_node_spec_unschedulable == 1, taint
// adımıyla aynı blokta. SÖZLEŞME: KSM `node` anahtarlı; sorgu hata verirse ya
// da seri yoksa alan false kalır, node listesi ve öteki alanlar (taint dahil)
// aynen gelir.
func TestNodeUnschedulableQuery(t *testing.T) {
	if q := nodeUnschedulableQuery(); q != `max by (node) (kube_node_spec_unschedulable == 1)` {
		t.Fatalf("cordon: %s", q)
	}
	if got := withClusterMatcher(nodeUnschedulableQuery(), "cluster", "c1"); got != `max by (node) (kube_node_spec_unschedulable{cluster="c1"} == 1)` {
		t.Fatalf("cluster matcher: %s", got)
	}
}

func TestNodeMetricsUnschedulable(t *testing.T) {
	const taint = `{"metric":{"node":"worker-1","key":"node.kubernetes.io/unschedulable","effect":"NoSchedule"},"value":[1784271068,"1"]}`
	m := nodeCapFixture()
	m["kube_node_spec_taint"] = vec(taint)
	m["kube_node_spec_unschedulable"] = vec(`{"metric":{"node":"worker-1"},"value":[1784271068,"1"]}`)
	if r := oneNodeRow(t, m); !r.Unschedulable || len(r.Taints) != 1 {
		t.Fatalf("cordon okunmadı: unsched=%v taints=%v", r.Unschedulable, r.Taints)
	}
	for _, how := range []string{"boş", "hata"} {
		m := nodeCapFixture()
		m["kube_node_spec_taint"] = vec(taint)
		if how == "hata" {
			m["kube_node_spec_unschedulable"] = `{"status":"error","errorType":"execution","error":"nope"}`
		}
		r := oneNodeRow(t, m)
		if r.Unschedulable {
			t.Errorf("%s: cordon false kalmalıydı", how)
		}
		if r.Node != "worker-1" || len(r.Taints) != 1 || r.Ready != "true" || r.CPUCapacityCores != 16 || r.MemPct != 50 {
			t.Errorf("%s: öteki alanlar etkilenmemeliydi: %+v", how, r)
		}
	}
}

// v0.10.2567 — kart sayıları: cordon'lu node ve taint'li node
// (rutin control-plane rol taint'i NoSchedule HARİÇ; otomatik
// unschedulable / not-ready taint'leri SAYILIR). Hafif uçta iki skaler.
func TestSummaryNodeSchedQueries(t *testing.T) {
	if q := summaryCordonedQuery; q != `count(kube_node_spec_unschedulable == 1)` {
		t.Fatalf("cordon: %s", q)
	}
	want := `count(count by (node) (kube_node_spec_taint unless kube_node_spec_taint{key=~"node-role.kubernetes.io/(master|control-plane)",effect="NoSchedule"}))`
	if summaryTaintedQuery != want {
		t.Fatalf("taint: %s", summaryTaintedQuery)
	}
	got := withClusterMatcher(summaryTaintedQuery, "cluster", "c1")
	if strings.Count(got, `cluster="c1"`) != 2 {
		t.Fatalf("her iki seçici de matcher taşımalı: %s", got)
	}
}

func TestSummaryNodeSchedCounts(t *testing.T) {
	srv := fakeQuerier(t, "", map[string]string{
		`mode="idle"`:                  scalarVec("6"),
		"kube_node_spec_unschedulable": scalarVec("2"),
		"kube_node_spec_taint":         scalarVec("3"),
	})
	defer srv.Close()
	sum, err := New().Summary(context.Background(), ClusterConfig{Name: "c", URL: srv.URL, Enabled: true})
	if err != nil || sum.NodesCordoned != 2 || sum.NodesTainted != 3 || sum.Nodes != 6 {
		t.Fatalf("sum=%+v err=%v", sum, err)
	}
	// Hata: sayılar 0, kart yine gelir.
	srv2 := fakeQuerier(t, "", map[string]string{
		`mode="idle"`:                  scalarVec("6"),
		"kube_node_spec_unschedulable": `{"status":"error","errorType":"execution","error":"nope"}`,
		"kube_node_spec_taint":         `{"status":"error","errorType":"execution","error":"nope"}`,
	})
	defer srv2.Close()
	sum, err = New().Summary(context.Background(), ClusterConfig{Name: "c", URL: srv2.URL, Enabled: true})
	if err != nil || sum.NodesCordoned != 0 || sum.NodesTainted != 0 || sum.Nodes != 6 {
		t.Fatalf("hata: sum=%+v err=%v", sum, err)
	}
}
