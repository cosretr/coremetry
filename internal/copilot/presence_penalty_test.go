package copilot

import (
	"context"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/cilcenk/coremetry/internal/ai/modelcaps"
)

// QA 2026-12-19 ayar deneyi — profil presencePenalty: doğrudan kipte kartın
// değerini ezer; nil = gövde bayt bayt bugünkü; düşünme kipi, katı JSON ve
// yeteneksiz model etkilenmez; uç reddederse aynı düşüşle sökülür.

func TestWithPresenceOverride(t *testing.T) {
	rec := tuneSampling()
	pp := 0.4
	if got := withPresenceOverride(rec, true, "off", &pp); got.PresencePenalty != 0.4 || got.TopP != rec.TopP {
		t.Fatalf("doğrudan kip ezilmedi: %+v", got)
	}
	for _, c := range []struct {
		hasRec   bool
		thinking string
		pp       *float64
	}{{true, "off", nil}, {true, "on", &pp}, {true, "", &pp}, {false, "off", &pp}} {
		if got := withPresenceOverride(rec, c.hasRec, c.thinking, c.pp); !reflect.DeepEqual(got, rec) {
			t.Errorf("%+v: öneri değişti: %+v", c, got)
		}
	}
}

func tuneSampling() modelcaps.Sampling {
	return modelcaps.Sampling{Temperature: 0.7, TopP: 0.8, TopK: 20, PresencePenalty: 1.5}
}

func TestPresencePenaltyBodies(t *testing.T) {
	pp := 0.25
	cases := []struct {
		name    string
		profile ModelProfile
		ctx     func(context.Context) context.Context
		wantPP  any // nil = alan yok
	}{
		{"profil değeri yok: kart (1.5)", ModelProfile{Model: tuneQwen, Thinking: "off"}, nil, 1.5},
		{"profil değeri doğrudan kipte ezer", ModelProfile{Model: tuneQwen, Thinking: "off", PresencePenalty: &pp}, nil, 0.25},
		{"düşünme kipi etkilenmez", ModelProfile{Model: tuneQwen, Thinking: "on", PresencePenalty: &pp}, nil, 0.0},
		{"katı JSON: örnekleme inmez", ModelProfile{Model: tuneQwen, Thinking: "off", PresencePenalty: &pp}, WithJSONMode, nil},
		{"yeteneksiz model: alan inmez", ModelProfile{Model: tuneGemma, PresencePenalty: &pp}, nil, nil},
	}
	for _, c := range cases {
		llm := newTuneLLM(t)
		s := llm.service(c.profile)
		ctx := context.Background()
		if c.ctx != nil {
			ctx = c.ctx(ctx)
		}
		if _, _, _, err := s.explainOpenAI(ctx, "sys", "user"); err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		body, _ := llm.last(t)
		got, has := body["presence_penalty"]
		if (c.wantPP == nil) == has || (has && got != c.wantPP) {
			t.Errorf("%s: presence_penalty=%v (var=%v), want %v", c.name, got, has, c.wantPP)
		}
	}
}

// Profil değeri yokken gövde, alan eklenmeden önceki gövdeyle bayt bayt aynı.
func TestPresencePenaltyUnsetBodyByteIdentical(t *testing.T) {
	a, b := newTuneLLM(t), newTuneLLM(t)
	sa := a.service(ModelProfile{Model: tuneQwen, Thinking: "off"})
	sb := b.service(ModelProfile{Model: tuneQwen, Thinking: "off", PresencePenalty: nil})
	for _, s := range []*Service{sa, sb} {
		if _, _, _, err := s.explainOpenAI(context.Background(), "sys", "user"); err != nil {
			t.Fatal(err)
		}
	}
	if string(a.bodies[0]) != string(b.bodies[0]) || !strings.Contains(string(a.bodies[0]), `"presence_penalty":1.5`) {
		t.Fatalf("gövde değişti:\n%s\n%s", a.bodies[0], b.bodies[0])
	}
}

// Uç örnekleme alanlarını reddederse ezilen değer de aynı düşüşle sökülür.
func TestPresencePenaltyOverrideStrippedOnRejection(t *testing.T) {
	fakeSoftClock(t)
	llm := newPickyLLM(t, http.StatusBadRequest)
	base := llm.srv.URL + "/v1"
	pp := 0.3
	s := New(ProviderOpenAI, "", tuneQwen)
	s.Configure(ProviderOpenAI, "", tuneQwen, base, false, true)
	s.SetProfiles([]ModelProfile{{ID: "p", Provider: ProviderOpenAI, BaseURL: base, Model: tuneQwen, Thinking: "off", PresencePenalty: &pp}}, "p", nil)
	s = inheritThinking(s)
	out, _, _, err := s.explainOpenAI(context.Background(), "sys", "user")
	if err != nil || out != "tamam" {
		t.Fatalf("çağrı düşmemeli: %q %v", out, err)
	}
	if got := llm.seen(); !sameBools(got, true, false) {
		t.Fatalf("[alanlı, alansız] beklendi: %v", got)
	}
}

func TestValidateProfilePresencePenalty(t *testing.T) {
	for _, v := range []float64{-2, 0, 1.5, 2} {
		v := v
		if err := ValidateProfile(ModelProfile{ID: "p", Provider: ProviderOpenAI, PresencePenalty: &v}); err != nil {
			t.Errorf("%g reddedildi: %v", v, err)
		}
	}
	for _, v := range []float64{-2.01, 2.5} {
		v := v
		if err := ValidateProfile(ModelProfile{ID: "p", Provider: ProviderOpenAI, PresencePenalty: &v}); err == nil {
			t.Errorf("%g kabul edildi", v)
		}
	}
	a, b := 0.5, 0.5
	if !sameProfile(ModelProfile{PresencePenalty: &a}, ModelProfile{PresencePenalty: &b}) || sameProfile(ModelProfile{PresencePenalty: &a}, ModelProfile{}) {
		t.Fatal("sameProfile presencePenalty")
	}
}

func TestPresencePenaltyNote(t *testing.T) {
	pp := 0.5
	cases := []struct {
		p    ModelProfile
		want string // önek; "" = not yok
	}{
		{ModelProfile{Model: tuneQwen}, ""},
		{ModelProfile{Model: tuneQwen, Thinking: "off", PresencePenalty: &pp}, ""},
		{ModelProfile{Model: tuneQwen, Thinking: "on", PresencePenalty: &pp}, "uygulanmaz"},
		{ModelProfile{Model: tuneQwen, PresencePenalty: &pp}, "koşullu"},
		{ModelProfile{Model: tuneGemma, Thinking: "off", PresencePenalty: &pp}, "uygulanmaz"},
	}
	for _, c := range cases {
		got := PresencePenaltyNote(c.p)
		if (c.want == "") != (got == "") || !strings.HasPrefix(got, c.want) {
			t.Errorf("%+v → %q, want %q…", c.p, got, c.want)
		}
	}
}
