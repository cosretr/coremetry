package copilot

// profile_text_tool_calls_test.go — v0.10.2495 (loop-first audit dilim 1):
// ModelProfile.TextToolCalls profil VERİSİDİR (model adı dalı yok). İki ya da
// daha çok profilde her profil kendi değerini isteğe taşır; boş = bugünkü yol;
// geçersiz değer reddedilir; omitempty: boş profil blobu bayt bayt eski.

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	aiprov "github.com/cilcenk/coremetry/internal/ai/provider"
)

func TestProfileTextToolCallsPerProfile(t *testing.T) {
	s := New(ProviderOpenAI, "k", "model-a")
	s.Configure(ProviderOpenAI, "k", "model-a", "http://llm.example.test/v1", false, true)
	s.SetProfiles([]ModelProfile{
		{ID: "profil-hizli", Provider: ProviderOpenAI, BaseURL: "http://llm.example.test/v1", Model: "model-a", TextToolCalls: TextToolCallsOff},
		{ID: "profil-buyuk", Provider: ProviderOpenAI, BaseURL: "http://llm.example.test/v1", Model: "model-b"},
		{ID: "profil-ucuncu", Provider: ProviderOpenAI, BaseURL: "http://llm.example.test/v1", Model: "model-a"},
	}, "profil-buyuk", nil)
	for id, want := range map[string]bool{"profil-hizli": true, "profil-buyuk": false, "profil-ucuncu": false} {
		ctx := WithProfile(context.Background(), id)
		_, req, _, _, _ := s.callSnapshot(ctx)
		if req.TextToolCallsOff != want || chatRequest(ctx, req, "", nil, nil).TextToolCallsOff != want {
			t.Fatalf("%s: TextToolCallsOff=%v, beklenen %v", id, req.TextToolCallsOff, want)
		}
	}
}

func TestProfileTextToolCallsValidationAndBlob(t *testing.T) {
	base := ModelProfile{ID: "profil-hizli", Provider: ProviderOpenAI, BaseURL: "http://llm.example.test/v1", Model: "model-a"}
	for v, ok := range map[string]bool{"": true, "off": true, "on": false, "OFF": false} {
		p := base
		p.TextToolCalls = v
		if err := ValidateProfile(p); (err == nil) != ok {
			t.Fatalf("%q: err=%v", v, err)
		}
	}
	raw, _ := json.Marshal(base)
	if strings.Contains(string(raw), "textToolCalls") {
		t.Fatalf("boş alan bloba yazıldı: %s", raw)
	}
	off := base
	off.TextToolCalls = TextToolCallsOff
	if sameProfile(base, off) {
		t.Fatal("sameProfile farkı görmeli")
	}
}

// toolTransport = v2 seçeneği yalnız işaretli ctx'te isteğe iner.
func TestLenientToolArgsCtx(t *testing.T) {
	if chatRequest(context.Background(), aiprov.Request{}, "", nil, nil).LenientToolArgs {
		t.Fatal("işaretsiz ctx lenient")
	}
	if !chatRequest(WithLenientToolArgs(context.Background()), aiprov.Request{}, "", nil, nil).LenientToolArgs {
		t.Fatal("işaretli ctx lenient değil")
	}
	if AnswerCapOf(WithoutAnswerCap(WithAnswerCap(context.Background(), 512))) != 0 {
		t.Fatal("WithoutAnswerCap tavanı kaldırmadı")
	}
}
