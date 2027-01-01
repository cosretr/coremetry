package evaluator

// notify_kind_pin_test.go — v0.10.747: evaluator'ın ürettiği RuleID'lerin
// kanal türü. Exception patlamaları (fatal altyapı / paylaşılan bağımlılık)
// otomatik tespittir → "anomaly" (operatör kararı 2026-09-17); kural,
// SLO, DB, runtime, watcher → "problem". Pin sabitin SAHİBİNDE.

import (
	"testing"

	"github.com/cilcenk/coremetry/internal/chstore"
)

func TestEvaluatorRuleIDsClassify(t *testing.T) {
	cases := []struct {
		ruleID string
		want   string
	}{
		{fatalExcRuleID, chstore.NotifyKindAnomaly},        // fatal_exception.go
		{chstore.RuleAppOOM, chstore.NotifyKindAnomaly},    // app_oom.go
		{chstore.RuleDBMissing, chstore.NotifyKindAnomaly}, // app_oom.go
		{sharedBurstRuleID, chstore.NotifyKindAnomaly},     // shared_exception.go
		{dbSlowStmtRuleID, chstore.NotifyKindProblem},      // db_slow_statement.go
		{"runtime:jvm-gc", chstore.NotifyKindProblem},      // runtime_vm.go
		// v0.10.1073 — db_health.go: veritabanı sağlığı bir eşik kuralı → problem.
		{chstore.DBHealthRuleID("oracle", "db-host-01", "crm-db"), chstore.NotifyKindProblem},
		// v0.10.1091 — service_slowdown.go: yaygın yavaşlama bir eşik kuralı → problem.
		{chstore.SvcSlowdownRuleID("crm-svc"), chstore.NotifyKindProblem},
		{"slo:slo-1:critical", chstore.NotifyKindProblem},
		{"builtin-error-rate", chstore.NotifyKindProblem},
		{"r-1a2b3c", chstore.NotifyKindProblem}, // operatör kuralı (r.ID)
		// v0.10.814 — desen anomalisi terfisi: "anomaly-auto:" `anomaly:` önekini
		// ıskalıyordu → kural sayılıyordu; operatör Anomali tikini kaldırsa da mail gidiyordu.
		{promoteAnomalyRuleID + "ev-1", chstore.NotifyKindAnomaly},
	}
	if promoteAnomalyRuleID != chstore.PromotedAnomalyRulePrefix {
		t.Fatalf("promoteAnomalyRuleID %q ≠ chstore.PromotedAnomalyRulePrefix %q — sınıflandırıcı sabiti sahibinden koptu", promoteAnomalyRuleID, chstore.PromotedAnomalyRulePrefix)
	}
	for _, c := range cases {
		if got := chstore.ProblemNotifyKind(chstore.Problem{RuleID: c.ruleID}); got != c.want {
			t.Errorf("RuleID=%q → %q, istenen %q", c.ruleID, got, c.want)
		}
	}
}
