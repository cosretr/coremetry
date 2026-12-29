package entity

import (
	"reflect"
	"testing"
	"time"
)

// coverage_test.go — kapsama dilim 1: SAF sınıflama tablo testleri
// (docs/specs/coverage-map-spec.md "Testler"). Adlar kurgusal.

func covView(cid string, ksm *LiveKSM, pods ...LivePod) *LiveView {
	return newLiveView(LiveSnapshot{Format: liveFormat, ClusterID: cid, Gen: covNow.UnixMilli(), Pods: pods, KSM: ksm})
}

var (
	covNow = time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)
	covKSM = &LiveKSM{PodInfo: 10, PodOwner: 10, RSOwner: 5}
)

func covPod(ns, name, wl string, svcs ...LiveService) LivePod {
	return LivePod{Namespace: ns, Name: name, Workload: wl, Services: svcs, Source: SourceThanos, LastSeen: covNow.Add(-5 * time.Minute).Unix()}
}

func TestClassifyCoverage(t *testing.T) {
	const cid = "c-1"
	wl := func(ns, kind, name string) string { return WorkloadID(cid, ns, kind, name) }
	span := LiveService{Name: "checkout", Spans: 40, Src: LiveSrcSpan}
	metric := LiveService{Name: "checkout", Src: LiveSrcMetric}
	both := LiveService{Name: "checkout", Spans: 40, Src: LiveSrcSpan | LiveSrcMetric}

	cases := []struct {
		name    string
		cluster CoverageCluster
		serves  []ServeEdge
		want    map[string]CoverageStatus // id → durum; listede olmayan id YOK
		trace   map[string]string
	}{
		{
			name:    "yalnız span → kısmi",
			cluster: CoverageCluster{ID: cid, Name: "edge", View: covView(cid, covKSM, covPod("shop", "web-1", wl("shop", "Deployment", "web"), span))},
			want:    map[string]CoverageStatus{wl("shop", "Deployment", "web"): CoveragePartial},
			trace:   map[string]string{wl("shop", "Deployment", "web"): SignalYes},
		},
		{
			name:    "yalnız metrik → kısmi",
			cluster: CoverageCluster{ID: cid, Name: "edge", View: covView(cid, covKSM, covPod("shop", "web-1", wl("shop", "Deployment", "web"), metric))},
			want:    map[string]CoverageStatus{wl("shop", "Deployment", "web"): CoveragePartial},
			trace:   map[string]string{wl("shop", "Deployment", "web"): SignalNo},
		},
		{
			name: "iki pod, biri span biri metrik → tam",
			cluster: CoverageCluster{ID: cid, Name: "edge", View: covView(cid, covKSM,
				covPod("shop", "web-1", wl("shop", "Deployment", "web"), span),
				covPod("shop", "web-2", wl("shop", "Deployment", "web"), metric))},
			want: map[string]CoverageStatus{wl("shop", "Deployment", "web"): CoverageFull},
		},
		{
			name:    "aynı kenarda iki bit → tam",
			cluster: CoverageCluster{ID: cid, Name: "edge", View: covView(cid, covKSM, covPod("shop", "web-1", wl("shop", "Deployment", "web"), both))},
			want:    map[string]CoverageStatus{wl("shop", "Deployment", "web"): CoverageFull},
		},
		{
			name:    "hiçbiri → yok",
			cluster: CoverageCluster{ID: cid, Name: "edge", View: covView(cid, covKSM, covPod("shop", "db-0", wl("shop", "StatefulSet", "db")))},
			want:    map[string]CoverageStatus{wl("shop", "StatefulSet", "db"): CoverageNone},
			trace:   map[string]string{wl("shop", "StatefulSet", "db"): SignalNo},
		},
		{
			name:    "açık serves, 1 sa sessiz → iz var",
			cluster: CoverageCluster{ID: cid, Name: "edge", View: covView(cid, covKSM, covPod("shop", "web-1", wl("shop", "Deployment", "web"), metric))},
			serves:  []ServeEdge{{Workload: wl("shop", "Deployment", "web"), Service: "checkout", Source: SourceSpan, LastSeen: covNow.Add(-3 * time.Hour)}},
			want:    map[string]CoverageStatus{wl("shop", "Deployment", "web"): CoverageFull},
			trace:   map[string]string{wl("shop", "Deployment", "web"): SignalYes},
		},
		{
			name:    "bayat serves → iz bayat, sayılmaz",
			cluster: CoverageCluster{ID: cid, Name: "edge", View: covView(cid, covKSM, covPod("shop", "web-1", wl("shop", "Deployment", "web")))},
			serves:  []ServeEdge{{Workload: wl("shop", "Deployment", "web"), Service: "checkout", Source: SourceSpan, LastSeen: covNow.Add(-72 * time.Hour)}},
			want:    map[string]CoverageStatus{wl("shop", "Deployment", "web"): CoverageNone},
			trace:   map[string]string{wl("shop", "Deployment", "web"): SignalStale},
		},
		{
			name:    "metrik kaynaklı serves iz sayılmaz",
			cluster: CoverageCluster{ID: cid, Name: "edge", View: covView(cid, covKSM, covPod("shop", "web-1", wl("shop", "Deployment", "web"), metric))},
			serves:  []ServeEdge{{Workload: wl("shop", "Deployment", "web"), Service: "checkout", Source: SourceMetric, LastSeen: covNow}},
			want:    map[string]CoverageStatus{wl("shop", "Deployment", "web"): CoveragePartial},
			trace:   map[string]string{wl("shop", "Deployment", "web"): SignalNo},
		},
		{
			name:    "türetilmiş iş yükü sayılır",
			cluster: CoverageCluster{ID: cid, Name: "edge", View: covView(cid, covKSM, covPod("shop", "agent-x2k9p", wl("shop", "Derived", "agent"), span))},
			want:    map[string]CoverageStatus{wl("shop", "Derived", "agent"): CoveragePartial},
		},
		{
			name: "Job / CronJob / static pod hariç",
			cluster: CoverageCluster{ID: cid, Name: "edge", View: covView(cid, covKSM,
				covPod("shop", "mig-1", wl("shop", "Job", "mig")),
				covPod("shop", "rep-1", wl("shop", "CronJob", "rep")),
				covPod("kube-system", "etcd-n1", ""))},
			want: map[string]CoverageStatus{},
		},
		{
			name:    "blob yok → serves'ten bilinen iş yükü bilinmiyor",
			cluster: CoverageCluster{ID: cid, Name: "edge"},
			serves: []ServeEdge{
				{Workload: wl("shop", "Deployment", "web"), Service: "checkout", Source: SourceSpan, LastSeen: covNow},
				{Workload: WorkloadID("c-2", "shop", "Deployment", "other"), Service: "x", Source: SourceSpan, LastSeen: covNow},
			},
			want:  map[string]CoverageStatus{wl("shop", "Deployment", "web"): CoverageUnknown},
			trace: map[string]string{wl("shop", "Deployment", "web"): SignalUnknown},
		},
		{
			name:    "KSM pod_info yok → bilinmiyor",
			cluster: CoverageCluster{ID: cid, Name: "edge", View: covView(cid, &LiveKSM{}, covPod("shop", "web-1", wl("shop", "Derived", "web"), span))},
			want:    map[string]CoverageStatus{wl("shop", "Derived", "web"): CoverageUnknown},
		},
		{
			name:    "span-only cluster → bilinmiyor",
			cluster: CoverageCluster{ID: cid, Name: "edge", SpanOnly: true, View: covView(cid, nil, covPod("shop", "web-1", wl("shop", "Derived", "web"), span))},
			want:    map[string]CoverageStatus{wl("shop", "Derived", "web"): CoverageUnknown},
		},
		{
			name:    "eski blob (bitsiz): span>0 iz, 0 span metrik",
			cluster: CoverageCluster{ID: cid, Name: "edge", View: covView(cid, nil, covPod("shop", "web-1", wl("shop", "Deployment", "web"), LiveService{Name: "a", Spans: 3}, LiveService{Name: "b"}))},
			want:    map[string]CoverageStatus{wl("shop", "Deployment", "web"): CoverageFull},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res := ClassifyCoverage(CoverageInput{Clusters: []CoverageCluster{tc.cluster}, Serves: tc.serves, Now: covNow})
			got := map[string]CoverageStatus{}
			for _, w := range res.Workloads {
				got[w.ID] = w.Status
				if want, ok := tc.trace[w.ID]; ok && w.Signals.Trace != want {
					t.Errorf("%s iz = %q, want %q", w.ID, w.Signals.Trace, want)
				}
				if w.Signals.Log != SignalUnknown {
					t.Errorf("%s log = %q, want unknown (dilim 3)", w.ID, w.Signals.Log)
				}
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("durumlar = %v, want %v", got, tc.want)
			}
			if len(res.Sources) != 1 {
				t.Fatalf("kaynak satırı = %d", len(res.Sources))
			}
		})
	}
}

func TestClassifyCoverageSourceAndTeam(t *testing.T) {
	const cid = "c-1"
	wlA := WorkloadID(cid, "shop", "Deployment", "web")
	wlB := WorkloadID(cid, "shop", "Derived", "agent")
	view := covView(cid, covKSM,
		covPod("shop", "web-1", wlA, LiveService{Name: "zeta", Spans: 1, Src: LiveSrcSpan}, LiveService{Name: "alpha", Src: LiveSrcMetric}),
		covPod("shop", "agent-1", wlB))
	res := ClassifyCoverage(CoverageInput{
		Clusters: []CoverageCluster{{ID: cid, Name: "edge", View: view}},
		Teams:    map[string]string{"zeta": "payments"},
		Now:      covNow,
	})
	src := res.Sources[0]
	if src.State != CoverageSrcOK || src.Workloads != 2 || src.Derived != 1 || src.DerivedRatio != 0.5 {
		t.Fatalf("kaynak = %+v", src)
	}
	// Liste sırası: önce Yok.
	if res.Workloads[0].ID != wlB || res.Workloads[1].ID != wlA {
		t.Fatalf("sıra = %s, %s", res.Workloads[0].ID, res.Workloads[1].ID)
	}
	a := res.Workloads[1]
	if a.Team != "payments" || !reflect.DeepEqual(a.Services, []string{"alpha", "zeta"}) || a.LastTraceAt == 0 || a.Pods != 1 {
		t.Fatalf("satır = %+v", a)
	}
	if res.Workloads[0].Team != "" {
		t.Fatalf("servissiz iş yükü takımsız olmalı: %+v", res.Workloads[0])
	}
}

func TestIsSystemNamespace(t *testing.T) {
	for ns, want := range map[string]bool{
		"kube-system": true, "kube-public": true, "openshift-monitoring": true, "openshift": true,
		"olm": true, "cert-operator": true, "acme-operators": true,
		"shop": false, "default": false, "kubeflow": false, "operator-ui": false,
	} {
		if got := IsSystemNamespace(ns); got != want {
			t.Errorf("IsSystemNamespace(%q) = %v, want %v", ns, got, want)
		}
	}
}

func TestFilterAndSummarizeCoverage(t *testing.T) {
	rows := []WorkloadCoverage{
		{ID: "wl:c-1/shop/Deployment/web", ClusterID: "c-1", Namespace: "shop", Name: "web", Team: "payments", Status: CoverageFull, Services: []string{"checkout"}},
		{ID: "wl:c-1/shop/StatefulSet/db", ClusterID: "c-1", Namespace: "shop", Name: "db", Status: CoverageNone},
		{ID: "wl:c-2/ops/Deployment/cron", ClusterID: "c-2", Namespace: "ops", Name: "cron", Team: "platform", Status: CoveragePartial},
		{ID: "wl:c-2/kube-system/DaemonSet/proxy", ClusterID: "c-2", Namespace: "kube-system", Name: "proxy", Status: CoverageNone, System: true},
	}
	cases := []struct {
		name string
		f    CoverageFilter
		want int
	}{
		{"varsayılan sistem gizli", CoverageFilter{}, 3},
		{"sistem göster", CoverageFilter{IncludeSystem: true}, 4},
		{"cluster", CoverageFilter{ClusterID: "c-2"}, 1},
		{"namespace", CoverageFilter{Namespace: "shop"}, 2},
		{"takım", CoverageFilter{Team: "payments"}, 1},
		{"takımsız", CoverageFilter{Team: TeamlessKey}, 1},
		{"durum", CoverageFilter{Status: CoverageNone, IncludeSystem: true}, 2},
		{"arama servis", CoverageFilter{Q: "CHECK"}, 1},
		{"arama namespace", CoverageFilter{Q: "ops"}, 1},
	}
	for _, tc := range cases {
		if got := len(FilterCoverage(rows, tc.f)); got != tc.want {
			t.Errorf("%s: %d satır, want %d", tc.name, got, tc.want)
		}
	}

	visible := FilterCoverage(rows, CoverageFilter{})
	groups, total := SummarizeCoverage(visible, "cluster")
	if total.Total != 3 || total.None != 1 || total.Partial != 1 || total.Full != 1 {
		t.Fatalf("toplam = %+v", total)
	}
	if len(groups) != 2 || groups[0].Key != "c-1" || groups[0].None != 1 {
		t.Fatalf("cluster grupları = %+v", groups)
	}
	groups, _ = SummarizeCoverage(visible, "namespace")
	if len(groups) != 2 || groups[0].Key != "c-1/shop" || groups[0].Namespace != "shop" || groups[0].ClusterID != "c-1" {
		t.Fatalf("namespace grupları = %+v", groups)
	}
	groups, _ = SummarizeCoverage(visible, "team")
	keys := []string{}
	for _, g := range groups {
		keys = append(keys, g.Key)
	}
	if !reflect.DeepEqual(keys, []string{TeamlessKey, "payments", "platform"}) {
		t.Fatalf("takım grupları = %v", keys)
	}
}

func TestSortCoverage(t *testing.T) {
	rows := []WorkloadCoverage{
		{ID: "a", Name: "a", Pods: 1, Status: CoverageFull},
		{ID: "b", Name: "b", Pods: 5, Status: CoverageNone},
		{ID: "c", Name: "c", Pods: 3, Status: CoverageUnknown},
	}
	ids := func() []string { return []string{rows[0].ID, rows[1].ID, rows[2].ID} }
	SortCoverage(rows, "")
	if got := ids(); !reflect.DeepEqual(got, []string{"b", "c", "a"}) {
		t.Fatalf("status sırası = %v", got)
	}
	SortCoverage(rows, "name")
	if got := ids(); !reflect.DeepEqual(got, []string{"a", "b", "c"}) {
		t.Fatalf("ad sırası = %v", got)
	}
	SortCoverage(rows, "pods")
	if got := ids(); !reflect.DeepEqual(got, []string{"b", "c", "a"}) {
		t.Fatalf("pod sırası = %v", got)
	}
}

// "Nasıl izlenir" metni k8s.cluster.name değerini kaynak satırından okur.
func TestClassifyCoverageCarriesSpanCluster(t *testing.T) {
	res := ClassifyCoverage(CoverageInput{Now: covNow, Clusters: []CoverageCluster{{ID: "c-1", Name: "edge", SpanCluster: "edge-spans"}}})
	if len(res.Sources) != 1 || res.Sources[0].SpanCluster != "edge-spans" {
		t.Fatalf("spanCluster taşınmadı: %+v", res.Sources)
	}
}
