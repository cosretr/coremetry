package vmetrics

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

func TestHostServicesQuery(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	expr := func(f chstore.MetricQueryFilter) string {
		t.Helper()
		e, err := buildLatest(LatestQuery{Filter: f}, "")
		if err != nil {
			t.Fatal(err)
		}
		return e
	}
	e := expr(hostServiceFilter(HostServiceDownMetric, now, HostServiceRecent, []string{"host.name", "name"}, nil, nil))
	for _, must := range []string{"windows_service_down_time_seconds", "by (host_name, name)", "[900s]"} {
		if !strings.Contains(e, must) {
			t.Errorf("%q yok: %s", must, e)
		}
	}
	e = expr(hostServiceFilter(HostServiceStatusMetric, now, HostServiceKeep, []string{"host.name"}, []string{"app-01"}, []string{"MSSQL$PAY"}))
	for _, must := range []string{"windows_service_status", `host_name="app-01"`, "MSSQL", "[86400s]"} {
		if !strings.Contains(e, must) {
			t.Errorf("%q yok: %s", must, e)
		}
	}
	// Uzun liste sorguya yazılmaz.
	if e = expr(hostServiceFilter(HostServiceStatusMetric, now, HostServiceKeep, []string{"host.name"}, slices.Repeat([]string{"app"}, 501), nil)); strings.Contains(e, "app|app") {
		t.Error("501 sunucu adı sorguda")
	}
}

func TestFoldHostServicesDown(t *testing.T) {
	row := func(host, svc, name, display, code, ran string, v float64) chstore.SpanMetricSeries {
		return chstore.SpanMetricSeries{GroupKey: []string{host, svc, name, display, code, ran}, Points: []chstore.SpanMetricPoint{{Value: v}}}
	}
	got := foldHostServicesDown([]chstore.SpanMetricSeries{
		row("app-02", "", "Pay", "", "1053", "false", 60),
		// Hata kodu değişti: eski seri pencerede, yenisi sıfırdan sayar değil, kısa olan yenisidir.
		row("app-01", "orders", "Orders", "Orders Service", "1067", "true", 900), row("app-01", "orders", "Orders", "Orders Service", "1053", "false", 700),
		row("", "x", "Orders", "", "1", "true", 1),
	})
	want := []HostServiceDown{
		{"app-01", "orders", "Orders", "Orders Service", "1053", true, 700 * time.Second},
		{"app-02", "app-02", "Pay", "Pay", "1053", false, time.Minute},
	}
	if !slices.Equal(got, want) {
		t.Errorf("%+v", got)
	}
	if !got[0].Alarming() || got[1].Alarming() {
		t.Error("dikkat ölçütü")
	}
}
