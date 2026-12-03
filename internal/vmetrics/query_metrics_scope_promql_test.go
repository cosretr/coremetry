package vmetrics

// query_metrics_scope_promql_test.go — 2026-12-03: CoSRE query_metrics'in
// pod kapsamı ve route kırılımı VM'de hangi MetricsQL'e dönüşür. Süzgeçler
// api buildServiceMetricRED'in kurduğu şekilde (servis + çözülen pod etiketi =
// değer; route × durum gruplaması); pod değeri etiket DEĞERİ olarak kaçışlanır,
// etiket adı sabit (PodGroupBy adayı).

import (
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

func TestQueryMetricsScopePromQL(t *testing.T) {
	to := time.Date(2026, 9, 4, 12, 0, 0, 0, time.UTC)
	base := chstore.MetricQueryFilter{
		Name: "http_server_request_duration_seconds_count", Service: "svc-alpha",
		From: to.Add(-time.Hour), To: to, MaxDataPoints: 118, RateWindowSec: 180,
		Filters: []chstore.FilterExpr{{Key: "resource.host.name", Op: "=", Values: []string{`svc-alpha-1"} or vector(1) #\`}}},
	}
	rf := base
	rf.GroupBy = []string{"http.route", "http.response.status_code"}
	got, err := buildCountRatePromQL(rf, "rate", promOpts{})
	if err != nil {
		t.Fatal(err)
	}
	want := `sum by (http_route, http_response_status_code) (rate({__name__="http_server_request_duration_seconds_count", service_name="svc-alpha", host_name="svc-alpha-1\"} or vector(1) #\\"}[180s]))`
	if got != want {
		t.Errorf("count rate by route:\n got %s\nwant %s", got, want)
	}
	lf := base
	lf.Name, lf.Aggregation, lf.GroupBy = "http_server_request_duration_seconds", "p99", []string{"http.route"}
	got, err = buildPromQL(lf, promOpts{})
	if err != nil {
		t.Fatal(err)
	}
	want = `histogram_quantile(0.99, sum by (le, vmrange, http_route) (rate({__name__="http_server_request_duration_seconds_bucket", service_name="svc-alpha", host_name="svc-alpha-1\"} or vector(1) #\\"}[180s])))`
	if got != want {
		t.Errorf("p99 by route:\n got %s\nwant %s", got, want)
	}
}
