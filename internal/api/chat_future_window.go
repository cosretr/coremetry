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
	"time"
)

var futureTodayRe = regexp.MustCompile(`(?i)\b(bug[uü]n(?:k[uü])?|bu ak[sş]am|bu sabah|yar[ıi]n(?:ki)?)`)

// futureWindowAnswerTR — SAF.
func futureWindowAnswerTR(future, back string) string {
	out := future + " henüz gelmedi, o saatler için veri yok."
	if back != "" {
		out += " En son geçen aynı saatlere, " + back + " arasına bakayım mı?"
	}
	return out
}

// pastQuestion — SAF: kabul edilen önerinin yürüteceği soru; "bugün" ya da
// "yarın" öne alınan pencereyle çelişmesin. toMs: önerilen pencerenin sonu.
func pastQuestion(q string, toMs int64, now time.Time, loc *time.Location) string {
	if loc == nil {
		loc = time.UTC
	}
	at, today := time.UnixMilli(toMs).Add(-time.Millisecond).In(loc), dayStart(now, loc)
	day := at.Format("02/01/2006")
	switch {
	case !at.Before(today):
		day = "bugün"
	case !at.Before(today.AddDate(0, 0, -1)):
		day = "dün"
	}
	return futureTodayRe.ReplaceAllStringFunc(q, func(m string) string {
		l := strings.ToLower(m)
		switch {
		case strings.HasSuffix(l, "sabah"):
			return day + " sabah"
		case strings.HasPrefix(l, "bu "):
			return day + " akşam"
		}
		return day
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
