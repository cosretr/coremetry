package chstore

import "testing"

func TestProblemMetricUnit(t *testing.T) {
	for metric, want := range map[string]string{
		"error_rate": "%", "ERROR_RATE": "%", "cpu_pct": "%",
		"p99_ms": " ms", "latency_p95": " ms", "rps": " req/s", "throughput": " req/s",
		"queue_depth": "",
	} {
		if got := ProblemMetricUnit(metric); got != want {
			t.Errorf("ProblemMetricUnit(%q) = %q, want %q", metric, got, want)
		}
	}
}

// Denetim 2026-12-19 S1 (B5): ML terfi satırı error_rate'i kesir saklar.
func TestProblemDisplayScalesPromotedErrorRate(t *testing.T) {
	cases := []struct {
		p        Problem
		v, thr   float64
		wantUnit string
	}{
		{Problem{RuleID: "anomaly-auto:svc:api-gateway", Metric: "error_rate", Value: 0.0133, Threshold: 0.005}, 1.33, 0.5, "%"},
		{Problem{RuleID: "builtin:err-critical", Metric: "error_rate", Value: 22, Threshold: 15}, 22, 15, "%"},
		{Problem{RuleID: "anomaly-auto:svc:x", Metric: "p50_ms", Value: 242.6, Threshold: 135}, 242.6, 135, " ms"},
		{Problem{RuleID: "anomaly:ext:1", Metric: "error_rate", Value: 3, Threshold: 1}, 3, 1, "%"},
	}
	for _, c := range cases {
		v, thr, u := ProblemDisplay(c.p)
		if d := v - c.v; d > 1e-9 || d < -1e-9 {
			t.Errorf("%s value = %v, want %v", c.p.RuleID, v, c.v)
		}
		if d := thr - c.thr; d > 1e-9 || d < -1e-9 {
			t.Errorf("%s threshold = %v, want %v", c.p.RuleID, thr, c.thr)
		}
		if u != c.wantUnit {
			t.Errorf("%s unit = %q, want %q", c.p.RuleID, u, c.wantUnit)
		}
	}
}
