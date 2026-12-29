package problemengine

import (
	"fmt"
	"slices"
	"testing"

	"github.com/cilcenk/coremetry/internal/entity"
	pc "github.com/cilcenk/coremetry/internal/problemcore"
)

func TestNewTopology(t *testing.T) {
	const wl = "wl:c1/shop/Deployment/orders"
	svc := []entity.LiveService{{Name: "orders"}}
	rels := []entity.Relation{
		calls("svc:shop", "svc:orders"), calls("svc:shop", "svc:orders"), calls("svc:web", "svc:orders"),
		calls("svc:orders", "queue:kafka:created"), calls("queue:kafka:created", "svc:mailer"),
		{Type: entity.RelServes, ParentID: "wl:c1/shop/Deployment/orders-v2", ChildID: "svc:orders"},
	}
	views := []*entity.LiveView{nil,
		{ClusterID: "c1", Pods: []entity.LivePod{
			{Namespace: "shop", Name: "orders-1", Workload: wl, Node: "n1", Services: svc},
			{Namespace: "shop", Name: "orders-2", Workload: wl, Node: "n1", Services: svc},
			{Namespace: "shop", Name: "orders-3", Workload: wl, Node: "n2", Services: svc},
			{Namespace: "shop", Name: "bare", Node: "n2"},
			{Namespace: "shop", Name: "twin", Node: "n2"}, {Namespace: "test", Name: "twin", Node: "n2"}}},
		{ClusterID: entity.HostClusterID, Hosts: []entity.LiveHost{{Name: "h1", Services: []entity.LiveService{{Name: "legacy"}}}}},
	}
	tp := NewTopology(rels, views, false)
	eq := func(name string, got, want []string) {
		t.Helper()
		if !slices.Equal(got, want) {
			t.Errorf("%s: %v, beklenen %v", name, got, want)
		}
	}
	eq("çağrılan", tp.Callees("svc:shop"), []string{"svc:orders"})
	eq("kuyruk → tüketici", tp.Callees("queue:kafka:created"), []string{"svc:mailer"})
	eq("servis → iş yükü", tp.Parents("svc:orders"), []string{wl, "wl:c1/shop/Deployment/orders-v2"})
	eq("pod → iş yükü", tp.Parents("pod:c1/shop/orders-1"), []string{wl})
	eq("iş yükü → node", tp.Parents(wl), []string{"node:c1/n1", "node:c1/n2"})
	eq("iş yüksüz pod → node", tp.Parents("pod:c1/shop/bare"), []string{"node:c1/n2"})
	eq("servis → host", tp.Parents("svc:legacy"), []string{"host:h1"})
	if n, ok := tp.Callers("svc:orders"); n != 2 || !ok {
		t.Errorf("çağıran %d %v", n, ok)
	}
	if _, ok := tp.Callers("svc:none"); ok {
		t.Error("bilinmeyen varlığın çağıranı biliniyor")
	}
	if a, b, ok := tp.PodShare("svc:orders", "node:c1/n1"); a != 2 || b != 3 || !ok {
		t.Errorf("pod payı %d/%d %v", a, b, ok)
	}
	if _, _, ok := tp.PodShare("svc:legacy", "node:c1/n1"); ok {
		t.Error("pod'suz servisin payı biliniyor")
	}
	if tp.Measured("svc:shop", "svc:orders", pc.ClsError) || tp.Truncated() || !NewTopology(nil, nil, true).Truncated() {
		t.Error("Measured hep false, Truncated verilen değer olmalı")
	}
	in := newTopology(rels, views, false, map[string]bool{"svc:mailer": true})
	if _, ok := in.Callers("svc:orders"); ok {
		t.Error("çağıran yönü okunmamış varlığın sayısı eksik, bilinmiyor denmeliydi")
	}
	if id, ok := in.podID("orders-1"); id != "pod:c1/shop/orders-1" || !ok {
		t.Errorf("pod kimliği %q", id)
	}
	if _, ok := in.podID("twin"); ok {
		t.Error("iki namespace'teki aynı ad çözüldü")
	}
}

func TestTopologyCalleeCap(t *testing.T) {
	var rels []entity.Relation
	for i := range 100 {
		rels = append(rels, calls("svc:hub", fmt.Sprintf("svc:s%03d", 99-i)))
	}
	tp := newTopology(rels, nil, false, nil)
	got := tp.Callees("svc:hub")
	if len(got) != 64 || !slices.IsSorted(got) || len(tp.targets["svc:hub"]) != 100 {
		t.Errorf("%d çağrılan, hedef listesi %d", len(got), len(tp.targets["svc:hub"]))
	}
}
