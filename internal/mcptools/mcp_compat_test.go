package mcptools

// Dış MCP istemcisinin okuduğu alanlar sohbet için yapılan kısaltmayla
// kaybolmaz: eski ad ve değer kalır, doğru birimli alan yanına eklenir.

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/thanos"
)

func compatMap(t *testing.T, v any) map[string]any {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func wantKeys(t *testing.T, what string, m map[string]any, keys ...string) {
	t.Helper()
	for _, k := range keys {
		if _, ok := m[k]; !ok {
			t.Errorf("%s: %q alanı yok: %v", what, k, m)
		}
	}
}

func TestExternalMetricsForSpanKeepsRawSeries(t *testing.T) {
	at := time.Unix(1_800_000_000, 0)
	from, to := at.Add(-time.Hour), at.Add(time.Hour)
	var pts []chstore.SpanMetricPoint
	for i := 0; i < 40; i++ {
		pts = append(pts, chstore.SpanMetricPoint{Time: from.Add(time.Duration(i) * 3 * time.Minute).UnixNano(), Value: float64(i) + 0.123456789})
	}
	in := []chstore.SpanMetricSeries{{GroupKey: []string{"p99"}, Points: pts}}
	a := getMetricsForSpanArgs{Service: "s", AtUnixNs: at.UnixNano()}

	ext := spanPivotPayload(a, from, to, 3600, in, false)
	if ext["from_ns"] != from.UnixNano() || ext["to_ns"] != to.UnixNano() {
		t.Errorf("pencere: %v %v", ext["from_ns"], ext["to_ns"])
	}
	m := compatMap(t, ext)
	wantKeys(t, "dış", m, "service", "from_ns", "to_ns", "window_s", "metrics", "count", "at_iso", "from_iso", "to_iso", "summary")
	row := m["metrics"].([]any)[0].(map[string]any)
	wantKeys(t, "ham seri", row, "groupKey", "points")
	if p := row["points"].([]any); len(p) != 40 || p[1].(map[string]any)["value"] != 1.123456789 {
		t.Errorf("ham noktalar değişti: %d", len(p))
	}

	chat := compatMap(t, spanPivotPayload(a, from, to, 3600, in, true))
	// from_ns / to_ns sohbette de gerekli: hata oranı grafiği onları okur.
	wantKeys(t, "sohbet", chat, "from_ns", "to_ns", "window_s", "metrics")
	if p := chat["metrics"].([]any)[0].(map[string]any)["points"].([]any); len(p) > spanPivotPoints || chat["summary"] != nil {
		t.Errorf("sohbet gövdesi kısalmadı: %d nokta", len(p))
	}
}

func TestExternalCorrelatedChangesKeepOldFields(t *testing.T) {
	var in []chstore.ChangedService
	for i := 0; i < 14; i++ {
		in = append(in, chstore.ChangedService{Service: "s", Direction: chstore.ChangeWorse, BaselineErr: 0.05, CurrentErr: 0.0488123, ErrDeltaPct: 3, RateDeltaPct: 80, P99DeltaPct: -33})
	}
	ext := compatMap(t, correlatedChangesBody(in, false))
	rows := ext["changes"].([]any)
	if len(rows) != 14 || ext["count"] != 14.0 {
		t.Fatalf("dış istemcinin satırları kırpıldı: %d", len(rows))
	}
	r := rows[0].(map[string]any)
	wantKeys(t, "dış satır", r, "service", "baselineRate", "currentRate", "rateDeltaPct", "baselineErrorRate", "currentErrorRate", "errDeltaPct",
		"baselineP99Ms", "currentP99Ms", "p99DeltaPct", "score", "reasons", "direction")
	if r["currentErrorRate"] != 0.0488123 || r["current_error_rate_pct"] != 4.88 || r["direction"] != string(chstore.ChangeWorse) || r["direction_detail"] != "traffic_up" {
		t.Errorf("dış satır: %v", r)
	}
	chat := correlatedChangesBody(in, true)
	if chat["count"] != correlatedChangesMax || chat["total"] != 14 {
		t.Errorf("sohbet satırı: %v / %v", chat["count"], chat["total"])
	}
}

func TestExternalDeployDiffKeepsOldFields(t *testing.T) {
	im := &chstore.DeployImpact{Service: "s", Version: "v2", DeployTimeNs: 1_800_000_000_123_456_789, WindowSec: 600,
		Before: chstore.DeployImpactStats{Count: 400, RPS: 1.234567, ErrorRate: 0.0123456, P99Ms: 10, AvgMs: 5},
		After:  chstore.DeployImpactStats{Count: 500, RPS: 2, ErrorRate: 0.02, P99Ms: 20, AvgMs: 6}, P99DeltaPct: 100, AvgDeltaPct: 20, ErrorRateDeltaPct: 0.76544}
	named := deployDiffPayload(im)["impact"].(map[string]any)
	out := deployImpactCompat(im, named)
	wantKeys(t, "impact", out, "service", "version", "deployTimeNs", "windowSec", "before", "after", "p99DeltaPct", "avgDeltaPct", "errorRateDeltaPct",
		"deploy_time_iso", "error_rate_delta_points")
	if out["deployTimeNs"] != im.DeployTimeNs || out["errorRateDeltaPct"] != 0.76544 {
		t.Errorf("eski değerler: %v", out)
	}
	b := out["before"].(map[string]any)
	wantKeys(t, "before", b, "count", "rps", "errorRate", "p99Ms", "avgMs", "error_rate_pct", "calls")
	if b["errorRate"] != 0.0123456 || b["error_rate_pct"] != 1.23 {
		t.Errorf("before: %v", b)
	}
}

func TestExternalClusterMetricKeepsWindowAndPoints(t *testing.T) {
	d := Deps{ClusterMetrics: &fakeClusterMetrics{}, Clusters: func() []ClusterRef { return []ClusterRef{{ID: "c", Name: "c"}} }}
	tool := toolByName(t, ToolList(d), "cluster_metric")
	args := json.RawMessage(`{"kind":"pod","cluster":"c","namespace":"n","pod":"p"}`)
	out, err := tool.Handler(context.Background(), args)
	if err != nil {
		t.Fatal(err)
	}
	m := out.(map[string]any)
	wantKeys(t, "dış", m, "fromNs", "toNs", "from_iso", "to_iso", "averages")
	if n := len(m["points"].([]thanos.TrendPoint)); n != clusterMetricPoints {
		t.Errorf("dış istemci %d nokta aldı", n)
	}
	out, err = tool.Handler(WithChatReads(context.Background()), args)
	if err != nil {
		t.Fatal(err)
	}
	if n := len(out.(map[string]any)["points"].([]thanos.TrendPoint)); n != clusterMetricChat {
		t.Errorf("sohbet %d nokta aldı", n)
	}
}

// Dedektör pencerenin 12 katını taban okur: varsayılan büyürse her varsayılan
// çağrı Elasticsearch'te o kadar fazla log tarar.
func TestLogPatternsDefaultWindow(t *testing.T) {
	if logPatternDefaultS != 300 || snapLogPatternWindow(logPatternDefaultS) != 5*time.Minute {
		t.Errorf("varsayılan pencere %d sn", logPatternDefaultS)
	}
	if n := logPatternsNote(logPatternDefaultS, 300, 0); !containsAll(n, "last 300 s") {
		t.Errorf("okunan pencere yazılmıyor: %s", n)
	}
}
