package copilot

import (
	"context"
	"testing"

	"github.com/cilcenk/coremetry/internal/ai/modelcaps"
)

// Model kartı döngü düşünmesini kapatan profilde (Qwen 3.8 Flash) sağlık
// sorusu işaretli tur düşünür; işaretsiz tur kapalı kalır.
func TestHealthThinkingTurnsLoopThinkingOn(t *testing.T) {
	s := &Service{}
	p := ModelProfile{Model: "qwen3.8-flash", ThinkingSwitchKind: "enable_thinking"}
	if modelcaps.For(p.Model).LoopThinkingDefault != modelcaps.ThinkingOff {
		t.Skip("model kartı döngü düşünmesini kapatmıyor")
	}
	base := WithThinkingSurface(context.Background(), ThinkInvestigation)
	if got, _ := s.effectiveThinking(base, p); got != string(modelcaps.ThinkingOff) {
		t.Fatalf("işaretsiz tur: %q, off bekleniyordu", got)
	}
	if got, _ := s.effectiveThinking(WithHealthThinking(base), p); got != string(modelcaps.ThinkingOn) {
		t.Fatalf("sağlık turu: %q, on bekleniyordu", got)
	}
}
