package api

import (
	"reflect"
	"testing"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// 2026-12-19 (Messaging tur 4, M5) — /api/messaging/problems özeti: yalnız
// kuyruk öznesine düşen problemler, özne başına gruplu, en ağır önem ve
// temsilci problem; Kafka lag öznesi (sahip tüketici servis) olayın
// subject_id'sinden; ad eşleştirmesi yok.
func TestSummarizeQueueProblems(t *testing.T) {
	sidA := chstore.QueueSubjectID("kafka", "orders.created")
	sidB := chstore.QueueSubjectID("kafka", "orders_created") // lag metriği yazımı: ayrı kimlik
	pre := chstore.PromotedAnomalyRulePrefix
	probs := []chstore.Problem{
		{ID: "p1", RuleID: pre + "e1", Service: sidA, Severity: "warning", StartedAt: 10},
		{ID: "p2", RuleID: pre + "e2", Service: sidA, Severity: "critical", StartedAt: 5},
		{ID: "p3", RuleID: pre + "e3", Service: "orders-api", Severity: "warning", StartedAt: 20},   // lag, özne olaydan
		{ID: "p4", RuleID: pre + "e4", Service: "content-api", Severity: "critical", StartedAt: 30}, // servis anomalisi: kuyruk değil
		{ID: "p5", RuleID: pre + "e5", Service: sidA, Severity: "info", StartedAt: 40},
	}
	if got := lagEventIDs(probs); !reflect.DeepEqual(got, []string{"e3", "e4"}) {
		t.Fatalf("lagEventIDs = %v", got)
	}
	events := map[string]string{"e3": sidB}
	noise := map[string]struct{}{chstore.RuleProblemVerdictSignature(pre+"e5", sidA): {}}
	got, truncated := summarizeQueueProblems(probs, events, noise, 2000)
	if truncated {
		t.Fatal("truncated")
	}
	want := map[string]msgProblemSummary{
		sidA: {Open: 2, TopSeverity: "critical", ProblemID: "p2", SubjectOwned: true},
		sidB: {Open: 1, TopSeverity: "warning", ProblemID: "p3", SubjectOwned: false},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v\nwant %+v", got, want)
	}
	if _, tr := summarizeQueueProblems(probs, events, nil, len(probs)); !tr {
		t.Fatal("tavana dayanan okuma truncated demeli")
	}
}

func TestQueueSubjectOfProblem(t *testing.T) {
	sid := chstore.QueueSubjectID("rabbitmq", "billing")
	pre := chstore.PromotedAnomalyRulePrefix
	cases := []struct {
		p    chstore.Problem
		ev   map[string]string
		want string
	}{
		{chstore.Problem{RuleID: "x", Service: sid}, nil, sid},
		{chstore.Problem{RuleID: pre + "e", Service: "orders-api"}, map[string]string{"e": sid}, sid},
		{chstore.Problem{RuleID: "other:e", Service: "orders-api"}, map[string]string{"e": sid}, ""},
		{chstore.Problem{RuleID: pre + "e", Service: "orders-api"}, map[string]string{"e": "db:oracle@x"}, ""},
		{chstore.Problem{RuleID: pre + "e", Service: "orders-api"}, nil, ""},
	}
	for i, c := range cases {
		if got := queueSubjectOfProblem(c.p, c.ev); got != c.want {
			t.Errorf("%d: %q, want %q", i, got, c.want)
		}
	}
}

func TestMsgProblemsCacheKeyStatic(t *testing.T) {
	if msgProblemsCacheKey != "msg-problems:v1" || msgProblemsCacheKey == dbProblemsCacheKey {
		t.Fatal(msgProblemsCacheKey)
	}
}
