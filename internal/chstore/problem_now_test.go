package chstore

import (
	"strings"
	"testing"
)

func TestProblemNowPlan(t *testing.T) {
	base := Problem{RuleID: "builtin-error-rate-15pct", Service: "orders", Kind: "service", Status: "open", Metric: "error_rate"}
	with := func(f func(*Problem)) Problem { p := base; f(&p); return p }
	for name, c := range map[string]struct {
		p  Problem
		ok bool
	}{
		"hata oranı":     {base, true},
		"üstlenilen":     {with(func(p *Problem) { p.Status = "acknowledged" }), true},
		"p99":            {with(func(p *Problem) { p.Metric = "p99_ms" }), true},
		"kuyruk p99":     {with(func(p *Problem) { p.Metric = "mq_consume_p99_ms" }), true},
		"ham span ister": {with(func(p *Problem) { p.Metric = "http_p99_ms" }), false},
		"sayaç":          {with(func(p *Problem) { p.Metric = "error_count" }), false},
		"çözülmüş":       {with(func(p *Problem) { p.Status = "resolved" }), false},
		"pod":            {with(func(p *Problem) { p.Pod = "orders-0" }), false},
		"veritabanı":     {with(func(p *Problem) { p.Kind = "db" }), false},
		"ML":             {with(func(p *Problem) { p.RuleID = "anomaly-auto:x" }), false},
		"monitör":        {with(func(p *Problem) { p.RuleID = "monitor:1" }), false},
		"bilinmeyen":     {with(func(p *Problem) { p.Metric = "heap_pct" }), false},
	} {
		plan, ok := problemNowPlan(c.p, "spanmetrics_1m")
		if ok != c.ok {
			t.Errorf("%s: ok=%v", name, ok)
		}
		if !ok {
			continue
		}
		for _, want := range []string{"service_name IN (?)", "time_bucket >= ?", "LIMIT", "max_execution_time"} {
			if !strings.Contains(plan.sql, want) {
				t.Errorf("%s: %q yok:\n%s", name, want, plan.sql)
			}
		}
		if strings.Contains(plan.sql, "FROM spans") {
			t.Errorf("%s: ham span okunmaz", name)
		}
	}
}
