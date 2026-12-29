package chstore

import (
	"reflect"
	"strings"
	"testing"
	"time"
)

// v1.0.2 — Operator-reported: servis + kimlik çipleri (name, http.status_code)
// seçiliyken FUNCTION_CODE başlık süzgeci boş geliyordu; hücre doluydu.
func TestTraceColumnNeedsLookup(t *testing.T) {
	to := time.Date(2026, 12, 29, 1, 0, 0, 0, time.UTC)
	sc := AggregateFilter{Service: "login-api", From: to.Add(-3 * time.Hour), To: to,
		Filters: []FilterExpr{{Key: "name", Op: "=", Values: []string{"POST"}}, {Key: "http.status_code", Op: "=", Values: []string{"400"}}}}
	noSvc, orRoot := sc, sc
	noSvc.Service = ""
	orRoot.FilterRoot = &FilterGroup{Join: "OR", Filters: sc.Filters}
	for _, c := range []struct {
		name string
		f    TraceColumnValuesFilter
		want bool
	}{
		{"operatörün vakası", TraceColumnValuesFilter{Scope: sc, Column: "attr", Key: "FUNCTION_CODE"}, true},
		{"kimlik sütunu servisin span'inde kalır", TraceColumnValuesFilter{Scope: sc, Column: "attr", Key: "http.status_code"}, false},
		{"resource sütunu", TraceColumnValuesFilter{Scope: sc, Column: "attr", Key: "k8s.pod.name"}, false},
		{"servis yok — liste de aynı span'de arar", TraceColumnValuesFilter{Scope: noSvc, Column: "attr", Key: "FUNCTION_CODE"}, false},
		{"OR grubu", TraceColumnValuesFilter{Scope: orRoot, Column: "attr", Key: "FUNCTION_CODE"}, false},
		{"operasyon", TraceColumnValuesFilter{Scope: sc, Column: "operation"}, false},
	} {
		if got := traceColumnNeedsLookup(c.f); got != c.want {
			t.Errorf("%s: %v, beklenen %v", c.name, got, c.want)
		}
	}
	sql, args := traceColumnLookupIDsSQL(TraceColumnValuesFilter{Scope: sc, Column: "attr", Key: "FUNCTION_CODE"}, "cluster")
	if strings.Count(sql, "?") != len(args) {
		t.Errorf("yer tutucu %d, bağ %d", strings.Count(sql, "?"), len(args))
	}
	for _, need := range []string{"time >= ?", "time <= ?", "LIMIT 500", "max_execution_time"} {
		if !strings.Contains(sql, need) {
			t.Errorf("sınır kayıp: %s", need)
		}
	}
}

// Aggregated sekmesi ve başlık süzgeci listenin kuralını izler: servis
// seçiliyken özel attribute çipi yarı-birleşim olur, kimlik çipi WHERE'de kalır.
func TestAggregateServiceChipSelectsTrace(t *testing.T) {
	to := time.Date(2026, 12, 29, 1, 0, 0, 0, time.UTC)
	f := AggregateFilter{Service: "login-api", From: to.Add(-3 * time.Hour), To: to,
		Filters: []FilterExpr{{Key: "name", Op: "=", Values: []string{"POST"}}, {Key: "FUNCTION_CODE", Op: "=", Values: []string{"ABC2000"}}}}
	count := func(f AggregateFilter) (semi int) {
		wc, _, inner := aggregateInnerWhere(f, "cluster")
		if n := strings.Count(wc.sql(), "?"); n != len(wc.args) {
			t.Errorf("yer tutucu %d, bağ %d (iç %d)", n, len(wc.args), len(inner))
		}
		for _, c := range wc.conds {
			if strings.HasPrefix(c, "trace_id GLOBAL IN (") {
				semi++
			}
		}
		return semi
	}
	if n := count(f); n != 1 {
		t.Errorf("yarı-birleşim %d, 1 bekleniyordu", n)
	}
	f.Service = ""
	if n := count(f); n != 0 {
		t.Errorf("servissiz: yarı-birleşim %d, 0 bekleniyordu", n)
	}
}

func TestTraceColumnMergeAndMatch(t *testing.T) {
	m := likeMatcher(traceColLike("abc2"))
	if !m("ABC2000") || m("ABC") || !likeMatcher("")("x") || likeMatcher(traceColLike("A.*"))("ABC") || !likeMatcher(traceColLike("a?c"))("ABC") {
		t.Error("ILIKE karşılığı yanlış")
	}
	got := topTraceColumnValues(mergeTraceColumnValues(
		[]TraceColumnValue{{Value: "a", Count: 9}, {Value: "b", Count: 1}},
		[]TraceColumnValue{{Value: "b", Count: 4}, {Value: "c", Count: 2}}), 2)
	if want := []TraceColumnValue{{"a", 9, true}, {"b", 4, true}}; !reflect.DeepEqual(got, want) {
		t.Errorf("%+v", got)
	}
}
