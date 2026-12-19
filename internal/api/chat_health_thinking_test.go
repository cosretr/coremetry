package api

import "testing"

func TestHealthThinkAsk(t *testing.T) {
	svcs := []string{"checkout", "orders-api", "payments"}
	for q, want := range map[string]bool{
		"checkout nasıl?":                     true,
		"orders-api son 1 saatte nasıl?":      true,
		"payments'ın durumu ne?":              true,
		"servislerim nasıl?":                  true,
		"takımımın servisleri nasıl gidiyor?": true,
		"hata oranı kaç?":                     false,
		"checkout'ta p99 kaç?":                false,
		"deploy oldu mu?":                     false,
		"checkout'a nasıl log eklerim?":       false,
	} {
		if got := healthThinkAsk(q, svcs, nil); got != want {
			t.Errorf("%q: got %v want %v", q, got, want)
		}
	}
}

func TestFastThinkingSkipsHealthAsk(t *testing.T) {
	in := fastThinkIn{Tier: complexitySimple, Route: wouldRouteFast}
	if !fastThinkingTurn(true, in) {
		t.Fatal("basit tur kısaltılmalıydı")
	}
	in.Health = true
	if fastThinkingTurn(true, in) {
		t.Fatal("sağlık sorusu düşünmeli, kısaltılmamalı")
	}
}

func TestHealthThinkAskHowTo(t *testing.T) {
	svcs := []string{"checkout"}
	for _, q := range []string{"checkout'a nasıl log eklerim?", "checkout durumuna nasıl bakabilirim?", "checkout sağlığı nasıl ölçülür?"} {
		if healthThinkAsk(q, svcs, nil) {
			t.Errorf("%q yapılış sorusu, sağlık değil", q)
		}
	}
}
