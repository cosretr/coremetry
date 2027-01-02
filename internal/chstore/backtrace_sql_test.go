package chstore

import (
	"encoding/json"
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

// Backtrace p50/p95/p99 sütunları 5 dakikalık kovaların en yüksek değerini
// pencerenin yüzdeliği diye gösteriyordu (ortalama 1071 ms, p50 = p99 = 2663 ms).
// Ortalama pencerenin tamamından gelir; en yüksek 5 dk değeri kendi adıyla döner;
// p50 hiç okunmaz.
func TestServiceCallersAggLatencyIsNamedForWhatItIs(t *testing.T) {
	sql := serviceCallersAggSQL(50, true)
	for _, want := range []string{"sum(sum_duration_ns) / nullIf(sum(calls), 0) / 1e6", "AS max_5m_p95_ms", "AS max_5m_p99_ms"} {
		if !strings.Contains(sql, want) {
			t.Errorf("sorguda %q yok:\n%s", want, sql)
		}
	}
	for _, bad := range []string{"p50", "AS p95_ms", "AS p99_ms"} {
		if strings.Contains(sql, bad) {
			t.Errorf("sorgu kova değerini pencere yüzdeliği diye adlandırıyor (%q):\n%s", bad, sql)
		}
	}

	keys := func(v any) map[string]any {
		t.Helper()
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		m := map[string]any{}
		if err := json.Unmarshal(b, &m); err != nil {
			t.Fatal(err)
		}
		return m
	}
	agg, raw := keys(CallerRow{}), keys(CallerSpanRow{})
	for _, k := range []string{"callerService", "avgMs", "max5mP95Ms", "max5mP99Ms", "lastSeenNs"} {
		if _, ok := agg[k]; !ok {
			t.Errorf("yanıtta %q yok: %v", k, agg)
		}
	}
	for _, k := range []string{"p50Ms", "p95Ms", "p99Ms"} {
		if _, ok := agg[k]; ok {
			t.Errorf("özet satırı %q alanını taşımamalı", k)
		}
		if _, ok := raw[k]; !ok {
			t.Errorf("ham span satırı %q alanını taşımalı", k)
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

// Servis başına toplam kırılımın LIMIT'inden bağımsız hesaplanır: iç GROUP BY kırılımla
// aynı beşli, genel toplam LIMIT'ten önceki pencere fonksiyonundan. Önyüz kesik listeyi
// toplasaydı az çağıran servisler sessizce kaybolurdu.
func TestServiceCallerSummarySQL(t *testing.T) {
	sql := serviceCallerSummarySQL(true)
	for _, want := range []string{
		"FROM service_callers_5m FINAL", "WHERE service = ?", "time_bucket >= ?", "time_bucket < ?",
		"LIMIT 500", "max_execution_time = 10",
		"sum(s_calls) OVER ()", "sum(s_rows) OVER ()", "count() OVER ()",
		"countIf(c_errors > 0)", "groupUniqArrayIf(50)(caller_cluster, caller_cluster != '')",
	} {
		if !strings.Contains(sql, want) {
			t.Errorf("sorguda %q yok:\n%s", want, sql)
		}
	}
	if strings.Count(sql, "LIMIT") != 1 {
		t.Errorf("iç sorguda LIMIT olmamalı, toplam eksik kalır:\n%s", sql)
	}
	for _, bad := range []string{"AS calls", "AS errors", "AS p95_ms", "AS p99_ms", "p50"} {
		if strings.Contains(sql, bad) {
			t.Errorf("takma ad kolonu gölgeliyor ya da p50 okunuyor (%q):\n%s", bad, sql)
		}
	}
	if sql := serviceCallerSummarySQL(false); strings.Contains(sql, "caller_cluster") || !strings.Contains(sql, "emptyArrayString()") {
		t.Errorf("cluster kolonu yokken sorgu onu okumamalı:\n%s", sql)
	}
}
