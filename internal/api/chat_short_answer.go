package api

// chat_short_answer.go — kullanıcı açıkça kısa cevap istediyse (v2 sohbet).
// Çekirdek istemin "bulgu, kanıt, öneri" düzeni baskın çıkıyordu: "sadece sayı
// ver" ve "kısaca: iyi mi kötü mü" sorularına madde madde cevap geldi.

import (
	"regexp"
	"strings"
)

// shortAnswerRe — yalnız açık istek; "kısa süreli kesinti" gibi sözler girmez.
// RE2'de \b Türkçe harfte çalışmadığı için sınırlar elle yazıldı.
var shortAnswerRe = regexp.MustCompile(`(?:^|[^\p{L}])(?:` +
	`(?:sadece|yalnızca|yalnız|sırf)\s+(?:(?:bir|tek)\s+)?(?:sayı|sayıyı|rakam|isim|ismi|ad|adı|adını|sonuç|sonucu)(?:\s+(?:ver|yaz|söyle|yeter)|\s*[?.!]*\s*$)` +
	`|kısaca|kısa\s+(?:cevap|yanıt|yaz|söyle|kes|tut)|tek\s+(?:cümle|kelime)(?:yle|de|lik)?|tek\s+satır(?:la|lık)|evet\s+(?:ya\s+da|veya|mı)\s+hayır` +
	`)(?:[^\p{L}]|$)`)

// chatShortAnswerTR — SAF: istek kısaysa son sözü bu satır söyler; değilse "".
func chatShortAnswerTR(question string) string {
	q := strings.ToLower(strings.NewReplacer("İ", "i", "I", "ı").Replace(question))
	if !shortAnswerRe.MatchString(q) {
		return ""
	}
	return "\n\nKISA CEVAP İSTENDİ: araçları gerektiği kadar çağır ama cevabı EN ÇOK iki cümle yaz. İlk cümle doğrudan " +
		"istenen sayı, ad ya da hüküm; ikincisi yalnız onu değiştirecek bir çekince varsa. Madde, ek bulgu, " +
		"öneri ve \"istersen\" cümlesi yazma."
}
