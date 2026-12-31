package chstore

import (
	"slices"
	"strings"
	"testing"
)

// SQL ile Go aynı satırları sahiplenilmiş saymalı: ayrışırsa bildirimi düşen satır
// listede kalır ya da bildirimi süren satır listeden kaybolur.
func TestEngineOwnedSQLMatchesRule(t *testing.T) {
	sql, args := engineOwnedConjunct()
	if strings.Count(sql, "?") != len(args) || !strings.HasPrefix(sql, "(") {
		t.Fatalf("yer tutucu %d, argüman %d: %s", strings.Count(sql, "?"), len(args), sql)
	}
	n := strings.Count(sql[:strings.Index(sql, ")")], "?")
	inSQL := func(rule string) bool {
		return slices.Contains(args[:n], any(rule)) ||
			slices.ContainsFunc(args[n:], func(p any) bool { return strings.HasPrefix(rule, p.(string)) })
	}
	for _, rule := range []string{
		"anomaly-auto:svc:orders", "anomaly-auto:group:x", "anomaly-auto:fp", "anomaly-auto:subject:x",
		"exception-storm", "exception:shared-dependency", "exception-group:ab", "db-health:a@b/c", "db-capacity:x", "db-slow-stmt",
		"runtime:jvm-gc", "monitor:site", "anomaly:ext-down:s", "anomaly:ext-cap:s", "anomaly:ext:s/a", "anomaly-cluster:ext:s", "anomaly-cluster:orders",
		RuleHostDisk, RuleHostService, RuleIISPool, "", "my-rule", "builtin-x", "slo:orders", "self-disk-eta", "watcher-1", "pm:error",
	} {
		if got := inSQL(rule); got != EngineOwnsRule(rule) {
			t.Errorf("%q: SQL %v", rule, got)
		}
	}
}

func TestProblemCountScopeEngineOwned(t *testing.T) {
	s := &Store{hasProblemKindCol: true}
	base := ProblemCountScope{Exclude: []string{"resolved"}, Env: []string{"orders"}}
	plain, plainArgs := s.problemCountScopeWhere(base)
	cond, condArgs := engineOwnedConjunct()
	for scope, want := range map[EngineOwnedScope]string{EngineOwnedHide: " AND NOT " + cond, EngineOwnedOnly: " AND " + cond} {
		sc := base
		sc.EngineOwned = scope
		sql, args := s.problemCountScopeWhere(sc)
		if sql != plain+want || !slices.Equal(args, append(slices.Clone(plainArgs), condArgs...)) {
			t.Errorf("%s: %s %v", scope, sql, args)
		}
	}
}
