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

// docDateVerbs — tarih sütununu adı geçmeden söyleyen fiiller ("biten",
// "dolan", "başlayan") ve karşılık geldiği başlık sözcükleri.
var docDateVerbs = []struct {
	ask   *regexp.Regexp
	heads []string
}{
	{regexp.MustCompile(`^(?:bit(?:en|ec|iy|ti|mi|me|er)|dol(?:an|ac|uy|du|mu|ma|ar)|sona$)`), []string{"bitis", "son", "eol", "end", "expiry", "garanti"}},
	{regexp.MustCompile(`^(?:basla(?:y|d|m|r)|basliy)`), []string{"baslangic", "start"}},
}

func docVerbNames(words []string, col string) bool {
	for _, v := range docDateVerbs {
		for _, w := range words {
			if v.ask.MatchString(w) && docAnyPrefix(docWords(col), v.heads) {
				return true
			}
		}
	}
	return false
}

// docBoundColumn — SAF: aralığın sütunu. Adı geçen sütun; tarihte ad geçmiyorsa
// tablo konusu anılmış ve soru o sütunun fiilini taşıyorsa ("biten" → Destek
// Bitiş) o. Tek tarih sütunu olması yetmez: "bu ay hangi sunucular yeniden
// başladı" destek bitişini sormaz. tie: belirsiz adaylar.
func docBoundColumn(t *docTable, b docBound, words []string, subject bool) (col string, score int, tie []string) {
	var verb []string
	for _, c := range t.Cols {
		if !docColumnIs(t, c, b.Kind) {
			continue
		}
		if b.Kind == docBoundDate && subject && docVerbNames(words, c) {
			verb = append(verb, c)
		}
		switch s := docNamed(words, c); {
		case s == 0:
		case s > score:
			col, score, tie = c, s, []string{c}
		case s == score:
			tie = append(tie, c)
		}
	}
	if score == 0 && len(verb) > 0 {
		if len(verb) == 1 {
			return verb[0], 1, nil
		}
		return "", 0, verb
	}
	if len(tie) > 1 {
		return "", score, tie
	}
	return col, score, nil
}

// docValues — sorudaki değer koşulları (sütun → değerler); ne: "olmayan",
// "hariç" ile dışlananlar.
type docValues struct{ eq, ne map[string][]string }

func (v docValues) empty() bool { return len(v.eq) == 0 && len(v.ne) == 0 }

var (
	// docNegAfterRe — değerden ya da sınırdan hemen sonra gelen olumsuzluk.
	docNegAfterRe = regexp.MustCompile(`^ ?(?:(?:[dt][ae]n?|n?[iu]n|y?[iu]|ol(?:an|up)\w*|(?:ortam|sunucu|uygulama|sistem|ekib|ekip)\w*) )*(?:olmayan|haric|disin|degil)\w*`)
	// docNegWordRe — değere bağlanması gereken olumsuzluk; bitiş / başlangıç
	// fiilininki (docVerbNegRe) tarih sınırına aittir.
	docNegWordRe = regexp.MustCompile(`\b(?:olmayan\w*|haric\w*|disin\w*|degil\w*|\w{2,}m[ae]y[ae][nc]\w*)`)
	docAndRe     = regexp.MustCompile(`^ ?(?:ve |veya |ya da |ile )?`)
)

// docEqual — SAF: sorudaki ifadeye birebir eşit hücre değerleri. Başlık ya da
// tablo adıyla aynı sözcük değer sayılmaz. "prod olmayan" dışlamadır; "prod ve
// test hariç" aynı sütunun iki değerini de dışlar.
func docEqual(t *docTable, rest string) docValues {
	fq := foldWords(rest)
	out := docValues{eq: map[string][]string{}, ne: map[string][]string{}}
	for _, c := range t.Cols {
		seen := map[string]bool{}
		var raws, folds []string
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
			raws, folds = append(raws, raw), append(folds, fv)
		}
		for i, fv := range folds {
			if docValueNegated(fq[strings.Index(fq, fv)+len(fv)-1:], folds) {
				out.ne[c] = append(out.ne[c], raws[i])
			} else {
				out.eq[c] = append(out.eq[c], raws[i])
			}
		}
	}
	return out
}

// docValueNegated — SAF: after, değerden sonraki metin (baştaki boşlukla).
func docValueNegated(after string, same []string) bool {
	for range same {
		if docNegAfterRe.MatchString(after) {
			return true
		}
		next := " " + strings.TrimPrefix(after[len(docAndRe.FindString(after)):], " ")
		found := false
		for _, v := range same {
			if strings.HasPrefix(next, v) {
				after, found = next[len(v)-1:], true
				break
			}
		}
		if !found {
			return false
		}
	}
	return false
}

// docOpenNegation — SAF: hiçbir koşula bağlanmamış olumsuz söz ("" = yok).
func docOpenNegation(rest string) string {
	for _, w := range docNegWordRe.FindAllString(rest, -1) {
		if !docVerbNegRe.MatchString(w) {
			return w
		}
	}
	return ""
}

func docKeep(rows []docRowMatch, v docValues) []docRowMatch {
	if v.empty() {
		return rows
	}
	hit := func(r docRowMatch, c string, vals []string) bool {
		for _, x := range vals {
			if foldWords(x) == foldWords(docCell(r, c)) {
				return true
			}
		}
		return false
	}
	var out []docRowMatch
	for _, r := range rows {
		ok := true
		for c, vals := range v.eq {
			ok = ok && hit(r, c, vals)
		}
		for c, vals := range v.ne {
			ok = ok && !hit(r, c, vals)
		}
		if ok {
			out = append(out, r)
		}
	}
	return out
}

func docEqualText(t *docTable, v docValues) []string {
	var out []string
	for _, c := range t.Cols {
		if x := v.eq[c]; len(x) > 0 {
			out = append(out, c+" = "+strings.Join(x, " ya da "))
		}
		if x := v.ne[c]; len(x) > 0 {
			out = append(out, c+" ≠ "+strings.Join(x, ", "))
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
	bounds, rest := docBounds(question, now, tables...)
	words := docWords(rest)
	if len(bounds) > 0 {
		if res, ok := docFilterAsk(tables, bounds, rest, words); ok {
			return res
		}
	}
	if t := docTableOf(tables, base); t != nil && docNegWordRe.MatchString(rest) { // "prod olmayan sunucular": değer araması tersini bulur
		if v := docEqual(t, rest); len(v.ne) > 0 {
			rows, conds := docKeep(t.Rows, v), docEqualText(t, v)
			if len(rows) == 0 {
				return docTableResult{Text: fmt.Sprintf("%s tablosunda bu koşula uyan satır yok (%s; %d satıra bakıldı).", t.title(), strings.Join(conds, ", "), len(t.Rows)), Docs: base[:1]}
			}
			return docTableResult{Rows: docCapRows(rows, fmt.Sprintf("Süzme: %s. %d satırın %d tanesi uyuyor.", strings.Join(conds, ", "), len(t.Rows), len(rows))), Vals: conds}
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
	if why := docBoundsWhy(bounds, p.cols); why != "" {
		return docTableResult{Text: why, Docs: docs}, true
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
	note, negated := "", len(eq.ne) > 0
	// Değer yalnız öteki tabloda geçiyorsa (uygulama adı, servis) o tablodan eşle.
	for _, o := range tables {
		if o == p.t {
			continue
		}
		oeq := docEqual(o, rest)
		drop := func(theirs map[string][]string, mine ...map[string][]string) {
			for c, vs := range theirs {
				for _, m := range mine {
					for _, vals := range m {
						for _, v := range vals {
							if containsStr(vs, v) {
								delete(theirs, c)
							}
						}
					}
				}
			}
		}
		drop(oeq.eq, eq.eq, eq.ne)
		drop(oeq.ne, eq.eq, eq.ne)
		if oeq.empty() {
			continue
		}
		negated = negated || len(oeq.ne) > 0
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
	if w := docOpenNegation(rest); w != "" && !negated {
		return docTableResult{Text: fmt.Sprintf("%s tablosunda \"%s\" sözünü hangi sütuna uygulayacağımı çıkaramadım. Dışlanacak değeri tablodaki yazımıyla yazar mısın?", p.t.title(), w), Docs: docs}, true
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
