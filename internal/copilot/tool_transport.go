package copilot

// tool_transport.go — v0.10.2495 (docs/cosre/loop-first-audit.md dilim 1):
// cosre_conversation.toolTransport = v2 için çağrı ctx seçenekleri ve modele
// giden iki kısa not. İşaretsiz ctx'te (v1) hiçbiri etkili değil: istek
// gövdesi bayt aynı.

import "context"

type lenientToolArgsKey struct{}

// WithLenientToolArgs — tamponlu yol nesne olarak gelen function.arguments'ı
// kabul eder (provider.ChatRequest.LenientToolArgs).
func WithLenientToolArgs(ctx context.Context) context.Context {
	return context.WithValue(ctx, lenientToolArgsKey{}, true)
}

func lenientToolArgsFrom(ctx context.Context) bool {
	v, _ := ctx.Value(lenientToolArgsKey{}).(bool)
	return v
}

// WithoutAnswerCap — bu çağrıda cevap sınıfı tavanı UYGULANMAZ (araç sunulan
// tur: düşünme + çağrı argümanı aynı bütçeden yenir; kısa tavan çağrıyı
// kesebilir). Yalnız toolTransport = v2 döngüsü kullanır.
func WithoutAnswerCap(ctx context.Context) context.Context {
	if AnswerCapOf(ctx) <= 0 {
		return ctx
	}
	return context.WithValue(ctx, answerCapKey{}, 0)
}

// ChatTruncatedCallNote — kesilen araç çağrısından sonraki tek ek turun
// istem eki (döngü isteminin sonuna, yalnız o tur).
func ChatTruncatedCallNote() string {
	return "\n\nNOT: Önceki çıktın uzunluk sınırında kesildi; araç çağrısının argümanları tamamlanmadı ve çağrı yürütülmedi. Aracı kısa ve geçerli JSON argümanlarla yeniden çağır ya da elindekiyle kısa cevap ver."
}

// ChatEmptyAnswerNote — boş cevaptan sonraki tek yeniden deneme turunun eki.
func ChatEmptyAnswerNote() string {
	return "\n\nNOT: Önceki turun boş döndü (ne metin ne araç çağrısı). Şimdi soruya kısa ve doğrudan bir cevap yaz ya da gereken aracı çağır."
}
