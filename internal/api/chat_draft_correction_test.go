package api

import (
	"strings"
	"testing"

	"github.com/cilcenk/coremetry/internal/copilot"
)

// QA 2026-12-20 — ek turdan sonra cevap kullanıcının görmediği taslağı
// "düzeltmez"; olağan cümleler ("önceki 6 saate göre") kalır.
func TestStripDraftCorrection(t *testing.T) {
	cases := []struct{ in, want string }{
		{"Önceki cevabımı düzeltiyorum: svc-a son 3 saatte telemetri üretiyor, \"veri yok\" demiştim — yanlışmış.\n\nHata logu gerçekten yok: 0 satır.",
			"Hata logu gerçekten yok: 0 satır."},
		{"Toplam 62 hata satırı.\n\nÖnceki turda \"hiç hata satırı yok\" demiştim; bu yanlış — svc-a'ya daraltmıştım, orada gerçekten yok.\n\nSatırlar karışık.",
			"Toplam 62 hata satırı.\n\nSatırlar karışık."},
		{"Not: bu sayılar tüm span'lerden ve yaklaşık percentil; önceki turda verdiğim 132/1.397 gibi istek sayılarına ulaşan araç olmadı, onları sil. İstersen dağılıma bakayım.",
			"Not: bu sayılar tüm span'lerden ve yaklaşık percentil. İstersen dağılıma bakayım."},
		{"Önceki 6 saate göre hata oranı %1,55'ten %1,74'e çıktı.", "Önceki 6 saate göre hata oranı %1,55'ten %1,74'e çıktı."},
	}
	for _, c := range cases {
		if got := stripDraftCorrection(c.in); got != c.want {
			t.Errorf("\n in: %q\ngot: %q\nwnt: %q", c.in, got, c.want)
		}
	}
}

func TestScrubDraftMentionOnlyAfterReread(t *testing.T) {
	text := "Önceki cevabımı düzeltiyorum: \"veri yok\" demiştim — yanlışmış.\n\n0 hata satırı."
	turn := copilot.ChatTurn{Text: text}
	var none ungroundedRetry
	none.scrubDraftMention(&turn)
	if turn.Text != text {
		t.Fatal("ek tur yokken turlar arası düzeltme silinmemeli")
	}
	used := ungroundedRetry{used: true, draft: &copilot.ChatTurn{Text: "taslak"}}
	used.scrubDraftMention(&turn)
	if turn.Text != "0 hata satırı." {
		t.Fatalf("ek turdan sonra taslak atfı düşmeli: %q", turn.Text)
	}
	for _, n := range []string{copilot.ChatNoToolReadNote(), copilot.ChatUngroundedValuesNote([]string{"1", "2"}), seamRegenNote([]verifyClaim{{Text: "5 ms"}})} {
		if !strings.Contains(n, "GÖSTERİLMEDİ") {
			t.Errorf("düzeltme notu taslağın gösterilmediğini söylemiyor: %q", n)
		}
	}
}

func TestSanitizeHistoryDropsServerNotes(t *testing.T) {
	in := []copilot.ChatMessage{
		{Role: "user", Text: "durum?"},
		{Role: "assistant", Text: "Rollout 12 saat † önce.\n\n" + verifyFootnotePrefix + "«12 saat» — yerlerine tahmin yazılmadı._\n\n⚠ Kaynak: hiçbir telemetri aracı çağrılmadı."},
		{Role: "user", Text: verifyFootnotePrefix + "kullanıcı metni"},
	}
	out, _, _ := sanitizeClientHistory(in)
	if out[1].Text != "Rollout 12 saat † önce." {
		t.Fatalf("asistan geçmişi: %q", out[1].Text)
	}
	if out[2].Text != in[2].Text {
		t.Fatal("kullanıcı metnine dokunulmamalı")
	}
}
