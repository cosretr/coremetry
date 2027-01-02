package api

// answer_verify_shape_dates_test.go — kanıtı olan cümle silinmez: tarih yazımları,
// kesinti sözü, oranlar; silinen cümlenin ardında metin bozulmaz.

import (
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/copilot"
)

func TestEvidenceDateFormats(t *testing.T) {
	for _, c := range []struct{ answer, ev string }{
		{"Sertifika 20 Aralık 2026'da bitmiş.", "certificate has expired NotAfter: Dec 20 23:59:59 2026 GMT"},
		{"27 Aralık 2026'da yazılmış.", "ORA-00942 27-DEC-26 10.15.00"},
		{"27 Aralık 2026'da yazılmış.", "10.0.0.1 [27/Dec/2026:10:15:00 +0000] GET /a"},
		{"27 Aralık 2026'da yazılmış.", "imaj app:20261227-1015"},
		{"27 Aralık 2026'da yazılmış.", "tarih 27/12/2026 kayıt"},
		{"27 Aralık 2026'da yazılmış.", "tarih 27.12.2026 kayıt"},
		{"27 Aralık 2026'da yazılmış.", "2026/12/27 10:15:00 panic"},
		{"27 Aralık'ta yazılmış.", "Dec 27 10:15:00 host app[1]: panic"},
		{"25 Aralık'ta başlamış.", "25-27 Aralık arasında ne oldu"},
		{"28 Aralık 2025 sürümünde açılmış.", "28 Aralık 2025 sürümü ne oldu"},
	} {
		if got := badTexts(c.answer, c.ev); got != "" {
			t.Errorf("%q / %q: uyuşmayan %q", c.answer, c.ev, got)
		}
	}
	for _, c := range []struct{ answer, ev string }{
		{"26 Aralık 2026'da yazılmış.", "tarih 27/12/2026 kayıt"},
		{"28 Aralık 2026'da açılmış.", "28 Aralık 2025 sürümü"},
		{"20 Aralık'ta oldu.", "gecikme 20.12 ms"},
	} {
		if got := badTexts(c.answer, c.ev); got == "" {
			t.Errorf("%q / %q: kanıtsız tarih geçti", c.answer, c.ev)
		}
	}
	for _, q := range []string{"27.12 de ne oldu", "27/12 deki hata"} {
		v := &answerVerifyTurn{loc: time.UTC}
		v.noteAsked([]copilot.ChatMessage{{Role: "user", Text: q}})
		if got := badTexts("27 Aralık'ta açılmış.", v.evidenceTexts()...); got != "" {
			t.Errorf("%q: kullanıcının tarihi tanınmadı: %q", q, got)
		}
	}
}

func TestOutageHedgeAndBackedKept(t *testing.T) {
	for _, keep := range []string{
		"Telemetri kesik mi bilmiyorum, henüz bakmadım.", "Veri kesik olduğunu söyleyemem.", "Telemetri kesildi diyemem, bakmadım.",
		"Collector kapalıyken telemetri gelmiyor; grafik boş görünür.", "Collector kapanınca veri gelmiyor.",
	} {
		if got := dropRun(t, keep, false); got != keep {
			t.Errorf("%q → %q", keep, got)
		}
	}
	const claim = "Evet, web'den veri gelmiyor."
	for _, ev := range []string{"son veri 12:35, sonrası 0 kayıt", "HİÇBİR servisten veri yok: toplama boşluğu", "web: bu pencerede kayıt yok."} {
		if got := dropRun(t, claim, false, ev); got != claim {
			t.Errorf("%q dayanağıyla silindi: %q", ev, got)
		}
	}
	for _, ev := range []string{"boş sonuçta \"veri yok\" deme", "veri yok denemez", "veri yok mu"} {
		if got := dropRun(t, claim, false, ev); got == claim {
			t.Errorf("%q dayanak sayıldı", ev)
		}
	}
	setVerification(t, chstore.CosreVerifyEnforce)
	v := &answerVerifyTurn{loc: time.UTC}
	if v.draftPasses(verifyTierLoop, "Telemetri akışı kesik.") {
		t.Error("silinecek cümle taslakta gösterildi")
	}
	v.noteToolRead()
	if !v.draftPasses(verifyTierLoop, "Telemetri akışı kesik.") {
		t.Error("araç okuyan turun taslağı dondu")
	}
}

func TestVerifyRatesAndOutcomeCounts(t *testing.T) {
	ev := verifyEvidence{Texts: []string{`{"calls":5400,"errors":33}`}, Numbers: []float64{3600}, Loc: time.UTC}
	for answer, want := range map[string]string{
		"Son 1 saatte 5.400 çağrı geldi, saniyede 1,5 istek.": "",
		"Dakikada 90 istek geliyor.":                          "",
		"Dakikada ortalama 90 istek geliyor.":                 "",
		"5.400 isteğin 33'ü hatalı, 5.367 istek başarılı.":    "",
		"5.367 istek hatasız bitti.":                          "",
		"Saniyede 4,7 istek geliyor.":                         "4,7",
		"Son 1 saatte 164 çağrı geldi.":                       "164", // 5400/33
		"Çağrıların on binde 61'i hatalı.":                    "",
		"Çağrıların on binde 75'i hatalı.":                    "on binde 75",
	} {
		var bad []string
		for _, c := range verifyAnswer(verifyTierLoop, answer, ev, nil).mismatches() {
			bad = append(bad, c.Text)
		}
		if got := strings.Join(bad, "|"); got != want {
			t.Errorf("%s: uyuşmayan %q, beklenen %q", answer, got, want)
		}
	}
}

func TestDropKeepsTextShape(t *testing.T) {
	ev := "2027-01-01 calls 5400 errors 33"
	for _, c := range []struct {
		name, answer string
		want, not    []string
	}{
		{"kalın başlık", "**1 Ocak:**\n- 5.400 çağrı\n\n**30 Aralık:**\n- 33 hata", []string{"**30 Aralık †:**\n- 33 hata"}, []string{"çıkarıldı"}},
		{"kalın cümle", "**Problem 30 Aralık'ta açıldı. Hâlâ açık.**", []string{"**Hâlâ açık.**"}, []string{"30 Aralık"}},
		{"kalın cümle sonu", "**Hâlâ açık. Problem 30 Aralık'ta açıldı.**", []string{"**Hâlâ açık.**"}, []string{"30 Aralık"}},
		{"kısaltma", "Kayıtlar eski, ör. 30 Aralık. Toplam 33 hata var.", []string{"Toplam 33 hata var."}, []string{"ör.", "30 Aralık"}},
		{"tablo", "Gün | Hata\n--- | ---\n30 Aralık | 33", []string{"30 Aralık † | 33"}, []string{"çıkarıldı"}},
	} {
		got := dropRun(t, c.answer, true, ev)
		t.Run(c.name, func(t *testing.T) { wantAll(t, got, c.want, c.not) })
	}
}
