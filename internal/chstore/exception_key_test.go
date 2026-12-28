package chstore

import (
	"strings"
	"testing"
)

// Hata türü anahtarı bölmede ve süzgeçte AYNI ifadeye iner; düz anahtar değişmez.
func TestExceptionTypeKey(t *testing.T) {
	prev := exColsReady.Load()
	t.Cleanup(func() { exColsReady.Store(prev) })
	for _, ready := range []bool{true, false} {
		exColsReady.Store(ready)
		group, args := groupKeyExpr(ExceptionTypeKey, true)
		if len(args) != 0 || strings.Contains(group, "ex_type") != ready || strings.Contains(group, "events") {
			t.Errorf("kolon=%v: %s %v", ready, group, args)
		}
		for op, vs := range map[string][]string{"=": {"Timeout"}, "IN": {"a", "b"}, "EXISTS": nil, "NOT EXISTS": nil} {
			sql, args, err := (FilterExpr{Key: ExceptionTypeKey, Op: op, Values: vs}).SQLWithPromoted(nil)
			if err != nil || !strings.Contains(sql, group) || len(args) != len(vs) || countPlaceholders(sql) != len(args) {
				t.Errorf("kolon=%v %s: %q %v %v", ready, op, sql, args, err)
			}
		}
		if sql, _, _ := (FilterExpr{Key: ExceptionTypeKey, Op: "=", Values: []string{"x"}}).SQLAliased("c"); strings.Contains(sql, "c.") == false {
			t.Errorf("kolon=%v: takma ad yok: %s", ready, sql)
		}
	}
	exColsReady.Store(true)
	if sql, _, _ := (FilterExpr{Key: "exception.type", Op: "=", Values: []string{"x"}}).SQLWithPromoted(nil); strings.Contains(sql, "ex_type") {
		t.Errorf("düz anahtar değişti: %s", sql)
	}
}
