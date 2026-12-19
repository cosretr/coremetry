package api

// QA 2026-12-19 ayar deneyi — profil presencePenalty: gövdede alan yoksa
// saklanan değer korunur, açık null temizler; görünümde değer + uygulanmama
// notu döner; audit eki yalnız ayarlıyken.

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/cilcenk/coremetry/internal/copilot"
)

func TestResolvePresencePenalty(t *testing.T) {
	stored := 0.5
	existing := []copilot.ModelProfile{{ID: "p", Provider: "openai", PresencePenalty: &stored}}
	decode := func(body string) aiProfileInput {
		var in aiProfileInput
		if err := json.Unmarshal([]byte(body), &in); err != nil {
			t.Fatal(err)
		}
		return in
	}
	if got, err := resolvePresencePenalty(decode(`{"provider":"openai"}`).PresencePenalty, "p", existing); err != nil || got == nil || *got != 0.5 {
		t.Fatalf("alan yok saklananı korumalı: %v %v", got, err)
	}
	if got, _ := resolvePresencePenalty(decode(`{"provider":"openai"}`).PresencePenalty, "q", existing); got != nil {
		t.Fatalf("yeni profil model kartı: %v", *got)
	}
	if got, err := resolvePresencePenalty(decode(`{"presencePenalty":null}`).PresencePenalty, "p", existing); err != nil || got != nil {
		t.Fatalf("null temizlemeli: %v %v", got, err)
	}
	got, err := resolvePresencePenalty(decode(`{"presencePenalty":0.25}`).PresencePenalty, "p", existing)
	if err != nil || got == nil || *got != 0.25 {
		t.Fatalf("sayı: %v %v", got, err)
	}
	if _, err := resolvePresencePenalty(decode(`{"presencePenalty":"x"}`).PresencePenalty, "p", existing); err == nil {
		t.Fatal("sayı olmayan reddedilmeli")
	}
	bad := 3.0
	if copilot.ValidateProfile(copilot.ModelProfile{ID: "p", Provider: "openai", PresencePenalty: &bad}) == nil {
		t.Fatal("3 reddedilmeli")
	}
}

func TestProfilePresencePenaltyViewAudit(t *testing.T) {
	pp := 0.5
	qwen := copilot.ModelProfile{ID: "p", Provider: "openai", Model: "qwen3.8-flash-test", Thinking: "off", PresencePenalty: &pp}
	b, _ := json.Marshal(aiProfileViews([]copilot.ModelProfile{qwen}, "p")[0])
	if !strings.Contains(string(b), `"presencePenalty":0.5`) || strings.Contains(string(b), "presencePenaltyNote") {
		t.Fatalf("uygulanan ayar görünümü: %s", b)
	}
	other := copilot.ModelProfile{ID: "g", Provider: "openai", Model: "gemma-test", PresencePenalty: &pp}
	b, _ = json.Marshal(aiProfileViews([]copilot.ModelProfile{other}, "g")[0])
	if !strings.Contains(string(b), `"presencePenaltyNote":"uygulanmaz`) {
		t.Fatalf("uygulanmayan ayar notsuz: %s", b)
	}
	b, _ = json.Marshal(aiProfileViews([]copilot.ModelProfile{{ID: "o", Provider: "openai"}}, "o")[0])
	if strings.Contains(string(b), "presencePenalty") {
		t.Fatalf("eski profil görünümü değişti: %s", b)
	}
	if got := aiProfileUpsertAudit(qwen, false); !strings.HasSuffix(got, " presencePenalty=0.5") {
		t.Fatalf("audit %q", got)
	}
	if got := aiProfileUpsertAudit(copilot.ModelProfile{Provider: "openai"}, false); strings.Contains(got, "presencePenalty") {
		t.Fatalf("audit varsayılanda değişti: %q", got)
	}
}
