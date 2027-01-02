package api

import (
	"strings"
	"testing"
	"time"
)

func TestChatShortAnswerTR(t *testing.T) {
	for _, q := range []string{"kaç hata var, sadece sayı ver", "kısaca: iyi mi kötü mü", "Kısaca anlat",
		"KISA CEVAP VER", "tek cümleyle söyle", "yalnızca ismi yaz", "evet ya da hayır: sağlıklı mı", "kaç hata var, sadece sayı"} {
		if !strings.Contains(chatShortAnswerTR(q), "EN ÇOK iki cümle") {
			t.Errorf("kısa istek tanınmadı: %q", q)
		}
	}
	for _, q := range []string{"kısa süreli kesinti oldu mu", "sadece hatalı trace'leri göster", "tek satırda toplanan loglar neden",
		"yalnız payment-service'e bak", "sayı neden farklı", "sadece adres servisine bak", "sadece adı payment ile başlayan servisleri listele",
		"yalnız sonucu hata olan trace'leri göster", "tek satır log yazan servisler neler", ""} {
		if got := chatShortAnswerTR(q); got != "" {
			t.Errorf("kısa istek sanıldı: %q", q)
		}
	}
	if src := readSourceFile(t, "copilot_chat.go"); !strings.Contains(src, "stt.promptLine()+chatShortAnswerTR(lastUserText(req.Messages)))") {
		t.Error("v2 istemine bağlı değil")
	}
}

// 17:51 ile 21:33 arası "~1,5 saat" diye yazıldı.
func TestTodayLineForbidsMentalDurations(t *testing.T) {
	if got := todayLineTR(time.Date(2027, 1, 2, 12, 0, 0, 0, time.UTC), time.UTC); !strings.Contains(got, "kafadan süreye çevirme") {
		t.Errorf("süre kuralı yok: %q", got)
	}
}
