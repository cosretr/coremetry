package copilot

// tool_transport.go — v0.10.2495 (docs/cosre/loop-first-audit.md dilim 1):
// cosre_conversation.toolTransport = v2 için çağrı ctx seçenekleri ve modele
// giden iki kısa not. İşaretsiz ctx'te (v1) hiçbiri etkili değil: istek
// gövdesi bayt aynı.

import (
	"context"
	"strings"
)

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

// ChatNoToolReadNote — devam sorusuna hiçbir araç çağırmadan verilmiş
// telemetri cevabından sonraki tek ek turun düzeltme notu (api/chat_ungrounded_retry.go):
// "deploy yok", "sayıları okuyorum" gibi okunmamış iddia ya da yer tutucu
// cümle teslim edilmez; model aracı çağırır.
func ChatNoToolReadNote() string {
	return "DÜZELTME: Bu soru canlı telemetri istiyor ama bu turda hiçbir araç çağırmadın; önceki cevaplar ve " +
		"konuşma geçmişi bu sorunun kanıtı değil. Gereken aracı ŞİMDİ çağır ve cevabı yalnız okuduğun veriyle yaz. " +
		"\"bakıyorum / okuyorum\" gibi yapılmamış bir okumayı duyuran cümle yazma. " + ChatDraftUnseenTR
}

// ChatDraftUnseenTR — QA 2026-12-20: düzeltme notlarının ortak kuyruğu (api seamRegenNote da).
// Taslak konuşmaya assistant mesajı olarak eklenir; model onu kullanıcının
// gördüğü önceki cevap sanıp "Önceki cevabımı düzeltiyorum … demiştim"
// yazıyordu. Kullanıcı taslağı görmedi.
const ChatDraftUnseenTR = "Yukarıdaki taslak kullanıcıya GÖSTERİLMEDİ: cevabı ilk kez yazıyormuş gibi yaz; " +
	"taslağa, önceki cevaba ya da bu düzeltmeye atıf yapma (\"önceki cevabım\", \"demiştim\", \"düzeltiyorum\", \"sil\" yok)."

// ChatUngroundedValuesNote — veri okumadan yazılmış rakamlı cevaptan sonraki tek
// ek turun düzeltme notu (api/chat_ungrounded_retry.go): values = bu turda
// hiçbir araçtan okunmamış değerler; en çok altısı yazılır.
func ChatUngroundedValuesNote(values []string) string {
	if len(values) > 6 {
		values = values[:6]
	}
	return "DÜZELTME: Bu turda hiçbir veri okumadın, ama cevabında şu değerler var: «" + strings.Join(values, "», «") +
		"». Önceki cevaplardaki sayılar kanıt sayılmaz. Bu değerleri veren aracı şimdi çağır ve cevabı okuduğun değerlerle yeniden yaz. " +
		"Hiçbir araçla okunamayan değeri yazma; kullanıcının SORDUĞU bir değer okunamadıysa bunu tek cümleyle söyle. " + ChatDraftUnseenTR
}
