package vmetrics

import (
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

func TestWindowsDisksQuery(t *testing.T) {
	expr, err := buildLatest(LatestQuery{Filter: hostDiskFilter(time.Unix(1_700_000_000, 0))}, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, must := range []string{"system_filesystem_usage", `mountpoint=~"[A-Za-z]:.*"`, `state=~"used|free"`, `type!~"CDFS|UDF"`, "[300s]", "[86400s]"} {
		if !strings.Contains(expr, must) {
			t.Errorf("%q yok: %s", must, expr)
		}
	}
}

func TestFoldWindowsDisks(t *testing.T) {
	row := func(host, svc, drive, state string, v float64) chstore.SpanMetricSeries {
		return chstore.SpanMetricSeries{GroupKey: []string{host, svc, drive, state}, Points: []chstore.SpanMetricPoint{{Value: v}}}
	}
	got := foldWindowsDisks([]chstore.SpanMetricSeries{
		row("app-02", "", "C:", "used", 50), row("app-02", "", "C:", "free", 50),
		row("app-01", "orders", "E:", "used", 90), row("app-01", "orders", "E:", "free", 10),
		row("app-01", "eski-ad", "E:", "used", 80), row("app-01", "eski-ad", "E:", "free", 20),
		row("app-01", "orders", "D:", "used", 90), // free gelmedi: doluluk bilinmiyor
		row("", "x", "C:", "used", 1), row("", "x", "C:", "free", 1),
	})
	want := []HostDiskUsage{{"app-01", "orders", "E:", 90, 10}, {"app-02", "app-02", "C:", 50, 50}}
	if len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
		t.Errorf("%+v", got)
	}
}
