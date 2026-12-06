package api

// chat_eval_clock.go — v0.10.2582: değerlendirme saati dikişi. Göreli tarih
// vakaları ("dün gece", "bu sabah", "son 2 saat", "geçen hafta sonu" …)
// pencerelerini "şimdi"den çözer; gerçek saatle koşan vakanın beklenen
// argümanı koşu saatine bağlı olur. Koşucu (evalsetServerAgent) vakanın
// sabit saatini (evalCase.Clock) bağlama koyar; sohbet yolunda göreli
// tarihi çözen ve pencereyi argümana indiren noktalar (durum çözücüsü,
// ayrıntı devri, çıpa, ekran kapsamı) saati buradan okur. Bağlamda saat
// yoksa (canlı sohbet) davranış aynen: verilen yedek saat.

import (
	"context"
	"time"
)

type evalClockKey struct{}

// withEvalClock — yalnız değerlendirme koşucusu çağırır. Sıfır saat bağlamı
// değiştirmez.
func withEvalClock(ctx context.Context, t time.Time) context.Context {
	if t.IsZero() {
		return ctx
	}
	return context.WithValue(ctx, evalClockKey{}, t)
}

// evalClockFrom — bağlamdaki sabit değerlendirme saati.
func evalClockFrom(ctx context.Context) (time.Time, bool) {
	if ctx == nil {
		return time.Time{}, false
	}
	t, ok := ctx.Value(evalClockKey{}).(time.Time)
	return t, ok && !t.IsZero()
}

// chatClockNow — sohbet yolunun "şimdi"si: değerlendirme saati varsa o,
// yoksa fallback (canlıda time.Now ya da chatStateNow).
func chatClockNow(ctx context.Context, fallback func() time.Time) time.Time {
	if t, ok := evalClockFrom(ctx); ok {
		return t
	}
	return fallback()
}
