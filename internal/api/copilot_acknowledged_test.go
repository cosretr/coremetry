package api

import (
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// Üstlenilmiş Problem CoSRE kanıtında sayılır ve öyle işaretlenir.
func TestProblemsEvidenceMarksAcknowledged(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	mk := func(svc, status string) chstore.Problem {
		return chstore.Problem{Service: svc, RuleName: "p99", Severity: "critical", Priority: "P1", Status: status,
			StartedAt: now.Add(-time.Hour).UnixNano()}
	}
	got := renderProblemsEvidenceTR([]chstore.Problem{mk("orders-api", "acknowledged"), mk("cart-api", "open")}, "", "", now, problemsTotal{n: 2, known: true})
	if !strings.Contains(got, "toplam 2") || strings.Count(got, "üstlenildi, sürüyor") != 1 {
		t.Errorf("sayım ya da işaret eksik:\n%s", got)
	}
	for _, l := range strings.Split(got, "\n") {
		if strings.Contains(l, "cart-api") && strings.Contains(l, "üstlenildi") {
			t.Errorf("yeni Problem üstlenilmiş görünmemeli: %s", l)
		}
	}
}
