package chstore

// spanmetric_whole_range_test.go — explore-ab S4 / Y2: bütün aralığın değeri nokta
// ortalaması değildir. Gerçek okuma: spanmetric_whole_range_chsmoke_test.go.

import (
	"math"
	"strings"
	"testing"
)

func TestWindowFromPoints(t *testing.T) {
	pts := []SpanMetricPoint{{Value: 2}, {Value: 4}}
	for _, c := range []struct {
		agg       string
		step, win int
		want      float64
		ok        bool
	}{
		{"count", 0, 0, 6, true}, {"", 0, 0, 6, true}, {"errors", 0, 0, 6, true}, {"SUM", 0, 0, 6, true},
		{"rate", 60, 240, 1.5, true}, {"per_min", 60, 120, 3, true}, {"rate", 0, 240, 0, false},
		// Toplanamayan ölçü noktadan ÇIKMAZ: ortalamaların ortalaması olurdu.
		{"avg", 60, 120, 0, false}, {"p95", 60, 120, 0, false}, {"error_rate", 60, 120, 0, false}, {"apdex", 60, 120, 0, false},
	} {
		v, ok := windowFromPoints(c.agg, pts, c.step, c.win)
		if ok != c.ok || (ok && *v != c.want) {
			t.Errorf("%s: %v %v", c.agg, v, ok)
		}
	}
	if _, ok := windowFromPoints("count", nil, 0, 0); ok {
		t.Error("noktasız seri")
	}
	if v, ok := windowFromPoints("sum", []SpanMetricPoint{{Value: math.Inf(1)}}, 0, 0); !ok || v != nil {
		t.Error("sonsuz değer JSON'a girmemeli")
	}
}

func TestWindowSQL(t *testing.T) {
	src := spanMetricSource{table: "spans", where: []string{"time >= ?"}, args: []any{1}, gk: "[f(?)]", gkArgs: []any{"k"},
		agg: func(step int) (string, error) { return aggToSQL("rate", "1", step) }, maxExec: 25}
	sql, args, err := windowSQL(src, 3600, &groupSel{keys: [][]string{{"x"}}, others: true}, 2)
	if err != nil || countPlaceholders(sql) != len(args) {
		t.Fatalf("%v: %d bağ\n%s", err, len(args), sql)
	}
	for _, must := range []string{"/ 3600.0", "LIMIT 2", "max_execution_time = 25", "time >= ?"} {
		if !strings.Contains(sql, must) {
			t.Errorf("%q yok", must)
		}
	}
	if strings.Contains(sql, "bucket") {
		t.Error("kovasız olmalı")
	}
}

// Kayıt sayısı ilk-N'in 1. aşamasından gelir: ek sorgu yok (Store boş).
func TestFillTopNWindowCarriesCalls(t *testing.T) {
	v := 42.0
	res := SpanMetricTopN{Series: []SpanMetricSeries{{GroupKey: []string{"east"}}, {GroupKey: []string{"west"}}}}
	ranked := []rankRow{{Key: []string{"west"}, Rank: &v, Calls: 7}, {Key: []string{"east"}, Rank: &v, Calls: 900}}
	(&Store{}).fillTopNWindow(t.Context(), SpanMetricFilter{Aggregation: "p95"}, spanMetricSource{}, ranked, &groupSel{}, &res)
	if res.Series[0].Calls != 900 || res.Series[1].Calls != 7 {
		t.Fatalf("calls = %d, %d; beklenen 900, 7", res.Series[0].Calls, res.Series[1].Calls)
	}
	if res.Series[0].Window == nil || *res.Series[0].Window != v {
		t.Fatal("bütün aralık değeri düştü")
	}
}
