package api

// ai_settings_thinking_kind_test.go — v0.10.2656: profil thinkingSwitchKind
// görünümde döner, gövdede yoksa saklanan değer korunur, audit eki yalnız
// beyan varken; düşünme ekranının "switch" sütunu beyanı sayar.

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/cilcenk/coremetry/internal/copilot"
)

func TestProfileThinkingSwitchKindViewInputAudit(t *testing.T) {
	existing := []copilot.ModelProfile{{ID: "p", Provider: "openai", ThinkingSwitchKind: "reasoning"}}
	if got := resolveThinkingSwitchKind(nil, "p", existing); got != "reasoning" {
		t.Fatalf("nil gövde saklananı korur: %q", got)
	}
	if got := resolveThinkingSwitchKind(nil, "q", existing); got != "" {
		t.Fatalf("yeni profil otomatik: %q", got)
	}
	empty := ""
	if got := resolveThinkingSwitchKind(&empty, "p", existing); got != "" {
		t.Fatalf("açık '' otomatiğe döner: %q", got)
	}

	var in aiProfileInput
	if err := json.Unmarshal([]byte(`{"provider":"openai","thinkingSwitchKind":" reasoning "}`), &in); err != nil {
		t.Fatal(err)
	}
	if got := resolveThinkingSwitchKind(in.ThinkingSwitchKind, "p", nil); got != "reasoning" {
		t.Fatalf("gövde kırpılır: %q", got)
	}
	var old aiProfileInput
	_ = json.Unmarshal([]byte(`{"provider":"openai"}`), &old)
	if old.ThinkingSwitchKind != nil {
		t.Fatal("alansız gövde nil olmalı")
	}

	views := aiProfileViews(existing, "p")
	b, _ := json.Marshal(views[0])
	if !strings.Contains(string(b), `"thinkingSwitchKind":"reasoning"`) {
		t.Fatalf("görünüm: %s", b)
	}
	b, _ = json.Marshal(aiProfileViews([]copilot.ModelProfile{{ID: "o", Provider: "openai"}}, "o")[0])
	if strings.Contains(string(b), "thinkingSwitchKind") {
		t.Fatalf("eski profil görünümü değişti: %s", b)
	}

	if got := aiProfileUpsertAudit(copilot.ModelProfile{Provider: "openai", ThinkingSwitchKind: "reasoning"}, false); !strings.HasSuffix(got, " thinkingSwitchKind=reasoning") {
		t.Fatalf("audit %q", got)
	}
	if got := aiProfileUpsertAudit(copilot.ModelProfile{Provider: "openai", ThinkingSwitchKind: "enable_thinking"}, false); !strings.HasSuffix(got, " thinkingSwitchKind=enable_thinking") {
		t.Fatalf("audit %q", got)
	}
	b, _ = json.Marshal(aiProfileViews([]copilot.ModelProfile{{ID: "e", Provider: "openai", ThinkingSwitchKind: "enable_thinking"}}, "e")[0])
	if !strings.Contains(string(b), `"thinkingSwitchKind":"enable_thinking"`) {
		t.Fatalf("görünüm enable_thinking: %s", b)
	}
	if got := aiProfileUpsertAudit(copilot.ModelProfile{Provider: "openai"}, false); strings.Contains(got, "thinkingSwitchKind") {
		t.Fatalf("otomatikte audit satırı eski: %q", got)
	}
}
