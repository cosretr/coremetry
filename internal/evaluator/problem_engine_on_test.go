package evaluator

import (
	"testing"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// pm: satırının yaşam döngüsü yalnız Problem motorundadır.
func TestEvaluatorLeavesEngineRows(t *testing.T) {
	pm := chstore.Problem{ID: "pm:a:1", RuleID: "pm:error", Service: "orders", Kind: chstore.ProblemKindService, Severity: "warning", Status: "open"}
	other := chstore.Problem{ID: "x", RuleID: "u-1", Service: "orders", Status: "open"}
	toClose, skipped := staleSweepCandidates([]chstore.Problem{pm, other}, nil)
	if len(toClose) != 1 || toClose[0].ID != "x" || len(skipped) != 1 {
		t.Errorf("süpürme: kapanan %v, atlanan %v", toClose, skipped)
	}
	if !escalationExempt(pm.RuleID) || escalationExempt("u-1") {
		t.Error("yaşla yükseltme muafiyeti")
	}
	if k, _, _ := graphUnitKey(pm); k != "" {
		t.Errorf("graf kümesine girdi: %q", k)
	}
	if got := chstore.NewOpenProblems([]chstore.Problem{pm, other}).Filter("open", "", 0); len(got) != 1 || got[0].ID != "x" {
		t.Errorf("Filter: %v", got)
	}
}
