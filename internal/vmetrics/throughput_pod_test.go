package vmetrics

import (
	"strings"
	"testing"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// v0.10.2530 — pod Overview'un by-route kartları: /metric-throughput ?pod=
// süzgeci (api.withPodScopeRate, ilk aday resource.host.name) VM'de operatörün
// Grafana referansının şekline iner:
//
//	sum by (http_route) (rate({__name__=~"…_count", service_name=…, host_name="<pod>"}[Ws]))
func TestCountRatePodScopeRendersHostName(t *testing.T) {
	f := chstore.MetricQueryFilter{
		Name:    "http.server.request.duration",
		GroupBy: []string{"http.route"},
		Filters: []chstore.FilterExpr{
			{Key: "service_name", Op: "=~", Values: []string{"svc-alpha"}},
			{Key: "resource.host.name", Op: "=", Values: []string{"pod-alpha-7f9c"}},
		},
		RateWindowSec: 180,
	}
	q, err := buildCountRatePromQL(f, "rate", promOpts{})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"sum by (http_route) (rate(", `host_name="pod-alpha-7f9c"`, "service_name=~", "_count"} {
		if !strings.Contains(q, want) {
			t.Errorf("%q yok: %s", want, q)
		}
	}
	if strings.Contains(q, "resource_") || strings.Contains(q, "k8s_") {
		t.Errorf("resource. öneki düşmedi ya da k8s_* eşleyicisi var: %s", q)
	}
}
