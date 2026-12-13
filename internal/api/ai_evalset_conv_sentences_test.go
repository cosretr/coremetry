package api

// ai_evalset_conv_sentences_test.go — haftalık AI dışa aktarımı 2026-12-13:
// konuşma kipinin cümle sınırı sunucunun eklediği cümleleri de sayıyordu
// (varsayım cümlesi, kaynak uyarısı, doğrulayıcı dipnotu); model tek cümle
// yazdığı hâlde tur "cümle 3 > 2" ile düşüyordu. Sınır modelin metnini ölçer.

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestEvalConvSentenceCapMeasuresModelText(t *testing.T) {
	const model1 = "Son 1 saatte hata oranı %0,8."
	decorated := "checkout için baktım. " + model1 +
		"\n\n⚠ Kaynak: hiçbir telemetri aracı çağrılmadı — bu cevap yalnız modelin kendi bilgisine dayanıyor, canlı veriye değil." +
		"\n\n" + verifyFootnotePrefix + "«%0,8»" + verifyFootnoteTail
	const model4 = "Hata oranı %0,8. Bir önceki saat de aynıydı. p95 310 ms. p99 540 ms."

	cases := []struct {
		name      string
		answer    string
		modelBody string
		max       int
		wantFail  bool
	}{
		{"model tek cümle, sunucu üç cümle ekledi: sınırda", decorated, model1, 2, false},
		{"dikiş metni bildirmedi: cevabın tamamı ölçülür (eski ölçüm)", decorated, "", 2, true},
		{"model sınırı gerçekten aştı", "checkout için baktım. " + model4, model4, 3, true},
		{"model metni yalnız boşluk: cevabın tamamı", decorated, "  \n", 2, true},
		{"sınır yok: denetim koşmaz", decorated, "", 0, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			tr := evalConvTurnResult{Answer: c.answer, modelBody: c.modelBody}
			fails := scoreEvalConvTurn(evalConvExpect{MaxSentences: c.max}, tr, "", time.Unix(0, 0), time.UTC)
			got := false
			for _, f := range fails {
				if strings.HasPrefix(f, "cümle ") {
					got = true
				}
			}
			if got != c.wantFail {
				t.Fatalf("cümle ihlali=%v, beklenen %v (ihlaller: %v)", got, c.wantFail, fails)
			}
		})
	}
}

// Dikiş, modelin metnini değerlendirme turuna bildirir; sunucu cümlesi girmez.
func TestAnswerSeamReportsModelTextToEvalTurn(t *testing.T) {
	const model = "Son 1 saatte checkout hata oranı %0,8."
	conv := &evalConvTurn{}
	st := &answerStyleTurn{on: true, class: classStatus, rangeS: 3600, modelText: model, conv: conv}
	g := &answerSeam{ctx: context.Background(), t: st, style: true}
	g.answer(map[string]any{"text": model})
	if got := conv.modelText(); got != model {
		t.Fatalf("model metni %q, beklenen %q", got, model)
	}
	var nilTurn *evalConvTurn
	nilTurn.noteModelText("x") // üretimde conv nil: panik yok
}
