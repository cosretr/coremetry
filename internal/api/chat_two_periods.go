package api

// chat_two_periods.go — "dün gece iyiydi sabah bozuldu mu": soruda iki gün
// dilimi var. Konuşmanın penceresi tektir (ilk dilim); model yalnız geceyi
// okuyup "sabaha doğru yeni kırılma görünmüyor" dedi. Sunucu iki dilimi de
// çözer, kıyas çağrısının argümanlarını hazır verir ve okunmayan dilimi araç
// sonucunda söyler.

import (
	"strings"
	"time"
)

// askedPeriod — soruda geçen bir gün dilimi, çözülmüş.
type askedPeriod struct {
	Label    string
	From, To time.Time
}

// twoPeriodsOf — SAF: soruda tam iki farklı gün dilimi varsa zaman sırasıyla
// ikisi; yoksa nil. Tek aralık sözleri ("sabahtan akşama kadar", "sabahtan
// beri", "sabaha karşı") ve saat yazılmış sorular dışarıda kalır.
func twoPeriodsOf(q string, now time.Time, loc *time.Location) []askedPeriod {
	loc = chatLocOr(loc)
	toks := guidedTokens(quotedTextRe.ReplaceAllString(normalizeGuidedMsg(q), " "))
	var at []int
	var keys []string
	for i, t := range toks {
		if t[0] >= '0' && t[0] <= '9' || hasTok(toks[i:i+1], "kadar", "beri", "itibaren", "karşı", "karsi") {
			return nil
		}
		k := dayPartOf(toks[i : i+1])
		if k == "" || hasTok(keys, k) {
			continue
		}
		at, keys = append(at, i), append(keys, k)
	}
	if len(at) != 2 {
		return nil
	}
	resolve := func(seg []string) (askedPeriod, bool) {
		w, ok := relativeDayWindow(seg, now, loc)
		if !ok {
			w, ok = resolveTurnWindow(strings.Join(seg, " "), seg, ChatContext{}, now, loc)
		}
		if !ok || w.ToMs == 0 || w.RangeS > 12*3600 { // gün dilimi yarım günü aşmaz; aşan başka bir sözdür
			return askedPeriod{}, false
		}
		to := time.UnixMilli(w.ToMs).In(loc)
		return askedPeriod{Label: w.Label, From: to.Add(-time.Duration(w.RangeS) * time.Second), To: to}, true
	}
	seg2 := toks[at[0]+1 : at[1]+1]
	a, ok1 := resolve(toks[:at[0]+1])
	b, ok2 := resolve(seg2)
	if !ok1 || !ok2 {
		return nil
	}
	_, _, dated := daysAgoOf(seg2, dayStart(now, loc))
	if !dated && !hasTok(seg2, "dün", "dünkü", "dun", "bu", "bugün", "bugun") {
		// Günü yazılmayan ikinci dilim birinciyi izleyen ilkidir:
		// "dün sabah iyiydi akşam bozuldu" → dün akşam.
		for d := b.From.AddDate(0, 0, -1); !d.Before(a.To); d = b.From.AddDate(0, 0, -1) {
			p := dayParts[keys[1]]
			b.From, b.To = d, dayStart(d, loc).Add(time.Duration(p.to)*time.Hour)
			b.Label = p.ago + " (" + clockSpan(b.From, b.To, loc) + ")"
		}
	}
	if b.From.Before(a.To) {
		return nil
	}
	return []askedPeriod{a, b}
}

// twoPeriodsPromptTR — SAF: turun eki; iki dönem yoksa "".
func twoPeriodsPromptTR(ps []askedPeriod, loc *time.Location) string {
	if len(ps) != 2 {
		return ""
	}
	iso := func(t time.Time) string { return t.In(chatLocOr(loc)).Format(time.RFC3339) }
	return "\n\nİKİ DÖNEM SORULDU (sunucu çözdü): önce " + ps[0].Label + ", sonra " + ps[1].Label + ". Servis belliyse ikisini tek çağrıyla oku: " +
		"compare_periods reference=custom, ref_from_iso=" + iso(ps[0].From) + ", ref_to_iso=" + iso(ps[0].To) +
		", from_iso=" + iso(ps[1].From) + ", to_iso=" + iso(ps[1].To) + ". Okumadığın dönem için \"okumadım\" de."
}

// unreadPeriodTR — SAF: [from, to) penceresinin hiç değmediği sorulan dönem.
func unreadPeriodTR(ps []askedPeriod, from, to time.Time) string {
	if len(ps) != 2 || from.IsZero() || to.IsZero() {
		return ""
	}
	for _, p := range ps {
		if !from.Before(p.To) || !to.After(p.From) {
			return "; soruda geçen " + p.Label + " bu sonuçta OKUNMADI"
		}
	}
	return ""
}
