package evaluator

import (
	"fmt"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/vmetrics"
)

func TestPlanHostDisks(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	disk := func(host string, pct float64) vmetrics.HostDiskUsage {
		return vmetrics.HostDiskUsage{Host: host, Service: "svc-" + host, Drive: "C:", UsedPct: pct, FreeBytes: 3 << 30}
	}
	cur := func(host string) map[string]*chstore.Problem {
		id := hostDiskProblemID(host, "C:")
		return map[string]*chstore.Problem{id: {ID: id, RuleID: chstore.RuleHostDisk, Severity: "warning", Status: "open", StartedAt: 7, Value: 90}}
	}
	for name, c := range map[string]struct {
		disks     []vmetrics.HostDiskUsage
		open      map[string]*chstore.Problem
		complete  bool
		o, rf, rs int
	}{
		"eşik altında":               {[]vmetrics.HostDiskUsage{disk("a", 84.9)}, nil, true, 0, 0, 0},
		"eşikte açılır":              {[]vmetrics.HostDiskUsage{disk("a", 85)}, nil, true, 1, 0, 0},
		"bantta açık kalır":          {[]vmetrics.HostDiskUsage{disk("a", 83.5)}, cur("a"), true, 0, 1, 0},
		"bandın altında kapanır":     {[]vmetrics.HostDiskUsage{disk("a", 82.9)}, cur("a"), true, 0, 0, 1},
		"kaldırılan sunucu kapanır":  {[]vmetrics.HostDiskUsage{disk("b", 10)}, cur("a"), true, 0, 0, 1},
		"yarım okumada kapanmaz":     {[]vmetrics.HostDiskUsage{disk("b", 10)}, cur("a"), false, 0, 0, 0},
		"kaynak susunca kapanmaz":    {nil, cur("a"), true, 0, 0, 0},
		"dolu sunucu tek kez açılır": {[]vmetrics.HostDiskUsage{disk("a", 99)}, cur("a"), true, 0, 1, 0},
	} {
		o, rf, rs := planHostDisks(c.disks, c.open, c.complete, now)
		if len(o) != c.o || len(rf) != c.rf || len(rs) != c.rs {
			t.Errorf("%s: açılan %d, tazelenen %d, kapanan %d", name, len(o), len(rf), len(rs))
		}
		for _, p := range rf {
			if p.StartedAt != 7 || p.Status != "open" {
				t.Errorf("%s: tazeleme başlangıcı ya da durumu değiştirdi: %+v", name, p)
			}
		}
	}
	o, _, _ := planHostDisks([]vmetrics.HostDiskUsage{disk("app-01", 97.2)}, nil, true, now)
	if p := o[0]; p.Severity != "warning" || p.Service != "svc-app-01" || p.Description != "C: diski %97 dolu, 3.0 GB boş · sunucu app-01" {
		t.Errorf("%+v", p)
	}
	// Bildirim yok: yaşlanınca yükseltme bildirim gönderirdi.
	if !escalationExempt(chstore.RuleHostDisk) {
		t.Error("disk Problem'i yükseltmeden muaf değil")
	}
	if p := o[0]; chstore.ProblemCategory(p) != chstore.CategoryResource || chstore.ProblemBubbleMode(&p) != chstore.BubbleModeNone {
		t.Errorf("sınıf: %s, %s", chstore.ProblemCategory(p), chstore.ProblemBubbleMode(&p))
	}
	many := make([]vmetrics.HostDiskUsage, 200)
	for i := range many {
		many[i] = disk(fmt.Sprint("h", i), 95)
	}
	if o, _, _ := planHostDisks(many, nil, true, now); len(o) != hostDiskMaxNew {
		t.Errorf("tur tavanı: %d", len(o))
	}
}
