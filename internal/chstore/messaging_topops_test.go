package chstore

import (
	"strings"
	"testing"
)

// v0.10.553 — messaging Top-ops: operation kırılımı okuma-anında coalesce
// (yeni semconv → eski): messaging.operation.type → messaging.operation.name →
// messaging.operation; ingest'te ad dayatması yok. Sınırlar: ham spans ama
// zaman-sınırlı + LIMIT + max_execution_time (mevcut sorgunun aynısı).
func TestMsgTopOpsSQL(t *testing.T) {
	sql := msgTopOpsSQL("coalesce(x, 'unknown')")
	i1 := strings.Index(sql, "'messaging.operation.type'")
	i2 := strings.Index(sql, "'messaging.operation.name'")
	i3 := strings.Index(sql, "'messaging.operation')")
	if i1 < 0 || i2 < 0 || i3 < 0 || !(i1 < i2 && i2 < i3) {
		t.Fatalf("coalesce sırası yeni→eski olmalı: %d %d %d\n%s", i1, i2, i3, sql)
	}
	for _, want := range []string{"FROM spans", "time >= ? AND time < ?", "msg_system = ?", "coalesce(x, 'unknown') = ?",
		"GROUP BY stmt, operation", "LIMIT 20", "max_execution_time = 15"} {
		if !strings.Contains(sql, want) {
			t.Errorf("SQL %q taşımalı:\n%s", want, sql)
		}
	}
}

// TestMsgTopOpsWeighted — 2026-12-19 (Messaging tur 2, M3): üst sınır yarı
// açık; weighRawSQL kapalıyken SQL birebir aynı, açıkken ağırlıksız count() /
// avg(duration) kalmaz ve bağ sayısı değişmez (Count = Calls ile aynı ölçü).
func TestMsgTopOpsWeighted(t *testing.T) {
	sql := msgTopOpsSQL("coalesce(x, 'unknown')")
	if strings.Contains(sql, "time <= ?") {
		t.Fatalf("kapalı üst sınır kaldı:\n%s", sql)
	}
	if weighRawSQLWith(false, sql) != sql {
		t.Fatal("ağırlık kapalıyken SQL değişti")
	}
	w := weighRawSQLWith(true, sql)
	for _, bare := range []string{"count()", "avg(duration)"} {
		if strings.Contains(w, bare) {
			t.Errorf("ağırlıksız %q kaldı:\n%s", bare, w)
		}
	}
	if !strings.Contains(w, "toUInt64(round(sum("+rawWeight+")))") {
		t.Errorf("ağırlıklı sayım yok:\n%s", w)
	}
	if countPlaceholders(w) != countPlaceholders(sql) {
		t.Error("bağ sayısı değişti")
	}
}
