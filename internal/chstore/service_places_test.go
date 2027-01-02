package chstore

import (
	"strings"
	"testing"
	"time"
)

func TestServicePlacesSQL(t *testing.T) {
	to := time.Date(2026, 10, 9, 12, 0, 0, 0, time.UTC)
	sql, args := servicePlacesSQL(to.Add(-time.Hour), to)
	for _, w := range []string{"FROM entity_seen_5m", "time_bucket >= toStartOfFiveMinute(?)", "time_bucket <= ?", "GROUP BY cluster, k8s_namespace", "LIMIT 201", "max_execution_time = 10"} {
		if !strings.Contains(sql, w) {
			t.Errorf("%q yok: %s", w, sql)
		}
	}
	if len(args) != 2 {
		t.Errorf("bağ sayısı %d", len(args))
	}
}
