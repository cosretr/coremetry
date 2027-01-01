package chstore

import (
	"encoding/json"
	"strings"
	"testing"
)

// Tavan dolunca en eskiler düşer, en yeni kalır.
func TestFitEngineHistory(t *testing.T) {
	var rows []EngineHistoryRow
	for i := range 200 {
		rows = append(rows, EngineHistoryRow{Problem: Problem{ID: "pm" + strings.Repeat("x", i%3), StartedAt: int64(i), Description: strings.Repeat("a", 500)}, OpenedAt: int64(i)})
	}
	raw, err := FitEngineHistory(rows, 40_000)
	if err != nil || len(raw) > 40_000 {
		t.Fatal(len(raw), err)
	}
	var got []EngineHistoryRow
	if err := json.Unmarshal(raw, &got); err != nil || len(got) < 20 || got[0].StartedAt != 199 || got[0].OpenedAt != 199 {
		t.Fatalf("%d satır, %v", len(got), err)
	}
}
