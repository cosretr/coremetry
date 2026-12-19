package modelcaps

import (
	"encoding/json"
	"testing"
)

// v0.10.2656 — "reasoning" nesnesi anahtarı: kapalı effort=none, açık
// enabled=true, varsayılan gövdeye dokunmaz; şablon alanı hiç inmez.
func TestExtraBodyReasoningSwitch(t *testing.T) {
	c := Caps{Family: FamilyQwen3, Reasoning: true, ThinkingSwitch: SwitchReasoning}
	cases := []struct {
		th   Thinking
		want string
	}{
		{ThinkingOff, `{"reasoning":{"effort":"none"}}`},
		{ThinkingOn, `{"reasoning":{"enabled":true}}`},
	}
	for _, tc := range cases {
		eb, ok := ExtraBody(c, tc.th)
		if !ok {
			t.Fatalf("%s: ok=false", tc.th)
		}
		b, _ := json.Marshal(eb)
		if string(b) != tc.want {
			t.Errorf("%s: %s, want %s", tc.th, b, tc.want)
		}
	}
	if eb, ok := ExtraBody(c, ThinkingDefault); !ok || eb != nil {
		t.Errorf("default: %v %v, want nil true", eb, ok)
	}
}

func TestValidSwitch(t *testing.T) {
	for _, s := range []string{"", SwitchChatTemplate, SwitchReasoning} {
		if !ValidSwitch(s) {
			t.Errorf("%q geçersiz sayıldı", s)
		}
	}
	for _, s := range []string{"auto", "reasoning_effort", "Reasoning"} {
		if ValidSwitch(s) {
			t.Errorf("%q geçerli sayıldı", s)
		}
	}
}
