package api

// chat_doc_table.go — v2 sohbetin yüklü tablolarda süzmesi ve eşlemesi. Sayfaya
// sığmayan envanterde "desteği mart 2027'den önce bitecek sunucular" ya da
// "X hangi sunucularda" sorusunu model değil sunucu cevaplar: sütunu adından,
// sınırı sorudan bulur, satırları süzer; iki tabloyu ortak kimlik sütunundan
// eşler. Sütun ya da anahtar belirsizse tahmin etmez, belirsizliği yazar.
// Uygulanan süzme ve anahtar her cevapta görünür (docRowMatch.Note).
//
// Saf hesap; okuma chat_doc_table_read.go'da.

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/cilcenk/coremetry/internal/rag"
	"github.com/cilcenk/coremetry/internal/wiki"
)

// ── tablolar ────────────────────────────────────────────────────────────────

type docTable struct {
	Doc, URL, Sheet string
	Cols            []string
	Rows            []docRowMatch
}

func (t *docTable) title() string {
	d := t.Doc
	for _, ext := range []string{".xlsx", ".csv"} {
		d = strings.TrimSuffix(d, ext)
	}
	return d
}

// buildDocTables — SAF: belge + sayfa başına bir tablo.
func buildDocTables(chunks []docRowChunk) []*docTable {
	var out []*docTable
	at := map[string]*docTable{}
	seen := map[string]bool{}
	for _, c := range chunks {
		for _, r := range rag.ParseTableRows(c.Text) {
			k := c.Title + "\x00" + c.Path + "\x00" + r.Sheet
			t := at[k]
			if t == nil {
				t = &docTable{Doc: c.Title, URL: c.URL, Sheet: r.Sheet}
				at[k] = t
				out = append(out, t)
			}
			if rk := fmt.Sprintf("%s\x00%d", k, r.Row); seen[rk] {
				continue
			} else {
				seen[rk] = true
			}
			for _, cell := range r.Cells {
				if !containsStr(t.Cols, cell.Key) {
					t.Cols = append(t.Cols, cell.Key)
				}
			}
			t.Rows = append(t.Rows, docRowMatch{Doc: c.Title, URL: c.URL, TableRow: r})
		}
	}
	return out
}

func docCell(r docRowMatch, col string) string {
	for _, c := range r.Cells {
		if c.Key == col {
			return c.Val
		}
	}
	return ""
}

// ── sorudaki sınırlar ───────────────────────────────────────────────────────

type docBoundKind int

const (
	docBoundDate docBoundKind = iota
	docBoundNumber
)

// docBound — [Lo, Hi) tarih ya da sayı aralığı. Sayıda LoIn / HiIn uçların dahil
// olup olmadığı; nil uç = sınırsız.
type docBound struct {
	Kind       docBoundKind
	Lo, Hi     *float64
	LoIn, HiIn bool
}

func dayNum(t time.Time) float64 { return float64(t.Unix()) }

func (b docBound) has(v float64) bool {
	if b.Lo != nil && (v < *b.Lo || (v == *b.Lo && !b.LoIn)) {
		return false
	}
	return b.Hi == nil || v < *b.Hi || (v == *b.Hi && b.HiIn)
}

func (b docBound) text(col string) string {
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

const docMonthPat = `(ocak|subat|mart|nisan|mayis|haziran|temmuz|agustos|eylul|ekim|kasim|aralik)`

// docSuf — tarih ya da sayıdan sonra gelen ek ("2027den", "marttan", "16 dan").
const docSuf = `\s?(?:[dt][ae]n|[dt][ae]|n?[iu]n|y?[aeiu])?`

var (
	docISORe      = regexp.MustCompile(`\b(20\d\d)-(\d{1,2})(?:-(\d{1,2}))?` + docSuf + `\b`)
	docDMYRe      = regexp.MustCompile(`\b(\d{1,2})[./](\d{1,2})[./](20\d\d)` + docSuf + `\b`)
	docMonthRe    = regexp.MustCompile(`\b(?:(\d{1,2}) )?` + docMonthPat + `(?: (20\d\d))?` + docSuf + `\b`)
	docYearMonRe  = regexp.MustCompile(`\b(20\d\d)(?: yili)? ` + docMonthPat + docSuf + `\b`)
	docYearRe     = regexp.MustCompile(`\b(20\d\d)` + docSuf + `\b`)
	docRelRe      = regexp.MustCompile(`\b(?:onumuzdeki|gelecek|sonraki) (\d{1,3}) (gun|hafta|ay|yil)\w*`)
	docThisRe     = regexp.MustCompile(`\b(bu|gelecek|onumuzdeki) (ay|yil)\b(?: ic\w+)?`)
	docDateRelRe  = regexp.MustCompile(`^ ?(?:tarihi\w* |ayi\w* |yili\w* )?(sonu\w* kadar|once\w*|evvel\w*|kadar|sonra\w*|itibaren)\b`)
	docBetweenRe  = regexp.MustCompile(`^ ?(?:ile|ve|-) ?$`)
	docBetweenEnd = regexp.MustCompile(`^ ?aras\w+`)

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

type docDateSpan struct {
	at, end int
	lo, hi  time.Time
}

// docDateSpans — SAF: metindeki gün / ay / yıl ifadeleri, sırayla.
func docDateSpans(text string, now time.Time) []docDateSpan {
	var out []docDateSpan
	add := func(m []int, y, mo, d int) {
		for _, s := range out {
			if m[0] < s.end && s.at < m[1] {
				return
			}
		}
		if mo < 0 || mo > 12 || d > 31 {
			return
		}
		lo := time.Date(y, time.Month(max(mo, 1)), max(d, 1), 0, 0, 0, 0, time.UTC)
		hi := lo.AddDate(1, 0, 0)
		if d > 0 {
			hi = lo.AddDate(0, 0, 1)
		} else if mo > 0 {
			hi = lo.AddDate(0, 1, 0)
		}
		out = append(out, docDateSpan{m[0], m[1], lo, hi})
	}
	g := func(m []int, i int) string {
		if m[2*i] < 0 {
			return ""
		}
		return text[m[2*i]:m[2*i+1]]
	}
	n := func(s string) int { v, _ := strconv.Atoi(s); return v }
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
		if mon == "aralik" && g(m, 1) == "" && y == 0 {
			continue // "o aralıkta" ay değildir
		}
		if y == 0 {
			y = now.Year()
		}
		add(m, y, int(absMonthsTR[mon]), n(g(m, 1)))
	}
	for _, m := range docYearRe.FindAllStringSubmatchIndex(text, -1) {
		add(m, n(g(m, 1)), 0, 0)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].at < out[j].at })
	return out
}

// docBounds — SAF: sorudaki tarih ve sayı aralıkları; rest = aralık metni çıkmış
// soru (sütun adı buradan aranır).
func docBounds(question string, now time.Time) (bounds []docBound, rest string) {
	text := docAskText(question)
	now = now.UTC()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	p := func(t time.Time) *float64 { v := dayNum(t); return &v }
	date := func(lo, hi *float64) {
		bounds = append(bounds, docBound{Kind: docBoundDate, Lo: lo, Hi: hi, LoIn: true})
	}
	type cut struct{ a, b int }
	var cuts []cut
	for _, m := range docRelRe.FindAllStringSubmatchIndex(text, -1) {
		n, _ := strconv.Atoi(text[m[2]:m[3]])
		hi := today
		switch text[m[4]:m[5]] {
		case "gun":
			hi = today.AddDate(0, 0, n)
		case "hafta":
			hi = today.AddDate(0, 0, 7*n)
		case "ay":
			hi = today.AddDate(0, n, 0)
		default:
			hi = today.AddDate(n, 0, 0)
		}
		date(p(today), p(hi.AddDate(0, 0, 1)))
		cuts = append(cuts, cut{m[0], m[1]})
	}
	for _, m := range docThisRe.FindAllStringSubmatchIndex(text, -1) {
		next := text[m[2]:m[3]] != "bu"
		lo := time.Date(now.Year(), 1, 1, 0, 0, 0, 0, time.UTC)
		dy, dm := 1, 0
		if text[m[4]:m[5]] == "ay" {
			lo, dy, dm = time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC), 0, 1
		}
		if next {
			lo = lo.AddDate(dy, dm, 0)
		}
		date(p(lo), p(lo.AddDate(dy, dm, 0)))
		cuts = append(cuts, cut{m[0], m[1]})
	}
	spans := docDateSpans(text, now)
	for i := 0; i < len(spans); i++ {
		s := spans[i]
		if i+1 < len(spans) && docBetweenRe.MatchString(text[s.end:spans[i+1].at]) {
			if m := docBetweenEnd.FindStringIndex(text[spans[i+1].end:]); m != nil {
				date(p(s.lo), p(spans[i+1].hi))
				cuts = append(cuts, cut{s.at, spans[i+1].end + m[1]})
				i++
				continue
			}
		}
		m := docDateRelRe.FindStringSubmatchIndex(text[s.end:])
		if m == nil {
			date(p(s.lo), p(s.hi))
			cuts = append(cuts, cut{s.at, s.end})
			continue
		}
		switch rel := text[s.end+m[2] : s.end+m[3]]; {
		case strings.HasPrefix(rel, "sonu"), rel == "kadar" && s.hi.Sub(s.lo) <= 24*time.Hour:
			date(nil, p(s.hi))
		case strings.HasPrefix(rel, "sonra"):
			date(p(s.hi), nil)
		case rel == "itibaren":
			date(p(s.lo), nil)
		default: // önce, evvel, kadar
			date(nil, p(s.lo))
		}
		cuts = append(cuts, cut{s.at, s.end + m[1]})
	}
	strip := func(t string, cs []cut) string {
		sort.Slice(cs, func(i, j int) bool { return cs[i].a > cs[j].a })
		for _, c := range cs {
			if c.b <= len(t) && c.a <= c.b {
				t = t[:c.a] + " " + t[c.b:]
			}
		}
		return strings.Join(strings.Fields(t), " ")
	}
	text = strip(text, cuts)
	if docNumUnitRe.MatchString(text) {
		return bounds, text // birimli eşik ("500 ms'den yavaş", "%5") tablo sayısı değil
	}
	for _, c := range docNumRes {
		m := c.re.FindStringSubmatchIndex(text)
		if m == nil {
			continue
		}
		v, _ := strconv.ParseFloat(strings.ReplaceAll(text[m[2]:m[3]], ",", "."), 64)
		b := docBound{Kind: docBoundNumber}
		switch {
		case c.both:
			w, _ := strconv.ParseFloat(strings.ReplaceAll(text[m[4]:m[5]], ",", "."), 64)
			b.Lo, b.Hi, b.LoIn, b.HiIn = &v, &w, true, true
		case c.lo:
			b.Lo, b.LoIn = &v, c.in
		default:
			b.Hi, b.HiIn = &v, c.in
		}
		bounds = append(bounds, b)
		text = strip(text, []cut{{m[0], m[1]}})
		break
	}
	return bounds, text
}

// ── hücre değeri ────────────────────────────────────────────────────────────

var docSerialCue = []string{"tarih", "date", "bitis", "baslangic", "destek", "son", "eol", "garanti"}

// docCellDate — SAF: hücre tarihi. Excel tarihi seri sayısı olarak saklanır;
// yalnız tarih anlatan sütun başlığında tarihe çevrilir.
func docCellDate(col, v string) (time.Time, bool) {
	v = strings.TrimSpace(v)
	for _, l := range []string{"2006-01-02", "2006-01-02 15:04:05", "2006-01-02T15:04:05Z07:00", "02.01.2006", "2.1.2006", "02/01/2006", "2/1/2006", "2006/01/02", "2006-01"} {
		if t, err := time.Parse(l, v); err == nil {
			return t.UTC(), true
		}
	}
	if n, err := strconv.ParseFloat(v, 64); err == nil && n >= 30000 && n < 80000 && tokenHasPrefix(docWords(col), docSerialCue...) {
		return time.Date(1899, 12, 30, 0, 0, 0, 0, time.UTC).AddDate(0, 0, int(n)), true
	}
	return time.Time{}, false
}

func docCellNumber(v string) (float64, bool) {
	n, err := strconv.ParseFloat(strings.ReplaceAll(strings.TrimSpace(v), ",", "."), 64)
	return n, err == nil
}

func docCellValue(kind docBoundKind, col, v string) (float64, bool) {
	t, isDate := docCellDate(col, v)
	if kind == docBoundDate {
		return dayNum(t), isDate
	}
	n, ok := docCellNumber(v)
	return n, ok && !isDate
}

// docColumnIs — SAF: dolu hücrelerin çoğu (en az %60) bu türden mi.
func docColumnIs(t *docTable, col string, kind docBoundKind) bool {
	full, hit := 0, 0
	for _, r := range t.Rows {
		v := docCell(r, col)
		if v == "" {
			continue
		}
		full++
		if _, ok := docCellValue(kind, col, v); ok {
			hit++
		}
	}
	return full > 0 && hit*10 >= full*6
}

// ── sütun eşleme ────────────────────────────────────────────────────────────

func docWords(s string) []string {
	return strings.FieldsFunc(wiki.Fold(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
}

// docWordIs — SAF: sorudaki çekimli sözcük başlık sözcüğü mü ("desteği" ↔
// "Destek", "sunucularda" ↔ "Sunucu", "ekibi" ↔ "Ekip").
func docWordIs(word, head string) bool {
	n := len(head)
	if n < 3 || len(word) < 3 {
		return word == head
	}
	if n == 3 {
		return strings.HasPrefix(word, head) && len(word) <= n+4
	}
	// son ünsüz yumuşar: k→g, p→b, t→d, ç→c (katlanmış c)
	stem := head[:n-1]
	if !strings.HasPrefix(word, stem) {
		return false
	}
	if len(word) == n-1 {
		return false
	}
	soft := map[byte]byte{'k': 'g', 'p': 'b', 't': 'd'}
	return word[n-1] == head[n-1] || word[n-1] == soft[head[n-1]]
}

func docNamed(words []string, name string) int {
	n := 0
	for _, h := range docWords(name) {
		for _, w := range words {
			if docWordIs(w, h) {
				n++
				break
			}
		}
	}
	return n
}

// docBoundColumn — SAF: aralığın sütunu. Adı geçen sütun; tarihte ad geçmiyorsa
// tablo konusu anılmış ve tek tarih sütunu varsa o. tie: belirsiz adaylar.
func docBoundColumn(t *docTable, b docBound, words []string, subject bool) (col string, score int, tie []string) {
	var typed []string
	for _, c := range t.Cols {
		if !docColumnIs(t, c, b.Kind) {
			continue
		}
		typed = append(typed, c)
		switch s := docNamed(words, c); {
		case s == 0:
		case s > score:
			col, score, tie = c, s, []string{c}
		case s == score:
			tie = append(tie, c)
		}
	}
	if score == 0 && b.Kind == docBoundDate && subject {
		if len(typed) == 1 {
			return typed[0], 1, nil
		}
		return "", 0, typed
	}
	if len(tie) > 1 {
		return "", score, tie
	}
	return col, score, nil
}

// docEqual — SAF: sorudaki ifadeye birebir eşit hücre değerleri (sütun → değerler).
// Başlık ya da tablo adıyla aynı sözcük değer sayılmaz.
func docEqual(t *docTable, rest string) map[string][]string {
	fq := foldWords(rest)
	out := map[string][]string{}
	for _, c := range t.Cols {
		seen := map[string]bool{}
		for _, r := range t.Rows {
			raw := docCell(r, c)
			fv := foldWords(raw)
			v := strings.TrimSpace(fv)
			if seen[v] || len([]rune(v)) < 3 || isDigitsOnly(v) || !strings.Contains(fq, fv) {
				continue
			}
			seen[v] = true
			if ws := strings.Fields(v); len(ws) == 1 && (docNamed(ws, t.title()) > 0 || docNamed(ws, strings.Join(t.Cols, " ")) > 0) {
				continue
			}
			out[c] = append(out[c], raw)
		}
	}
	return out
}

func docKeep(rows []docRowMatch, eq map[string][]string) []docRowMatch {
	if len(eq) == 0 {
		return rows
	}
	var out []docRowMatch
	for _, r := range rows {
		ok := true
		for c, vals := range eq {
			hit := false
			for _, v := range vals {
				hit = hit || foldWords(v) == foldWords(docCell(r, c))
			}
			ok = ok && hit
		}
		if ok {
			out = append(out, r)
		}
	}
	return out
}

func docEqualText(t *docTable, eq map[string][]string) []string {
	var out []string
	for _, c := range t.Cols {
		if v := eq[c]; len(v) > 0 {
			out = append(out, c+" = "+strings.Join(v, " ya da "))
		}
	}
	return out
}

// ── iki tabloyu eşleme ──────────────────────────────────────────────────────

var docKeyWords = []string{"kod", "code", "kimlik", "id", "no", "key", "host", "hostname", "sunucu", "server", "servis", "service"}

// docUnique — SAF: sütun tabloda satırı tek başına belirliyor mu.
func docUnique(t *docTable, col string) bool {
	seen := map[string]bool{}
	for _, r := range t.Rows {
		v := foldWords(docCell(r, col))
		if strings.TrimSpace(v) == "" {
			continue
		}
		if seen[v] {
			return false
		}
		seen[v] = true
	}
	return len(seen) > 0
}

type docJoin struct {
	Key  string // iki tablodaki ortak sütun adı
	Vals []string
	Rows []docRowMatch
	Why  string // eşlenemedi: gerekçe
}

// joinDocRows — SAF: from satırlarından to tablosunun satırları. Anahtar iki
// tabloda aynı adlı, birinde satırı tek başına belirleyen sütundur: yalnız ortak
// olan (Ekip gibi) sütunla eşlemek alakasız satırları bağlar. Birden çok anahtar
// aynı satırları vermiyorsa kod / kimlik adlı tek anahtar seçilir, o da yoksa
// eşleme yapılmaz.
func joinDocRows(from []docRowMatch, a, b *docTable) docJoin {
	norm := func(c string) string { return strings.Join(docWords(c), " ") }
	var common []string
	var keys []docJoin
	for _, ca := range a.Cols {
		for _, cb := range b.Cols {
			if norm(ca) != norm(cb) {
				continue
			}
			common = append(common, ca)
			if !docUnique(a, ca) && !docUnique(b, cb) {
				continue
			}
			j := docJoin{Key: ca}
			want := map[string]bool{}
			for _, r := range from {
				if v := docCell(r, ca); v != "" && !want[foldWords(v)] {
					want[foldWords(v)] = true
					j.Vals = append(j.Vals, v)
				}
			}
			for _, r := range b.Rows {
				if v := docCell(r, cb); v != "" && want[foldWords(v)] {
					j.Rows = append(j.Rows, r)
				}
			}
			keys = append(keys, j)
		}
	}
	names := func(js []docJoin) string {
		var out []string
		for _, j := range js {
			out = append(out, fmt.Sprintf("%s (%d satır)", j.Key, len(j.Rows)))
		}
		return strings.Join(out, ", ")
	}
	switch {
	case len(common) == 0:
		return docJoin{Why: fmt.Sprintf("%s ile %s arasında ortak sütun yok; eşleme yapılmadı.", a.title(), b.title())}
	case len(keys) == 0:
		return docJoin{Why: fmt.Sprintf("%s ile %s arasında ortak sütun yalnız %s; kayıtları tek tek belirlemediği için eşleme yapılmadı.", a.title(), b.title(), strings.Join(common, ", "))}
	}
	same := true
	sig := func(j docJoin) string {
		var b strings.Builder
		for _, r := range j.Rows {
			fmt.Fprintf(&b, "%d,", r.Row)
		}
		return b.String()
	}
	for _, k := range keys[1:] {
		same = same && sig(k) == sig(keys[0])
	}
	if len(keys) == 1 || same {
		return keys[0]
	}
	var named []docJoin
	for _, k := range keys {
		if docNamed(docKeyWords, k.Key) > 0 || docAnyPrefix(docWords(k.Key), docKeyWords) {
			named = append(named, k)
		}
	}
	if len(named) == 1 {
		return named[0]
	}
	return docJoin{Why: fmt.Sprintf("%s ile %s birden çok sütunla eşleşiyor ve sonuçlar farklı: %s. Hangi sütunla eşleyeceğimi söyle.", a.title(), b.title(), names(keys))}
}

func docAnyPrefix(words, keys []string) bool {
	for _, w := range words {
		for _, k := range keys {
			if docWordIs(w, k) {
				return true
			}
		}
	}
	return false
}

// ── soru ────────────────────────────────────────────────────────────────────

// docTableResult — Rows dolu: cevap satırları (Rows[0].Note süzmeyi anlatır).
// Rows boş ve Text dolu: tabloya bakıldı, cevap metindir (uyan satır yok ya da
// belirsiz).
type docTableResult struct {
	Rows []docRowMatch
	Vals []string
	Text string
	Docs []docRowMatch // Text cevabının kaynağı (tablo başına bir satır)
}

// docTableAsk — SAF: soru + tablolar → süzülmüş / eşlenmiş satırlar. base:
// değer aramasının bulduğu satırlar. Sonuç sıfır değerse soru tablo süzmesi
// değildir, çağıran bugünkü yolunda kalır.
func docTableAsk(tables []*docTable, question string, base []docRowMatch, baseVals []string, now time.Time) docTableResult {
	bounds, rest := docBounds(question, now)
	words := docWords(rest)
	if len(bounds) > 0 {
		if res, ok := docFilterAsk(tables, bounds, rest, words); ok {
			return res
		}
	}
	return docJoinAsk(tables, words, base, baseVals)
}

func docFilterAsk(tables []*docTable, bounds []docBound, rest string, words []string) (docTableResult, bool) {
	type plan struct {
		t     *docTable
		cols  []string
		score int
		tie   []string
	}
	var best []plan
	for _, t := range tables {
		title := docNamed(words, t.title())
		subject := title > 0 || len(t.Cols) > 0 && docNamed(words, t.Cols[0]) > 0
		p := plan{t: t, score: title}
		if len(t.Cols) > 0 {
			p.score += docNamed(words, t.Cols[0])
		}
		for _, b := range bounds {
			c, s, tie := docBoundColumn(t, b, words, subject)
			if c == "" && len(tie) < 2 {
				p.score = -1
				break
			}
			p.cols, p.score = append(p.cols, c), p.score+2*s
			if c == "" {
				p.tie = tie
			}
		}
		switch {
		case p.score < 0:
		case len(best) == 0 || p.score > best[0].score:
			best = []plan{p}
		case p.score == best[0].score:
			best = append(best, p)
		}
	}
	if len(best) == 0 {
		return docTableResult{}, false
	}
	p := best[0]
	docs := make([]docRowMatch, 0, len(best))
	for _, x := range best {
		docs = append(docs, x.t.Rows[0])
	}
	if len(best) > 1 {
		names := make([]string, 0, len(best))
		for _, x := range best {
			names = append(names, x.t.title())
		}
		return docTableResult{Text: "Bu süzme birden çok yüklü tabloya uyuyor: " + strings.Join(names, ", ") + ". Hangisine bakayım?", Docs: docs}, true
	}
	if len(p.tie) > 1 {
		return docTableResult{Text: fmt.Sprintf("%s tablosunda bu sınırın hangi sütun için olduğu belirsiz: %s. Hangisine göre süzeyim?", p.t.title(), strings.Join(p.tie, ", ")), Docs: docs}, true
	}
	rows, unread := []docRowMatch{}, 0
	for _, r := range p.t.Rows {
		ok := true
		for i, b := range bounds {
			v, read := docCellValue(b.Kind, p.cols[i], docCell(r, p.cols[i]))
			if !read {
				unread++
			}
			ok = ok && read && b.has(v)
		}
		if ok {
			rows = append(rows, r)
		}
	}
	eq := docEqual(p.t, rest)
	rows = docKeep(rows, eq)
	var conds []string
	for i, b := range bounds {
		conds = append(conds, b.text(p.cols[i]))
	}
	conds = append(conds, docEqualText(p.t, eq)...)
	note := ""
	// Değer yalnız öteki tabloda geçiyorsa (uygulama adı, servis) o tablodan eşle.
	for _, o := range tables {
		if o == p.t {
			continue
		}
		oeq := docEqual(o, rest)
		for c, vs := range oeq {
			for _, mine := range eq {
				for _, v := range mine {
					if containsStr(vs, v) {
						delete(oeq, c)
					}
				}
			}
		}
		if len(oeq) == 0 {
			continue
		}
		src := docKeep(o.Rows, oeq)
		if len(src) == 0 || len(src) == len(o.Rows) {
			continue
		}
		j := joinDocRows(src, o, p.t)
		if j.Why != "" {
			return docTableResult{Text: j.Why, Docs: append(docs, o.Rows[0])}, true
		}
		in := map[int]bool{}
		for _, r := range j.Rows {
			in[r.Row] = true
		}
		kept := rows[:0:0]
		for _, r := range rows {
			if in[r.Row] {
				kept = append(kept, r)
			}
		}
		rows = kept
		conds = append(conds, docEqualText(o, oeq)...)
		note = docJoinNote(o, p.t, j)
		docs = append(docs, o.Rows[0])
	}
	cond := strings.Join(conds, ", ")
	if unread > 0 {
		note += fmt.Sprintf(" %d satırda bu sütun boş ya da okunamadı.", unread)
	}
	if len(rows) == 0 {
		return docTableResult{Text: strings.TrimSpace(fmt.Sprintf("%s tablosunda bu koşula uyan satır yok (%s; %d satıra bakıldı).%s", p.t.title(), cond, len(p.t.Rows), " "+strings.TrimSpace(note))), Docs: docs}, true
	}
	if i := docDateBound(bounds); i >= 0 {
		sort.SliceStable(rows, func(a, b int) bool {
			x, _ := docCellValue(docBoundDate, p.cols[i], docCell(rows[a], p.cols[i]))
			y, _ := docCellValue(docBoundDate, p.cols[i], docCell(rows[b], p.cols[i]))
			return x < y
		})
		rows = docReadableDates(rows, p.cols[i])
	}
	note = strings.TrimSpace(fmt.Sprintf("Süzme: %s. %d satırın %d tanesi uyuyor. %s", cond, len(p.t.Rows), len(rows), strings.TrimSpace(note)))
	return docTableResult{Rows: docCapRows(rows, note), Vals: conds}, true
}

func docDateBound(bounds []docBound) int {
	for i, b := range bounds {
		if b.Kind == docBoundDate {
			return i
		}
	}
	return -1
}

// docReadableDates — SAF: Excel seri sayısı cevapta tarih olarak görünür.
func docReadableDates(rows []docRowMatch, col string) []docRowMatch {
	out := make([]docRowMatch, len(rows))
	for i, r := range rows {
		if _, err := strconv.ParseFloat(docCell(r, col), 64); err == nil {
			cells := append([]rag.TableCell(nil), r.Cells...)
			for k := range cells {
				if cells[k].Key == col {
					t, _ := docCellDate(col, cells[k].Val)
					cells[k].Val = t.Format("2006-01-02")
				}
			}
			r.Cells = cells
		}
		out[i] = r
	}
	return out
}

func docCapRows(rows []docRowMatch, note string) []docRowMatch {
	if len(rows) > docRowsMax {
		rows = rows[:docRowsMax]
		note += fmt.Sprintf(" İlk %d satır gösteriliyor.", docRowsMax)
	}
	rows = append([]docRowMatch(nil), rows...)
	rows[0].Note = note
	return rows
}

func docJoinNote(a, b *docTable, j docJoin) string {
	vals := j.Vals
	if len(vals) > 5 {
		vals = append(append([]string(nil), vals[:5]...), "…")
	}
	return fmt.Sprintf("Eşleme: %s ile %s, %s sütunundan (%s).", a.title(), b.title(), j.Key, strings.Join(vals, ", "))
}

// docJoinAsk — SAF: bulunan satırların tablosunda olmayan bir sütun sorulduysa
// o sütunu taşıyan tabloya geçer ("loan-service hangi sunucularda?").
func docJoinAsk(tables []*docTable, words []string, base []docRowMatch, vals []string) docTableResult {
	a := docTableOf(tables, base)
	if a == nil {
		return docTableResult{}
	}
	var asked []string
	for _, w := range words {
		if docNamed([]string{w}, strings.Join(a.Cols, " ")+" "+a.title()) > 0 || strings.Contains(" "+strings.Join(vals, " ")+" ", w) {
			continue
		}
		asked = append(asked, w)
	}
	var b *docTable
	best := 0
	for _, t := range tables {
		if t == a || len(t.Rows) == 0 {
			continue
		}
		if s := docNamed(asked, strings.Join(t.Cols, " ")); s > best {
			b, best = t, s
		}
	}
	if b == nil {
		return docTableResult{}
	}
	src := append([]docRowMatch(nil), base...)
	j := joinDocRows(src, a, b)
	if j.Why != "" {
		src[0].Note = j.Why
		return docTableResult{Rows: src, Vals: vals}
	}
	if len(j.Rows) == 0 {
		src[0].Note = docJoinNote(a, b, j) + fmt.Sprintf(" %s tablosunda karşılığı yok.", b.title())
		return docTableResult{Rows: src, Vals: vals}
	}
	return docTableResult{Rows: docCapRows(j.Rows, docJoinNote(a, b, j)), Vals: vals}
}

// docTableOf — SAF: satırların hepsinin geldiği tablo; birden çok tablodansa nil
// (soru zaten iki tabloda da karşılık buldu).
func docTableOf(tables []*docTable, rows []docRowMatch) *docTable {
	if len(rows) == 0 {
		return nil
	}
	for _, r := range rows[1:] {
		if r.Doc != rows[0].Doc || r.Sheet != rows[0].Sheet {
			return nil
		}
	}
	for _, t := range tables {
		if t.Doc == rows[0].Doc && t.Sheet == rows[0].Sheet {
			return t
		}
	}
	return nil
}
