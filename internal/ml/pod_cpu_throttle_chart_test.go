package ml

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

func TestThrottleChartWindow(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	start := now.Add(-2 * time.Hour)
	cases := []struct {
		name          string
		startNs, endN int64
		wantStep      int
		wantFrom      time.Time
		wantTo        time.Time
		ok            bool
	}{
		{"open: start−30m → now, 1 dk", start.UnixNano(), 0, 60, start.Add(-30 * time.Minute), now, true},
		{"resolved: end bound", start.UnixNano(), now.Add(-time.Hour).UnixNano(), 60, start.Add(-30 * time.Minute), now.Add(-time.Hour), true},
		{"end in future → now", start.UnixNano(), now.Add(time.Hour).UnixNano(), 60, start.Add(-30 * time.Minute), now, true},
		{"no start", 0, 0, 0, time.Time{}, time.Time{}, false},
		{"end before start−30m", start.UnixNano(), start.Add(-time.Hour).UnixNano(), 0, time.Time{}, time.Time{}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f, to, step, ok := ThrottleChartWindow(c.startNs, c.endN, now)
			if ok != c.ok {
				t.Fatalf("ok=%v", ok)
			}
			if !ok {
				return
			}
			if step != c.wantStep || !f.Equal(c.wantFrom) || !to.Equal(c.wantTo) {
				t.Fatalf("got %v→%v step %d", f, to, step)
			}
		})
	}
}

func TestThrottleChartWindowBoundedPoints(t *testing.T) {
	now := time.Unix(1_800_000_037, 0)
	for _, d := range []time.Duration{time.Minute, 3 * time.Hour, 5*time.Hour + 17*time.Minute, 26 * time.Hour, 6 * 24 * time.Hour, 40 * 24 * time.Hour} {
		f, to, step, ok := ThrottleChartWindow(now.Add(-d).UnixNano(), 0, now)
		if !ok {
			t.Fatalf("%v: not ok", d)
		}
		pts := int(to.Sub(f).Seconds())/step + 1
		if step%60 != 0 || pts > ThrottleChartMaxPoints || f.Unix()%int64(step) != 0 || to.Unix()%int64(step) != 0 {
			t.Fatalf("%v: step %d points %d from %v to %v", d, step, pts, f, to)
		}
		if to.Sub(f) > ThrottleChartMaxSpan+time.Duration(step)*time.Second {
			t.Fatalf("%v: span not bounded: %v", d, to.Sub(f))
		}
		if to.After(now) {
			t.Fatalf("%v: to after now", d)
		}
	}
}

func throttleEv(ev map[string]any) chstore.MLEvent {
	raw, _ := json.Marshal(ev)
	return chstore.MLEvent{Detector: detPodCPUThrottle, Evidence: string(raw)}
}

func TestThrottleChartTargetOf(t *testing.T) {
	tg, ok := ThrottleChartTargetOf(throttleEv(map[string]any{"cluster": "c-1", "clusterName": "ch-0", "namespace": "shop", "pod": "pod-a",
		"throttledPods": 9, "pods": []map[string]any{{"namespace": "shop", "pod": "pod-a"}, {"namespace": "shop", "pod": "pod-b"}}}))
	if !ok || tg.ClusterID != "c-1" || tg.ClusterName != "ch-0" || len(tg.Pods) != 2 || tg.Total != 9 {
		t.Fatalf("got %+v ok=%v", tg, ok)
	}
	// eski kanıt: yalnız öncü pod
	tg, ok = ThrottleChartTargetOf(throttleEv(map[string]any{"cluster": "c-1", "namespace": "shop", "pod": "pod-a"}))
	if !ok || len(tg.Pods) != 1 || tg.Total != 1 {
		t.Fatalf("lead only: %+v", tg)
	}
	if _, ok := ThrottleChartTargetOf(throttleEv(map[string]any{"namespace": "shop", "pod": "pod-a"})); ok {
		t.Fatal("no cluster must fail")
	}
	e := throttleEv(map[string]any{"cluster": "c-1", "namespace": "shop", "pod": "pod-a"})
	e.Detector = "pod_mem_leak"
	if _, ok := ThrottleChartTargetOf(e); ok {
		t.Fatal("other detector must fail")
	}
}

func TestThrottleChartExprSameShape(t *testing.T) {
	tg := ThrottleChartTarget{Pods: []leakKey{{"shop", "pod-a"}}}
	got := ThrottleChartExpr(tg, "")
	want := "max by (namespace, pod) (" + throttleRangeExpr(tg.Pods, "") + ")"
	if got != want || !strings.Contains(got, "container_cpu_cfs_throttled_periods_total") || !strings.Contains(got, `pod=~"pod-a"`) {
		t.Fatalf("expr %s", got)
	}
}

func TestThrottleChartTopCapAndMore(t *testing.T) {
	var rows []ThanosRangeSeries
	for i, peak := range []float64{0.2, 0.9, 0.55, 0.7, 0.95, 0.6, 0.8, 0.51} {
		rows = append(rows, ThanosRangeSeries{Labels: map[string]string{"pod": "pod-" + string(rune('a'+i))},
			Points: []chstore.SpanMetricPoint{{Time: 1, Value: 0.1}, {Time: 2, Value: peak}}})
	}
	rows = append(rows, ThanosRangeSeries{Labels: map[string]string{"pod": "pod-empty"}})
	s, more := ThrottleChartTop(rows, 3)
	if len(s) != ThrottleChartMaxPods || more != 2 {
		t.Fatalf("len %d more %d", len(s), more)
	}
	if s[0].GroupKey[0] != "pod-e" || s[0].Points[1].Value != 95 || s[1].GroupKey[0] != "pod-b" {
		t.Fatalf("order %v %v", s[0], s[1])
	}
	// kanıttaki toplam daha büyükse "+N" ondan
	if _, more := ThrottleChartTop(rows[:2], 12); more != 10 {
		t.Fatalf("more from total = %d", more)
	}
}

type fakeThrottleTh struct {
	cls  []ThanosCluster
	expr string
}

func (f *fakeThrottleTh) Clusters() []ThanosCluster { return f.cls }
func (f *fakeThrottleTh) Instant(context.Context, string, string, time.Time) ([]ThanosSample, error) {
	return nil, nil
}
func (f *fakeThrottleTh) Range(_ context.Context, _ string, expr string, _, _ time.Time, _ time.Duration) ([]ThanosRangeSeries, error) {
	f.expr = expr
	return nil, nil
}

func TestThrottleChartRead(t *testing.T) {
	tg := ThrottleChartTarget{ClusterID: "c-1", Pods: []leakKey{{"shop", "pod-a"}}}
	if _, _, err := ThrottleChartRead(context.Background(), nil, tg, time.Unix(0, 0), time.Unix(60, 0), 60); err != ErrThrottleChartNoSource {
		t.Fatalf("nil th: %v", err)
	}
	f := &fakeThrottleTh{cls: []ThanosCluster{{ID: "c-2"}}}
	if _, _, err := ThrottleChartRead(context.Background(), f, tg, time.Unix(0, 0), time.Unix(60, 0), 60); err != ErrThrottleChartNoCluster {
		t.Fatalf("missing cluster: %v", err)
	}
	f.cls = append(f.cls, ThanosCluster{ID: "c-1", NamespaceFilter: "shop"})
	_, expr, err := ThrottleChartRead(context.Background(), f, tg, time.Unix(0, 0), time.Unix(60, 0), 60)
	if err != nil || expr != f.expr || !strings.Contains(expr, "namespace=~") {
		t.Fatalf("read: %v %s", err, expr)
	}
}
