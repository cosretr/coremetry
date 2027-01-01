package chstore

import (
	"reflect"
	"strings"
	"testing"
)

// Pod kolonu açılışta doğrulanamadıysa `k8s.pod.name = X` span attribute'unda
// aranıyor, pod sayfası "trace yok" diyordu; anahtar resource'ta yaşar.
func TestPodFilterReadsResourceWithoutColumn(t *testing.T) {
	setSplitCols(t, false, nil)
	const lhs = "coalesce(nullIf(res_values[indexOf(res_keys, ?)], ''), nullIf(attr_values[indexOf(attr_keys, ?)], ''), "
	for _, c := range []struct {
		f    FilterExpr
		sql  string
		args []any
	}{
		{FilterExpr{Key: "k8s.pod.name", Op: "=", Values: []string{"p-1"}}, lhs + "host_name) = ?", []any{"k8s.pod.name", "k8s.pod.name", "p-1"}},
		{FilterExpr{Key: "k8s.pod.name", Op: "IN", Values: []string{"a", "b"}}, lhs + "host_name) IN (?,?)", []any{"k8s.pod.name", "k8s.pod.name", "a", "b"}},
		{FilterExpr{Key: "k8s.node.name", Op: "!=", Values: []string{"n"}}, lhs + "'') != ?", []any{"k8s.node.name", "k8s.node.name", "n"}},
		{FilterExpr{Key: "k8s.pod.name", Op: "NOT EXISTS"}, "NOT (has(res_keys, ?) OR has(attr_keys, ?))", []any{"k8s.pod.name", "k8s.pod.name"}},
	} {
		sql, args, err := c.f.SQL()
		if err != nil || sql != c.sql || !reflect.DeepEqual(args, c.args) {
			t.Errorf("%s %s = %q %v (%v)", c.f.Key, c.f.Op, sql, args, err)
		}
	}
	// Takma adlı sorguda her kolon öneklenir.
	sql, _, _ := FilterExpr{Key: "k8s.pod.name", Op: "=", Values: []string{"p"}}.SQLAliased("c")
	if strings.Count(sql, "c.") != 5 {
		t.Errorf("takma ad eksik: %q", sql)
	}
	// metric_points kendi yolunda kalır.
	if sql, _, _ := (FilterExpr{Key: "k8s.pod.name", Op: "=", Values: []string{"p"}}).SQLForMetricPoints(); sql != "attr_values[indexOf(attr_keys, ?)] = ?" {
		t.Errorf("metric_points = %q", sql)
	}
	// Kolon doğrulandıysa yol değişmez.
	setSplitCols(t, true, k8sPromoted)
	if sql, _, _ := (FilterExpr{Key: "k8s.pod.name", Op: "=", Values: []string{"p"}}).SQL(); sql != "k8s_pod = ?" {
		t.Errorf("kolon = %q", sql)
	}
}
