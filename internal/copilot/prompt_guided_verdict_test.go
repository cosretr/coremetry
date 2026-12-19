package copilot

import (
	"strings"
	"testing"
)

// TestGuidedChatVerdictOnlyFromHüküm — guided anlatım istemi hüküm etiketini
// (Sağlıklı / Dikkat / Sorunlu) yalnız HÜKÜM satırına bağlar: biçim örneği
// etiketle başlamaz, HÜKÜM'süz cevapta etiket yasağı yazılıdır, ve istem
// kanıt bloğunu api'nin yazdığı başlıkla ("VERİ:") anar — "ÖZET VERİ" diye
// var olmayan bir blok aranınca dolu sıralama "Veri yetersiz" diye anlatıldı.
func TestGuidedChatVerdictOnlyFromHüküm(t *testing.T) {
	for name, p := range map[string]string{"plain": SystemPromptGuidedChat(), "style": SystemPromptGuidedChatStyle()} {
		if strings.Contains(p, "ÖZET VERİ") {
			t.Errorf("%s: istem var olmayan \"ÖZET VERİ\" bloğunu anıyor (kanıt başlığı \"VERİ:\")", name)
		}
		if !strings.Contains(p, `"HÜKÜM" satırı YOKSA`) || !strings.Contains(p, "etiket YAZMA") {
			t.Errorf("%s: HÜKÜM'süz cevapta etiket yasağı yok", name)
		}
		i := strings.Index(p, "ÇIKTI ÖRNEĞİ")
		if i < 0 {
			t.Fatalf("%s: biçim örneği yok", name)
		}
		lines := strings.SplitN(p[i:], "\n", 3)
		if len(lines) < 2 {
			t.Fatalf("%s: örnek satırı yok", name)
		}
		for _, w := range []string{"Sağlıklı", "Dikkat", "Sorunlu", "Veri yetersiz"} {
			if strings.HasPrefix(strings.TrimSpace(lines[1]), w) {
				t.Errorf("%s: biçim örneği hüküm etiketiyle başlıyor: %q", name, lines[1])
			}
		}
	}
}
