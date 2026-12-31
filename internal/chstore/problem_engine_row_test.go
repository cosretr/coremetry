package chstore

import (
	"strings"
	"testing"
	"time"
)

func engineRow(prio string) Problem {
	return Problem{ID: "pm:ab:1", RuleID: "pm:slow", RuleName: "orders servisi yavaşladı", Service: "orders", Severity: EngineSeverity(prio), Status: "open",
		StartedAt: 1, Metric: "p90_ms", Value: 900, Threshold: 100, Comparator: ">=",
		Description: strings.Join([]string{"orders servisi yavaşladı", "Etkilenen: shop", EnginePriorityLine(prio, "çok istek"), EngineEntityLine("svc:orders")}, "\n")}
}

// Önceliği motor verir: ne oran, ne açık kalma süresi, ne tür kuralı değiştirir.
func TestEngineRowPriorityIsFinal(t *testing.T) {
	now := int64(400 * time.Hour)
	for _, prio := range []string{"P1", "P2", "P3"} {
		p := engineRow(prio)
		if got, why := PreviewProblemPriority(p, now, ProblemPriorityConfig{}); got != prio || why != "çok istek" {
			t.Errorf("%s → %s %q", prio, got, why)
		}
		p.Priority = prio
		if got := NotifyViewPriority(p, nil); got != prio {
			t.Errorf("bildirim görünümü %s → %s", prio, got)
		}
	}
	bad := engineRow("P2")
	bad.Description = ""
	if got := EngineRowPriority(bad); got != "P2" {
		t.Errorf("okunamayan satır: %s", got)
	}
}

func TestEngineRowClassification(t *testing.T) {
	for slug, cat := range map[string]string{"unavail": CategoryAvailability, "error": CategoryError, "slow": CategorySlowdown, "resource": CategoryResource} {
		p := engineRow("P2")
		p.RuleID = "pm:" + slug
		if got := ProblemCategory(p); got != cat {
			t.Errorf("%s kategori %s", slug, got)
		}
		if ProblemNotifyKind(p) != NotifyKindProblem || ProblemMergeClass(p.RuleID) != MergeSeparate {
			t.Errorf("%s tür/birleşme", slug)
		}
		if k := classifyProblem(p); k.kind != "engine" || k.family == "" {
			t.Errorf("%s sınıf %+v", slug, k)
		}
	}
}

// Motorun kendi nedeniyle kapanan satır ÇÖZÜLDÜ göndermez; arıza bitince gönderir.
func TestEngineClosedReasons(t *testing.T) {
	end := int64(time.Hour)
	for why, quiet := range map[string]bool{EngineClosedOff: true, EngineClosedMerged: true, EngineClosedDropped: true, "normale döndü": false} {
		p := engineRow("P1")
		p.Status, p.ResolvedAt = "resolved", &end
		p.Description += "\n" + EngineClosedLine(why)
		v := ResolvedNotifyVerdict(ResolvedNotifyInput{Problem: p}, time.Unix(0, end)).Verdict
		if EngineQuietClosed(p) != quiet || (v == ResolvedNotifyNA) != quiet {
			t.Errorf("%q: sessiz %v, hüküm %v", why, EngineQuietClosed(p), v)
		}
	}
}
