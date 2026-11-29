package copilot

// fast_thinking_test.go — v0.10.2499: WithFastThinking yalnız düşünme anahtarı
// olan profilde ve yalnız işaretli ctx'te isteği değiştirir. Profil VERİSİ
// (thinkingSwitch beyanı); model adı dalı yok.

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"

	"github.com/cilcenk/coremetry/internal/ai/modelcaps"
)

func TestFastThinkingSwitchOnlyWhenMarkedAndSupported(t *testing.T) {
	s := New(ProviderOpenAI, "k", "model-a")
	s.Configure(ProviderOpenAI, "k", "model-a", "http://llm.example.test/v1", false, true)
	s.SetProfiles([]ModelProfile{
		{ID: "profil-anahtarli", Provider: ProviderOpenAI, BaseURL: "http://llm.example.test/v1", Model: "model-a", ThinkingSwitch: true},
		{ID: "profil-anahtarsiz", Provider: ProviderOpenAI, BaseURL: "http://llm.example.test/v1", Model: "model-b"},
	}, "profil-anahtarli", nil)
	surface := func(id string) context.Context {
		return WithThinkingSurface(WithProfile(context.Background(), id), ThinkInvestigation)
	}
	body := func(ctx context.Context) string {
		_, req, _, _, _ := s.callSnapshot(ctx)
		raw, _ := json.Marshal(req.ExtraBody)
		return string(raw)
	}

	// Anahtarlı profil: işaretsiz = yüzey varsayılanı (açık); işaretli = kapalı.
	ctx := surface("profil-anahtarli")
	if got := body(ctx); got != `{"chat_template_kwargs":{"enable_thinking":true}}` {
		t.Fatalf("işaretsiz gövde: %s", got)
	}
	if got := body(WithFastThinking(ctx)); got != `{"chat_template_kwargs":{"enable_thinking":false}}` {
		t.Fatalf("işaretli gövde: %s", got)
	}
	if !s.FastThinkingApplies(ctx) {
		t.Fatal("anahtarlı profilde FastThinkingApplies true olmalı")
	}
	p, _, _ := s.ProfilesSnapshot()
	if th, fromProfile := s.effectiveThinking(WithFastThinking(ctx), p[0]); th != string(modelcaps.ThinkingOff) || fromProfile {
		t.Fatalf("effectiveThinking: %q fromProfile=%v", th, fromProfile)
	}

	// Anahtarsız profil: işaretli ve işaretsiz istek AYNI (bütçe, örnekleme, gövde).
	ctx = surface("profil-anahtarsiz")
	_, a, _, _, _ := s.callSnapshot(ctx)
	_, b, _, _, _ := s.callSnapshot(WithFastThinking(ctx))
	if !reflect.DeepEqual(a, b) {
		t.Fatalf("anahtarsız profilde istek değişti:\n%+v\n%+v", a, b)
	}
	if s.FastThinkingApplies(ctx) {
		t.Fatal("anahtarsız profilde FastThinkingApplies false olmalı")
	}
}
