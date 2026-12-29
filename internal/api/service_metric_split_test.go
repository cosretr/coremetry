package api

import (
	"context"
	"reflect"
	"testing"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/vmetrics"
)

func TestClusterSplitKey(t *testing.T) {
	_, to := epFixtureWindow()
	s := &Server{}
	vm := func(lm vmetrics.LabelMap, vals map[string][]string) metricSource {
		return fakeVMRedSource{redFixtureSource("s", nil), &fakeVMReader{lm: lm, values: vals}}
	}
	ch := redFixtureSource("s", nil)
	ch.name = metricSourceCH
	env := map[string][]string{"deployment_environment_name": {"prod-cl-a", "prod-cl-b"}}
	for name, tc := range map[string]struct {
		src  metricSource
		want string
	}{
		"ayardaki cluster etiketi":       {scopeVMSource(), "k8s_cluster_name"},
		"ayar yok: ortam etiketi":        {vm(vmetrics.LabelMap{}, env), "deployment_environment_name"},
		"ayardaki etiketin değeri yok":   {vm(vmetrics.LabelMap{Cluster: "k8s_cluster_name"}, env), "deployment_environment_name"},
		"metrikte hiçbiri yok: bölünmez": {vm(vmetrics.LabelMap{}, nil), ""},
		"ClickHouse kaynağı":             {ch, "resource.k8s.cluster.name"},
	} {
		if got, err := s.clusterSplitKey(context.Background(), tc.src, "", to); err != nil || got != tc.want {
			t.Errorf("%s: %q %v, istenen %q", name, got, err, tc.want)
		}
	}
}

func TestClusterSplitRateGroups(t *testing.T) {
	var got []string
	rate := func(_ context.Context, f chstore.MetricQueryFilter, _ string) ([]chstore.SpanMetricSeries, error) {
		got = f.GroupBy
		return nil, nil
	}
	for b, want := range map[string][]string{
		"cluster": {"lbl"}, "route_cluster": {"http.route", "lbl"}, "rpc_method_cluster": {"rpc.method", "lbl"},
	} {
		if !throughputBreakdowns[b] || !breakdownByCluster(b) {
			t.Errorf("%s tanınmıyor", b)
		}
		_, _ = withClusterSplitRate(rate, "lbl")(context.Background(), chstore.MetricQueryFilter{GroupBy: breakdownGroupBy(b)}, "rate")
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %v, istenen %v", b, got, want)
		}
	}
	if breakdownByCluster("route") || breakdownByCluster("") {
		t.Error("cluster'sız kırılım bölündü")
	}
}
