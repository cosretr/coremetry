package copilot

// eval_thinking.go — v0.10.2513 (operatör onayı): değerlendirme koşusunun
// düşünme seçimi. Koşu isteğindeki "thinking" (on | off) YALNIZ o koşunun
// sohbet döngüsü vakalarının (tek turlu ajan vakası, konuşma turu) model
// çağrılarına uygulanır: araştırma düşünme yüzeyi (ThinkInvestigation).
// Açıklama / niyet / doğrulayıcı çağrıları üretim yüzeylerinin kipiyle kalır.
//
// Değeri yalnız api'nin değerlendirme koşucusu ctx'e yazar; üretim ctx'inde
// anahtar yoktur ve effectiveThinking bugünkü yoldan geçer (bayt aynı). Düşünme
// anahtarı olmayan profilde de hiçbir şey değişmez (fast_thinking.go ile aynı
// kural): bütçe, örnekleme ve gövde aynı.
//
// Sıra: koşunun açık seçimi basit tur kısaltmasından (WithFastThinking) ÖNCE
// gelir — "on" seçilen koşuda basit tur da düşünür; "off"ta zaten kapalı.

import "context"

type evalThinkingKey struct{}

// WithEvalThinking — değerlendirme koşusunun düşünme seçimi. Yalnız "on" ya da
// "off" yazılır; başka değer ("" = canlı davranış) ctx'i aynen döndürür.
func WithEvalThinking(ctx context.Context, mode string) context.Context {
	if mode != ThinkModeOn && mode != ThinkModeOff {
		return ctx
	}
	return context.WithValue(ctx, evalThinkingKey{}, mode)
}

// EvalThinkingFrom — ctx'teki koşu seçimi ("" = yok; üretim).
func EvalThinkingFrom(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	m, _ := ctx.Value(evalThinkingKey{}).(string)
	return m
}

// evalThinkingFor — SAF karar: seçim var, profilin düşünme anahtarı var ve
// çağrı araştırma yüzeyinde ise seçilen kip.
func evalThinkingFor(ctx context.Context, p ModelProfile) (string, bool) {
	m := EvalThinkingFrom(ctx)
	if m == "" || capsForProfile(p).ThinkingSwitch == "" || ThinkSurfaceOf(ctx) != ThinkInvestigation {
		return "", false
	}
	return m, true
}
