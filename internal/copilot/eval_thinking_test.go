package copilot

// eval_thinking_test.go — v0.10.2513: değerlendirme koşusunun düşünme seçimi
// yalnız araştırma yüzeyinde ve yalnız düşünme anahtarı olan profilde gövdeyi
// değiştirir; açık seçim basit tur kısaltmasından önce gelir; seçimsiz ctx
// (üretim) bugünkü istekle bayt aynı.

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"
)

func TestEvalThinkingOverride(t *testing.T) {
	s := New(ProviderOpenAI, "k", "model-a")
	s.Configure(ProviderOpenAI, "k", "model-a", "http://llm.example.test/v1", false, true)
	s.SetProfiles([]ModelProfile{
		{ID: "profil-anahtarli", Provider: ProviderOpenAI, BaseURL: "http://llm.example.test/v1", Model: "model-a", ThinkingSwitch: true},
		{ID: "profil-anahtarsiz", Provider: ProviderOpenAI, BaseURL: "http://llm.example.test/v1", Model: "model-b"},
	}, "profil-anahtarli", nil)
	at := func(profile string, surface ThinkSurface) context.Context {
		return WithThinkingSurface(WithProfile(context.Background(), profile), surface)
	}
	body := func(ctx context.Context) string {
		_, req, _, _, _ := s.callSnapshot(ctx)
		raw, _ := json.Marshal(req.ExtraBody)
		return string(raw)
	}
	const on, off = `{"chat_template_kwargs":{"enable_thinking":true}}`, `{"chat_template_kwargs":{"enable_thinking":false}}`

	inv := at("profil-anahtarli", ThinkInvestigation)
	cases := []struct {
		name string
		ctx  context.Context
		want string
	}{
		{"seçimsiz araştırma = yüzey varsayılanı", inv, on},
		{"off", WithEvalThinking(inv, ThinkModeOff), off},
		{"on", WithEvalThinking(inv, ThinkModeOn), on},
		{"basit tur, seçimsiz = kısaltma", WithFastThinking(inv), off},
		{"basit tur + on → açık seçim kazanır", WithEvalThinking(WithFastThinking(inv), ThinkModeOn), on},
		{"basit tur + off", WithEvalThinking(WithFastThinking(inv), ThinkModeOff), off},
		// Açıklama / niyet / doğrulayıcı yüzeyleri koşu seçimini okumaz.
		{"explain + on → üretim kipi (kapalı)", WithEvalThinking(at("profil-anahtarli", ThinkExplain), ThinkModeOn), off},
		{"intent + on → üretim kipi (kapalı)", WithEvalThinking(at("profil-anahtarli", ThinkIntent), ThinkModeOn), off},
		{"trace + on → üretim kipi (kapalı)", WithEvalThinking(at("profil-anahtarli", ThinkTrace), ThinkModeOn), off},
		{"verifier + off → üretim kipi (açık)", WithEvalThinking(at("profil-anahtarli", ThinkVerifier), ThinkModeOff), on},
	}
	for _, c := range cases {
		if got := body(c.ctx); got != c.want {
			t.Errorf("%s: %s, beklenen %s", c.name, got, c.want)
		}
	}

	// Anahtarsız profil: seçim ne olursa olsun istek AYNI (bütçe, örnekleme, gövde).
	noSw := at("profil-anahtarsiz", ThinkInvestigation)
	_, base, _, _, _ := s.callSnapshot(noSw)
	for _, m := range []string{ThinkModeOn, ThinkModeOff} {
		if _, got, _, _, _ := s.callSnapshot(WithEvalThinking(noSw, m)); !reflect.DeepEqual(base, got) {
			t.Fatalf("anahtarsız profilde %s isteği değiştirdi:\n%+v\n%+v", m, base, got)
		}
	}
}

// Üretim eşitliği: seçimsiz ya da geçersiz değer ctx'i AYNEN döndürür ve her
// yüzey × basit tur × profil bileşiminde istek bugünküyle aynıdır.
func TestEvalThinkingProductionUnchanged(t *testing.T) {
	ctx := context.Background()
	for _, m := range []string{"", "inherit", "ON", "x"} {
		if got := WithEvalThinking(ctx, m); got != ctx {
			t.Fatalf("%q ctx'i değiştirdi", m)
		}
	}
	if EvalThinkingFrom(ctx) != "" {
		t.Fatal("seçimsiz ctx'te değer var")
	}
	s := New(ProviderOpenAI, "k", "model-a")
	s.Configure(ProviderOpenAI, "k", "model-a", "http://llm.example.test/v1", false, true)
	s.SetProfiles([]ModelProfile{
		{ID: "p1", Provider: ProviderOpenAI, BaseURL: "http://llm.example.test/v1", Model: "model-a", ThinkingSwitch: true},
		{ID: "p2", Provider: ProviderOpenAI, BaseURL: "http://llm.example.test/v1", Model: "model-b"},
	}, "p1", nil)
	for _, p := range []string{"p1", "p2"} {
		for _, info := range ThinkSurfaces() {
			for _, fast := range []bool{false, true} {
				c := WithThinkingSurface(WithProfile(context.Background(), p), info.ID)
				if fast {
					c = WithFastThinking(c)
				}
				_, a, _, _, _ := s.callSnapshot(c)
				_, b, _, _, _ := s.callSnapshot(WithEvalThinking(c, ""))
				if !reflect.DeepEqual(a, b) {
					t.Fatalf("%s/%s/fast=%v: istek değişti", p, info.ID, fast)
				}
			}
		}
	}
}
