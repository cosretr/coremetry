package api

// ai_settings_max_concurrent_test.go — operatör kararı 2026-12-19: profil
// maxConcurrent görünümde döner, gövdede yoksa saklanan değer korunur,
// audit eki yalnız ayarlıyken.

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/cilcenk/coremetry/internal/copilot"
)

func TestProfileMaxConcurrentViewInputAudit(t *testing.T) {
	existing := []copilot.ModelProfile{{ID: "p", Provider: "openai", MaxConcurrent: 6}}
	if got := resolveMaxConcurrent(nil, "p", existing); got != 6 {
		t.Fatalf("nil gövde saklananı korur: %d", got)
	}
	if got := resolveMaxConcurrent(nil, "q", existing); got != 0 {
		t.Fatalf("yeni profil varsayılan: %d", got)
	}
	zero := 0
	if got := resolveMaxConcurrent(&zero, "p", existing); got != 0 {
		t.Fatalf("açık 0 varsayılana döner: %d", got)
	}

	var in aiProfileInput
	if err := json.Unmarshal([]byte(`{"provider":"openai","maxConcurrent":8}`), &in); err != nil {
		t.Fatal(err)
	}
	p := aiProfileFromInput("p", in)
	p.MaxConcurrent = resolveMaxConcurrent(in.MaxConcurrent, "p", existing)
	if p.MaxConcurrent != 8 || copilot.ValidateProfile(p) != nil {
		t.Fatalf("gövde değeri: %d %v", p.MaxConcurrent, copilot.ValidateProfile(p))
	}
	var old aiProfileInput
	_ = json.Unmarshal([]byte(`{"provider":"openai"}`), &old)
	if old.MaxConcurrent != nil {
		t.Fatal("alansız gövde nil olmalı")
	}
	bad := 33
	p.MaxConcurrent = resolveMaxConcurrent(&bad, "p", nil)
	if copilot.ValidateProfile(p) == nil {
		t.Fatal("33 reddedilmeli")
	}

	b, _ := json.Marshal(aiProfileViews(existing, "p")[0])
	if !strings.Contains(string(b), `"maxConcurrent":6`) {
		t.Fatalf("görünüm: %s", b)
	}
	b, _ = json.Marshal(aiProfileViews([]copilot.ModelProfile{{ID: "o", Provider: "openai"}}, "o")[0])
	if strings.Contains(string(b), "maxConcurrent") {
		t.Fatalf("eski profil görünümü değişti: %s", b)
	}

	if got := aiProfileUpsertAudit(copilot.ModelProfile{Provider: "openai", MaxConcurrent: 6}, false); !strings.HasSuffix(got, " maxConcurrent=6") {
		t.Fatalf("audit %q", got)
	}
	if got := aiProfileUpsertAudit(copilot.ModelProfile{Provider: "openai"}, false); strings.Contains(got, "maxConcurrent") {
		t.Fatalf("varsayılanda audit satırı eski: %q", got)
	}
}
