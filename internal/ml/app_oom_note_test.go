package ml

import (
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// P2 OOMKilled Problem'ine eklenen P1 düzeyindeki bellek hatası önceliği taşır;
// okuma düşerse öncelik inmez, hata bitince iner.
func TestAddAppOOMNotes(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	owner := chstore.Problem{ID: MLSvcRulePrefix + "orders", RuleID: MLSvcRulePrefix + "orders", Service: "orders", Metric: chstore.MLOOMMetric,
		Severity: "critical", Status: "open", Value: 1, Threshold: 4, StartedAt: now.UnixNano(), Description: chstore.MLPodOOMSentence("orders", 1, 1, 512)}
	member := func(sev string) []chstore.MLEvent {
		row := chstore.Problem{RuleID: chstore.RuleAppOOM, Service: "orders", Severity: sev, Value: 5, Threshold: 2}
		return []chstore.MLEvent{chstore.NewMemberEvent(chstore.MLDetMemberAppOOM, row, owner, now.UnixNano(), now.UnixNano(), false)}
	}
	noted := owner
	noted.Description += " Uygulama da birden çok kez bellek hatası verdi (5 istek)."
	for _, c := range []struct {
		name   string
		evs    []chstore.MLEvent
		unread bool
		open   chstore.Problem
		want   string
	}{
		{"yalnız OOMKilled", nil, false, owner, "P2"},
		{"bir kez", member("warning"), false, owner, "P2"},
		{"tekrar etti", member("critical"), false, owner, "P1"},
		{"okunamadı, önceki karar kalır", nil, true, noted, "P1"},
		{"bitti", nil, false, noted, "P2"},
	} {
		in := []svcProblemIn{{Service: "orders", Metric: chstore.MLOOMMetric, Desc: owner.Description}, {Service: "x", Metric: "p50_ms", Desc: "d"}}
		in[0].RTAlt = map[string]svcRTAlt{"p90_ms": {Desc: "a"}}
		addAppOOMNotes(in, c.evs, c.unread, []chstore.Problem{c.open}, now)
		p := owner
		p.Description = in[0].Desc
		if got, why, _ := chstore.PreviewProblemPriorityMsg(p, 0, chstore.DefaultProblemPriority()); got != c.want {
			t.Errorf("%s: %s (%s) %q", c.name, got, why, p.Description)
		}
		// Satırın ölçüsü hata oranına dönse de öncelik kalır.
		q := p
		q.Metric, q.Value, q.Threshold = "error_rate", 6, 5
		if got, _, _ := chstore.PreviewProblemPriorityMsg(q, 0, chstore.DefaultProblemPriority()); c.want == "P1" && got != "P1" {
			t.Errorf("%s: ölçü değişince %s", c.name, got)
		}
		if (in[0].RTAlt["p90_ms"].Desc != "a") != (c.want == "P1") {
			t.Errorf("%s: yedek ölçünün açıklaması %q", c.name, in[0].RTAlt["p90_ms"].Desc)
		}
		if in[1].Desc != "d" || chstore.StripRequestSplit(p.Description) != owner.Description {
			t.Errorf("%s: manşet bozuldu: %q", c.name, chstore.StripRequestSplit(p.Description))
		}
	}
}
