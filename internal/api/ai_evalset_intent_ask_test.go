package api

import (
	"strings"
	"testing"
)

// intent-problems-root-cause-chip (evalset/intent.json): sınıflandırıcı
// servissiz root_cause dedi; sunucu bunu bilinçli olarak "hangi servis?"
// sorusuna çevirir (intentNeedsService). Vakanın notu "servissiz root_cause
// sunucuda sorulur" → puan sorulan niyeti kabul eder; ask_service bekleyen
// vaka ve yanlış niyet aynen kalır.
func TestScoreIntentAcceptsAskedIntent(t *testing.T) {
	chip := evalCase{Surface: "IntentClassify", User: "Açık problemlerin kök nedeni?",
		Expect: evalExpect{Intent: "problems", IntentAnyOf: []string{"root_cause"}, KnownEntities: []string{"svc-a", "svc-b", "svc-c"}}}
	raw := `{"intent":"root_cause","service":"","subQuestions":["Açık problemler neler?","Kök neden ne?"]}`
	if fails, _ := scoreEvalCase(chip, "", raw, nil); len(fails) > 0 {
		t.Fatalf("servissiz root_cause kabul edilmeli: %v", fails)
	}
	if fails, _ := scoreEvalCase(chip, "", `{"intent":"service_health","service":""}`, nil); len(fails) == 0 {
		t.Fatal("servissiz service_health (sorulan niyet beklenmiyor) kırmızı kalmalı")
	}
	fuzzy := evalCase{Surface: "IntentClassify", User: "checkout svc'de hata var mı?",
		Expect: evalExpect{Intent: "ask_service", KnownEntities: []string{"checkout-service", "payments", "inventory"}}}
	if fails, _ := scoreEvalCase(fuzzy, "", `{"intent":"log_errors","service":"checkout svc"}`, nil); len(fails) > 0 {
		t.Fatalf("ask_service bekleyen vaka aynen geçmeli: %v", fails)
	}
	if fails, _ := scoreEvalCase(chip, "", `{"intent":"none"}`, nil); len(fails) == 0 || !strings.Contains(fails[0], "want") {
		t.Fatalf("none kırmızı: %v", fails)
	}
}
