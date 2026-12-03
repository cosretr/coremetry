package api

import (
	"os"
	"strings"
	"testing"

	"github.com/cilcenk/coremetry/internal/copilot"
)

// N6 (docs/audit/cosre-telemetry-agent.md) — alışveriş başına tool-çağrı
// tavanı kodda: 8 çağrı dönen bir turda bütçe 6 ise 6'sı çalışır, 2'si
// çalıştırılmadan hata sonucu alır; sıra korunur.
func TestSplitByCallBudget(t *testing.T) {
	calls := make([]copilot.ToolCall, 8)
	for i := range calls {
		calls[i] = copilot.ToolCall{ID: string(rune('a' + i)), Name: "search_traces"}
	}
	for _, tc := range []struct {
		left, run, over int
	}{
		{chatMaxToolCalls, 6, 2},
		{10, 8, 0},
		{0, 0, 8},
		{-1, 0, 8},
	} {
		run, over := splitByCallBudget(calls, tc.left)
		if len(run) != tc.run || len(over) != tc.over {
			t.Errorf("left=%d → run=%d over=%d, want %d/%d", tc.left, len(run), len(over), tc.run, tc.over)
		}
		if len(run) > 0 && run[0].ID != "a" {
			t.Errorf("sıra bozuldu: %v", run)
		}
	}
}

// Kaynak pini: döngü bütçeyi gerçekten uygular, tavan dolunca tavan turuna
// geçer ve tavan turu tool tanımlarını çağrı yasağıyla gönderir (saf
// yardımcı çağrılmıyorsa tablo testi hiçbir şeyi pinlemez).
func TestChatLoopEnforcesCallBudget(t *testing.T) {
	b, err := os.ReadFile("copilot_chat.go")
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	for _, want := range []string{
		// v0.10.2480 — ücretsiz çağrı (kayıttan / aynı tur önbelleği) haktan düşmez.
		"splitByChargedBudget(turn.ToolCalls, callsLeft, freeCall)",
		"callsLeft -= len(run) - countTrue(freeAt)",
		"for k, tc := range run {",
		// v0.10.1150 — tavanlar deepMode'dan (kapalıyken ölçekli taban loopBudgetFor, chat_deep_test.go).
		"maxCalls, maxRounds := dm.toolCalls(), dm.toolRounds()",
		"callsLeft := maxCalls",
		// agent-core S1 — karar chat_stop.go defaultStop'ta (≡ eski ifade:
		// TestDefaultStopMatchesOldLoopDecision); döngü onu çağırır.
		"loopStop := defaultStop(maxRounds)",
		"if isCapStop(reason) {",
		// v0.10.1273 — tur akan ikizden (chatLoopTurn → ChatWithToolsStream).
		// agent-core S3 — tavan turu capTurnPlan'dan (WithNoToolCalls + ek;
		// TestDefaultPrepareIdentity), tanımlar aynen (Specs: specs).
		"turn2, capPrompt, err2 := s.loopTurn(tctx2, loopPrompt, stepInput{",
		"Kind:  stepCap, Conv: conv, Specs: specs, Role: role,",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("copilot_chat.go %q içermiyor", want)
		}
	}
}
