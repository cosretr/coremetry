package chstore

import (
	"strings"
	"testing"
)

// TestMsgListRawSQL — 2026-12-19 (Messaging tur 4, M12): ortam seçiliyken
// /messaging ham spans okur; /databases env yolu gibi ağırlıklı, yarı açık,
// LIMIT + max_execution_time + zaman sınırlı WHERE + env yüklemi, kimlik MV'nin
// zinciriyle (msgClusterExpr / msgDestExpr).
func TestMsgListRawSQL(t *testing.T) {
	for name, sql := range map[string]string{"rows": msgListRawSQL, "kind": msgListRawKindSQL, "callers": msgListRawCallersSQL} {
		t.Run(name, func(t *testing.T) {
			for _, want := range []string{
				"FROM spans",
				"WHERE time >= ? AND time < ? AND msg_system != '' AND deploy_env = ?",
				"LIMIT ", "SETTINGS max_execution_time = ",
				msgClusterExpr + " AS cluster", msgDestExpr + " AS destination",
			} {
				if !strings.Contains(sql, want) {
					t.Errorf("eksik %q:\n%s", want, sql)
				}
			}
			if strings.Contains(sql, "time <= ?") {
				t.Errorf("üst sınır kapalı")
			}
			if countPlaceholders(sql) != 3 {
				t.Errorf("bağ sayısı %d, 3 bekleniyor", countPlaceholders(sql))
			}
			if weighRawSQLWith(false, sql) != sql {
				t.Fatal("ağırlık kapalıyken SQL değişti")
			}
			w := weighRawSQLWith(true, sql)
			for _, bare := range []string{"count()", "countIf(", "sum(duration)", "quantilesTDigest("} {
				if strings.Contains(w, bare) {
					t.Errorf("ağırlıksız %q kaldı:\n%s", bare, w)
				}
			}
			if countPlaceholders(w) != countPlaceholders(sql) {
				t.Errorf("ağırlıkla bağ sayısı değişti")
			}
		})
	}
	if !strings.Contains(msgListRawSQL, "LIMIT 2000") {
		t.Errorf("satır tavanı msgOverviewRowLimit değil")
	}
	if !strings.Contains(msgListRawKindSQL, "kind IN ('producer', 'consumer')") {
		t.Errorf("kind süzgeci yok")
	}
	if !strings.Contains(msgListRawCallersSQL, "LIMIT 5 BY msg_system, cluster, destination") {
		t.Errorf("çağıran kesmesi grup başına değil")
	}
}

// TestQueueSubjectsOfEventsSQL — M5: olay → kuyruk öznesi okuması sınırlı ve
// yalnız kuyruk türü.
func TestQueueSubjectsOfEventsSQL(t *testing.T) {
	for _, want := range []string{"FROM anomaly_events FINAL", "id IN (?)", "subject_kind = ?", "LIMIT 2000", "SETTINGS max_execution_time = 5"} {
		if !strings.Contains(queueSubjectsOfEventsSQL, want) {
			t.Errorf("eksik %q", want)
		}
	}
}
