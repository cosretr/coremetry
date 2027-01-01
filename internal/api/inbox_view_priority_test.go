package api

import (
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// Operatör (2027-01-01): "aynı Problem listede P3, detayda P2 çıkıyor."
// Listedeki satır kaynağın önceliğini taşır; yalnız anomali OLAY satırı P3.
func TestApplyInboxViewPriority(t *testing.T) {
	for _, kind := range []string{"problem", "incident", "exception", "httperror", "anomaly"} {
		for _, prio := range []string{"P1", "P2", "P3"} {
			items := []InboxItem{{Kind: kind, Priority: prio, PriorityReason: "kaynak"}}
			applyInboxViewPriority(items)
			want := prio
			if kind == "anomaly" {
				want = "P3"
			}
			if items[0].Priority != want {
				t.Errorf("%s %s → %s, want %s", kind, prio, items[0].Priority, want)
			}
			forced := want != prio
			if got := items[0].PriorityReason; (got != "kaynak") != forced || (forced && !strings.Contains(got, prio)) {
				t.Errorf("%s %s gerekçe %q", kind, prio, got)
			}
		}
	}
}

// Liste ile detay AYNI zincirden okur: her kural ailesinde satırın önceliği
// EnrichProblemsWithPriority'nin verdiğidir; P1 çipi, yalnız-P1 süzgeci ve
// CoSRE rozeti aynı Problem'leri sayar.
func TestInboxRowKeepsDetailPriority(t *testing.T) {
	now := time.Now().UnixNano()
	var probs []chstore.Problem
	for _, rule := range notifyPrioRules {
		probs = append(probs, chstore.Problem{ID: rule, RuleID: rule, Severity: "critical", Status: "open",
			Value: 10, Threshold: 1, StartedAt: now - int64(10*time.Minute)})
	}
	detail := chstore.EnrichProblemsWithPriority(probs)
	var items []InboxItem
	for _, p := range detail {
		items = append(items, problemToInbox(p))
	}
	applyInboxViewPriority(items)
	p1, badge := 0, []inboxBadgeRow{}
	for i, it := range items {
		if it.Priority != detail[i].Priority {
			t.Errorf("%s: liste %s, detay %s", detail[i].RuleID, it.Priority, detail[i].Priority)
		}
		if it.Priority == "P1" {
			p1++
		}
		badge = append(badge, inboxBadgeRow{Kind: it.Kind, Priority: it.Priority, Status: it.Status})
	}
	badge = append(badge, inboxBadgeRow{"exception", "P1", "open"}, inboxBadgeRow{"problem", "P1", "acknowledged"})
	counts := inboxFacetCounts(items)
	only := applyInboxFacets(append([]InboxItem(nil), items...), inboxKindsAll, []string{"P1"})
	if p1 == 0 || counts["P1"] != p1 || len(only) != p1 || p1OpenProblems(badge) != p1 {
		t.Errorf("P1: satır %d, çip %d, süzgeç %d, CoSRE %d", p1, counts["P1"], len(only), p1OpenProblems(badge))
	}
}

// Sıra pini: öncelik facet sayaçlarından ÖNCE kesinleşir.
func TestInboxViewPriorityBeforeFacetCounts(t *testing.T) {
	src := readSrc(t, "inbox.go")
	prio := strings.Index(src, "\t\tapplyInboxViewPriority(items)")
	counts := strings.Index(src, "counts := inboxFacetCounts(items)")
	if prio < 0 || counts < 0 || prio > counts {
		t.Fatalf("applyInboxViewPriority (%d) inboxFacetCounts'tan (%d) önce çağrılmalı", prio, counts)
	}
}
