package api

// chat_health_thinking.go — operatör 2026-12-19: "spesifik bir servisi ve
// takımın servisleri nasıl dediğimizde de düşünsün". Servis / takım sağlığı
// sorusunun döngü turu düşünerek koşar (copilot.WithHealthThinking); basit
// tur kısaltması (chat_fast_thinking.go) bu turda uygulanmaz.
//
// Karar yeni bir sınıflandırıcı değil: isServiceHealthAsk ("servislerim",
// "takımın servisleri nasıl") ya da katalogdaki bir servis adı + sağlık
// durumu sözcüğü ("mobile-bff nasıl", "checkout'un durumu"). Tek sayı soran
// takip ("hata oranı kaç?") sağlık sorusu sayılmaz.

import "strings"

// howToVerbSuffixes — birinci kişi / yeterlik fiil sonları (katlanmış):
// "eklerim", "bakarım", "görebilirim", "yapılır".
var howToVerbSuffixes = []string{"erim", "arim", "irim", "urum", "ebilirim", "abilirim", "ilir", "ulur"}

// healthThinkAsk — SAF: soru belirli bir servisin ya da takımın servislerinin
// sağlığını mı soruyor.
func healthThinkAsk(q string, services, envs []string) bool {
	if isServiceHealthAsk(q) {
		return true
	}
	norm := normalizeGuidedMsg(q)
	toks := guidedTokens(norm)
	if len(toks) == 0 || hasHowToShape(toks) || extractServiceEntity(norm, services, envs) == "" {
		return false
	}
	folded := strings.Fields(foldWords(norm))
	for _, t := range folded { // "nasıl log eklerim / bakabilirim" — yapılış sorusu, sağlık değil
		for _, suf := range howToVerbSuffixes {
			if len(t) > len(suf)+2 && strings.HasSuffix(t, suf) {
				return false
			}
		}
	}
	for _, t := range folded {
		for _, st := range healthStateStems {
			if strings.HasPrefix(t, st) {
				return true
			}
		}
	}
	return false
}
