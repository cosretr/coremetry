package copilot

// health_thinking.go — operatör 2026-12-19: "spesifik bir servisi ve takımın
// servisleri nasıl dediğimizde de düşünsün". Model kartı döngü düşünmesini
// kapatsa da (LoopThinkingDefault "off", Qwen 3.8 Flash) servis / takım
// sağlığı sorusunun döngü turu düşünerek koşar — Derin turla aynı kural
// (unsavedThinkMode). Admin'in KAYDETTİĞİ yüzey kipi yine kazanır; işaretsiz
// ctx'te istek gövdesi bayt bayt aynı.

import "context"

type healthThinkingKey struct{}

// WithHealthThinking — bu tur bir servis ya da takım sağlığı sorusu.
func WithHealthThinking(ctx context.Context) context.Context {
	return context.WithValue(ctx, healthThinkingKey{}, true)
}

func healthThinkingFrom(ctx context.Context) bool {
	v, _ := ctx.Value(healthThinkingKey{}).(bool)
	return v
}
