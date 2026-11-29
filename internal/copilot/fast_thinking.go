package copilot

// fast_thinking.go — v0.10.2499 (operatör: "basit sorulara bile geç cevap
// dönüyor"; ölçüm: tek araçlı turda düşünme, tamamlama token'larının yarısı
// ile üçte ikisi). cosre_conversation.fastThinking açıkken api, basit
// sınıflanan turun model turlarını bu işaretle çağırır (api/chat_fast_thinking.go).
//
// İşaretli ctx'te effectiveThinking, profilin MEVCUT düşünme anahtarı
// (modelcaps: bilinen aile ya da profil `thinkingSwitch` beyanı) varsa
// "off" döner — bütçe, cevap tavanı, örnekleme ve gövde aynı değerle karar
// verir (callSnapshot). Anahtarı olmayan profilde ve işaretsiz ctx'te hiçbir
// şey değişmez: istek gövdesi bayt aynı. Model adı / aile dalı yok.

import "context"

type fastThinkingKey struct{}

// WithFastThinking — bu çağrı basit bir turun model turu: düşünme kapalı
// (yalnız anahtarı olan profilde).
func WithFastThinking(ctx context.Context) context.Context {
	return context.WithValue(ctx, fastThinkingKey{}, true)
}

func fastThinkingFrom(ctx context.Context) bool {
	v, _ := ctx.Value(fastThinkingKey{}).(bool)
	return v
}

// FastThinkingApplies — ctx'in ÇÖZÜLEN profilinde düşünme anahtarı var mı
// (WithFastThinking o profilde gövdeyi değiştirir mi). Kayıt için; karar değil.
func (s *Service) FastThinkingApplies(ctx context.Context) bool {
	if s == nil {
		return false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return capsForProfile(s.resolveProfileLocked(ctx).cfg).ThinkingSwitch != ""
}
