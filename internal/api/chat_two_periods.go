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
	if recurringPeriod(toks) {
		return nil
	}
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
		w, ok := periodWindow(seg, now, loc)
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
	if !dated && !hasWeekday(seg2) && !hasTok(seg2, "dün", "dünkü", "dun", "bu", "bugün", "bugun") {
		// Günü yazılmayan ikinci dilim birinciyi izleyen ilkidir:
		// "dün sabah iyiydi akşam bozuldu" → dün akşam.
		for d := b.From.AddDate(0, 0, -1); !d.Before(a.To); d = b.From.AddDate(0, 0, -1) {
			p := dayParts[keys[1]]
			b.From, b.To = d, dayStart(d, loc).Add(time.Duration(p.to)*time.Hour)
			b.Label = clockLabel(b.From, b.To, loc) // "dün" yalnız gerçekten dünse doğru olurdu; tarih hep doğru
		}
	}
	if b.From.Before(a.To) {
		return nil
	}
	return []askedPeriod{a, b}
}

// periodWindow — SAF: günüyle birlikte tek gün dilimi ya da gün ("geçen cuma
// akşam", "3 gün önce sabah", "cuma akşamı", "dün gece"). Sayılar okunmaz:
// saatler resolveTurnClock'un işidir. Günü çözülemeyen söz bugüne kaydırılmaz.
func periodWindow(toks []string, now time.Time, loc *time.Location) (stateWindow, bool) {
	if w, ok := relativeDayWindow(toks, now, loc); ok {
		return w, true
	}
	s := strings.Join(toks, " ")
	if hasWeekday(toks) {
		days, bare := clockDays(s, now, loc)
		return clockDayPart(s, days, clockPartOf(bare), now, loc)
	}
	if hasTok(toks, "önceki", "evvelki", "evvelsi", "yarın", "yarınki") {
		return stateWindow{}, false
	}
	return resolveTurnWindow(nlDigitsRe.ReplaceAllString(s, " "), toks, ChatContext{}, now, loc)
}

func hasWeekday(toks []string) bool {
	for _, t := range toks {
		if _, ok := weekdayOf(t); ok {
			return true
		}
	}
	return false
}

// dayPartCount — SAF: sorudaki farklı gün dilimi sayısı.
func dayPartCount(toks []string) int {
	seen := map[string]bool{}
	for i := range toks {
		if k := dayPartOf(toks[i:min(i+2, len(toks))]); k != "" {
			seen[k] = true
		}
	}
	return len(seen)
}

// recurringPeriod — SAF: tek bir zamanı değil tekrarı anlatan söz: "her
// sabah", "her gün", "akşamları", "sabah akşam", "gece gündüz".
func recurringPeriod(toks []string) bool {
	for i, t := range toks {
		for _, p := range []string{"sabahlar", "akşamlar", "geceler"} {
			if strings.HasPrefix(t, p) {
				return true
			}
		}
		if i+1 == len(toks) {
			continue
		}
		next := toks[i+1 : i+2]
		if t == "her" && (dayPartOf(next) != "" || hasWeekday(next) || next[0] == "gün" || next[0] == "hafta") {
			return true
		}
		if t == "sabah" && next[0] == "akşam" || t == "gece" && next[0] == "gündüz" {
			return true
		}
	}
	return false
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

// unreadPeriodTR — SAF: [from, to) penceresinin hiç değmediği sorulan dönemler.
func unreadPeriodTR(ps []askedPeriod, from, to time.Time) string {
	if len(ps) != 2 || from.IsZero() || to.IsZero() {
		return ""
	}
	var missed []string
	for _, p := range ps {
		if !from.Before(p.To) || !to.After(p.From) {
			missed = append(missed, p.Label)
		}
	}
	if len(missed) == 0 {
		return ""
	}
	return "; soruda geçen " + strings.Join(missed, " ve ") + " bu sonuçta OKUNMADI"
}
