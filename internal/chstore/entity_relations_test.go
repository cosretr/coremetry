package chstore

import (
	"strings"
	"testing"
)

// Kapsama dilim 1 — EntityOpenServes SQL pini: FINAL (RMT state), açık ömür,
// last_seen alt sınırı, LIMIT tavanı, max_execution_time; niteliksiz tablo.
func TestEntityOpenServesSQL(t *testing.T) {
	sql := entityOpenServesSQL(entityOpenServesMax)
	for _, want := range []string{
		"FROM entity_relations FINAL",
		"rel_type = ?",
		"cluster_id IN (?)",
		"valid_to = toDateTime(0)",
		"last_seen >= ?",
		"LIMIT 50000",
		"SETTINGS max_execution_time = 5",
	} {
		if !strings.Contains(sql, want) {
			t.Errorf("SQL %q içermiyor:\n%s", want, sql)
		}
	}
	if strings.Contains(sql, "coremetry.") {
		t.Error("tablo niteliksiz olmalı")
	}
}
