package copilot

// thinking_switch_kind_test.go — v0.10.2656: profilin thinkingSwitchKind
// beyanı. "reasoning" seçili uçta dört gövde kurucusu (tek atış, akış,
// araçlı, araçlı akış) ve düşünmeyi kapatan alt görev şablon alanını DEĞİL
// reasoning nesnesini gönderir; alan yokken gövde bugünküyle bayt bayt aynı;
// alan profil blobunda gidip gelir, eski blob otomatik okunur.

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/cilcenk/coremetry/internal/ai/modelcaps"
)

// fourBuilders — openai-uyumlu gövdeyi kuran dört yol.
func fourBuilders() map[string]func(*Service, context.Context) error {
	msgs := []ChatMessage{{Role: "user", Text: "user"}}
	return map[string]func(*Service, context.Context) error{
		"tek-atış": func(s *Service, ctx context.Context) error {
			_, _, _, err := s.explainOpenAI(ctx, "sys", "user")
			return err
		},
		"akış": func(s *Service, ctx context.Context) error {
			_, _, _, err := s.streamOpenAIWithUsage(ctx, "sys", "user", func(string) {})
			return err
		},
		"araçlı": func(s *Service, ctx context.Context) error {
			_, err := s.chatOpenAIWithTools(ctx, "sys", msgs, nil)
			return err
		},
		"araçlı akış": func(s *Service, ctx context.Context) error {
			_, err := s.streamToolsOpenAI(ctx, "sys", msgs, nil, func(TextDelta) {})
			return err
		},
	}
}

func TestThinkingSwitchKindReasoningBodies(t *testing.T) {
	off := map[string]any{"effort": "none"}
	on := map[string]any{"enabled": true}
	cases := []struct {
		name    string
		profile ModelProfile
		ctx     func(context.Context) context.Context
		want    any // body["reasoning"]; nil = alan yok
	}{
		{"profil off", ModelProfile{Model: tuneQwen, Thinking: "off", ThinkingSwitchKind: "reasoning"}, nil, off},
		{"profil on", ModelProfile{Model: tuneQwen, Thinking: "on", ThinkingSwitchKind: "reasoning"}, nil, on},
		{"profil boş: gövdeye dokunma", ModelProfile{Model: tuneQwen, ThinkingSwitchKind: "reasoning"}, nil, nil},
		{"basit tur düşünmeyi kapatır", ModelProfile{Model: tuneQwen, Thinking: "on", ThinkingSwitchKind: "reasoning"}, WithFastThinking, off},
		{"katı JSON alt görevi, düşünme kapalı", ModelProfile{Model: tuneQwen, Thinking: "off", ThinkingSwitchKind: "reasoning"}, WithJSONMode, off},
		{"ad tanınmasa da beyan geçerli", ModelProfile{Model: "router-alias", Thinking: "off", ThinkingSwitchKind: "reasoning"}, nil, off},
	}
	for _, c := range cases {
		for name, call := range fourBuilders() {
			llm := newTuneLLM(t)
			ctx := context.Background()
			if c.ctx != nil {
				ctx = c.ctx(ctx)
			}
			if err := call(llm.service(c.profile), ctx); err != nil {
				t.Fatalf("%s / %s: %v", c.name, name, err)
			}
			body, _ := llm.last(t)
			if _, has := body["chat_template_kwargs"]; has {
				t.Errorf("%s / %s: chat_template_kwargs gövdede: %v", c.name, name, body)
			}
			if got := body["reasoning"]; !reflect.DeepEqual(got, c.want) {
				t.Errorf("%s / %s: reasoning=%v, want %v", c.name, name, got, c.want)
			}
		}
	}
}

// "enable_thinking" seçili uç: dört gövde kurucusu ve düşünmeyi kapatan alt
// görevler üst düzey boolean alanı gönderir; şablon alanı ve reasoning
// nesnesi inmez; profil boşken gövdeye dokunulmaz. Örnekleme düşüşü bu
// alanı sökmez (SamplingKeys dışında).
func TestThinkingSwitchKindEnableThinkingBodies(t *testing.T) {
	cases := []struct {
		name    string
		profile ModelProfile
		ctx     func(context.Context) context.Context
		want    any // body["enable_thinking"]; nil = alan yok
	}{
		{"profil off", ModelProfile{Model: tuneQwen, Thinking: "off", ThinkingSwitchKind: "enable_thinking"}, nil, false},
		{"profil on", ModelProfile{Model: tuneQwen, Thinking: "on", ThinkingSwitchKind: "enable_thinking"}, nil, true},
		{"profil boş: gövdeye dokunma", ModelProfile{Model: tuneQwen, ThinkingSwitchKind: "enable_thinking"}, nil, nil},
		{"basit tur düşünmeyi kapatır", ModelProfile{Model: tuneQwen, Thinking: "on", ThinkingSwitchKind: "enable_thinking"}, WithFastThinking, false},
		{"katı JSON alt görevi, düşünme kapalı", ModelProfile{Model: tuneQwen, Thinking: "off", ThinkingSwitchKind: "enable_thinking"}, WithJSONMode, false},
		{"ad tanınmasa da beyan geçerli", ModelProfile{Model: "router-alias", Thinking: "on", ThinkingSwitchKind: "enable_thinking"}, nil, true},
	}
	for _, c := range cases {
		for name, call := range fourBuilders() {
			llm := newTuneLLM(t)
			ctx := context.Background()
			if c.ctx != nil {
				ctx = c.ctx(ctx)
			}
			if err := call(llm.service(c.profile), ctx); err != nil {
				t.Fatalf("%s / %s: %v", c.name, name, err)
			}
			body, _ := llm.last(t)
			if body["chat_template_kwargs"] != nil || body["reasoning"] != nil {
				t.Errorf("%s / %s: başka anahtar gövdede: %v", c.name, name, tuningKeys(body))
			}
			if got := body["enable_thinking"]; !reflect.DeepEqual(got, c.want) {
				t.Errorf("%s / %s: enable_thinking=%v, want %v", c.name, name, got, c.want)
			}
		}
	}
	// örnekleme düşüşü alanı korur
	raw := []byte(`{"enable_thinking":false,"model":"m","top_p":0.8}`)
	stripped, _, ok := modelcaps.StripSampling(raw)
	if !ok || !strings.Contains(string(stripped), `"enable_thinking":false`) || strings.Contains(string(stripped), "top_p") {
		t.Errorf("StripSampling: %s %v", stripped, ok)
	}
}

// Yüzey varsayılanı (gerçek tablo) da aynı anahtardan iner: anlatım off,
// araştırma on (v0.10.2658: Qwen3.8 Flash kartında döngü off, Derin turu on).
func TestThinkingSwitchKindSurfaceDefaults(t *testing.T) {
	llm := newTuneLLM(t)
	s := llm.service(ModelProfile{Model: tuneQwen, ThinkingSwitchKind: "reasoning"})
	s.SetThinkingModes(nil)
	for _, c := range []struct {
		ctx  context.Context
		want any
	}{
		{surfaceCtx("chat-guided"), map[string]any{"effort": "none"}},
		{surfaceCtx("chat"), map[string]any{"effort": "none"}},
		{WithDeepAnswer(surfaceCtx("chat")), map[string]any{"enabled": true}},
	} {
		if _, err := s.Explain(c.ctx, "sys", "user"); err != nil {
			t.Fatal(err)
		}
		body, _ := llm.last(t)
		if !reflect.DeepEqual(body["reasoning"], c.want) || body["chat_template_kwargs"] != nil {
			t.Errorf("%s deep=%v: %v", MetaFromContext(c.ctx).Surface, DeepAnswerFrom(c.ctx), tuningKeys(body))
		}
	}
}

// Otomatik (alan yok) ve açıkça şablon alanı seçili profil: gövde bugünküyle
// bayt bayt aynı — Qwen3 ailesi (şablon alanı) ve düşünmeyen ad (alan yok).
func TestThinkingSwitchKindAutoBodiesUnchanged(t *testing.T) {
	msgs := `"messages":[{"content":"sys","role":"system"},{"content":"user","role":"user"}]`
	cases := []struct {
		profile ModelProfile
		want    string
	}{
		{ModelProfile{Model: "qwen3-30b", Thinking: "off"},
			`{"chat_template_kwargs":{"enable_thinking":false},"max_tokens":4096,` + msgs + `,"model":"qwen3-30b","temperature":0.2}`},
		{ModelProfile{Model: "qwen3-30b", Thinking: "on"},
			`{"chat_template_kwargs":{"enable_thinking":true},"max_tokens":4096,` + msgs + `,"model":"qwen3-30b","temperature":0.2}`},
		{ModelProfile{Model: "qwen3-30b", Thinking: "off", ThinkingSwitchKind: "chat_template_kwargs"},
			`{"chat_template_kwargs":{"enable_thinking":false},"max_tokens":4096,` + msgs + `,"model":"qwen3-30b","temperature":0.2}`},
		{ModelProfile{Model: tuneGemma, Thinking: "off"},
			`{"max_tokens":4096,` + msgs + `,"model":"` + tuneGemma + `","temperature":0.2}`},
	}
	for _, c := range cases {
		llm := newTuneLLM(t)
		s := llm.service(c.profile)
		if _, _, _, err := s.explainOpenAI(context.Background(), "sys", "user"); err != nil {
			t.Fatal(err)
		}
		if _, err := s.chatOpenAIWithTools(context.Background(), "sys", []ChatMessage{{Role: "user", Text: "user"}}, nil); err != nil {
			t.Fatal(err)
		}
		for i, b := range llm.bodies {
			if string(b) != c.want {
				t.Errorf("%s kind=%q #%d:\n got  %s\n want %s", c.profile.Model, c.profile.ThinkingSwitchKind, i, b, c.want)
			}
		}
	}
	// akış gövdesi: stream alanları dışında aynı karar.
	for name, call := range fourBuilders() {
		llm := newTuneLLM(t)
		if err := call(llm.service(ModelProfile{Model: "qwen3-30b", Thinking: "off"}), context.Background()); err != nil {
			t.Fatal(err)
		}
		body, _ := llm.last(t)
		if !reflect.DeepEqual(body["chat_template_kwargs"], map[string]any{"enable_thinking": false}) || body["reasoning"] != nil {
			t.Errorf("%s: %v", name, tuningKeys(body))
		}
	}
}

func TestThinkingSwitchKindPersistRoundTrip(t *testing.T) {
	ctx := context.Background()
	store := newMemStore()
	s := New(ProviderOpenAI, "", "m0")
	p := ModelProfile{ID: "router", Provider: ProviderOpenAI, BaseURL: "http://router.invalid/v1", APIKey: "test-key", Model: "qwen-x", ThinkingSwitchKind: "reasoning"}
	if err := s.UpsertProfile(ctx, store, p); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(store.m[settingsKey]), `"thinkingSwitchKind":"reasoning"`) {
		t.Fatalf("blobda yok: %s", store.m[settingsKey])
	}
	s2 := New("anthropic", "", "")
	if err := s2.LoadPersisted(ctx, store); err != nil {
		t.Fatal(err)
	}
	var got ModelProfile
	for _, q := range s2.Profiles() {
		if q.ID == "router" {
			got = q
		}
	}
	if got.ThinkingSwitchKind != "reasoning" {
		t.Fatalf("yükleme: %+v", got)
	}
	// başka alan değişince beyan korunur (UpsertProfile tam profil yazar)
	got.Label = "Router"
	if err := s2.UpsertProfile(ctx, store, got); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(store.m[settingsKey]), `"thinkingSwitchKind":"reasoning"`) {
		t.Fatal("yeniden kayıtta düştü")
	}

	// alanı olmayan eski blob → otomatik; serileştirme anahtarı hiç yazmaz
	old := newMemStore()
	old.m[settingsKey] = []byte(`{"provider":"openai","model":"qwen3-8b","baseUrl":"http://vllm.invalid/v1","enabled":true,"profiles":[{"id":"default","provider":"openai","baseUrl":"http://vllm.invalid/v1","model":"qwen3-8b","thinkingSwitch":true}],"defaultProfile":"default"}`)
	s3 := New("anthropic", "", "")
	if err := s3.LoadPersisted(ctx, old); err != nil {
		t.Fatal(err)
	}
	if ps := s3.Profiles(); len(ps) != 1 || ps[0].ThinkingSwitchKind != "" || !ps[0].ThinkingSwitch {
		t.Fatalf("eski blob: %+v", ps)
	}
	b, _ := json.Marshal(ModelProfile{ID: "x", Provider: ProviderOpenAI})
	if strings.Contains(string(b), "thinkingSwitchKind") {
		t.Fatalf("boş alan serileşti: %s", b)
	}
}

func TestThinkingSwitchKindValidate(t *testing.T) {
	ok := ModelProfile{ID: "a", Provider: ProviderOpenAI, BaseURL: "http://x.invalid/v1", Model: "m"}
	for _, k := range []string{"", "chat_template_kwargs", "reasoning", "enable_thinking"} {
		p := ok
		p.ThinkingSwitchKind = k
		if err := ValidateProfile(p); err != nil {
			t.Errorf("%q: %v", k, err)
		}
	}
	p := ok
	p.ThinkingSwitchKind = "reasoning_effort"
	if ValidateProfile(p) == nil {
		t.Error("bilinmeyen tür kabul edildi")
	}
	p = ModelProfile{ID: "b", Provider: ProviderAnthropic, Model: "m", ThinkingSwitchKind: "reasoning"}
	if ValidateProfile(p) == nil {
		t.Error("anthropic profilde tür kabul edildi")
	}
	p = ModelProfile{ID: "c", Provider: ProviderAnthropic, Model: "m", ThinkingSwitchKind: "enable_thinking"}
	if ValidateProfile(p) == nil {
		t.Error("anthropic profilde enable_thinking kabul edildi")
	}
	if !ProfileHasThinkingSwitch(ModelProfile{Model: "router-alias", ThinkingSwitchKind: "enable_thinking"}) {
		t.Error("ProfileHasThinkingSwitch enable_thinking")
	}
	if !ProfileHasThinkingSwitch(ModelProfile{Model: "router-alias", ThinkingSwitchKind: "reasoning"}) || ProfileHasThinkingSwitch(ModelProfile{Model: "router-alias"}) {
		t.Error("ProfileHasThinkingSwitch")
	}
}
