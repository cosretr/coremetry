package copilot

// prompt_short_answer_test.go — gerçek küçük model denemesi (2027-01-02):
// exception cevabı 1242 token iç içe listeydi, açıklama sonrası serbest soru
// başlıklı rapor ve kaynaksız "%90+" aldı. Uzunluk / biçim kuralları pinli.

import (
	"strings"
	"testing"
)

func TestShortAnswerRules(t *testing.T) {
	flat := func(s string) string { return strings.Join(strings.Fields(s), " ") }
	for _, c := range []struct {
		name, prompt string
		want, gone   []string
	}{
		{"exception", SystemPromptException(),
			[]string{"at most 2-3 short sentences", "no lists or sub-bullets under a header", "never call it a 24-hour count", "never guess it (URL, payload, timeout, config)"},
			[]string{"Produce a DEEP", "1-3 bullets", "the deploy is close in time but"}},
		{"exception kodlu", SystemPromptExceptionWithCode(),
			[]string{"do not count toward that limit", "KOD ALINTISI ZORUNLU", "ÖNERİLEN DÜZELTME ZORUNLU"}, nil},
		{"çekmece", SystemPromptDrawerChat(),
			[]string{"2-5 cümlelik düz metin", "madde işareti KULLANMA", "Kanıtta olmayan genel sayı", "Yalnız adım sorulursa", "kısa bir liste"},
			[]string{"madde işaretleri kullan;"}},
		{"anomali", SystemPromptAnomaly(),
			[]string{"DEPLOY HÜKMÜ", "çağıran", "çağrılan", "never convert it yourself", "Do not mention commits, query plans",
				"at most 4 bullets, one sentence each", "ÖLÇÜLMEYENLER"},
			[]string{"as many as the evidence supports", "benign or actionable"}},
		{"vardiya", SystemPromptShiftSummary(),
			[]string{"DEVİR SIRASI", "Kalan açık", "en çok 2 cümle"}, []string{"recovered"}},
		{"log", SystemPromptExplainLogs(),
			[]string{"BASKIN HATA", "ayrı desenleri tek olay gibi bağlama"}, nil},
		{"grafik", SystemPromptServiceCharts(),
			[]string{"EN BÜYÜK DEĞİŞİMLER", "iki satırın saatini tek aralıkta birleştirme"}, nil},
		{"servis", SystemPromptServiceHealth(),
			[]string{`Never call a series marked "oynak" or "yükseliyor" stable`, "AZ İSTEK", "not proof that nothing is wrong",
				"at most 3 bullets", "ÖNE ÇIKAN"},
			[]string{"first 2-3 things", "as many as the"}},
	} {
		p := flat(c.prompt)
		for _, w := range c.want {
			if !strings.Contains(p, w) {
				t.Errorf("%s: %q yok", c.name, w)
			}
		}
		for _, w := range c.gone {
			if strings.Contains(p, w) {
				t.Errorf("%s: eski %q duruyor", c.name, w)
			}
		}
	}
}
