package api

// chat_compare_ask.go — göreli kıyasın tabanını ve penceresini SUNUCU seçer.
//
// Gerçek model turu (2027-01-01): "düne göre nasıl" sorusu iki kez araçsız,
// uydurma değerlerle cevaplandı; uyarılınca taban yanlış seçildi
// (last_week). Taban ve pencere artık sorudan çıkar, modelin argümanını ezer
// ve kıyas model konuşmadan önce okunur (chat_subject_prefetch.go).

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	compareShiftMaxS  = 31 * 86400
	compareMinWindowS = 300 // 5 dk kova
)

var (
	compareWordRe = `(göre|gore|kıyas\p{L}*|karşılaştır\p{L}*|oranla|nazaran)`
	// compareAgoRe — "2 saat öncesine göre", "iki gün önceki ile kıyasla".
	compareAgoRe = regexp.MustCompile(`(?:^|\s)(\d{1,3}|\p{L}+)\s+(dakika|dk|saat|gün|gun|hafta)\s+(önce\p{L}*|once\p{L}*)(?:\s+(?:ile|hâl\p{L}*|hal\p{L}*))?\s+` + compareWordRe)
	// compareDayRe — "pazartesiye göre", "salıyla kıyasla".
	compareDayRe = regexp.MustCompile(`(?:^|\s)(\p{L}+?)(?:y?[ae]|yl[ae]|l[ae]|\s+(?:günü\p{L}*|ile))\s+` + compareWordRe)
	// comparePartRe — "sabaha göre", "dün akşama göre".
	comparePartRe = regexp.MustCompile(`(?:^|\s)(sabah|öğle|öğlen|akşam|gece)y?[ae]\s+` + compareWordRe)
	// compareEveRe — "evvelsi güne göre".
	compareEveRe = regexp.MustCompile(`(?:^|\s)(evvelki|evvelsi)\s+gün\p{L}*\s+` + compareWordRe)
	// compareDeployRe — "deploy öncesine göre", "deploydan sonra arttı mı".
	compareDeployRe = regexp.MustCompile(`(?:^|\s)(deploy|sürüm)\p{L}*(\s+\p{L}+)?\s+(önce|sonra)\p{L}*(\s+\p{L}+){0,3}\s+(göre|kıyas|karşılaştır|art|düş|değiş|boz|yavaşla|fark)|(?:^|\s)(?:deploy|sürüm)\p{L}*(?:\s+\p{L}+)?\s+önce\p{L}*\s+(?:de\s+|da\s+)?(?:nasıl|böyle|öyle|iyi|var|durum|ne\s+durum)`)
	// compareSameRe — "dün de böyle miydi", "dün de yavaş mıydı": bugünkü
	// pencerenin dünküyle kıyası, dünün kendisi değil.
	compareSameRe = regexp.MustCompile(`(?:^|\s)(dün|geçen hafta)\s+[dt][ae]\s+(?:.*m[ıiuü]yd|böyle|öyle|aynı)`)
	// compareBaseWordsRe — tabanı adlandıran sözcükler; pencere bunlardan okunmaz.
	compareBaseWordsRe = regexp.MustCompile(`(^|\s)(dün(kü\p{L}*|e|le)?(\s+(aynı|ayni|bu)\s+(saat|zaman)\p{L}*)?|(geçen|gecen|(bir\s+)?önceki|evvelki|evvelsi)\s+(hafta|gün)\p{L}*(\s+(aynı|ayni|bu)\s+(gün|saat|zaman)\p{L}*)?|(bir\s+)?önceki\s+(saat|pencere|dönem|periyo|aralı)\p{L}*|(aynı|ayni)\s+(saat|zaman|gün)\p{L}*)`)
	// shift_<kayma>m[_<taban uzunluğu>m]: taban istenen pencereden kısaysa uzunluğu da yazılır.
	compareShiftRe = regexp.MustCompile(`^shift_(\d{1,5})m(?:_(\d{1,5})m)?$`)
)

// compareShift — SAF: sunucunun yazdığı serbest kayma tabanı ("shift_120m").
// Modelin şemasında yoktur.
func compareShift(base string) (time.Duration, bool) {
	m := compareShiftRe.FindStringSubmatch(base)
	if m == nil {
		return 0, false
	}
	n, _ := strconv.Atoi(m[1])
	d := time.Duration(n) * time.Minute
	return d, d > 0 && d <= compareShiftMaxS*time.Second
}

func compareShiftBase(d time.Duration) string {
	d = d.Round(5 * time.Minute) // kova adımı
	if d < 5*time.Minute || d > compareShiftMaxS*time.Second {
		return ""
	}
	return "shift_" + strconv.Itoa(int(d/time.Minute)) + "m"
}

// comparePairBase — SAF: iki açık pencerenin taban yazımı. Taban kısaysa
// bitişler hizalanır ve uzunluk yazılır; yoksa taban kendi saatlerinden taşardı.
func comparePairBase(f1, t1, f2, t2 time.Time) string {
	if d := t1.Sub(f1); d < t2.Sub(f2) {
		b := compareShiftBase(t2.Sub(t1))
		if b == "" || d < compareMinWindowS*time.Second {
			return b
		}
		return b + "_" + strconv.Itoa(int(d/time.Minute)) + "m"
	}
	return compareShiftBase(f2.Sub(f1))
}

// compareBaseLen — SAF: tabanın kendi uzunluğu (0 = istenen pencereyle aynı).
func compareBaseLen(base string) time.Duration {
	m := compareShiftRe.FindStringSubmatch(base)
	if m == nil {
		return 0
	}
	return time.Duration(atoiOr(m[2], 0)) * time.Minute
}

// compareAskBaseline — SAF: sorudaki göreli kıyasın tabanı ("" = kıyas değil):
// previous | yesterday | last_week | deploy | shift_<dk>m.
func compareAskBaseline(norm string, toks []string, now time.Time, loc *time.Location) string {
	if loc == nil {
		loc = time.UTC
	}
	if compareDeployRe.MatchString(norm) {
		return "deploy"
	}
	if m := compareAgoRe.FindStringSubmatch(norm); m != nil {
		if n, ok := dayNumber(m[1]); ok || atoiOr(m[1], 0) > 0 {
			if !ok {
				n = atoiOr(m[1], 0)
			}
			unit := map[string]time.Duration{"dakika": time.Minute, "dk": time.Minute, "saat": time.Hour, "hafta": 7 * 24 * time.Hour}[m[2]]
			if unit == 0 {
				unit = 24 * time.Hour
			}
			switch d := time.Duration(n) * unit; d {
			case 24 * time.Hour:
				return "yesterday"
			case 7 * 24 * time.Hour:
				return "last_week"
			default:
				return compareShiftBase(d)
			}
		}
	}
	if m := compareSameRe.FindStringSubmatch(norm); m != nil {
		if m[1] == "dün" {
			return "yesterday"
		}
		return "last_week"
	}
	if compareEveRe.MatchString(norm) {
		return compareShiftBase(48 * time.Hour)
	}
	if m := comparePartRe.FindStringSubmatch(norm); m != nil {
		return comparePartBase(m[1], hasTok(toks, "dün", "dun"), now, loc)
	}
	if b := compareCueBaseline(norm, toks); b != "" {
		return b
	}
	if m := compareDayRe.FindStringSubmatch(norm); m != nil {
		for _, w := range trWeekdays {
			if m[1] == w.stem {
				n := (int(now.In(loc).Weekday()) - int(w.day) + 7) % 7
				if n == 0 {
					n = 7
				}
				if n == 1 {
					return "yesterday"
				}
				if n == 7 {
					return "last_week"
				}
				return compareShiftBase(time.Duration(n) * 24 * time.Hour)
			}
		}
	}
	b, _ := relCompareBaseline(toks)
	if b == "" && strings.Contains(norm, "önceki") && regexpCompareWord.MatchString(norm) && guidedRangeRe.MatchString(norm) {
		b = "previous" // "önceki 6 saate göre"
	}
	return b
}

var regexpCompareWord = regexp.MustCompile(`(^|\s)` + compareWordRe)

func atoiOr(s string, def int) int {
	if n, err := strconv.Atoi(s); err == nil {
		return n
	}
	return def
}

// comparePartBase — SAF: "sabaha göre" → taban pencere o dilimin sonunda biter.
func comparePartBase(part string, yesterday bool, now time.Time, loc *time.Location) string {
	end := map[string]int{"sabah": 12, "öğle": 14, "öğlen": 14, "akşam": 24, "gece": 6}[part]
	at := dayStart(now, loc).Add(time.Duration(end) * time.Hour)
	if yesterday && part != "gece" { // "dün gece" bugün 06:00'da biter
		at = at.AddDate(0, 0, -1)
	}
	for at.After(now.Add(-30 * time.Minute)) {
		at = at.AddDate(0, 0, -1)
	}
	return compareShiftBase(now.Sub(at))
}

// partBaseAsk — soruda taban olarak yazılan gün dilimi ("dün sabaha göre").
type partBaseAsk struct{ day, key string } // day: dün | bu | bugün | ""

var partBaseRe = regexp.MustCompile(`(?:^|\s)(?:(dün|bu|bugün)\s+)?(sabah|öğle|öğlen|akşam|gece)y?[ae]\s+` + compareWordRe)

// splitPartBase — SAF: taban dilimi ve ondan arındırılmış soru; kalan metnin
// saatleri sorulan dönemindir.
func splitPartBase(norm string) (partBaseAsk, string) {
	m := partBaseRe.FindStringSubmatchIndex(norm)
	if m == nil {
		return partBaseAsk{}, norm
	}
	p := partBaseAsk{key: norm[m[4]:m[5]]}
	if m[2] >= 0 {
		p.day = norm[m[2]:m[3]]
	}
	if p.key == "öğle" {
		p.key = "öğlen"
	}
	return p, strings.TrimSpace(norm[:m[0]] + " " + norm[m[1]:])
}

// window — SAF: [from, to) döneminin tabanı. Aynı dilimde aynı saatler, değilse
// dilimin kendi saatleri; gün yazılmadıysa dönemden önceki en yakın dilim.
func (p partBaseAsk) window(from, to, now time.Time, loc *time.Location) (time.Time, time.Time) {
	h := clockPartHours[p.key]
	a, b := time.Duration(h[0])*time.Hour, time.Duration(h[1])*time.Hour
	own := dayStart(from, loc)
	if x := from.Sub(own); x >= a && to.Sub(own) <= b {
		a, b = x, to.Sub(own)
	}
	day := own
	switch {
	case p.day == "dün" && p.key != "gece": // "dün gece" bugün 06:00'da biter
		day = dayStart(now, loc).AddDate(0, 0, -1)
	case p.day != "":
		day = dayStart(now, loc)
	}
	// Dönemle örtüşen ya da henüz gelmemiş dilim bir önceki gündür.
	for p.day == "" && day.Add(b).After(from) || day.Add(a).Before(to) && day.Add(b).After(from) || day.Add(a).After(now.Add(-time.Minute)) {
		day = day.AddDate(0, 0, -1)
	}
	return day.Add(a), day.Add(b)
}

// span — pencerenin uçları; abs: geçmişe sabit.
func (w stateWindow) span(now time.Time) (from, to time.Time, abs bool) {
	to, abs = now, w.ToMs > 0
	if abs {
		to = time.UnixMilli(w.ToMs)
	}
	return to.Add(-time.Duration(w.RangeS) * time.Second), to, abs
}

// compareTurnWindow — SAF: kıyas sorusunun ŞİMDİKİ penceresi; tabanı
// adlandıran sözcükler ("dün", "geçen hafta") pencere sayılmaz.
func compareTurnWindow(base, norm string, prev ChatContext, now time.Time, loc *time.Location) (stateWindow, bool) {
	if base == "deploy" { // "deploydan sonra hata artan var mı dün": taban deploy, pencere yazılan gün
		toks := guidedTokens(norm)
		if w, ok := relativeDayWindow(toks, now, loc); ok {
			return w, true
		}
		return resolveTurnWindow(norm, toks, prev, now, loc)
	}
	rest := compareAgoRe.ReplaceAllString(norm, " ")
	rest = comparePartRe.ReplaceAllString(rest, " ")
	rest = strings.TrimSpace(compareBaseWordsRe.ReplaceAllString(rest, " "))
	if w, ok := resolveTurnWindow(rest, guidedTokens(rest), prev, now, loc); ok {
		return w, true
	}
	if base == "previous" && tokenHasPrefix(guidedTokens(norm), "saat", "hour") {
		return stateWindow{RangeS: 3600, Label: fmtRangeTR(3600)}, true
	}
	return stateWindow{}, false
}

// compareWindowS — SAF: kıyas penceresi tabanın kaymasını aşmaz; aşarsa iki
// pencere üst üste biner ve fark kaybolur.
func compareWindowS(base string, rangeS int64) int64 {
	if rangeS <= 0 {
		rangeS = subjectPrefetchDefault
	}
	if rangeS < compareMinWindowS {
		rangeS = compareMinWindowS
	}
	max := int64(0)
	switch base {
	case "yesterday":
		max = 86400
	case "last_week":
		max = 7 * 86400
	default:
		if d, ok := compareShift(base); ok {
			max = int64(d / time.Second)
			if n := int64(compareBaseLen(base) / time.Second); n > 0 && n < max {
				max = n
			}
		}
	}
	if max > 0 && rangeS > max {
		return max
	}
	return rangeS
}

// compareServiceAsk — SAF: kıyas tek servisin ölçüsü mü. Veritabanı, kuyruk,
// operasyon, pod, log ve filo soruları compare_windows'un konusu değildir.
func compareServiceAsk(q, service string) bool {
	toks := guidedTokens(normalizeGuidedMsg(q))
	return service != "" && !hasOperationWord(toks) && !hasPodWord(toks) && !hasLogSignal(toks) && !hasHowToShape(toks) &&
		!depSignal(plainSubjectTokens(toks, service)) && !tokenHasPrefix(toks, "trace", "span", "sorgu", "query") &&
		!scopeWiderThanPage(q) && !productSlowAsk(q) && !externalHostsAsk(q)
}

// partialWindowNoteTR — SAF: pencerenin yalnız bir bölümünde telemetri varsa
// bunu ve hızın neye bölündüğünü söyler ("" = pencere dolu).
func partialWindowNoteTR(n int, covered, asked float64, first time.Time, loc *time.Location) string {
	if covered <= 0 || covered >= 0.9*asked {
		return ""
	}
	return fmt.Sprintf("NOT: pencere %d eksik; telemetri bu pencerenin yalnız %s kadarında var (ilk veri %s). Hız o süreye göre hesaplandı, span sayıları doğrudan kıyaslanmaz; bunu cevapta söyle.\n",
		n, strings.TrimPrefix(fmtRangeTR(int64(covered)), "son "), first.In(loc).Format("02.01 15:04"))
}

// emptyWindowNoteTR — SAF: servisin verisi olmayan pencerenin nedeni. covered:
// filonun o penceredeki telemetri süresi (sn). Üç hal ayrıdır: toplama boşluğu,
// yalnız servis sessiz, filo durumu okunamadı.
func emptyWindowNoteTR(label, service string, covered float64, err error) string {
	why := "o aralıkta başka servislerden veri var, " + service + " veri göndermemiş"
	switch {
	case err != nil:
		why = "servisin mi yoksa bütün filonun mu sessiz olduğu okunamadı; nedenini yazma"
	case covered <= 0:
		why = "o aralıkta hiçbir servisten veri yok; bu toplama boşluğudur, " + service + " durmuş ya da çağrı almamış denemez"
	}
	return "NOT: " + label + ": " + service + " için veri yok; " + why + ". Boş pencere \"hata yoktu\" demek değildir: başka bir okumada sayısı olan hataya \"yeni\" ya da \"yoktu\" deme, o sayıyı yaz.\n"
}

// compareSummaryTR — SAF: iki pencerenin yönü sunucunun cümlesiyle. Küçük
// model farkın yönünü ters anlatıyordu.
func compareSummaryTR(service string, wins []absWindow, reds []aiRED, loc *time.Location) string {
	if len(wins) != 2 || len(reds) != 2 || reds[0].Spans == 0 || reds[1].Spans == 0 {
		return ""
	}
	a, c := reds[0], reds[1]
	dir := func(x, y, rel float64) string {
		switch d := y - x; {
		case d > rel*max(x, y):
			return "arttı"
		case -d > rel*max(x, y):
			return "azaldı"
		}
		return "hemen hemen aynı"
	}
	clean := ""
	for i, r := range reds {
		if r.ErrorRate == 0 {
			clean += " " + absWindowLabel(wins[i], loc) + " penceresinde veri var, hata yok."
		}
	}
	return "KISACA: " + service + ", " + absWindowLabel(wins[0], loc) + " ile karşılaştırıldığında " + absWindowLabel(wins[1], loc) + " penceresinde: " +
		"hatalı span payı %" + trDec(a.ErrorRate, 2) + " → %" + trDec(c.ErrorRate, 2) + " (" + dir(a.ErrorRate, c.ErrorRate, 0.05) + "); " +
		"p99 " + slowMsTR(a.P99Ms) + " → " + slowMsTR(c.P99Ms) + " (" + dir(a.P99Ms, c.P99Ms, 0.05) + "); " +
		"yük " + trDec(a.Rate, 2) + " → " + trDec(c.Rate, 2) + " span/sn (" + dir(a.Rate, c.Rate, 0.05) + "). İlk değer eski, ikinci değer yeni pencere." + clean + "\n"
}
