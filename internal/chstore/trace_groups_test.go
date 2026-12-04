package chstore

import (
	"context"
	"strings"
	"testing"
	"time"
)

// Argüman sayısı ve sırası metindeki ? ile birebir (iç içe yol derinden sığa).
func TestTraceGroupsArgs(t *testing.T) {
	s := &Store{}
	lo, hi := time.Unix(100, 0), time.Unix(200, 0)
	for k := 0; k <= 4; k++ {
		path := make([]TraceGroupKey, k)
		for i := range path {
			path[i] = TraceGroupKey{Service: "svc" + string(rune('a'+i)), Name: "op" + string(rune('a'+i))}
		}
		args := traceGroupsArgs("t", lo, hi, path)
		if n := strings.Count(s.traceGroupsSQL(k), "?"); n != len(args) {
			t.Fatalf("k=%d: ? sayısı %d, argüman %d", k, n, len(args))
		}
		if k >= 2 {
			// İlk yol halkası (kök) EN SONDA: en içteki küme.
			if args[len(args)-2] != "svca" || args[9] != path[k-1].Service {
				t.Fatalf("k=%d sıra: %v", k, args)
			}
		}
	}
}

// Sorgu pinleri: LIMIT 200, süre, bellek, açık UTC, dar kolon, GLOBAL IN ve
// satır kırma (audit CHECK 5), adım özetiyle ORTAK toplamlar.
func TestTraceGroupsSQLPins(t *testing.T) {
	s := &Store{}
	for k := 0; k <= 3; k++ {
		q := s.traceGroupsSQL(k)
		for _, want := range []string{"LIMIT 200\n", "max_execution_time = 15", "max_memory_usage = ", "group_by_overflow_mode = 'any'",
			"time >= toDateTime64(?, 9, 'UTC') AND time <= toDateTime64(?, 9, 'UTC')", traceStepAggCols, "count() OVER () AS groups"} {
			if !strings.Contains(q, want) {
				t.Errorf("k=%d %q taşımalı", k, want)
			}
		}
		if strings.Contains(q, "IN (SELECT") || strings.Contains(q, "JOIN (SELECT") {
			t.Errorf("k=%d tek satırda IN (SELECT olmamalı", k)
		}
		if strings.Count(q, "GLOBAL IN (\n") != k+1 {
			t.Errorf("k=%d: %d iç içe küme + çocuk kümesi beklenir", k, k+1)
		}
		if strings.Count(q, "toDateTime64(?, 9, 'UTC')") != 2*(k+2) {
			t.Errorf("k=%d: her taramada iki uçlu UTC sınır", k)
		}
		for _, wide := range []string{"attr_keys", "attr_values", "res_keys", "res_values", "events", "db_statement", "status_msg"} {
			if strings.Contains(q, wide) {
				t.Errorf("k=%d geniş kolon %q", k, wide)
			}
		}
	}
	if !strings.Contains(s.traceStepsSQL(), traceStepAggCols) {
		t.Error("adım özeti ortak toplamları kullanmalı")
	}
	if _, err := s.TraceGroupsFor(context.Background(), "t", make([]TraceGroupKey, TraceGroupsMaxDepth+1)); err != ErrTraceGroupsDepth {
		t.Errorf("derinlik tavanı: %v", err)
	}
}

func TestSortTraceGroups(t *testing.T) {
	g := func(svc, name string, total int64) TraceGroup {
		return TraceGroup{TraceStep: TraceStep{Service: svc, Name: name, TotalNs: total}, FirstNs: total}
	}
	out := sortTraceGroups([]TraceGroup{g("b", "x", 5), g("a", "y", 5), g("a", "z", 9)}, 2)
	if len(out) != 2 || out[0].Name != "z" || out[1].Service != "a" || out[1].FirstNs != 5 {
		t.Errorf("%+v", out)
	}
	st := TraceStep{Calls: 4, TotalNs: 10}
	finishTraceStep(&st)
	if st.AvgNs != 2.5 {
		t.Error("ortalama tek yerde")
	}
}
