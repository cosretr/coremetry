package chstore

import (
	"context"
	"fmt"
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
		args := traceGroupsArgs("t", lo, hi, path, false)
		if n := strings.Count(s.traceGroupsSQL(k, false), "?"); n != len(args) {
			t.Fatalf("k=%d: ? sayısı %d, argüman %d", k, n, len(args))
		}
		// Yetim dalı: yetim koşulunun (id, lo, hi) argümanları EN SONDA.
		oargs := traceGroupsArgs("t", lo, hi, path, true)
		if n := strings.Count(s.traceGroupsSQL(k, true), "?"); n != len(oargs) || oargs[len(oargs)-3] != "t" {
			t.Fatalf("k=%d yetim: ? sayısı %d, argüman %d", k, n, len(oargs))
		}
		if k >= 1 {
			sa := append([]any{"t", "a", "b"}, traceGroupPathArgs("t", "a", "b", path, true)...)
			for _, eo := range []bool{false, true} {
				if n := strings.Count(s.traceGroupSamplesSQL(k, true, eo), "?"); n != len(sa) {
					t.Fatalf("k=%d örnek: ? %d, argüman %d", k, n, len(sa))
				}
			}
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
		q := s.traceGroupsSQL(k, false)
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

// v0.10.2553 — yetim dalı ve dala özel örnek sorguları: pinler.
func TestTraceGroupsOrphanAndSamplesSQL(t *testing.T) {
	s := &Store{}
	o := s.traceOrphansSQL()
	for _, q := range []string{o, s.traceGroupsSQL(0, true), s.traceGroupsSQL(2, true), s.traceGroupSamplesSQL(2, false, false), s.traceGroupSamplesSQL(1, true, true)} {
		for _, want := range []string{"LIMIT ", "max_execution_time = ", "max_memory_usage = ", "time >= toDateTime64(?, 9, 'UTC') AND time <= toDateTime64(?, 9, 'UTC')"} {
			if !strings.Contains(q, want) {
				t.Errorf("%q taşımalı:\n%s", want, q)
			}
		}
		if strings.Contains(q, "IN (SELECT") || strings.Contains(q, "attr_keys") || strings.Contains(q, "events") {
			t.Errorf("tek satır IN (SELECT / geniş kolon yok:\n%s", q)
		}
	}
	if !strings.Contains(o, "parent_id != '' AND parent_id GLOBAL NOT IN (\n") || !strings.Contains(o, traceStepAggCols) {
		t.Error("yetim: ebeveyni trace'te olmayan, ortak toplamlar")
	}
	if !strings.Contains(s.traceGroupSamplesSQL(2, false, false), "span_id GLOBAL IN (\nSELECT span_id FROM spans") ||
		!strings.Contains(s.traceGroupSamplesSQL(2, false, true), "status_code = 'error'") {
		t.Error("dala özel örnek: grubun span kümesi")
	}
	if p, o := splitOrphanPath([]TraceGroupKey{{Orphan: true}, {Service: "a", Name: "b"}}); !o || len(p) != 1 {
		t.Error("yetim işareti")
	}
	if _, err := s.TraceGroupSamples(context.Background(), "t", []TraceGroupKey{{Orphan: true}}); err != ErrTraceGroupsPathEmpty {
		t.Errorf("boş yol: %v", err)
	}
}

// v0.10.2553 — yetimli sentetik trace: ağacın (kökler + yetim dalı, kurallar
// SQL'in aynası) toplamı adım özetinin toplamına HER durumda eşit. Ölçüm
// ClickHouse'ta da aynısını verdi (rapor); bu test kuralı pinler.
func TestTraceGroupTreeEqualsStepsWithOrphans(t *testing.T) {
	type sp struct{ id, parent, svc, name string }
	var spans []sp
	spans = append(spans, sp{"r", "", "batch-job", "job.run"})
	for i := 0; i < 40; i++ {
		it := fmt.Sprint("i", i)
		parent := "r"
		if i%10 == 0 {
			parent = "missing" // yetim yineleme
		}
		spans = append(spans, sp{it, parent, "batch-job", "iteration"})
		for c := 0; c < 3; c++ {
			spans = append(spans, sp{fmt.Sprint(it, "c", c), it, "batch-job", []string{"read", "write", "commit"}[c]})
		}
	}
	ids := map[string]bool{}
	for _, s := range spans {
		ids[s.id] = true
	}
	// Kural: kök (parent '') ya da yetim (parent trace'te yok) düğümleri; her
	// düzey bir öncekinin span kümesinin çocukları, (servis, ad) ile gruplanır.
	type key struct{ svc, name string }
	tree := map[key]int{}
	var walk func(set map[string]bool)
	walk = func(set map[string]bool) {
		groups := map[key]map[string]bool{}
		for _, s := range spans {
			if set[s.parent] {
				k := key{s.svc, s.name}
				if groups[k] == nil {
					groups[k] = map[string]bool{}
				}
				groups[k][s.id] = true
			}
		}
		for k, g := range groups {
			tree[k] += len(g)
			walk(g)
		}
	}
	roots, orphans := map[string]bool{}, map[string]bool{}
	for _, s := range spans {
		switch {
		case s.parent == "":
			roots[s.id] = true
		case !ids[s.parent]:
			orphans[s.id] = true
		}
	}
	for _, set := range []map[string]bool{roots, orphans} {
		groups := map[key]map[string]bool{}
		for _, s := range spans {
			if set[s.id] {
				k := key{s.svc, s.name}
				if groups[k] == nil {
					groups[k] = map[string]bool{}
				}
				groups[k][s.id] = true
			}
		}
		for k, g := range groups {
			tree[k] += len(g)
			walk(g)
		}
	}
	steps := map[key]int{}
	for _, s := range spans {
		steps[key{s.svc, s.name}]++
	}
	if len(orphans) != 4 {
		t.Fatalf("yetim %d", len(orphans))
	}
	for k, n := range steps {
		if tree[k] != n {
			t.Errorf("%v: ağaç %d, adım özeti %d", k, tree[k], n)
		}
	}
}
