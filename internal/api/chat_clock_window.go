package api

// chat_clock_window.go — sohbet sorusundaki SAAT ifadeleri (yalnız v2 konuşma
// durumu; v1 yönlendirici extractAbsoluteWindows'u aynen kullanır).
//
// Soru turları 3 ve 4 (2027-01-02): saat çifti yalnız "-" ya da "ile" ile
// tanınıyordu; gün, gün dilimi ve saat ayrı ayrı çözülüp ilki kazanıyordu
// ("dün akşam 6 ile 8 arası" → bütün akşam), tanınmayan saatte önceki pencere
// sessizce kalıyordu. Burada gün + gün dilimi + saat TEK yerde birleşir:
//   - saat aralığı ("15 16 arasında", "10-11", "9'dan 12'ye kadar")
//   - "<saat>'dan beri", "sabahtan beri", "dünden beri"
//   - tek saat ("gece 3'te" → etrafındaki bir saat)
//   - "N saat / gün önce", "son yarım saat"
//   - iki pencere ("10-11 ile 11-12", "15:00'i 14:00'le karşılaştır")
//   - "şimdi": geçmişe sabitlenmiş pencereyi bırakır
// Gün yazılmadıysa konuşulan pencerenin günü, o da yoksa bugün; saat henüz
// gelmediyse dün. Kullanıcı açıkça "bugün" dediyse kaydırılmaz: Future dolar.

import (
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// turnClock — sorunun saat ifadesi. Set=false → saat ifadesi yok.
type turnClock struct {
	Win stateWindow
	Set bool
	// Base — iki pencere yazıldıysa kıyasın tabanı ("shift_60m"); Win yenisidir.
	Base string
	// BaseWin — tabanın yazıldığı gibi tam penceresi; uzunluğu Win'den farklı olabilir.
	BaseWin stateWindow
	// Future — istenen pencere henüz gelmedi: etiketi. Back: dünün aynı saatleri.
	Future string
	Back   stateWindow
	// Rest — saat ve günü çıkarılmış metin (kıyas deyişi ayrıca aranır).
	Rest string
}

const (
	clockHourPat = `(\d{1,2})(?:[:.](\d{2}))?`
	// clockMidPartPat — ikinci saatin kendi gün dilimi: "11 ile sabah 6 arası".
	clockMidPartPat = `(?:(?:bu\s+|ertesi\s+)?(?:sabah\p{L}*|akşam\p{L}*|aksam\p{L}*|gece\p{L}*|öğlen|öğleden\s+sonra)\s+)?`
)

var (
	clockGlueRe = regexp.MustCompile(`^(\d{1,2}(?:[:.]\d{2})?(?:[-–—]\d{1,2}(?:[:.]\d{2})?)?)(\p{L}+)([.,;!?]*)$`)
	// clockRangeRe — 1:saat 2,3:başı 4:ayraç 5,6:sonu 7:arası sözcüğü.
	clockRangeRe = regexp.MustCompile(`(?:^|\s)(saat\s+)?` + clockHourPat + `\s*(-|–|—|(?:ile|ila|ve|den|dan|ten|tan)\s)?\s*` + clockMidPartPat + `(?:saat\s+)?` + clockHourPat +
		`(?:(?:\s+(?:y?[aeıiuü]|n[ıi]n|[dt][ae]))?\s+(aras\p{L}*|aralığ\p{L}*|kadar))?`)
	clockSinceRe  = regexp.MustCompile(`(?:^|\s)(saat\s+)?` + clockHourPat + `\s*(?:den|dan|ten|tan)\s+(beri|bu\s+yana|itibaren|sonra\p{L}*)`)
	clockSingleRe = regexp.MustCompile(`(?:^|\s)(saat\s+)?` + clockHourPat + `\s*(?:([dt][ae](?:ki)?|civar\p{L}*|gibi|sular\p{L}*|sıralar\p{L}*)(?:\s|[.,?!]|$)|$)`)
	// clockPairRe — "15:00 i 14:00 le", "saat 15 ile 14 ü" (kıyas fiiliyle).
	clockPairRe = regexp.MustCompile(`(?:^|\s)(?:saat\s+)?` + clockHourPat + `\s*(?:y?[ıiuü]\s|ile\s|y?l[ae]\s)\s*(?:saat\s+)?` + clockHourPat + `(?:\s|[.,?!]|$)`)
	clockAgoRe  = regexp.MustCompile(`(?:^|\s)(?:(\d{1,3}|\p{L}+)\s*(?:-|–|ile|veya|ya da)\s*)?(\d{1,3}(?:[.,]\d)?|\p{L}+)\s+(dakika|dk|saat|gün|gun|hafta|ay)\s+önce(\p{L}*)`)
	clockLastRe = regexp.MustCompile(`(?:^|\s)son\s+(\p{L}+|\d{1,2}[.,]\d)\s+(dakika|dk|saat|gün|gun|hafta)`)
	clockForRe  = regexp.MustCompile(`(?:^|\s)(\p{L}+|\d{1,2}[.,]\d)\s+(dakika|saat|gün|gun|hafta)(?:t[ıi]r|d[ıi]r|d[uü]r)(?:\s|[.,?!]|$)`)
	clockNowRe  = regexp.MustCompile(`(?:^|\s)(şimdi|şimdiki|şimdilik|şu\s*an(da|daki|ki)?|su\s*an(da|daki|ki)?|hala|hâlâ|halen)(?:\s|[.,?!]|$)`)
	// clockAdviceRe — "şimdi ne yapayım": zaman değil, tavsiye sorusu.
	clockAdviceRe = regexp.MustCompile(`(?:^|\s)ne\s+(?:yap|de[mrys]|di[yr]|öner)`)
	clockUnitRe   = regexp.MustCompile(`^\s*(saat|sa|dakika|dk|gün|gun|min|hour|day|sn|saniye|sec|ms|%|bin|milyon|hata|istek|span|kez|kere|tane|adet)(\p{L}*)`)

	// clockCountRe — "10-15 servis", "10-15 yavaş endpoint": adettir, saat değil.
	// clockRankRe — çiftten önce "en yavaş", "ilk": sıralanan adet.
	clockCountRe = regexp.MustCompile(`^\s*(?:(?:en|yavaş|hatalı|açık|kritik|aktif|büyük|yeni|farklı|problemli|sorunlu|yoğun|çok|hızlı|ayrı)\s+)*(?:servis|endpoint|uç\s+nokta|operasyon|trace|sorgu|log|pod|node|problem|alarm|exception|istisna|deploy|sürüm|satır|kayıt|kuyruk|topic|konu|host|sunucu|cluster|veritaban|tablo|metrik|kişi|kullanıcı|müşteri|timeout|takım|ekip|mesaj|olay|örnek|sonuç|instance)`)
	clockRankRe  = regexp.MustCompile(`(?:^|\s)(?:ilk|toplam|yaklaşık|en\s+(?:az|fazla|çok|\p{L}+))$`)

	// clockCountPairRe — adet olabilecek "10-15"; withoutCountPairs.
	clockCountPairRe = regexp.MustCompile(`(?:^|\s)\d{1,3}\s*(?:-|–|—|ile|ila)\s*\d{1,3}(?:\s|$)`)
	// clockHalfRe / clockHalfHourRe — "bir buçuk saat", "9 buçukta".
	clockHalfRe     = regexp.MustCompile(`(\d{1,2}|\p{L}+)\s+bu[çc]uk\s+(dakika|dk|saat|gün|gun|hafta)`)
	clockHalfHourRe = regexp.MustCompile(`(?:^|\s)(\d{1,2})\s+bu[çc]u(?:k|ğ)(\p{L}*)`)

	clockMonthPat = `(ocak|ocağ|şubat|subat|mart|nisan|mayıs|mayis|haziran|temmuz|ağustos|agustos|eylül|eylul|ekim|kasım|kasim|aralık|aralik)(?:\s?(?:[dt][ae]n?|[dt][ae]ki|[ıiuü]n?|y?[ae]))?`
	clockDateRe   = regexp.MustCompile(`(?:^|\s)(\d{1,2})\s+` + clockMonthPat + `(?:\s+(20\d{2}))?(?:\s|[.,?!]|$)`)
	clockYearRe   = regexp.MustCompile(`(?:^|\s)(20\d{2})\s+` + clockMonthPat + `\s+(\d{1,2})(?:\s|[.,?!]|$)`)
	// clockThousandRe — Türkçe binlik ayracı ("10.000", "1.250.000"); saat değildir.
	clockThousandRe = regexp.MustCompile(`\b\d{1,3}(?:\.\d{3})+\b`)
	clockBigNumRe   = regexp.MustCompile(`^\d{3,}(?:[-–]\d{3,})?[.,;!?]*$`)
	clockYearTokRe  = regexp.MustCompile(`^20[23]\d[.,;!?]*$`)
	// clockLookRe — "20-22 arasına bakınca": zamanı ölçü alan kıyas.
	clockLookRe = regexp.MustCompile(`(?:\d|aras\p{L}*|saat\p{L}*|akşam\p{L}*|sabah\p{L}*|gece\p{L}*|öğlen\p{L}*)\s+(?:y?[aeıiuü]\s+)?bak(?:ınca|arsak|arak)(?:\s|[.,?!]|$)`)
	// clockFixRe — önceki turun kıyas dönemini düzelten söz (clockFixAsk);
	// clockFixWithRe tek başına yeter: "18-22 arası ile bak".
	clockFixRe     = regexp.MustCompile(`^(?:demi[şs]tim|dedim|sordum|kastett\p{L}*|değil|hayır|yanlış)$`)
	clockFixWithRe = regexp.MustCompile(`aras\p{L}*\s+ile\s+(?:bak|kıyas|karşılaştır)`)
	// clockPartAskRe — ikinci dilimin hemen ardından gelen durum sorusu: "bu
	// sabah düzeldi mi". "Bu sabah müşteri aradı" dönem değildir.
	clockPartAskRe = regexp.MustCompile(`^[\s,]*(?:(?:de|da|ise|peki|hata\p{L}*|hız\p{L}*|durum\p{L}*)\s+)*(?:nasıl|ne\s+durum|hâlâ|hala|aynı\s+mı|normal\s+mi|(?:düzel|iyileş|kötüleş|yavaşla|hızlan|art|azal|düş|geç|bit|devam|sür)\p{L}*\s+(?:ediyor\s+|etti\s+|etmiş\s+)?m[ıiuü])`)
	// clockLastWeekRe — "geçen hafta 9-11", "geçen haftaki".
	clockLastWeekRe = regexp.MustCompile(`(?:^|\s)(ge[çc]en\s+hafta(?:ki)?)(\s+(?:saat\s+)?\d)?(?:\s|$|[\d:.\-–])`)
	// clockNotTimeRe — saat olmayan sayı çifti: yüzde, kod, sürüm.
	clockNotTimeRe = regexp.MustCompile(`%\s*\d+(?:[.,]\d+)?\s*(?:-|–|ile|ila)\s*%?\d+(?:[.,]\d+)?|(?:^|\s)(?:kod\p{L}*|java|port\p{L}*)\s+\d+\s*(?:-|–|ile|ila|ve)\s*\d+|\d+(?:[.,]\d+)*\s*(?:ile|ila|ve)\s*\d+(?:[.,]\d+)*\s+(?:sürüm|versiyon)(?:ler|ü|u)\p{L}*`)
	clockDashRe    = regexp.MustCompile(`\d\s*[-–]\s*$`)
)

// clockText — SAF: saat ayrıştırmasının okuduğu metin. Kesme işareti ve
// bitişik ek ayrılır ("9'dan", "9dan" → "9 dan"); servis adı, sürüm ve ölçü adı
// ("pay-15", "p95", "r2082") saat sanılmasın diye düşer.
func clockText(norm string) string {
	norm = clockThousandRe.ReplaceAllString(norm, " ~ ")
	norm = strings.NewReplacer("'", " ", "’", " ", "`", " ", "(", " ", ")", " ").Replace(norm)
	var out []string
	for _, f := range strings.Fields(norm) {
		if m := clockGlueRe.FindStringSubmatch(f); m != nil {
			out = append(out, m[1], m[2]+m[3])
			continue
		}
		if clockBigNumRe.MatchString(f) && !clockYearTokRe.MatchString(f) {
			out = append(out, "~") // "10.000", "2000": adet ya da eşiktir
			continue
		}
		letter := strings.IndexFunc(f, func(r rune) bool { return r >= 'a' && r <= 'z' || r > 127 && r != '–' && r != '—' })
		if letter >= 0 && strings.ContainsAny(f, "0123456789_/") || letter >= 0 && strings.Contains(strings.Trim(f, "-"), "-") {
			out = append(out, "~")
			continue
		}
		out = append(out, f)
	}
	return clockHalves(strings.Join(out, " "))
}

// clockHalves — SAF: "bir buçuk saat" → "1.5 saat", "9 buçukta" → "9:30 ta".
func clockHalves(s string) string {
	s = clockHalfRe.ReplaceAllStringFunc(s, func(m string) string {
		g := clockHalfRe.FindStringSubmatch(m)
		n, ok := clockNumber(g[1])
		if !ok || n != float64(int(n)) {
			return m
		}
		return strconv.Itoa(int(n)) + ".5 " + g[2]
	})
	return clockHalfHourRe.ReplaceAllString(s, " $1:30 $2")
}

// withoutCountPairs — SAF: adet olan sayı çifti ("en yavaş 10-15 servis")
// metinden düşer; yoksa ortak saat ayrıştırıcısı onu 10:00–15:00 okuyordu.
func withoutCountPairs(norm string) string {
	for _, m := range clockCountPairRe.FindAllStringIndex(norm, -1) {
		after := " " + norm[m[1]:]
		if strings.HasPrefix(strings.TrimSpace(after), "ara") {
			continue
		}
		if clockRankRe.MatchString(strings.TrimSpace(norm[:m[0]])) || clockCountRe.MatchString(after) {
			norm = blankSpan(norm, m[0], m[1])
		}
	}
	return norm
}

// clockDay — metindeki bir gün anması.
type clockDay struct {
	at, end int // bayt aralığı
	day     time.Time
}

func blankSpan(s string, a, b int) string { return s[:a] + strings.Repeat(" ", b-a) + s[b:] }

func clockYearDay(d, y int, mon string, now time.Time, loc *time.Location) (time.Time, bool) {
	if mon == "ocağ" { // "2 ocağı"
		mon = "ocak"
	}
	mo := absMonthsTR[mon]
	if mo == 0 || d < 1 || d > 31 {
		return time.Time{}, false
	}
	if y > 0 {
		return time.Date(y, mo, d, 0, 0, 0, 0, loc), true
	}
	t := time.Date(now.In(loc).Year(), mo, d, 0, 0, 0, 0, loc)
	// Yıl yazılmadı: en son geçen o gün. Bir ay içinde gelecek gün geçen yıl
	// değildir ("3 ocak", bugün 2 ocak); "henüz gelmedi" denir.
	if t.After(now.AddDate(0, 0, 31)) {
		t = time.Date(now.In(loc).Year()-1, mo, d, 0, 0, 0, 0, loc)
	}
	return t, true
}

// clockDays — SAF: gün anmaları (yazılış sırası) ve günleri silinmiş metin
// (bayt konumları korunur).
func clockDays(s string, now time.Time, loc *time.Location) ([]clockDay, string) {
	var out []clockDay
	add := func(a, b int, t time.Time) {
		out = append(out, clockDay{at: a, end: b, day: t})
		s = blankSpan(s, a, b)
	}
	for _, re := range []*regexp.Regexp{absDateSlashRe, absDateISORe} {
		for _, m := range re.FindAllStringSubmatchIndex(s, -1) {
			n := [3]int{atoiOr(s[m[2]:m[3]], 0), atoiOr(s[m[4]:m[5]], 0), atoiOr(s[m[6]:m[7]], 0)}
			if re == absDateISORe {
				n[0], n[2] = n[2], n[0]
			}
			if n[0] >= 1 && n[0] <= 31 && n[1] >= 1 && n[1] <= 12 {
				add(m[0], m[1], time.Date(n[2], time.Month(n[1]), n[0], 0, 0, 0, 0, loc))
			}
		}
	}
	for _, m := range clockYearRe.FindAllStringSubmatchIndex(s, -1) {
		if t, ok := clockYearDay(atoiOr(s[m[6]:m[7]], 0), atoiOr(s[m[2]:m[3]], 0), s[m[4]:m[5]], now, loc); ok {
			add(m[2], m[7], t)
		}
	}
	for _, m := range clockDateRe.FindAllStringSubmatchIndex(s, -1) {
		if clockDashRe.MatchString(s[:m[2]]) && strings.HasPrefix(s[m[4]:m[5]], "aral") {
			continue // "19-20 aralık": saat aralığı da olabilir
		}
		y, end := 0, m[5]
		if m[6] >= 0 {
			y, end = atoiOr(s[m[6]:m[7]], 0), m[7]
		}
		if t, ok := clockYearDay(atoiOr(s[m[2]:m[3]], 0), y, s[m[4]:m[5]], now, loc); ok {
			add(m[2], end, t)
		}
	}
	today := dayStart(now, loc)
	type tok struct {
		t    string
		a, b int
	}
	var toks []tok
	for i := 0; i < len(s); {
		if s[i] == ' ' {
			i++
			continue
		}
		j := i
		for j < len(s) && s[j] != ' ' {
			j++
		}
		toks = append(toks, tok{strings.Trim(s[i:j], ".,;!?"), i, j})
		i = j
	}
	for i, t := range toks {
		next := ""
		if i+1 < len(toks) {
			next = toks[i+1].t
		}
		switch {
		case t.t == "dün" || t.t == "dünkü":
			add(t.a, t.b, today.AddDate(0, 0, -1))
		case strings.HasPrefix(t.t, "bugün"):
			add(t.a, t.b, today)
		case t.t == "yarın" || t.t == "yarınki" || t.t == "yarin" || t.t == "yarinki":
			add(t.a, t.b, today.AddDate(0, 0, 1))
		case strings.HasPrefix(next, "gün") && i+2 < len(toks) && strings.HasPrefix(toks[i+2].t, "önce") && !compareAgoRe.MatchString(s):
			if n, ok := clockNumber(t.t); ok && n >= 1 {
				add(t.a, toks[i+2].b, today.AddDate(0, 0, -int(n)))
			}
		case (t.t == "önceki" || t.t == "evvelki" || t.t == "evvelsi") && strings.HasPrefix(next, "gün") && (i == 0 || toks[i-1].t != "bir"):
			add(t.a, toks[i+1].b, today.AddDate(0, 0, -2))
		default:
			wd, ok := weekdayOf(t.t)
			if !ok {
				continue
			}
			n, a := (int(today.Weekday())-int(wd)+7)%7, t.a
			if i > 0 && isGecen(toks[i-1].t) {
				a = toks[i-1].a
				if n == 0 {
					n = 7
				}
			}
			add(a, t.b, today.AddDate(0, 0, -n))
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].at < out[j].at })
	return out, s
}

// clockPartOf — gün dilimi; "akşamüstü" ayrıca.
func clockPartOf(s string) string {
	if strings.Contains(s, "akşamüst") || strings.Contains(s, "aksamüst") || strings.Contains(s, "aksamust") || strings.Contains(s, "akşam üst") {
		return "akşamüstü"
	}
	return dayPartOf(strings.Fields(s))
}

// clockTo24 — SAF: "akşam 6" → 18. Gün dilimi yoksa saat yazıldığı gibi.
func clockTo24(h int, part string) int {
	switch part {
	case "akşam", "akşamüstü":
		if h >= 1 && h <= 12 {
			return h + 12
		}
	case "öğleden", "öğlen":
		if h >= 1 && h <= 8 {
			return h + 12
		}
	case "gece":
		if h == 12 || h == 0 {
			return 24
		}
		if h >= 8 && h < 12 {
			return h + 12
		}
		if h < 8 {
			return h + 24 // gecenin küçük saati ertesi gündür
		}
	}
	return h
}

// clockRange — ham saat çifti.
type clockRange struct {
	at, end        int
	h1, m1, h2, m2 int
	zero2          bool // sonu "01" gibi yazıldı: 24 saatlik yazım
	p1, p2         string
	mid            bool // ikinci saatin kendi gün dilimi var
	cue            bool // "arası" ile yazıldı
	sure           bool // "saat" ya da dakika taşıyor
}

// clockPart — metindeki gün dilimi sözcüğü; this: "bu sabah".
type clockPart struct {
	at, end int
	key     string
	this    bool
}

// clockPartHours — dilimin saatleri ("akşamüstü" dayParts'ta yoktur).
var clockPartHours = map[string][2]int{"sabah": {6, 12}, "öğlen": {12, 14}, "öğleden": {12, 18}, "akşamüstü": {16, 19}, "akşam": {18, 24}, "gece": {0, 6}}

// clockParts — SAF: gün dilimi anmaları, yazılış sırasıyla.
func clockParts(s string) []clockPart {
	var out []clockPart
	prev := ""
	idx := clockWordRe.FindAllStringIndex(s, -1)
	for i, m := range idx {
		w := s[m[0]:m[1]]
		two := w
		if i+1 < len(idx) {
			two += " " + s[idx[i+1][0]:idx[i+1][1]]
		}
		if k := clockPartOf(two); k != "" && (clockPartOf(w) != "" || strings.HasPrefix(w, "öğle")) {
			out = append(out, clockPart{at: m[0], end: m[1], key: k, this: prev == "bu"})
		}
		prev = w
	}
	return out
}

var clockWordRe = regexp.MustCompile(`\p{L}+`)

// clockPartBefore — SAF: saatten önceki en yakın dilim (floor'dan sonra); yoksa def.
func clockPartBefore(parts []clockPart, at, floor int, def string) string {
	for i := len(parts) - 1; i >= 0; i-- {
		if p := parts[i]; p.at <= at && p.at >= floor {
			return p.key
		}
	}
	return def
}

// clockOtherPart — SAF: aralığın dışında, ondan sonra yazılmış "bu akşamüstü"
// gibi ikinci dönem (nil = yok). Yalnız kıyas sözüyle ya da dilimin kendi durum
// sorusuyla; yoksa dilim bir olay anlatıyordur.
func clockOtherPart(s string, parts []clockPart, r clockRange, compare bool) *clockPart {
	for i := range parts {
		if p := parts[i]; p.this && p.key != "gece" && p.at >= r.end && (compare || clockPartAskRe.MatchString(s[p.end:])) {
			return &parts[i]
		}
	}
	return nil
}

// clockFixAsk — SAF: söz yalnız dönemi düzeltiyor; kendi sorusu ya da konusu
// olan cümle ("dün 20-22 arası hangi hatalar var, timeout değil") düzeltme değildir.
func clockFixAsk(s string) bool {
	if clockFixWithRe.MatchString(s) {
		return true
	}
	fix := false
	for _, t := range strings.FieldsFunc(s, func(r rune) bool { return strings.ContainsRune(" .,:;?!-–—", r) }) {
		_, err := strconv.Atoi(t)
		switch {
		case clockFixRe.MatchString(t):
			fix = true
		case strings.HasPrefix(t, "nasıl") || t == "ne" || t == "mi" || t == "mı" || strings.HasPrefix(t, "ol"):
			return false
		case err != nil && !clockFillers[t] && t != "ben" && t != "sana" && t != "zaten":
			return false
		}
	}
	return fix
}

// clockLoneRange — SAF: "dün 9-11 arası 2-3 pod": kıyas sözü yokken "arası" ile
// yazılan dönemin yanındaki adet ikinci dönem değildir.
func clockLoneRange(s string, rs []clockRange) []clockRange {
	if len(rs) != 2 || rs[0].cue == rs[1].cue {
		return rs
	}
	keep := 0
	if rs[1].cue {
		keep = 1
	}
	if r := rs[1-keep]; r.sure || !clockCountRe.MatchString(s[r.end:]) {
		return rs
	}
	return rs[keep : keep+1]
}

// clockPartSpan — SAF: bir günün dilimi; "dün gece" 22:00'de başlar.
func clockPartSpan(day time.Time, key string, named bool) (from, to time.Time) {
	h := clockPartHours[key]
	if key == "gece" && named {
		h = [2]int{22, 30}
	}
	return day.Add(time.Duration(h[0]) * time.Hour), day.Add(time.Duration(h[1]) * time.Hour)
}

// clockPartPair — SAF: "dün sabah ile dün akşamı kıyasla": iki dilim iki
// dönemdir. İkincinin günü yazılmadıysa birincininkidir.
func clockPartPair(s string, days []clockDay, parts []clockPart, today time.Time, tonight bool) (out [][2]time.Time) {
	if len(parts) != 2 {
		return nil
	}
	day, named := time.Time{}, false
	for _, p := range parts {
		found := false
		for _, d := range days {
			if d.end <= p.at && strings.TrimSpace(s[d.end:p.at]) == "" {
				day, named, found = d.day, !d.day.Equal(today), true
			}
		}
		if p.this && !found {
			day, named, found = today, false, true
			if tonight && strings.HasPrefix(p.key, "akşam") {
				day = today.AddDate(0, 0, -1)
			}
		}
		if day.IsZero() {
			return nil
		}
		a, b := clockPartSpan(day, p.key, named)
		out = append(out, [2]time.Time{a, b})
	}
	if out[0] == out[1] {
		return nil
	}
	return out
}

// clockDaysAround — SAF: iki aralığın arasındaki ve ikincisinden sonraki gün.
// Aradaki günden SONRA bağlaç varsa gün ilk aralığındır ("16-17 bugün, 20-22 dün").
func clockDaysAround(days []clockDay, rs []clockRange, s string) (between, after *clockDay) {
	for i := range days {
		switch d := days[i]; {
		case d.at >= rs[1].end && after == nil:
			after = &days[i]
		case d.at > rs[0].at && d.at <= rs[1].at:
			between = &days[i]
		}
	}
	if between != nil && after != nil && !clockJoinRe.MatchString(s[between.at:min(rs[1].at+1, len(s))]) {
		after = nil
	}
	return between, after
}

var (
	clockJoinRe  = regexp.MustCompile(`(?:^|\s)(?:ile|ve|y?l[ae])\s|[,;]`)
	clockWholeRe = regexp.MustCompile(`(?:^|\s)(?:bütün|tüm|tamam\p{L}*|genel\p{L}*)(?:\s|$)`)
)

type clockDatedIn struct {
	s                string
	days             []clockDay
	part             string
	compare          bool
	now              time.Time
	loc              *time.Location
	prevFrom, prevTo time.Time // önceki turun açık penceresi (sıfır = yok)
}

// clockDatedDays — SAF: saatsiz ekli tarihler ("20 kasımda", "1 ocak ile 2
// ocağı sordum"); göreli günler eski yoldadır (ok=false). Aynı gün iki kez
// anıldıysa bir kez sayılır ("…, bugün 2 ocak"). İki gün kıyasında dilimin ya
// da önceki turun saatleri iki güne de uygulanır.
func clockDatedDays(in clockDatedIn, pair func(f1, t1, f2, t2 time.Time) turnClock, win func(from, to time.Time, relative bool, label string) stateWindow) (turnClock, bool) {
	s := in.s
	if len(in.days) == 0 || !(clockDateRe.MatchString(s) || clockYearRe.MatchString(s) || absDateSlashRe.MatchString(s) || absDateISORe.MatchString(s)) {
		return turnClock{}, false
	}
	var ds []clockDay
	for _, d := range in.days {
		dup := false
		for _, x := range ds {
			dup = dup || x.day.Equal(d.day)
		}
		if !dup {
			ds = append(ds, d)
		}
	}
	if len(ds) == 2 {
		next := strings.TrimSpace(s[ds[1].end:])
		span := strings.HasPrefix(next, "aras") && !in.compare && !strings.HasPrefix(next, "arasındaki fark")
		mid := strings.TrimSpace(s[min(ds[0].end, ds[1].at):ds[1].at])
		switch {
		case ds[0].day.After(in.now) || ds[1].day.After(in.now):
		case span && in.part == "":
			a, b := ds[0].day, ds[1].day
			if b.Before(a) {
				a, b = b, a
			}
			return turnClock{Win: win(a, b.AddDate(0, 0, 1), false, ""), Set: true}, true
		case in.compare || mid == "ile" || mid == "ve":
			a, b := time.Duration(0), 24*time.Hour
			if h, ok := clockPartHours[in.part]; ok {
				a, b = time.Duration(h[0])*time.Hour, time.Duration(h[1])*time.Hour
			} else if d := in.prevTo.Sub(in.prevFrom); !in.prevFrom.IsZero() && d < 24*time.Hour && !clockWholeRe.MatchString(s) {
				a = in.prevFrom.Sub(dayStart(in.prevFrom, in.loc))
				b = a + d
			}
			if c := pair(ds[0].day.Add(a), ds[0].day.Add(b), ds[1].day.Add(a), ds[1].day.Add(b)); c.Set {
				return c, true
			}
		}
	}
	if in.part != "" {
		return turnClock{}, false
	}
	if ds[0].day.After(in.now) {
		return turnClock{Future: ds[0].day.Format("02/01/2006")}, true
	}
	return turnClock{Win: win(ds[0].day, ds[0].day.AddDate(0, 0, 1), false, ""), Set: true}, true
}

func minTime(a, b time.Time) time.Time {
	if b.Before(a) {
		return b
	}
	return a
}

// clockObjectionRe — asistanın önceki cevabındaki değere itiraz.
var (
	clockObjectionRe = regexp.MustCompile(`ner(?:e)?den\s+(çık(?:tı|mış|ardın\p{L}*)|geldi|al(?:dın|ıyorsun)\p{L}*|bul(?:dun|uyorsun)\p{L}*|uydur\p{L}*)`)
	clockClauseRe    = regexp.MustCompile(`[,;!?\n]|\.(?:\s|$)`)
	clockNegDayRe    = regexp.MustCompile(`(?:^|\s)((?:(?:bugün|dün(?:kü)?|bu|sabah|öğlen|öğle|öğleden|sonra|akşam|akşamüstü|gece|saat|aras[ıi]|arası(?:nı|nda)?|\d{1,2}\s+` + clockMonthPat + `|\d{1,2}(?:[:.]\d{2})?(?:\s*[-–]\s*\d{1,2}(?:[:.]\d{2})?)?)[ıiuüey]?\s+)+)değil(\s+m[iı]\p{L}*)?(?:\s|[.,;!?]|$)`)
)

// withoutDeniedTimes — SAF: soruda reddedilen zaman pencere kurmaz: "öğlen
// değil, 18-22", "27 aralık nerden çıktı", "o saati nereden aldın". "Dün değil
// mi" reddetmez; "bu hata dün nereden çıktı" gerçek bir sorudur.
func withoutDeniedTimes(norm string) string {
	for _, m := range clockNegDayRe.FindAllStringSubmatchIndex(norm, -1) {
		if m[len(m)-2] < 0 {
			norm = blankSpan(norm, m[2], m[3])
		}
	}
	start := 0
	ends := append(clockClauseRe.FindAllStringIndex(norm, -1), []int{len(norm), len(norm)})
	for _, e := range ends {
		clause := norm[start:e[0]]
		if m := clockObjectionRe.FindStringSubmatchIndex(clause); m != nil {
			verb, only := clause[m[2]:m[3]], true
			if verb == "çıktı" || verb == "çıkmış" || verb == "geldi" {
				for _, t := range strings.FieldsFunc(clause[:m[0]], func(r rune) bool { return strings.ContainsRune(" .:-–'’", r) }) {
					_, err := strconv.Atoi(t)
					only = only && (err == nil || clockFillers[t] || absMonthsTR[t] != 0 || t == "tarihi" || t == "penceresi" || t == "günü")
				}
			}
			if only {
				norm = blankSpan(norm, start, e[0])
			}
		}
		start = e[1]
	}
	return norm
}

// noonCross — SAF: "12-1", "sabah 10-2", "9-5" öğleni geçer (sonu 13, 14, 17);
// önceden ertesi günün 01:00'ine uzayıp bütün günü okuyordu. Gece ve akşam
// dilimi, 24 saatlik yazım ve iki ayrı gün dışarıda kalır.
func noonCross(r clockRange, part string, days []clockDay) clockRange {
	if r.mid || part == "gece" || strings.HasPrefix(part, "akşam") || r.zero2 || r.h1 < 1 || r.h1 > 12 || r.h2 < 1 || r.h2 > 11 || r.h2*60+r.m2 > r.h1*60+r.m1 {
		return r
	}
	for _, d := range days {
		if d.at > r.at && d.at < r.end {
			return r
		}
	}
	r.h2 += 12
	return r
}

func clockHM(s string, m []int, i int) (h, min int, ok bool) {
	h = atoiOr(s[m[i]:m[i+1]], 99)
	if m[i+2] >= 0 {
		min = atoiOr(s[m[i+2]:m[i+3]], 99)
	}
	return h, min, h <= 24 && min <= 59
}

// clockRanges — SAF: kabul edilen saat çiftleri. dated: metinde gün ya da gün
// dilimi var; pairOnly: konuşmada pencere var ve soru yalnız bir saat çifti.
func clockRanges(s string, dated, pairOnly bool) []clockRange {
	var out []clockRange
	for pos := 0; pos < len(s) && len(out) < 2; {
		m := clockRangeRe.FindStringSubmatchIndex(s[pos:])
		if m == nil {
			break
		}
		for i := range m {
			if m[i] >= 0 {
				m[i] += pos
			}
		}
		next := m[11]
		if next < 0 {
			next = m[1]
		}
		h1, m1, ok1 := clockHM(s, m, 4)
		h2, m2, ok2 := clockHM(s, m, 10)
		sep := ""
		if m[8] >= 0 {
			sep = strings.TrimSpace(s[m[8]:m[9]])
		}
		cue, saat, mins := m[14] >= 0, m[2] >= 0, m[6] >= 0 || m[12] >= 0
		colon := m[6] >= 0 && s[m[5]] == ':' || m[12] >= 0 && s[m[11]] == ':'
		ok := ok1 && ok2 && (cue || !clockUnitRe.MatchString(s[m[1]:]))
		if ok && !saat && !mins { // "en yavaş 10-15 servis" adettir; "dün 10-11 servis nasıldı" bir saattir
			rank, count := clockRankRe.MatchString(strings.TrimSpace(s[:m[0]])), clockCountRe.MatchString(s[m[1]:])
			switch {
			case rank && (count || !cue):
				ok = false
			case count && !cue && !(dated && h2 == h1+1):
				ok = false
			}
		}
		mid := ""
		if a := m[5]; ok {
			if m[9] > 0 {
				a = m[9]
			}
			if t := strings.TrimSpace(strings.TrimLeft(s[a:m[10]], ":.0123456789")); t != "" && t != "saat" {
				mid = clockPartOf(t)
			}
		}
		if mid != "" && !cue { // "sabah 9 ile akşam 6'yı kıyasla" iki ayrı saattir
			ok = false
		}
		if mins && !colon && !cue && !saat && !dated {
			ok = false // "3.17 ile 3.59" ölçüdür
		}
		switch sep {
		case "-", "–", "—", "ile", "ila":
			two := m[5]-m[4] == 2 && m[11]-m[10] == 2
			ok = ok && (cue || saat || mins || dated || two || pairOnly)
		case "":
			ok = ok && m[10] > m[5] && (cue || pairOnly || (colon && dated))
		case "ve":
			ok = ok && cue
		default: // "9 dan 12 ye kadar"
			ok = ok && cue
		}
		// Ön taraf: "son 1-2 saat" ve ondalık parçası saat değildir.
		if ok && !cue && strings.HasSuffix(strings.TrimSpace(s[:m[0]]), "son") {
			ok = false
		}
		if !ok {
			pos = m[4] + 1
			for pos < len(s) && s[pos] != ' ' {
				pos++
			}
			continue
		}
		out = append(out, clockRange{at: m[0], end: m[1], h1: h1, m1: m1, h2: h2, m2: m2, zero2: s[m[10]] == '0', p2: mid, mid: mid != "", cue: cue, sure: saat || mins})
		pos = next
		if m[1] > pos {
			pos = m[1]
		}
	}
	return out
}

// clockFillers — saat çiftinin yanında anlam taşımayan sözcükler.
var clockFillers = setOf("peki", "ya", "e", "ee", "bir", "de", "da", "saat", "arası", "arasi", "arasında", "arasinda", "nasıl", "nasil", "nasıldı", "nasildi", "nasılmış",
	"ne", "oldu", "olmuş", "olmus", "durum", "durumu", "ise", "sadece", "yalnız", "sadece", "için", "ile", "o", "bu", "aralık", "aralığı", "aralığında",
	"dün", "dünkü", "bugün", "öğlen", "sabah", "akşam", "aksam", "öğleden", "sonra", "önce", "gece", "geçen", "son", "dakika", "gün", "hafta", "yarım", "iki", "üç",
	"beri", "den", "dan", "ten", "tan", "te", "ta", "şimdi", "şu", "an", "anda", "içinde", "a", "i", "ı", "u", "ü", "ye", "ya", "yi", "mi", "mı", "aynı", "bakar", "mısın", "bak", "bakarsan", "göster")

// windowOnlyAsk — SAF: soru yalnız bir zaman söylüyor ("peki 16 17 arası?",
// "dün 10-11 nasıldı"); konu konuşmanınkidir.
func windowOnlyAsk(q string) bool {
	s := clockText(normalizeGuidedMsg(q))
	_, s = clockDays(s, time.Now(), time.UTC)
	n := 0
	for _, t := range strings.FieldsFunc(s, func(r rune) bool { return strings.ContainsRune(" .,:;?!-–—", r) }) {
		if _, err := strconv.Atoi(t); err != nil && !clockFillers[t] {
			return false
		}
		n++
	}
	return n > 0
}

func clockNumber(t string) (float64, bool) {
	switch t {
	case "yarım", "yarim":
		return 0.5, true
	case "çeyrek", "ceyrek":
		return 0.25, true
	}
	if n, ok := trNumberWords[t]; ok {
		return float64(n), true
	}
	n, err := strconv.ParseFloat(strings.Replace(t, ",", ".", 1), 64)
	return n, err == nil && n > 0
}

var clockUnits = map[string]time.Duration{"dakika": time.Minute, "dk": time.Minute, "saat": time.Hour, "gün": 24 * time.Hour, "gun": 24 * time.Hour, "hafta": 7 * 24 * time.Hour, "ay": 30 * 24 * time.Hour}

// clockLabel — "01/01 cuma 18:00–20:00": gün adı cevapta günü karıştırmaz.
func clockLabel(from, to time.Time, loc *time.Location) string {
	f, t := from.In(loc), to.In(loc)
	day := func(x time.Time) string { return x.Format("02/01") + " " + trWeekdayName(x.Weekday()) }
	if t.Sub(f) == 24*time.Hour && f.Hour() == 0 && f.Minute() == 0 {
		return f.Format("02/01/2006") + " " + trWeekdayName(f.Weekday()) + " (tüm gün)"
	}
	if f.YearDay() == t.YearDay() && f.Year() == t.Year() || t.Equal(dayStart(f, loc).AddDate(0, 0, 1)) {
		return day(f) + " " + f.Format("15:04") + "–" + t.Format("15:04")
	}
	return day(f) + " " + f.Format("15:04") + " – " + day(t) + " " + t.Format("15:04")
}

// resolveTurnClock — SAF. prev: konuşmanın penceresi (günü buradan gelir);
// follow: önceki tur var; pinned: geçerli pencere geçmişte bitiyor.
func resolveTurnClock(norm string, prev ChatContext, follow, pinned bool, now time.Time, loc *time.Location) turnClock {
	if loc == nil {
		loc = time.UTC
	}
	s := clockText(norm)
	days, bare := clockDays(s, now, loc)
	part := clockPartOf(bare)
	parts := clockParts(bare)
	today := dayStart(now, loc)
	tonight := now.In(loc).Hour() < 6 // gece yarısından sonra "bu akşam" biten akşamdır
	compare := regexpCompareWord.MatchString(" "+strings.TrimSpace(bare)) || clockLookRe.MatchString(s)
	if m := clockLastWeekRe.FindStringSubmatchIndex(bare); m != nil && strings.ContainsAny(bare, "0123456789") && (m[4] >= 0 || !compare && len(days) == 0) {
		days = append(days, clockDay{at: m[2], end: m[3], day: today.AddDate(0, 0, -7)})
		sort.SliceStable(days, func(i, j int) bool { return days[i].at < days[j].at })
		bare = blankSpan(bare, m[2], m[3])
	}
	prevFrom, prevTo, prevDay := time.Time{}, time.Time{}, time.Time{}
	if follow && prev.WinToMs > 0 && prev.RangeExplicit && prev.RangeS > 0 {
		prevTo = time.UnixMilli(prev.WinToMs).In(loc)
		prevFrom = prevTo.Add(-time.Duration(prev.RangeS) * time.Second)
		prevDay = dayStart(prevFrom, loc)
	}
	// anchors — gün anmaları ve "bu sabah" gibi günü belli dilimler, yazılış sırasıyla.
	anchors := append([]clockDay(nil), days...)
	for _, p := range parts {
		if !p.this || p.key == "gece" {
			continue
		}
		d := today
		if tonight && strings.HasPrefix(p.key, "akşam") {
			d = today.AddDate(0, 0, -1)
		}
		anchors = append(anchors, clockDay{at: p.at, end: p.end, day: d})
	}
	sort.SliceStable(anchors, func(i, j int) bool { return anchors[i].at < anchors[j].at })
	dayFor := func(at int) (time.Time, bool) { // saatten önceki son gün; yoksa ilk anma
		base, explicit := prevDay, false
		for i, d := range anchors {
			if i == 0 || d.at <= at {
				base, explicit = d.day, true
			}
		}
		if base.IsZero() {
			base = today
		}
		return base, explicit
	}

	// buildOn — gün + saat → pencere. future: açıkça yazılan gün henüz gelmedi.
	buildOn := func(base time.Time, explicit bool, r clockRange) (from, to time.Time, future bool) {
		a, b := clockTo24(r.h1, r.p1), clockTo24(r.h2, r.p2)
		if b*60+r.m2 <= a*60+r.m1 {
			if r.h2+24 > a && r.h2 < 12 {
				b = r.h2 + 24
			} else {
				b += 24
			}
		}
		from = time.Date(base.Year(), base.Month(), base.Day(), a, r.m1, 0, 0, loc)
		to = time.Date(base.Year(), base.Month(), base.Day(), b, r.m2, 0, 0, loc)
		if from.After(now.Add(-time.Minute)) {
			// "gece" günü yazılmadıysa ya da "bu gece" ise en son geçendir; yarının gecesi gelmedi.
			if explicit && r.p1 != "gece" || base.After(today) {
				return from, to, true
			}
			from, to = from.AddDate(0, 0, -1), to.AddDate(0, 0, -1)
			if from.After(now.Add(-time.Minute)) { // 00:30'da "gece 2-3": bu gecenin o saati de gelmedi
				from, to = from.AddDate(0, 0, -1), to.AddDate(0, 0, -1)
			}
		}
		return from, to, false
	}
	build := func(at, h1, m1, h2, m2 int) (from, to time.Time, future bool) {
		base, explicit := dayFor(at)
		p := clockPartBefore(parts, at, 0, part)
		return buildOn(base, explicit, clockRange{at: at, h1: h1, m1: m1, h2: h2, m2: m2, p1: p, p2: p})
	}
	// buildRange — aralığın iki ucunun günü ayrı yazılabilir: "dün 23 ile bugün 6
	// arası", "akşam 11'den bu sabah 6'ya kadar".
	buildRange := func(base time.Time, explicit bool, r clockRange) (from, to time.Time, future bool) {
		for _, d := range anchors {
			if d.at <= r.at || d.at >= r.end {
				continue
			}
			before := false
			for _, e := range anchors {
				before = before || e.at <= r.at
			}
			at := func(day time.Time, h, m int) time.Time {
				return time.Date(day.Year(), day.Month(), day.Day(), h, m, 0, 0, loc)
			}
			to = at(d.day, clockTo24(r.h2, r.p2), r.m2)
			if !before {
				base = d.day
			}
			from = at(base, clockTo24(r.h1, r.p1), r.m1)
			if !before && !from.Before(to) {
				from = from.AddDate(0, 0, -1)
			}
			if from.Before(to) {
				return from, to, from.After(now.Add(-time.Minute))
			}
		}
		return buildOn(base, explicit, r)
	}
	rest := func(a, b int) string {
		r := blankSpan(bare, a, b)
		for _, d := range days { // kıyas tabanı olan gün geri konur
			if d.at > b {
				r = r[:d.at] + s[d.at:d.end] + r[d.end:]
			}
		}
		return strings.Join(strings.Fields(r), " ")
	}
	win := func(from, to time.Time, relative bool, label string) stateWindow {
		if to.After(now) {
			to = now
		}
		if label == "" {
			label = clockLabel(from, to, loc)
		}
		w, _ := windowFrom(from, to, now, label, relative)
		return w
	}
	notYet := func(from, to time.Time) turnClock {
		c := turnClock{Future: clockLabel(from, to, loc)}
		for n := 1; n <= 2; n++ { // en son geçen aynı saatler ("yarın" için bugünkü de gelmemiş olabilir)
			if bf, bt := from.AddDate(0, 0, -n), to.AddDate(0, 0, -n); bf.Before(now.Add(-time.Minute)) {
				c.Back = win(bf, bt, false, "")
				break
			}
		}
		return c
	}
	pair := func(f1, t1, f2, t2 time.Time) turnClock {
		if f2.Before(f1) { // kıyasta yeni pencere ikincidir
			f1, t1, f2, t2 = f2, t2, f1, t1
		}
		base := comparePairBase(f1, t1, f2, minTime(t2, now))
		if base == "" {
			return turnClock{}
		}
		c := turnClock{Win: win(f2, t2, false, ""), Set: true, Base: base}
		if now.Before(t2) && t2.Sub(f2) == t1.Sub(f1) { // bitmemiş pencere tabanın aynı saatleriyle kıyaslanır
			t1 = f1.Add(now.Sub(f2))
		}
		c.BaseWin = win(f1, t1, false, "")
		return c
	}

	pairOnly := follow && prev.RangeExplicit && onlyClockPair(bare)
	rs := clockRanges(bare, len(days) > 0 || part != "", pairOnly)
	if !compare {
		rs = clockLoneRange(bare, rs)
	}
	for i := range rs {
		floor, def := 0, part
		if i == 1 {
			floor, def = rs[0].end, rs[0].p1
		} else if len(rs) == 2 {
			def = ""
			if n := len(parts); n > 0 && parts[0].at > rs[1].at {
				def = part // "6-7 ile 7-8 arası akşam"
			}
		}
		rs[i].p1 = clockPartBefore(parts, rs[i].at, floor, def)
		if !rs[i].mid {
			rs[i].p2 = rs[i].p1
		}
		rs[i] = noonCross(rs[i], rs[i].p1, days)
	}
	switch {
	case len(rs) == 2:
		d1, e1 := dayFor(rs[0].at)
		d2, e2 := dayFor(rs[1].at)
		switch between, after := clockDaysAround(anchors, rs, s); {
		case between != nil && after != nil: // "16-17 bugün, 20-22 dün"
			d1, e1, d2, e2 = between.day, true, after.day, true
		case between != nil && anchors[0].at > rs[0].at: // "16-17:30 ile dün 20-22": gün ikinci aralığındır
			d1, e1 = today, false
		}
		f1, t1, fu1 := buildRange(d1, e1, rs[0])
		f2, t2, fu2 := buildRange(d2, e2, rs[1])
		if fu1 {
			return notYet(f1, t1)
		}
		if fu2 {
			return notYet(f2, t2)
		}
		if len(anchors) == 0 && prevDay.IsZero() && dayStart(f1, loc) != dayStart(f2, loc) { // biri düne kaydıysa ikisi de dündür
			if f1.After(f2) {
				f1, t1 = f1.AddDate(0, 0, -1), t1.AddDate(0, 0, -1)
			} else {
				f2, t2 = f2.AddDate(0, 0, -1), t2.AddDate(0, 0, -1)
			}
		}
		if c := pair(f1, t1, f2, t2); c.Set {
			return c
		}
	case len(rs) == 1 && len(days) == 2 && days[1].at > rs[0].at && compare && days[0].at < rs[0].at:
		// "dün 15-16 ile bugün" — ikinci gün aynı saatler
		f1, t1, _ := build(rs[0].at, rs[0].h1, rs[0].m1, rs[0].h2, rs[0].m2)
		f2, t2, fu := build(days[1].at, rs[0].h1, rs[0].m1, rs[0].h2, rs[0].m2)
		if fu {
			return notYet(f2, t2)
		}
		if c := pair(f1, t1, f2, t2); c.Set {
			return c
		}
	}
	if compare && len(rs) == 0 {
		if w := clockPartPair(s, days, parts, today, tonight); w != nil {
			for _, x := range w {
				if x[0].After(now.Add(-time.Minute)) {
					return notYet(x[0], x[1])
				}
			}
			if c := pair(w[0][0], w[0][1], w[1][0], w[1][1]); c.Set {
				return c
			}
		}
	}
	if compare && (len(rs) == 0 || len(rs) == 1 && !strings.Contains(bare[rs[0].at:rs[0].end], "ara")) {
		if m := clockPairRe.FindStringSubmatchIndex(bare); m != nil {
			h1, m1, ok1 := clockHM(bare, m, 2)
			h2, m2, ok2 := clockHM(bare, m, 6)
			if ok1 && ok2 && (h1 != h2 || m1 != m2 || len(days) == 2) && !clockUnitRe.MatchString(bare[m[7]:]) {
				f1, t1, fu1 := build(m[2], h1, m1, h1+1, m1)
				f2, t2, fu2 := build(m[6], h2, m2, h2+1, m2)
				if fu1 {
					return notYet(f1, t1)
				}
				if fu2 {
					return notYet(f2, t2)
				}
				if len(days) == 0 && dayStart(f1, loc) != dayStart(f2, loc) {
					if f1.After(f2) {
						f1, t1 = f1.AddDate(0, 0, -1), t1.AddDate(0, 0, -1)
					} else {
						f2, t2 = f2.AddDate(0, 0, -1), t2.AddDate(0, 0, -1)
					}
				}
				if c := pair(f1, t1, f2, t2); c.Set {
					return c
				}
			}
		}
	}
	if len(rs) >= 1 {
		r := rs[0]
		base, explicit := dayFor(r.at)
		from, to, fu := buildRange(base, explicit, r)
		if fu {
			return notYet(from, to)
		}
		if p := clockOtherPart(bare, parts, r, compare); p != nil && from.Before(today) { // "dün 20-22'ye bakınca bu akşamüstü nasıl"
			h := clockPartHours[p.key]
			f2, t2 := today.Add(time.Duration(h[0])*time.Hour), today.Add(time.Duration(h[1])*time.Hour)
			if tonight && strings.HasPrefix(p.key, "akşam") {
				f2, t2 = f2.AddDate(0, 0, -1), t2.AddDate(0, 0, -1)
			}
			if f2.After(now.Add(-time.Minute)) {
				return notYet(f2, t2)
			}
			if c := pair(from, to, f2, t2); c.Set {
				return c
			}
		}
		// Kıyas turunun ardından yalnız eski dönemi düzelten söz: yeni pencere kalır,
		// verilen saatler tabandır ("dün akşam demiştim, 18-22 arası ile bak").
		if follow && prev.CompareBase != "" && from.Before(today) && !strings.Contains(s, "bugün") && clockFixAsk(s) {
			f2, t2 := now.Add(-to.Sub(from)), now
			if !prevFrom.IsZero() && !prevFrom.Before(today) {
				f2, t2 = prevFrom, prevTo
			}
			if c := pair(from, to, f2, t2); c.Set {
				if t2.Equal(now) {
					c.Win = win(f2, t2, true, fmtRangeTR(int64(t2.Sub(f2)/time.Second)))
				}
				return c
			}
		}
		return turnClock{Win: win(from, to, false, ""), Set: true, Rest: rest(r.at, r.end)}
	}
	if len(days) == 1 && days[0].day.After(today) && len(rs) == 0 {
		return turnClock{} // "yarın 10'da deploy var, durum nasıl": sorulan pencere değil
	}
	if m := clockSinceRe.FindStringSubmatchIndex(bare); m != nil {
		if h, mi, ok := clockHM(bare, m, 4); ok {
			from, _, fu := build(m[4], h, mi, h+1, mi)
			if fu {
				return notYet(from, from.Add(time.Hour))
			}
			if strings.HasPrefix(bare[m[8]:m[9]], "sonra") && dayStart(from, loc).Before(today) && len(days) > 0 {
				return turnClock{Win: win(from, dayStart(from, loc).AddDate(0, 0, 1), false, ""), Set: true, Rest: rest(m[0], m[1])}
			}
			return turnClock{Win: win(from, now, true, clockSinceLabel(from, loc)), Set: true, Rest: rest(m[0], m[1])}
		}
	}
	if from, ok := clockWordSince(s, now, loc); ok {
		return turnClock{Win: win(from, now, true, clockSinceLabel(from, loc)), Set: true}
	}
	if m := clockSingleRe.FindStringSubmatchIndex(bare); m != nil && (m[2] >= 0 || m[8] >= 0) {
		h, mi, ok := clockHM(bare, m, 4)
		before := strings.TrimSpace(bare[:m[0]])
		if ok && (m[2] >= 0 || m[6] >= 0 && bare[m[5]] == ':' || len(days) > 0 || part != "") &&
			!strings.HasSuffix(before, "son") && !clockUnitRe.MatchString(bare[m[1]:]) {
			from, to, fu := build(m[4], h, mi, h+1, mi)
			if fu {
				return notYet(from, to)
			}
			from, to = from.Add(-30*time.Minute), to.Add(-30*time.Minute) // o saatin etrafı
			return turnClock{Win: win(from, to, false, ""), Set: true, Rest: rest(m[0], m[1])}
		}
	}
	if m := clockAgoRe.FindStringSubmatch(s); m != nil && !compareAgoRe.MatchString(s) && !strings.Contains(s, "deploy") && !strings.Contains(s, "sürüm") {
		// "2 saat önce başladı, hâlâ sürüyor mu": o andan şimdiye.
		if from, ok := clockAgoStart(m, now, loc); ok && clockNowRe.MatchString(s) {
			return turnClock{Win: win(from, now, true, clockSinceLabel(from, loc)), Set: true}
		}
		if w, ok := clockAgoWindow(m, now, loc); ok {
			return turnClock{Win: w, Set: true}
		}
	}
	for _, re := range []*regexp.Regexp{clockLastRe, clockForRe} {
		if m := re.FindStringSubmatch(s); m != nil {
			if n, ok := clockNumber(m[1]); ok {
				rs := int64(n * clockUnits[m[2]].Seconds())
				return turnClock{Win: stateWindow{RangeS: rs, Label: fmtRangeTR(rs)}, Set: true}
			}
		}
	}
	if part == "akşamüstü" {
		from, to, fu := build(len(s), 16, 0, 19, 0)
		if clockTo24(16, part) == 16 && !fu {
			return turnClock{Win: win(from, to, false, ""), Set: true}
		}
	}
	if c, ok := clockDatedDays(clockDatedIn{s: s, days: days, part: part, compare: compare, now: now, loc: loc, prevFrom: prevFrom, prevTo: prevTo}, pair, win); ok {
		if c.Set && c.Base == "" && len(days) == 1 {
			c.Rest = rest(0, 0)
		}
		return c
	}
	// Saatsiz gün dilimi önceki turun o dilimdeki açık saatlerini ezmez.
	if p, ok := dayParts[part]; ok && part != "gece" && len(anchors) == 0 && len(parts) == 1 && !compare && !prevFrom.IsZero() && !clockWholeRe.MatchString(s) {
		a, b := prevDay.Add(time.Duration(p.from)*time.Hour), prevDay.Add(time.Duration(p.to)*time.Hour)
		if !prevFrom.Before(a) && !prevTo.After(b) && prevTo.Sub(prevFrom) < b.Sub(a) {
			return turnClock{Win: stateWindow{RangeS: prev.RangeS, ToMs: prev.WinToMs, Label: clockLabel(prevFrom, prevTo, loc)}, Set: true}
		}
	}
	if w, ok := clockDayPart(s, days, part, now, loc); ok {
		return turnClock{Win: w, Set: true}
	}
	if pinned && len(days) == 0 && part == "" && clockNowRe.MatchString(s) && !clockAdviceRe.MatchString(s) && !guidedRangeRe.MatchString(s) {
		return turnClock{Win: stateWindow{RangeS: 3600, Label: fmtRangeTR(3600)}, Set: true}
	}
	return turnClock{}
}

// clockDayPart — SAF: saatsiz "pazartesi sabahı", "20 kasım akşamı". Göreli
// günler ("dün sabah", "2 gün önce akşam", "geçen salı gecesi") eski yoldadır.
func clockDayPart(s string, days []clockDay, part string, now time.Time, loc *time.Location) (stateWindow, bool) {
	p, ok := dayParts[part]
	if !ok || len(days) != 1 || days[0].end > len(s) {
		return stateWindow{}, false
	}
	said := strings.TrimSpace(s[days[0].at:days[0].end])
	for _, w := range []string{"dün", "bugün", "yar", "geçen", "gecen"} {
		if strings.HasPrefix(said, w) {
			return stateWindow{}, false
		}
	}
	if strings.Contains(said, "gün") {
		return stateWindow{}, false
	}
	hour := func(d time.Time, h int) time.Time { return time.Date(d.Year(), d.Month(), d.Day(), h, 0, 0, 0, loc) }
	a, b := p.from, p.to
	if part == "gece" { // "salı gecesi" = salı 22:00 → ertesi 06:00
		a, b = 22, 30
	}
	d := days[0].day
	if _, weekday := weekdayOf(strings.Trim(said, ".,;!?")); weekday && hour(d, a).After(now) {
		d = d.AddDate(0, 0, -7)
	}
	return windowFrom(hour(d, a), hour(d, b), now, clockLabel(hour(d, a), hour(d, b), loc), false)
}

func clockSinceLabel(from time.Time, loc *time.Location) string {
	f := from.In(loc)
	return f.Format("02/01") + " " + trWeekdayName(f.Weekday()) + " " + f.Format("15:04") + " – şimdi"
}

// onlyClockPair — SAF: metin yalnız iki saat ve dolgu sözcüğü.
func onlyClockPair(s string) bool {
	n := 0
	for _, t := range strings.FieldsFunc(s, func(r rune) bool { return strings.ContainsRune(" ,;?!-–—", r) }) {
		if t[0] >= '0' && t[0] <= '9' {
			n++
		} else if !clockFillers[t] || clockUnits[t] != 0 && t != "saat" {
			return false
		}
	}
	return n == 2
}

// clockWordSince — SAF: "sabahtan beri", "dünden beri", "cumadan bu yana".
func clockWordSince(s string, now time.Time, loc *time.Location) (time.Time, bool) {
	toks := strings.Fields(strings.NewReplacer("?", " ", ".", " ", ",", " ").Replace(s))
	today := dayStart(now, loc)
	for i := 1; i < len(toks); i++ {
		if !(toks[i] == "beri" || toks[i] == "itibaren" || toks[i] == "bu" && i+1 < len(toks) && toks[i+1] == "yana") {
			continue
		}
		w := toks[i-1]
		if (w == "dan" || w == "den" || w == "tan" || w == "ten") && i > 1 {
			w = toks[i-2] + w
		}
		var from time.Time
		switch {
		case strings.HasPrefix(w, "dün"):
			from = today.AddDate(0, 0, -1)
		case strings.HasPrefix(w, "bugün"), strings.HasPrefix(w, "yarısın"):
			from = today
		case strings.HasPrefix(w, "sabah"):
			from = today.Add(6 * time.Hour)
		case strings.HasPrefix(w, "öğle"):
			from = today.Add(12 * time.Hour)
		case strings.HasPrefix(w, "akşam"), strings.HasPrefix(w, "aksam"):
			from = today.Add(18 * time.Hour)
		default:
			wd, ok := weekdayOf(w)
			if !ok {
				return time.Time{}, false
			}
			from = today.AddDate(0, 0, -((int(today.Weekday()) - int(wd) + 7) % 7))
		}
		if i > 1 && (toks[i-2] == "dün") && !strings.HasPrefix(w, "dün") || !from.Before(now) {
			from = from.AddDate(0, 0, -1)
		}
		return from, true
	}
	return time.Time{}, false
}

// clockAgoStart — SAF: "N saat önce"nin başı; yarım saat pay, günde o günün başı.
func clockAgoStart(m []string, now time.Time, loc *time.Location) (time.Time, bool) {
	n, ok := clockNumber(m[2])
	unit := clockUnits[m[3]]
	if f, fok := clockNumber(m[1]); m[1] != "" && fok {
		n = max(n, f)
	}
	switch {
	case !ok || unit == 0:
		return time.Time{}, false
	case unit >= 24*time.Hour:
		return dayStart(now, loc).AddDate(0, 0, -int(n*unit.Hours()/24)), true
	case unit == time.Minute:
		return now.Add(-time.Duration(n*float64(unit)) - 15*time.Minute), true
	}
	return now.Add(-time.Duration(n*float64(unit)) - 30*time.Minute), true
}

// clockAgoWindow — SAF: "2 saat önce" → o anın etrafı; "3-4 saat önce" → aradaki
// pencere; gün ve üstü → o günün tamamı.
func clockAgoWindow(m []string, now time.Time, loc *time.Location) (stateWindow, bool) {
	n, ok := clockNumber(m[2])
	unit := clockUnits[m[3]]
	if !ok || unit == 0 {
		return stateWindow{}, false
	}
	far := n
	if m[1] != "" {
		if f, ok := clockNumber(m[1]); ok {
			n, far = min(n, f), max(n, f)
		}
	}
	var from, to time.Time
	if unit == 24*time.Hour && far == n && n <= 31 {
		return stateWindow{}, false // relativeDayWindow (gün dilimiyle birlikte)
	}
	if unit >= 24*time.Hour {
		day := func(x float64) time.Time {
			return dayStart(now, loc).AddDate(0, 0, -int(x*unit.Hours()/24))
		}
		from, to = day(far), day(n).AddDate(0, 0, 1)
	} else {
		pad := 30 * time.Minute
		if unit == time.Minute {
			pad = 15 * time.Minute
		}
		from, to = now.Add(-time.Duration(far*float64(unit))), now.Add(-time.Duration(n*float64(unit)))
		if far == n {
			from, to = from.Add(-pad), to.Add(pad)
		}
	}
	if to.After(now) {
		to = now
	}
	return windowFrom(from, to, now, clockLabel(from, to, loc), false)
}
