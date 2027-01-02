package api

// chat_loop_guards.go — v0.10.2580 (prod eval 2026-12-05, ChatLoop vakaları):
// CEVAP KONUSU (answerSubject): tek servise bakan turda cevap servisin tam
// adını anmıyorsa sunucu adı cevabın başına yazar. Ad yalnız başarılı araç
// çağrısının `service` argümanından gelir (araçla çözülmüş ad); sorudaki
// serbest metinden ad UYDURULMAZ. Oylar girdi değildir; model adı okunmaz.
//
// Ajan taslağındaki araç başına tavan, "kanıt yeter" eki ve yalnız-tekrar
// turu sıfırlaması BİLEREK yok: operatör 2026-12-05 "doğru yolu bulabilmek
// için çağrı çok yapabilir" (döngü çağrı sayısı kısılmaz).

import (
	"encoding/json"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/cilcenk/coremetry/internal/copilot"
)

// answerSubject — turun başarılı çağrılarının `service` argümanları (sırayla,
// tekil, büyük/küçük harf duyarsız).
type answerSubject struct{ svcs []string }

// note — başarılı çağrının argümanından servis adı.
func (a *answerSubject) note(args json.RawMessage) {
	if a == nil {
		return
	}
	var m map[string]any
	if json.Unmarshal(args, &m) != nil {
		return
	}
	v, _ := m["service"].(string)
	v = strings.TrimSpace(v)
	if v == "" {
		return
	}
	for _, s := range a.svcs {
		if strings.EqualFold(s, v) {
			return
		}
	}
	a.svcs = append(a.svcs, v)
}

// answerSubjectService — SAF: cevabın anması gereken servis. Soruda geçen
// tek çözülmüş ad; soruda hiçbiri geçmiyorsa ve tur tek servise baktıysa o
// (kullanıcı adı kısaltmış, araç tam adı çözmüş). Birden çok aday → "".
func answerSubjectService(question string, svcs []string) string {
	q := strings.ToLower(question)
	var inQ []string
	for _, s := range svcs {
		if nameInText(q, strings.ToLower(s)) {
			inQ = append(inQ, s)
		}
	}
	switch {
	case len(inQ) == 1:
		return inQ[0]
	case len(inQ) == 0 && len(svcs) == 1:
		return svcs[0]
	}
	return ""
}

// nameInText — SAF: ad metinde sözcük sınırlarıyla geçiyor mu (ikisi de
// küçük harfli). "payments" "payments-api" içinde de geçer sayılmaz: ad
// sonrası harf, rakam, '-', '_' ya da '.' ise eş değil.
func nameInText(text, name string) bool {
	if name == "" {
		return false
	}
	for i := 0; ; {
		j := strings.Index(text[i:], name)
		if j < 0 {
			return false
		}
		start, end := i+j, i+j+len(name)
		if !nameRuneAt(text, start-1, true) && !nameRuneAt(text, end, false) {
			return true
		}
		i = start + 1
	}
}

// nameRuneAt — metnin sınırdaki rune'u ad parçası mı (before: pos'ta biten
// rune, değilse pos'ta başlayan).
func nameRuneAt(text string, pos int, before bool) bool {
	if pos < 0 || pos >= len(text) {
		return false
	}
	var r rune
	if before {
		r, _ = utf8.DecodeLastRuneInString(text[:pos+1])
	} else {
		r, _ = utf8.DecodeRuneInString(text[pos:])
	}
	return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_' || r == '.'
}

// ensureAnswerNamesService — SAF: cevap servisi anmıyorsa ad başa yazılır
// (ters tırnakla; cevap yapılı başlıyorsa ayrı satırda). Boş cevap ve boş ad
// aynen.
func ensureAnswerNamesService(answer, svc string) string {
	if svc == "" || strings.TrimSpace(answer) == "" || strings.Contains(strings.ToLower(answer), strings.ToLower(svc)) {
		return answer
	}
	head := strings.TrimLeft(answer, " \t\r\n")
	if head != "" && strings.ContainsAny(head[:1], "#-*|>`0123456789") {
		return "`" + svc + "`:\n\n" + head
	}
	return "`" + svc + "`: " + head
}

// known — SAF: kullanıcı servisi zaten biliyor: o servisin sayfasında ya da
// ad bu konuşmada geçti (kendisi yazdı ya da önceki cevap söyledi). Ad o
// zaman cevabın başına konmaz.
func (a *answerSubject) known(pageService string, msgs []copilot.ChatMessage) bool {
	if a == nil || len(a.svcs) != 1 {
		return false
	}
	svc := strings.ToLower(a.svcs[0])
	if strings.EqualFold(pageService, svc) {
		return true
	}
	for _, m := range msgs {
		if nameInText(strings.ToLower(m.Text), svc) {
			return true
		}
	}
	return false
}

// howToAsk — SAF: soru ürünün nasıl kullanılacağını soruyor.
func howToAsk(question string) bool {
	return hasHowToShape(guidedTokens(normalizeGuidedMsg(question)))
}

// ensureNamed — döngünün cevap kapısı: yalnız v2 turunda (v1 bayt aynı).
func (a *answerSubject) ensureNamed(on bool, question, answer string) string {
	if !on || a == nil || howToAsk(question) { // yol tarifi bir servise ait değildir
		return answer
	}
	return ensureAnswerNamesService(answer, answerSubjectService(question, a.svcs))
}
