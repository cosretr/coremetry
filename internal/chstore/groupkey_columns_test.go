package chstore

// S1 (docs/frontend/explore-ab-plan.md): bölme anahtarı süzgeçle AYNI kolona,
// AYNI sırada çözülür; kolon kurulumda yoksa dizi yolu kalır.

import (
	"strings"
	"testing"
)

// setSplitCols — paket düzeyi kolon bayraklarını testlik kurar.
func setSplitCols(t *testing.T, clusterCol bool, promoted map[string]string) {
	t.Helper()
	prevC, prevP := clusterColReady.Load(), promotedColsPtr.Load()
	t.Cleanup(func() { clusterColReady.Store(prevC); promotedColsPtr.Store(prevP) })
	clusterColReady.Store(clusterCol)
	promotedColsPtr.Store(&promoted)
}

var k8sPromoted = map[string]string{
	"k8s.namespace.name": "k8s_namespace", "resource.k8s.namespace.name": "k8s_namespace",
	"k8s.pod.name": "k8s_pod", "resource.k8s.pod.name": "k8s_pod",
	"channel_code": "attr_channel_code",
}

func TestGroupKeyReadsColumns(t *testing.T) {
	setSplitCols(t, true, k8sPromoted)
	for key, want := range map[string]string{
		"cluster":                              "toString(cluster)",
		"resource.k8s.cluster.name":            "toString(cluster)",
		"resource.openshift.cluster.name":      "toString(cluster)",
		"resource.k8s.namespace.name":          "toString(k8s_namespace)",
		"k8s.namespace.name":                   "toString(k8s_namespace)",
		"resource.k8s.pod.name":                "toString(k8s_pod)",
		"channel_code":                         "toString(attr_channel_code)",
		"span.channel_code":                    "toString(attr_channel_code)",
		"resource.service.name":                "toString(service_name)",
		"resource.host.name":                   "toString(host_name)",
		"resource.deployment.environment.name": "toString(deploy_env)",
		"service.name":                         "toString(service_name)",
		"op_group":                             "toString(op_group)",
	} {
		if got, args := groupKeyExpr(key, true); got != want || len(args) != 0 {
			t.Errorf("groupKeyExpr(%q) = %q %v, want %q", key, got, args, want)
		}
	}
}

// Kolon okuma yolunda yoksa (dağıtık sarmalayıcıda kolon yok → prob
// kaydetmez) ifade kolonu ANMAZ: anılsaydı code 47.
func TestGroupKeyArrayPathWithoutColumns(t *testing.T) {
	setSplitCols(t, false, nil)
	for key, arg := range map[string]string{
		"resource.k8s.cluster.name":   "k8s.cluster.name",
		"resource.k8s.namespace.name": "k8s.namespace.name",
		"resource.k8s.pod.name":       "k8s.pod.name",
	} {
		got, args := groupKeyExpr(key, true)
		if got != "toString(res_values[indexOf(res_keys, ?)])" || len(args) != 1 || args[0] != arg {
			t.Errorf("groupKeyExpr(%q) = %q %v", key, got, args)
		}
	}
	if got, args := groupKeyExpr("channel_code", true); got != "toString(attr_values[indexOf(attr_keys, ?)])" || len(args) != 1 {
		t.Errorf("channel_code = %q %v", got, args)
	}
	if got, args := groupKeyExpr("cluster", true); got != "toString("+clusterDeriveExpr+")" || len(args) != 0 {
		t.Errorf("cluster = %q %v", got, args)
	}
}

// Bölme ile süzgeç her anahtarda aynı sol tarafı kullanır.
func TestGroupKeyMatchesFilterLHS(t *testing.T) {
	for _, ready := range []bool{true, false} {
		var pm map[string]string
		if ready {
			pm = k8sPromoted
		}
		setSplitCols(t, ready, pm)
		for _, key := range []string{"cluster", "resource.k8s.cluster.name", "resource.k8s.pod.name", "k8s.pod.name",
			"resource.k8s.namespace.name", "channel_code", "span.channel_code", "service.name", "resource.service.name",
			"span.http.method", "http.route", "x.custom", "resource.x.custom", "deployment.environment.name"} {
			g, gargs := groupKeyExpr(key, true)
			f, fargs, err := (FilterExpr{Key: key, Op: "!=", Values: []string{"v"}}).SQL()
			if err != nil {
				t.Fatal(err)
			}
			if g != "toString("+strings.TrimSuffix(f, " != ?")+")" || len(gargs) != len(fargs)-1 {
				t.Errorf("ready=%v %s: bölme %q %v, süzgeç %q %v", ready, key, g, gargs, f, fargs)
			}
		}
	}
}

// Y10 — değerinde `|` olan iki birleşim aynı seriye düşmez.
func TestSeriesMapKeyNoCollision(t *testing.T) {
	groups := [][]string{{}, {""}, {"", ""}, {"a|b", "c"}, {"a", "b|c"}, {"a|b|c"}, {"a", "b", "c"},
		{"a\x1fb", "c"}, {"a", "b\x1fc"}, {"1:a"}, {"a1:b"}, {"a", "b"}, {"\x00others"}}
	seen := map[string][]string{}
	for _, g := range groups {
		k := seriesMapKey(g)
		if prev, dup := seen[k]; dup {
			t.Errorf("%q ile %q aynı anahtar: %q", prev, g, k)
		}
		seen[k] = g
	}
}

func TestOrderAndDropByKeyNoCollision(t *testing.T) {
	a, b := SpanMetricSeries{GroupKey: []string{"a\x1fb", "c"}}, SpanMetricSeries{GroupKey: []string{"a", "b\x1fc"}}
	got := orderByKeys([]SpanMetricSeries{a, b}, [][]string{b.GroupKey, a.GroupKey})
	if got[0].GroupKey[0] != "a" {
		t.Errorf("sıra çakıştı: %q", got[0].GroupKey)
	}
	if d := dropTopN([]SpanMetricSeries{a, b}, []SpanMetricSeries{a}); len(d) != 1 {
		t.Errorf("kuyruk %d seri, 1 bekleniyordu", len(d))
	}
}
