package chstore

import (
	"strings"
	"testing"
)

func TestDBTargetCallersSQLBounded(t *testing.T) {
	for _, f := range []DBTargetField{DBTargetSystem, DBTargetInstance, DBTargetName} {
		col, ok := dbTargetColumn(f)
		if !ok {
			t.Fatalf("%s sütunu yok", f)
		}
		q := dbTargetCallersSQL(col)
		for _, want := range []string{"FROM db_caller_summary_5m", "time_bucket >= ? AND time_bucket < ?",
			"db_system IN ? AND " + col + " = ?", "LIMIT 201", "max_execution_time = 8", "GROUP BY service_name"} {
			if !strings.Contains(q, want) {
				t.Errorf("%s: SQL'de yok %q", f, want)
			}
		}
		if strings.Contains(q, "FROM spans") {
			t.Errorf("ham spans okunmamalı")
		}
	}
	if _, ok := dbTargetColumn("host_name; DROP"); ok {
		t.Error("bilinmeyen alan reddedilmeli")
	}
}
