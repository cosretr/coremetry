package api

// chat_future_window.go — istenen saat henüz gelmediyse cevabı sunucu verir.
//
// Soru turu 4 (2027-01-02): "bugün 15-16 arası" saat 01'de soruldu; pencere
// sessizce dünün aynı saatlerine kaydı ve cevap "bugün" diye yazıldı. Artık
// model çağrılmadan söylenir ve dünün aynı saatleri önerilir (öneri çipi;
// "evet" önceki soruyu o pencereyle yürütür).

import (
	"regexp"
	"strings"
)

var futureTodayRe = regexp.MustCompile(`(?i)\b(bug[uü]n(?:k[uü])?|bu ak[sş]am|bu sabah)`)

// futureWindowAnswerTR — SAF.
func futureWindowAnswerTR(future, back string) string {
	out := future + " henüz gelmedi, o saatler için veri yok."
	if back != "" {
		out += " Bir gün öncesine, " + back + " arasına bakayım mı?"
	}
	return out
}

// pastQuestion — SAF: kabul edilen önerinin yürüteceği soru; "bugün" öne
// alınan pencereyle çelişmesin.
func pastQuestion(q string) string {
	return futureTodayRe.ReplaceAllStringFunc(q, func(m string) string {
		switch {
		case strings.HasSuffix(strings.ToLower(m), "sabah"):
			return "dün sabah"
		case strings.HasPrefix(strings.ToLower(m), "bu "):
			return "dün akşam"
		}
		return "dün"
	})
}

// futureReply — bu turun sunucu cevabı; false = istenen saat gelecekte değil.
func (t *chatStateTurn) futureReply(emit func(string, any)) bool {
	if t == nil || t.res.FutureWindow == "" {
		return false
	}
	back := t.res.FutureBack
	if back.RangeS > 0 {
		t.fixedOffer = &chatOffer{Kind: offerKindWindow, RangeS: back.RangeS, ToMs: back.ToMs, Label: back.Label, At: chatStateNow().UnixMilli()}
	}
	emit("answer", map[string]any{"text": futureWindowAnswerTR(t.res.FutureWindow, back.Label),
		"sources": []any{}, "links": []guidedAnswerLink{}, "allowedLinks": []string{}})
	return true
}
