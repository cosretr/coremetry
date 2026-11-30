package chstore

// cosre_loop_first_settings_test.go — v0.10.2497 (loop-first audit dilim 3):
// loopFirst / loopFirstTeams blob alanları. Blob yok / alan yok / bilinmeyen
// değer = varsayılan (v0.10.2497: all); kuşağı damgalı blobda dört değer
// okunur; takım listesi kırpılır; Set geçersizi varsayılana çeker.

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestCosreConversationLoopFirst(t *testing.T) {
	for raw, want := range map[string]string{
		``:                                       CosreLoopFirstAll,
		`{"state":true}`:                         CosreLoopFirstAll,
		`{"loopFirst":""}`:                       CosreLoopFirstAll,
		`{"defaultsRev":2,"loopFirst":"herkes"}`: CosreLoopFirstAll,
		`{"defaultsRev":2,"loopFirst":"off"}`:    CosreLoopFirstOff,
		`{"defaultsRev":2,"loopFirst":"admin"}`:  CosreLoopFirstAdmin,
		`{"defaultsRev":2,"loopFirst":"team"}`:   CosreLoopFirstTeam,
		`{"loopFirst":"all"}`:                    CosreLoopFirstAll,
	} {
		c, ok := parseCosreConversation([]byte(raw))
		if !ok || c.LoopFirst != want {
			t.Errorf("%q → %q (ok=%v), want %q", raw, c.LoopFirst, ok, want)
		}
	}
	if DefaultCosreConversation().LoopFirst != CosreLoopFirstAll {
		t.Fatal("v0.10.2497: varsayılan all olmalı")
	}
	c, _ := parseCosreConversation([]byte(`{"defaultsRev":2,"loopFirst":"team","loopFirstTeams":[" platform ","Platform","","payments","kötü\u0007ad"]}`))
	if !reflect.DeepEqual(c.LoopFirstTeams, []string{"platform", "payments"}) {
		t.Errorf("takım listesi kırpılmış, tekil ve geçerli olmalı: %q", c.LoopFirstTeams)
	}
	prev := CurrentCosreConversation()
	t.Cleanup(func() { SetCosreConversation(prev) })
	SetCosreConversation(CosreConversation{LoopFirst: "x"})
	if CurrentCosreConversation().LoopFirst != CosreLoopFirstAll {
		t.Fatal("Set geçersiz kitleyi varsayılana (all) çekmeli")
	}
	// Yazılan blob kitleyi açık değeriyle taşır (off da yazılır).
	off := DefaultCosreConversation()
	off.LoopFirst = CosreLoopFirstOff
	b, _ := json.Marshal(off)
	if !strings.Contains(string(b), `"loopFirst":"off"`) || strings.Contains(string(b), "loopFirstTeams") {
		t.Errorf("blob: %s", b)
	}
}

// v0.10.2497 (dilim 4) — loopPrompt: blob yok / alan yok / boş / bilinmeyen
// değer = varsayılan; yazılı v1 ve v2 aynen okunur ve blobda açıkça durur.
func TestCosreConversationLoopPrompt(t *testing.T) {
	def := DefaultCosreConversation().LoopPrompt
	for raw, want := range map[string]string{
		``:                                    def,
		`{"state":true}`:                      def,
		`{"loopPrompt":""}`:                   def,
		`{"loopPrompt":"v9"}`:                 def,
		`{"defaultsRev":2,"loopPrompt":"v1"}`: CosreLoopPromptV1,
		`{"loopPrompt":"v2"}`:                 CosreLoopPromptV2,
	} {
		c, ok := parseCosreConversation([]byte(raw))
		if !ok || c.LoopPrompt != want {
			t.Errorf("%q → %q (ok=%v), want %q", raw, c.LoopPrompt, ok, want)
		}
	}
	if !ValidCosreLoopPrompt(def) {
		t.Fatalf("varsayılan geçersiz: %q", def)
	}
	prev := CurrentCosreConversation()
	t.Cleanup(func() { SetCosreConversation(prev) })
	SetCosreConversation(CosreConversation{LoopPrompt: "x"})
	if got := CurrentCosreConversation().LoopPrompt; got != def {
		t.Fatalf("Set geçersiz değeri varsayılana çekmeli: %q", got)
	}
	for _, v := range []string{CosreLoopPromptV1, CosreLoopPromptV2} {
		c := DefaultCosreConversation()
		c.LoopPrompt = v
		b, _ := json.Marshal(c)
		if back, ok := parseCosreConversation(b); !ok || back.LoopPrompt != v || !strings.Contains(string(b), `"loopPrompt":"`+v+`"`) {
			t.Errorf("%s gidiş-dönüş: %s", v, b)
		}
	}
}

func TestNormalizeLoopFirstTeams(t *testing.T) {
	got, err := NormalizeLoopFirstTeams([]string{" a ", "A", "", "b"})
	if err != nil || !reflect.DeepEqual(got, []string{"a", "b"}) {
		t.Fatalf("%q %v", got, err)
	}
	if got, err := NormalizeLoopFirstTeams(nil); err != nil || got != nil {
		t.Fatalf("boş liste nil olmalı: %q %v", got, err)
	}
	if _, err := NormalizeLoopFirstTeams([]string{strings.Repeat("x", LoopFirstTeamMaxBytes+1)}); err == nil {
		t.Error("uzun kimlik reddedilmeli")
	}
	many := make([]string, 0, LoopFirstTeamsMax+1)
	for i := 0; i <= LoopFirstTeamsMax; i++ {
		many = append(many, "t"+strings.Repeat("x", i))
	}
	if _, err := NormalizeLoopFirstTeams(many); err == nil {
		t.Error("tavanı aşan liste reddedilmeli")
	}
}
