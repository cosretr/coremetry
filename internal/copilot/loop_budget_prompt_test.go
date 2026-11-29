package copilot

// v0.10.2493 (C2, K10 a) — döngü isteminin tavan cümlesi gerçek bütçeyi taşır:
// varsayılan metin şablonun 8 / 5 basımıdır, her çekirdek varyantında tam bir
// kez geçer ve WithLoopBudget yalnız o cümleyi değiştirir.

import (
	"strings"
	"testing"
)

func TestLoopCapDefaultIsTemplate(t *testing.T) {
	if got := LoopCallCapSentence(LoopPromptDefaultCalls, LoopPromptDefaultRounds); got != chatAgentLoopCapDefault {
		t.Fatalf("varsayılan cümle şablondan sapmış:\n%q\n%q", got, chatAgentLoopCapDefault)
	}
}

func TestLoopCapSentenceInEveryCore(t *testing.T) {
	cores := map[string]string{
		"v1":          SystemPromptChatAgentLoopFor(false),
		"v1/simple":   SystemPromptChatAgentLoopFor(true),
		"v2/full":     SystemPromptChatAgentLoopV2For(false),
		"v2/simple":   SystemPromptChatAgentLoopV2For(true),
		"style/state": SystemPromptChatAgentLoopStyleFor(true, false),
		"style/v1":    SystemPromptChatAgentLoopStyleFor(false, true),
	}
	for name, p := range cores {
		if n := strings.Count(p, chatAgentLoopCapDefault); n != 1 {
			t.Errorf("%s: tavan cümlesi %d kez", name, n)
		}
		if strings.Contains(p, "en çok 6 tool") {
			t.Errorf("%s: eski sabit tavan kaldı", name)
		}
	}
}

func TestWithLoopBudget(t *testing.T) {
	base := SystemPromptChatAgentLoopFor(false)
	for _, c := range []struct{ calls, rounds int }{{8, 5}, {10, 6}, {14, 8}} {
		got := WithLoopBudget(base, c.calls, c.rounds)
		want := LoopCallCapSentence(c.calls, c.rounds)
		if strings.Count(got, want) != 1 {
			t.Fatalf("%d/%d: cümle yok: %q", c.calls, c.rounds, want)
		}
		if strings.Replace(got, want, chatAgentLoopCapDefault, 1) != base {
			t.Fatalf("%d/%d: cümle dışında değişiklik", c.calls, c.rounds)
		}
	}
	if WithLoopBudget(base, 0, 5) != base || WithLoopBudget("x", 9, 9) != "x" {
		t.Fatal("geçersiz bütçe ya da cümlesiz metin aynen dönmeli")
	}
}
