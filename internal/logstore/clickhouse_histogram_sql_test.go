package logstore

import (
	"strings"
	"testing"
)

// QA 2026-12-20 — sınırlı grup (severity / _total) logs'u tek kez tarar;
// yüksek kardinaliteli grup top-20 CTE'sini ve ikiye katlanmış bağları korur.
func TestCHLogsHistogramSQLSinglePassForBoundedGroups(t *testing.T) {
	wc := "time >= ? AND time <= ? AND service_name IN (?,?)"
	args := []any{1, 2, "a", "b"}
	for _, g := range []string{"severity", ""} {
		sql, out := chLogsHistogramSQL(g, chLogsGroupExpr(g), wc, 450, args)
		if strings.Contains(sql, "top_groups") || strings.Count(sql, "FROM logs") != 1 {
			t.Fatalf("%q tek tarama olmalı:\n%s", g, sql)
		}
		if len(out) != len(args) || !strings.Contains(sql, "LIMIT") || !strings.Contains(sql, "max_execution_time") {
			t.Fatalf("%q bağlar / koruma: %d %s", g, len(out), sql)
		}
	}
	sql, out := chLogsHistogramSQL("service", chLogsGroupExpr("service"), wc, 450, args)
	if !strings.Contains(sql, "top_groups") || len(out) != 2*len(args) {
		t.Fatalf("service grubu top-20 CTE'sini korumalı: %d\n%s", len(out), sql)
	}
}
