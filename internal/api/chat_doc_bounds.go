package api

// chat_doc_bounds.go — chat_doc_table.go'nun soru yarısı: sorudaki tarih ve sayı
// sınırları. Kesin bir aralığa çevrilemeyen ifade sessizce genişletilmez,
// kullanıcıya sorulur (docBoundsWhy). Saf hesap.

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/wiki"
)

type docBoundKind int

const (
	docBoundDate docBoundKind = iota
	docBoundNumber
)

// docBound — [Lo, Hi) tarih ya da sayı aralığı. Sayıda LoIn / HiIn uçların dahil
// olup olmadığı; nil uç = sınırsız. Or: sayılan öteki aralıklar ("2027 veya
// 2028"); Not: aralığın dışı ("bitmeyecek"). Unsure: çevrilemeyen ifade.
type docBound struct {
	Kind       docBoundKind
	Lo, Hi     *float64
	LoIn, HiIn bool
	Or         []docBound
	Not        bool
	Unsure     string
}

func dayNum(t time.Time) float64 { return float64(t.Unix()) }

func (b docBound) in(v float64) bool {
	if b.Lo != nil && (v < *b.Lo || (v == *b.Lo && !b.LoIn)) {
		return false
	}
	return b.Hi == nil || v < *b.Hi || (v == *b.Hi && b.HiIn)
}

func (b docBound) has(v float64) bool {
	hit := b.in(v)
	for _, o := range b.Or {
		hit = hit || o.in(v)
	}
	return hit != b.Not
}

func (b docBound) text(col string) string {
	out := b.one(col)
	for _, o := range b.Or {
		out += " ya da " + o.one(col)
	}
	if !b.Not {
		return out
	}
	if len(b.Or) == 0 && (b.Lo == nil) != (b.Hi == nil) { // tek uçlu sınırın tersi yine tek uçludur
		return docBound{Kind: b.Kind, Lo: b.Hi, Hi: b.Lo, LoIn: !b.HiIn, HiIn: !b.LoIn}.one(col)
	}
	return "şunun dışı: " + out
}

func (b docBound) one(col string) string {
	f := func(v float64) string {
		if b.Kind == docBoundDate {
			return time.Unix(int64(v), 0).UTC().Format("2006-01-02")
		}
		return strconv.FormatFloat(v, 'f', -1, 64)
	}
	op := func(in bool, s string) string {
		if in {
			return s + "="
		}
		return s
	}
	switch {
	case b.Lo != nil && b.Hi != nil && *b.Lo == *b.Hi:
		return col + " = " + f(*b.Lo)
	case b.Lo != nil && b.Hi != nil:
		return fmt.Sprintf("%s %s %s ve %s %s", col, op(b.LoIn, ">"), f(*b.Lo), op(b.HiIn, "<"), f(*b.Hi))
	case b.Lo != nil:
		return fmt.Sprintf("%s %s %s", col, op(b.LoIn, ">"), f(*b.Lo))
	case b.Hi != nil:
		return fmt.Sprintf("%s %s %s", col, op(b.HiIn, "<"), f(*b.Hi))
	}
	return col
}

// docBoundsWhy — SAF: sınırlar uygulanamıyorsa kullanıcıya sorulan cümle ("" =
// uygulanır). Birbirini dışlayan iki sınır "uyan satır yok" diye bildirilmez:
// büyük olasılıkla soru yanlış okunmuştur.
func docBoundsWhy(bounds []docBound, cols []string) string {
	for i, a := range bounds {
		if a.Unsure != "" {
			return fmt.Sprintf("\"%s\" ifadesini kesin bir tarih aralığına çeviremedim. Başlangıç ve bitiş ayını ya da gününü yazar mısın?", a.Unsure)
		}
		for j, b := range bounds[:i] {
			if cols[i] != cols[j] || a.Kind != b.Kind || a.Not || b.Not || len(a.Or)+len(b.Or) > 0 {
				continue
			}
			none := func(hi, lo docBound) bool {
				return hi.Hi != nil && lo.Lo != nil && (*hi.Hi < *lo.Lo || *hi.Hi == *lo.Lo && !(hi.HiIn && lo.LoIn))
			}
			if none(a, b) || none(b, a) {
				return fmt.Sprintf("Sorudaki iki sınır birlikte sağlanamıyor: %s; %s. Hangisine göre süzeyim?", b.text(cols[j]), a.text(cols[i]))
			}
		}
	}
	return ""
}

const docMonthPat = `(ocak|subat|mart|nisan|mayis|haziran|temmuz|agustos|eylul|ekim|kasim|aralik)`

// docSuf — tarih ya da sayıdan sonra gelen ek ("2027den", "marttan", "16 dan").
const docSuf = `\s?(?:[dt][ae]n|[dt][ae]|n?[iu]n|y?[aeiu])?`

var (
	docISORe     = regexp.MustCompile(`\b(20\d\d)-(\d{1,2})(?:-(\d{1,2}))?` + docSuf + `\b`)
	docDMYRe     = regexp.MustCompile(`\b(\d{1,2})[./](\d{1,2})[./](20\d\d)` + docSuf + `\b`)
	docMonthRe   = regexp.MustCompile(`\b(?:(\d{1,2}) )?` + docMonthPat + `(?: (20\d\d))?` + docSuf + `\b`)
	docYearMonRe = regexp.MustCompile(`\b(20\d\d)(?: yili)? ` + docMonthPat + docSuf + `\b`)
	docYearRe    = regexp.MustCompile(`\b(20\d\d)` + docSuf + `\b`)
	docRelRe     = regexp.MustCompile(`\b(?:onumuzdeki|gelecek|sonraki) (\d{1,3}) (gun|hafta|ay|yil)\w*`)
	docThisRe    = regexp.MustCompile(`\b(bu|gelecek|onumuzdeki) (ay|yil)\b(?: ic\w+)?`)
	// docPartRe — çeyrek ve yarıyıl: "2027'nin ilk çeyreği", "q1 2027".
	docPartRe = regexp.MustCompile(`\b(?:(20\d\d)(?: ?n?[iu]n)?(?: yili\w*)? )?(?:(ilk|birinci|ikinci|ucuncu|dorduncu|son|[1-4]\.?) (ceyre[kg]|yari)\w*|q([1-4]))(?: (20\d\d))?` + docSuf + `\b`)

	docDateRelRe  = regexp.MustCompile(`^ ?(?:tarihi\w* |ayi\w* |yili\w* )?(?:(sonu|basi)\w* )?(once\w*|evvel\w*|kadar|sonra\w*|itibaren)\b`)
	docBetweenRe  = regexp.MustCompile(`^ ?(?:ile|ve|-) ?$`)
	docBetweenEnd = regexp.MustCompile(`^ ?(?:aylari )?(?:aras|aralig)\w+`)
	// docLinkRe — iki tarih aynı sayımın ya da aralığın parçası.
	docLinkRe     = regexp.MustCompile(`^ ?(?:(?:ayi|yili)\w* )?(?:ve|veya|ya da|yahut|ile|-|,)? ?$`)
	docListRe     = regexp.MustCompile(`^ ?(?:(?:ayi|yili)\w* )?(?:ve|veya|ya da|yahut|ile|,) ?$`)
	docEitherRe   = regexp.MustCompile(`^ ?(?:veya|ya da|yahut) ?$`)
	docAblativeRe = regexp.MustCompile(`[dt][ae]n$`)
	docUntilRe    = regexp.MustCompile(`^ ?(?:tarihi\w* |ayi\w* |yili\w* )?(?:(?:sonu|basi)\w* )?kadar\b`)
	// docUnsureRe — yılın belirsiz bir parçası ("2027 sonunda", "ilk 3 ayı").
	docUnsureRe = regexp.MustCompile(`^ ?(?:(?:ilk|son) (?:\w+ )?(?:ay|hafta|gun)\w*|(?:sonun?da|sonlari\w*|basin?da|baslarin?da|ortasi\w*|ortalari\w*)\b)`)
	// docVersionRe — yıl değil ürün sürümü: "windows server 2019".
	docVersionRe = regexp.MustCompile(`\b(?:server|windows|sql|office|exchange|sharepoint|studio|surum\w*|version|v) $`)
	docAralikRe  = regexp.MustCompile(`(?:\b(?:ile|ve|veya|ya da)|[-,]) ?$`)
	// docVerbRe / docVerbNegRe — tarih sınırının fiili ve olumsuzu
	// ("bitmeyecek"); "bitmiş" olumludur.
	docVerbRe    = regexp.MustCompile(`\b(?:bit|dol|erec|eren|ermi|ermey|basla|basliy)\w*`)
	docVerbNegRe = regexp.MustCompile(`^(?:bit|dol|er|basla)m(?:[ea](?:y|m|z|di)|[iu]y)\w*`)

	docNum       = `(\d+(?:[.,]\d+)?)`
	docNumUnitRe = regexp.MustCompile(`\d(?: ?)(?:ms|sn|saniye|dakika|dk|saat|gun|hafta|%)|%|yuzde`)
	docNumRes    = []struct {
		re   *regexp.Regexp
		lo   bool
		in   bool
		both bool
	}{
		{re: regexp.MustCompile(`\b` + docNum + `(?: ?(?:ile|ve|-) ?)` + docNum + `(?: \w+)? aras\w+`), both: true, in: true},
		{re: regexp.MustCompile(`(?:\ben az|>=) ?` + docNum), lo: true, in: true},
		{re: regexp.MustCompile(`(?:\ben (?:fazla|cok)|<=) ?` + docNum), in: true},
		{re: regexp.MustCompile(`\b` + docNum + ` (?:ve|veya|ya da) (?:uzeri\w*|ustu\w*|daha fazla\w*)`), lo: true, in: true},
		{re: regexp.MustCompile(`\b` + docNum + ` (?:ve|veya|ya da) (?:alti\w*|daha az\w*)`), in: true},
		{re: regexp.MustCompile(`\b` + docNum + docSuf + `(?: daha)? (?:fazla|buyuk|yuksek|cok|uzeri|ustu)\w*`), lo: true},
		{re: regexp.MustCompile(`\b` + docNum + docSuf + `(?: daha)? (?:az|kucuk|dusuk|alti)\w*`)},
		{re: regexp.MustCompile(`> ?` + docNum), lo: true},
		{re: regexp.MustCompile(`< ?` + docNum)},
	}
)

// docAskText — SAF: katlanmış, kesme işareti boşluk olmuş soru.
func docAskText(q string) string {
	f := strings.NewReplacer("'", " ", "’", " ", "–", "-").Replace(wiki.Fold(q))
	return strings.Join(strings.Fields(f), " ")
}

// docDateSpan — sorudaki bir dönem. year: yılı soruda yazılı; whole: yılın
// tamamı; rel: "bu ay", "gelecek 3 ay" gibi şimdiye göre kurulan dönem.
type docDateSpan struct {
	at, end          int
	lo, hi           time.Time
	year, whole, rel bool
}

func (s *docDateSpan) shift(years int) {
	s.lo, s.hi = s.lo.AddDate(years, 0, 0), s.hi.AddDate(years, 0, 0)
}

// docVersionYear — SAF: "server 2019" gibi, yılın bir ürün adının parçası olduğu
// yer: öncesindeki sözcük ürün adı ya da ikisi birlikte bir hücrede geçiyor.
func docVersionYear(before, year string, tables []*docTable) bool {
	if docVersionRe.MatchString(before) {
		return true
	}
	w := strings.Fields(before)
	if len(w) == 0 {
		return false
	}
	pair := " " + w[len(w)-1] + " " + year + " "
	for _, t := range tables {
		for _, r := range t.Rows {
			for _, c := range r.Cells {
				if strings.Contains(c.Val, year) && strings.Contains(foldWords(c.Val), pair) {
					return true
				}
			}
		}
	}
	return false
}

// docDateSpans — SAF: metindeki gün / ay / çeyrek / yıl ifadeleri, sırayla;
// yazılmayan yıl komşu dönemden tamamlanır ("ocak ile mart 2028").
func docDateSpans(text string, now time.Time, tables []*docTable) []docDateSpan {
	var out []docDateSpan
	put := func(s docDateSpan) {
		for _, o := range out {
			if s.at < o.end && o.at < s.end {
				return
			}
		}
		out = append(out, s)
	}
	add := func(m []int, y, mo, d int) {
		if mo < 0 || mo > 12 || d > 31 {
			return
		}
		s := docDateSpan{at: m[0], end: m[1], year: y > 0, whole: mo == 0}
		if y == 0 {
			y = now.Year()
		}
		s.lo = time.Date(y, time.Month(max(mo, 1)), max(d, 1), 0, 0, 0, 0, time.UTC)
		switch {
		case d > 0:
			s.hi = s.lo.AddDate(0, 0, 1)
		case mo > 0:
			s.hi = s.lo.AddDate(0, 1, 0)
		default:
			s.hi = s.lo.AddDate(1, 0, 0)
		}
		put(s)
	}
	g := func(m []int, i int) string {
		if m[2*i] < 0 {
			return ""
		}
		return text[m[2*i]:m[2*i+1]]
	}
	n := func(s string) int { v, _ := strconv.Atoi(strings.TrimSuffix(s, ".")); return v }

	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	for _, m := range docRelRe.FindAllStringSubmatchIndex(text, -1) {
		k, hi := n(g(m, 1)), today
		switch g(m, 2) {
		case "gun":
			hi = today.AddDate(0, 0, k)
		case "hafta":
			hi = today.AddDate(0, 0, 7*k)
		case "ay":
			hi = today.AddDate(0, k, 0)
		default:
			hi = today.AddDate(k, 0, 0)
		}
		put(docDateSpan{at: m[0], end: m[1], lo: today, hi: hi.AddDate(0, 0, 1), year: true, rel: true})
	}
	for _, m := range docThisRe.FindAllStringSubmatchIndex(text, -1) {
		s := docDateSpan{at: m[0], end: m[1], year: true, rel: true, whole: g(m, 2) == "yil"}
		dy, dm := 0, 1
		s.lo = time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
		if s.whole {
			s.lo, dy, dm = time.Date(now.Year(), 1, 1, 0, 0, 0, 0, time.UTC), 1, 0
		}
		if g(m, 1) != "bu" {
			s.lo = s.lo.AddDate(dy, dm, 0)
		}
		s.hi = s.lo.AddDate(dy, dm, 0)
		put(s)
	}
	for _, m := range docPartRe.FindAllStringSubmatchIndex(text, -1) {
		size, count := 3, 4
		if g(m, 3) == "yari" {
			size, count = 6, 2
		}
		k := map[string]int{"ilk": 1, "birinci": 1, "ikinci": 2, "ucuncu": 3, "dorduncu": 4, "son": count}[g(m, 2)]
		if k == 0 {
			k = max(n(g(m, 2)), n(g(m, 4)))
		}
		y := max(n(g(m, 1)), n(g(m, 5)))
		if k < 1 || k > count {
			continue
		}
		s := docDateSpan{at: m[0], end: m[1], year: y > 0}
		if y == 0 {
			y = now.Year()
		}
		s.lo = time.Date(y, time.Month((k-1)*size+1), 1, 0, 0, 0, 0, time.UTC)
		s.hi = s.lo.AddDate(0, size, 0)
		put(s)
	}
	for _, m := range docISORe.FindAllStringSubmatchIndex(text, -1) {
		add(m, n(g(m, 1)), n(g(m, 2)), n(g(m, 3)))
	}
	for _, m := range docDMYRe.FindAllStringSubmatchIndex(text, -1) {
		add(m, n(g(m, 3)), n(g(m, 2)), n(g(m, 1)))
	}
	for _, m := range docYearMonRe.FindAllStringSubmatchIndex(text, -1) {
		add(m, n(g(m, 1)), int(absMonthsTR[g(m, 2)]), 0)
	}
	for _, m := range docMonthRe.FindAllStringSubmatchIndex(text, -1) {
		mon, y := g(m, 2), n(g(m, 3))
		if mon == "aralik" && g(m, 1) == "" && y == 0 && !docAralikRe.MatchString(text[:m[0]]) &&
			!strings.HasPrefix(strings.TrimLeft(text[m[1]:], " "), "ile ") {
			continue // "o aralıkta" ay değildir
		}
		add(m, y, int(absMonthsTR[mon]), n(g(m, 1)))
	}
	for _, m := range docYearRe.FindAllStringSubmatchIndex(text, -1) {
		if !docVersionYear(text[:m[0]], g(m, 1), tables) {
			add(m, n(g(m, 1)), 0, 0)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].at < out[j].at })
	linked := func(i int) bool { return docLinkRe.MatchString(text[out[i].end:out[i+1].at]) }
	for i := len(out) - 2; i >= 0; i-- {
		if a, b := &out[i], out[i+1]; !a.year && b.year && !b.rel && linked(i) {
			if a.shift(b.lo.Year() - a.lo.Year()); a.lo.After(b.lo) {
				a.shift(-1)
			}
			a.year = true
		}
	}
	for i := 1; i < len(out); i++ {
		if a, b := out[i-1], &out[i]; a.year && !b.year && linked(i-1) {
			if b.shift(a.lo.Year() - b.lo.Year()); b.lo.Before(a.lo) {
				b.shift(1)
			}
			b.year = true
		}
	}
	return out
}

// docItem — metindeki yeriyle bir sınır; plain: yalın dönem ("mart 2027'de").
type docItem struct {
	docBound
	at, end int
	plain   bool
}

// docDateItems — SAF: dönemler ve yanlarındaki söz ("önce", "arasında").
func docDateItems(text string, spans []docDateSpan) []docItem {
	var out []docItem
	p := func(t time.Time) *float64 { v := dayNum(t); return &v }
	add := func(lo, hi *float64, at, end int, plain bool) *docItem {
		out = append(out, docItem{docBound{Kind: docBoundDate, Lo: lo, Hi: hi, LoIn: true}, at, end, plain})
		return &out[len(out)-1]
	}
	for i := 0; i < len(spans); i++ {
		s := spans[i]
		if i+1 < len(spans) {
			next := spans[i+1]
			gap := text[s.end:next.at]
			m := docBetweenEnd.FindStringIndex(text[next.end:])
			if dash := strings.TrimSpace(gap) == "-"; docBetweenRe.MatchString(gap) && (m != nil || dash) {
				if !next.year && next.lo.Before(s.lo) {
					next.shift(1) // "kasım ile mart arasında" yıl dönümünü aşar
				}
				if next.lo.Before(s.lo) {
					s.lo, s.hi, next.lo, next.hi = next.lo, next.hi, s.lo, s.hi
				}
				end := next.end
				if m != nil {
					end += m[1]
				}
				add(p(s.lo), p(next.hi), s.at, end, true)
				i++
				continue
			}
			if strings.TrimSpace(gap) == "" && docAblativeRe.MatchString(text[s.at:s.end]) && docUntilRe.MatchString(text[next.end:]) {
				add(p(s.lo), nil, s.at, s.end, false) // "marttan hazirana kadar"
				continue
			}
		}
		after := text[s.end:]
		m := docDateRelRe.FindStringSubmatchIndex(after)
		if s.rel || m == nil {
			it := add(p(s.lo), p(s.hi), s.at, s.end, true)
			if u := docUnsureRe.FindString(after); u != "" && s.whole && !s.rel {
				it.Unsure = strings.TrimSpace(text[s.at:s.end] + u)
				it.end += len(u)
			}
			continue
		}
		edge := ""
		if m[2] >= 0 {
			edge = after[m[2]:m[3]]
		}
		end := s.end + m[1]
		switch rel := after[m[4]:m[5]]; {
		case strings.HasPrefix(rel, "sonra"):
			if edge == "basi" {
				add(p(s.lo), nil, s.at, end, false)
			} else {
				add(p(s.hi), nil, s.at, end, false)
			}
		case rel == "itibaren":
			if edge == "sonu" {
				add(p(s.hi), nil, s.at, end, false)
			} else {
				add(p(s.lo), nil, s.at, end, false)
			}
		case edge == "sonu", edge == "" && rel == "kadar" && s.hi.Sub(s.lo) <= 24*time.Hour:
			add(nil, p(s.hi), s.at, end, false)
		default: // önce, evvel, kadar
			add(nil, p(s.lo), s.at, end, false)
		}
	}
	return out
}

// docJoinItems — SAF: sayılan dönemler ("2027 ve 2028") ve "veya" ile bağlanan
// sınırlar tek sınırın seçenekleridir; kesişimleri alınmaz.
func docJoinItems(text string, items []docItem) []docItem {
	var out []docItem
	for _, it := range items {
		if n := len(out); n > 0 {
			last := &out[n-1]
			gap := text[last.end:it.at]
			if last.plain && it.plain && docListRe.MatchString(gap) || docEitherRe.MatchString(gap) {
				last.Or = append(last.Or, it.docBound)
				last.end = it.end
				if last.Unsure == "" {
					last.Unsure = it.Unsure
				}
				continue
			}
		}
		out = append(out, it)
	}
	return out
}

// docNegateDates — SAF: "bitmeyecek", "2027 hariç" sınırı tersine çevirir.
// Sınırın fiili kendisinden sonra gelen ilk, yoksa önceki son bitiş /
// başlangıç fiilidir.
func docNegateDates(text string, items []docItem) {
	verbs := docVerbRe.FindAllStringIndex(text, -1)
	for i := range items {
		it := &items[i]
		if m := docNegAfterRe.FindStringIndex(text[it.end:]); m != nil {
			it.Not, it.end = true, it.end+m[1]
			continue
		}
		verb := ""
		for _, v := range verbs {
			if verb = text[v[0]:v[1]]; v[0] >= it.end {
				break
			}
		}
		it.Not = docVerbNegRe.MatchString(verb)
	}
}

// docNumberItems — SAF: sayı sınırları, hepsi; önce yazılan kalıp kazanır.
func docNumberItems(text string) []docItem {
	var out []docItem
	num := func(a, b int) float64 {
		v, _ := strconv.ParseFloat(strings.ReplaceAll(text[a:b], ",", "."), 64)
		return v
	}
	for _, c := range docNumRes {
		for _, m := range c.re.FindAllStringSubmatchIndex(text, -1) {
			taken := false
			for _, o := range out {
				taken = taken || m[0] < o.end && o.at < m[1]
			}
			if taken {
				continue
			}
			v := num(m[2], m[3])
			b := docBound{Kind: docBoundNumber}
			switch {
			case c.both:
				w := num(m[4], m[5])
				if w < v {
					v, w = w, v
				}
				b.Lo, b.Hi, b.LoIn, b.HiIn = &v, &w, true, true
			case c.lo:
				b.Lo, b.LoIn = &v, c.in
			default:
				b.Hi, b.HiIn = &v, c.in
			}
			out = append(out, docItem{b, m[0], m[1], false})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].at < out[j].at })
	out = docJoinItems(text, out)
	for i := range out {
		if m := docNegAfterRe.FindStringIndex(text[out[i].end:]); m != nil {
			out[i].Not, out[i].end = true, out[i].end+m[1]
		}
	}
	return out
}

// docBounds — SAF: sorudaki tarih ve sayı aralıkları; rest = aralık metni çıkmış
// soru (sütun adı buradan aranır). tables: hücrede geçen ürün sürümünü yıldan
// ayırmak için.
func docBounds(question string, now time.Time, tables ...*docTable) (bounds []docBound, rest string) {
	text := docAskText(question)
	take := func(items []docItem) {
		for i := len(items) - 1; i >= 0; i-- {
			text = text[:items[i].at] + " " + text[items[i].end:]
		}
		for _, it := range items {
			bounds = append(bounds, it.docBound)
		}
		text = strings.Join(strings.Fields(text), " ")
	}
	dates := docJoinItems(text, docDateItems(text, docDateSpans(text, now.UTC(), tables)))
	docNegateDates(text, dates)
	take(dates)
	if docNumUnitRe.MatchString(text) {
		return bounds, text // birimli eşik ("500 ms'den yavaş", "%5") tablo sayısı değil
	}
	take(docNumberItems(text))
	return bounds, text
}
