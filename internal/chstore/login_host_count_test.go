package chstore

import (
	"strings"
	"testing"
	"time"
)

func TestLoginHostCountSQL(t *testing.T) {
	valid, args := entityValidAtSQL(time.Unix(0, 0))
	q := loginHostCountSQL(valid)
	for _, want := range []string{"FROM entities FINAL", "IN ('node', 'host')", valid, "GROUP BY n", "greatest(nodes, 1)", "LIMIT 1", "max_execution_time"} {
		if !strings.Contains(q, want) {
			t.Errorf("%q yok: %s", want, q)
		}
	}
	if strings.Count(q, "?") != len(args) {
		t.Errorf("yer tutucu %d, argüman %d", strings.Count(q, "?"), len(args))
	}
	if strings.Contains(q, "'pod'") {
		t.Error("pod host sayılmaz")
	}
}
