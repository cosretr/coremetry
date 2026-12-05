package chstore

import (
	"strings"
	"testing"
)

func TestAIExportSelectSQL(t *testing.T) {
	cols := []AIExportColumn{{"id", "String"}, {"created_at", "DateTime64(9)"}, {"user_email", "String"}, {"prompt_sample", "String"}}
	q, ok := aiExportSelectSQL(AIExportTable{Name: "ai_calls", TimeCol: "created_at"}, cols)
	if !ok {
		t.Fatal("ok=false")
	}
	// Tam sadakat: hiçbir sütun elenmez.
	for _, c := range []string{"`id`", "`user_email`", "`prompt_sample`"} {
		if !strings.Contains(q, c) {
			t.Errorf("sütun eksik %s: %s", c, q)
		}
	}
	for _, w := range []string{"toDateTime64(?, 9, 'UTC')", "LIMIT ?", "max_execution_time", "formatRowNoNewline('JSONEachRow'"} {
		if !strings.Contains(q, w) {
			t.Errorf("%q yok: %s", w, q)
		}
	}
	if strings.Contains(q, "FINAL") {
		t.Error("MergeTree'de FINAL olmamalı")
	}

	q, ok = aiExportSelectSQL(AIExportTable{Name: "cosre_tool_quality", TimeCol: "day", Final: true},
		[]AIExportColumn{{"day", "Date"}, {"tool", "String"}})
	if !ok || !strings.Contains(q, "FINAL") || !strings.Contains(q, "toDate(toDateTime64(?, 9, 'UTC'))") {
		t.Errorf("Date sütunu / FINAL: %s", q)
	}

	if _, ok := aiExportSelectSQL(AIExportTable{Name: "x", TimeCol: "created_at"}, []AIExportColumn{{"id", "String"}}); ok {
		t.Error("zaman sütunu yokken ok=true")
	}
}
