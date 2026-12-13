package api

import (
	"testing"
	"time"
)

// v0.10.2628 — döngü-önce aracın alt adımları araç bittikten sonra art arda
// yeniden yayınlandığı için alışveriş kaydında hep 0 ms görünüyordu; 20 sn'ye
// dayanan service_health çağrısında yavaş okuma seçilemiyordu. Kaydedici
// adım çipi ile kanıtı arasındaki gerçek süreyi durationMs'e yazar ve
// noteStepResult onu kullanır.
func TestLFRecorderStepDuration(t *testing.T) {
	clock := time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC)
	rec := lfRecorder{now: func() time.Time { return clock }}
	step := func(tool string) int {
		m := map[string]any{"tool": tool, "args": "{}"}
		rec.emit("step", m)
		i, _ := m["i"].(int)
		return i
	}
	a := step("service_context")
	clock = clock.Add(1500 * time.Millisecond)
	b := step("list_problems") // a hâlâ açık: iki adım iç içe ölçülür
	clock = clock.Add(17 * time.Second)
	rec.emit("step-result", map[string]any{"i": a, "tool": "service_context", "ok": true, "preview": "x"})
	clock = clock.Add(40 * time.Millisecond)
	rec.emit("step-result", map[string]any{"i": b, "tool": "list_problems", "ok": false, "preview": "y"})
	rec.emit("step-result", map[string]any{"i": b, "tool": "list_problems", "ok": true, "durationMs": 7}) // demet yazdıysa aynen
	rec.emit("step-result", map[string]any{"i": 99, "tool": "bilinmeyen", "ok": true})                    // adımı yok: süre yazılmaz
	c := step("bağlam")
	rec.emit("step-result", map[string]any{"i": c, "tool": "bağlam", "ok": true, "context": true}) // bağlam çipi: ölçüm değil

	var got []any
	for _, e := range rec.events {
		if e.kind == "step-result" {
			got = append(got, e.payload.(map[string]any)["durationMs"])
		}
	}
	want := []any{18500, 17040, 7, nil, nil}
	if len(got) != len(want) {
		t.Fatalf("step-result sayısı %d, want %d", len(got), len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("step-result #%d durationMs = %v, want %v", i, got[i], want[i])
		}
	}

	// Yeniden yayın: süre alışveriş kaydına (cosre_interactions tool_ms) iner.
	x := newChatExchange("root", "soru", false, clock)
	emit := withStepIDs(func(kind string, v any) {
		switch kind {
		case "step":
			x.noteStep(v, clock)
		case "step-result":
			x.noteStepResult(v, clock)
		}
	})
	lfReplay(emit, rec.events)
	if len(x.tools) != 3 || x.tools[0].Ms != 18500 || x.tools[1].Ms != 7 {
		t.Fatalf("alışveriş kaydı: %+v", x.tools)
	}
}
