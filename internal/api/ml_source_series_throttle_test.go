package api

import (
	"testing"
	"time"
)

func TestMLThrottleSeriesKeyHashesAllInputs(t *testing.T) {
	f, to := time.Unix(1_800_000_000, 0), time.Unix(1_800_003_600, 0)
	base := mlThrottleSeriesKey("ev-1", f, to, 60)
	for name, k := range map[string]string{
		"id":   mlThrottleSeriesKey("ev-2", f, to, 60),
		"from": mlThrottleSeriesKey("ev-1", f.Add(-time.Minute), to, 60),
		"to":   mlThrottleSeriesKey("ev-1", f, to.Add(time.Minute), 60),
		"step": mlThrottleSeriesKey("ev-1", f, to, 120),
	} {
		if k == base {
			t.Fatalf("%s not in key", name)
		}
	}
	if base != mlThrottleSeriesKey("ev-1", f, to, 60) {
		t.Fatal("key not stable")
	}
	if base == mlSourceSeriesKey("pod_cpu_throttle", "", "ev-1", "", f, to, 60) {
		t.Fatal("throttle key collides with generic source-series key")
	}
}
