package evaluator

import (
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

func TestPlanAppOOM(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	ago := func(m int) int64 { return now.Add(-time.Duration(m) * time.Minute).UnixNano() }
	hit := func(trace, pod string, m int) chstore.ExcGroup {
		return chstore.ExcGroup{Service: "orders", Namespace: "shop", Pod: pod, Key: "k", Count: 1, Requests: 1, Traces: []string{trace}, Kind: "heap", FirstNs: ago(m), LastNs: ago(m)}
	}
	hits := func(hs ...chstore.ExcGroup) map[string][]chstore.ExcGroup {
		return map[string][]chstore.ExcGroup{"orders": hs}
	}
	row := func(sev string) map[string]*chstore.Problem {
		return map[string]*chstore.Problem{"orders": {ID: "app-oom:orders", RuleID: chstore.RuleAppOOM, Service: "orders", Severity: sev, Status: "open", StartedAt: ago(40), Assignee: "ekip"}}
	}
	killed := map[string]*chstore.Problem{"orders": {ID: "anomaly-auto:svc:orders", Service: "orders", Metric: chstore.MLOOMMetric, Status: "open", StartedAt: ago(5)}}
	member := chstore.NewMemberEvent(chstore.MLDetMemberAppOOM, chstore.Problem{RuleID: chstore.RuleAppOOM, Service: "orders"}, *killed["orders"], ago(25), ago(3), false)
	joined := map[string]chstore.MLEvent{"orders": member}

	type want struct{ open, refresh, esc, resolve, events int }
	for _, c := range []struct {
		name         string
		hits         map[string][]chstore.ExcGroup
		open, killed map[string]*chstore.Problem
		joined       map[string]chstore.MLEvent
		w            want
		sev          string
	}{
		{"ilk hata", hits(hit("a", "p1", 1)), nil, nil, nil, want{open: 1}, "warning"},
		{"iki istek", hits(hit("a", "p1", 1), hit("b", "p1", 2)), nil, nil, nil, want{open: 1}, "critical"},
		{"açıkken tekrar etti", hits(hit("a", "p1", 1), hit("b", "p1", 9)), row("warning"), nil, nil, want{esc: 1}, "critical"},
		{"P1 geri inmez", hits(hit("a", "p1", 1)), row("critical"), nil, nil, want{refresh: 1}, "critical"},
		{"30 dk sessiz", nil, row("critical"), nil, nil, want{resolve: 1}, "critical"},
		{"OOMKilled açık: ayrı Problem yok", hits(hit("a", "p1", 1)), nil, killed, nil, want{events: 1}, ""},
		{"OOMKilled sonradan açıldı: kendi satırı ona katılır", hits(hit("a", "p1", 1)), row("warning"), killed, nil, want{events: 1, resolve: 1}, ""},
		{"eklenen hata bitti: olay kapanır", nil, nil, killed, joined, want{events: 1}, ""},
		{"OOMKilled kapandı: sayılmış hata yeniden açmaz", hits(hit("a", "p1", 4)), nil, nil, joined, want{}, ""},
		{"OOMKilled kapandı, yeni hata", hits(hit("a", "p1", 4), hit("b", "p1", 1)), nil, nil, joined, want{open: 1}, "warning"},
	} {
		p := planAppOOM(appOOMRow, c.hits, c.open, c.killed, c.joined, now)
		if got := (want{len(p.Open), len(p.Refresh), len(p.Escalated), len(p.Resolve), len(p.Events)}); got != c.w {
			t.Errorf("%s: %+v", c.name, got)
			continue
		}
		for _, r := range append(append(append([]chstore.Problem{}, p.Open...), p.Refresh...), p.Escalated...) {
			if r.Severity != c.sev || r.Pod != "p1" || r.Status != "open" {
				t.Errorf("%s: %+v", c.name, r)
			}
			if c.open != nil && (r.StartedAt != ago(40) || r.Assignee != "ekip") {
				t.Errorf("%s: satırın başlangıcı / sahibi korunmadı: %+v", c.name, r)
			}
		}
		for _, r := range p.Resolve {
			if r.Status != "resolved" || r.ResolvedAt == nil {
				t.Errorf("%s: %+v", c.name, r)
			}
		}
		for _, ev := range p.Events {
			if chstore.MLEventProblemID(ev) != "anomaly-auto:svc:orders" || ev.Detector != chstore.MLDetMemberAppOOM {
				t.Errorf("%s: %+v", c.name, ev)
			}
		}
	}
	// Katılan olayın başlangıcı pencereyle kaymaz.
	if ev := planAppOOM(appOOMRow, hits(hit("a", "p1", 1)), nil, killed, joined, now).Events[0]; ev.StartedAt != ago(25) {
		t.Errorf("başlangıç kaydı: %d", ev.StartedAt)
	}
}

// Sahip, ölçüsü hata oranına dönse de aynı satırdır; yabancı ailenin Problem'i
// sahip olmaz.
func TestAppOOMOwners(t *testing.T) {
	now := time.Unix(1_800_000_000, 0).UnixNano()
	ml := func(svc, metric string) chstore.Problem {
		id := "anomaly-auto:svc:" + svc
		return chstore.Problem{ID: id, RuleID: id, Service: svc, Metric: metric, Status: "open"}
	}
	rows := []chstore.Problem{ml("a", chstore.MLOOMMetric), ml("b", "error_rate"), ml("c", "error_rate"), ml("d", "error_rate"),
		{ID: "anomaly:e:error_rate", RuleID: "anomaly:e:error_rate", Service: "e", Status: "open"}}
	member := func(det, svc string, owner chstore.Problem) chstore.MLEvent {
		ev := chstore.NewMemberEvent(chstore.MLDetMemberAppOOM, chstore.Problem{RuleID: chstore.RuleAppOOM, Service: svc}, owner, now, now, false)
		ev.Detector = det
		return ev
	}
	pod := member(chstore.MLDetPodOOM, "c", rows[2])
	pod.Evidence = `{"svcShadow":{"live":true,"problemId":"anomaly-auto:svc:c"}}`
	got := appOOMOwners(chstore.NewOpenProblems(rows), []chstore.MLEvent{member(chstore.MLDetMemberAppOOM, "b", rows[1]), pod, member(chstore.MLDetMemberAppOOM, "e", rows[4])}, now)
	for svc, want := range map[string]bool{"a": true, "b": true, "c": true, "d": false, "e": false} {
		if (got[svc] != nil) != want {
			t.Errorf("%s: sahip %v, istenen %v", svc, got[svc] != nil, want)
		}
	}
}
