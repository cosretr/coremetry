package chstore

import (
	"strings"
	"testing"
)

// v0.7.41 — Operator-reported: service Backtrace returned HTTP 500 "code 184:
// Aggregate function sum(errors) AS errors is found inside another aggregate
// function". Root cause: `sum(calls) AS calls` / `sum(errors) AS errors`
// aliased the totals to the SAME names as the calls/errors columns, so the
// error_rate / avg_ms expressions that re-`sum()` those columns resolved the
// identifier to the alias → sum(sum(...)). This pins that the shadow can't
// return (CLAUDE.md #11).
func TestServiceCallersAggSQLNoAliasShadow(t *testing.T) {
	sql := serviceCallersAggSQL(50, false)

	// The totals must NOT be aliased to a column name that is re-aggregated in
	// error_rate / avg_ms (calls, errors). That shadow is what caused error 184.
	for _, bad := range []string{"AS calls\n", "AS calls,", "AS errors\n", "AS errors,"} {
		if strings.Contains(sql, bad) {
			t.Errorf("query reintroduces the alias/column shadow %q (CH error 184)\n--- SQL ---\n%s", bad, sql)
		}
	}
	// The renamed totals + the compound expressions that depend on the raw
	// columns must be present, and the read stays bounded.
	for _, want := range []string{
		"AS c_calls", "AS c_errors",
		"sum(errors) * 100.0 / nullIf(sum(calls), 0)", // error_rate references columns
		"ORDER BY c_calls DESC",
		"LIMIT 50",
		"max_execution_time = 10",
		"FINAL",
	} {
		if !strings.Contains(sql, want) {
			t.Errorf("query missing %q\n--- SQL ---\n%s", want, sql)
		}
	}
}

// v0.10.2584 — Backtrace Cluster kolonu: kolon varken anyIf ile okunur, yokken
// sorgu boş dize döner (eski şema kırılmaz); yazma ifadeleri kolon yokken boş.
func TestServiceCallersClusterColumn(t *testing.T) {
	if sql := serviceCallersAggSQL(50, true); !strings.Contains(sql, "anyIf(caller_cluster, caller_cluster != '')") {
		t.Errorf("kolon varken anyIf okunmalı:\n%s", sql)
	}
	if sql := serviceCallersAggSQL(50, false); strings.Contains(sql, "caller_cluster,") || !strings.Contains(sql, "''") {
		t.Errorf("kolon yokken boş dize:\n%s", sql)
	}
	if ins, sel, sub := callersClusterExprs(false, true); ins != "" || sel != "" || sub != "" {
		t.Error("hedef kolon yokken yazma eski şekil olmalı")
	}
	ins, sel, sub := callersClusterExprs(true, true)
	if ins != ", caller_cluster" || !strings.Contains(sel, "any(p.caller_cluster)") || sub != ", cluster AS caller_cluster" {
		t.Errorf("yazma ifadeleri: %q %q %q", ins, sel, sub)
	}
	if _, _, sub := callersClusterExprs(true, false); sub != ", '' AS caller_cluster" {
		t.Errorf("spans cluster kolonu yokken boş: %q", sub)
	}
}
