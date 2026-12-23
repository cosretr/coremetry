package devops

import (
	"regexp"
	"strconv"
	"strings"
)

// quote_expand.go — v0.10.544 (operatör 2026-09-07, CoSRE "Kod incelemesi":
// "bir satır öncesi bir satır sonrası kod bloğunda gözükse ama ilgili satır
// highlight daha iyi"). Model kod alıntısını çoğunlukla TEK satır olarak
// veriyor (`// yol:62` + `62| …`); bağlamsız tek satır okunmuyor. Prompt'la
// "±1 satır ver" demek küçük modelde güvenilir değil; sunucu elindeki kaynak
// PENCERESİNDEN deterministik yeniden kurar: alıntı aralığının bir öncesi ve
// bir sonrası eklenir, alıntılanan satır(lar) `>>>` ile vurgulanır (FE
// codeQuote.ts stripMarker/gutterLines sözleşmesi, Markdown.tsx codeLineMark).
//
// Kurallar:
//   - Yalnız `// yol:a[-b]` başlıklı çitler; yol pencereyle sonek eşleşir.
//   - Alıntı ≤ 3 satırsa genişletilir (±1, pencere sınırında kırpılır);
//     daha uzun blok zaten bağlam taşır, DOKUNULMAZ.
//   - Vurgu: gövdede `>>>` işaretli satırlar varsa onlar; yoksa a..b.
//   - Satır metni PENCEREDEN alınır (modelin yeniden yazdığı metin değil):
//     kaynak alıntısı kaynağın kendisi olmalı.
//   - Pencerede olmayan aralık / bilinmeyen yol → blok aynen.

var (
	quoteHdrRe    = regexp.MustCompile(`^\s*(?://|#|--)\s*([^\s:]+):(\d+)(?:-(\d+))?\s*(?:\([^)]*\))?\s*$`)
	quoteGutterRe = regexp.MustCompile(`^\s*(?:>>>\s?)?(\d{1,6})\|\s?(.*)$`)
	quoteMarkRe   = regexp.MustCompile(`^\s*>>>`)
	fixHeadRe     = regexp.MustCompile(`(?i)^[\s*_#>-]*önerilen[ \t]+düzeltme`)
	anyHeadRe     = regexp.MustCompile(`(?i)^\s*(?:#{1,6}\s|\*\*|olası hata|(?:önerilen[ \t]+)?sonraki[ \t]+adım)`)
	findingRefRe  = regexp.MustCompile(`([\p{L}\d_./$-]+\.[A-Za-z]{1,8}):(\d{1,6})(?:\s*[-–]\s*(\d{1,6}))?`)
)

const quoteExpandMaxSpan = 3

// windowLines — pencere içeriği (N| metin) → satır no → metin.
func windowLines(w CodeWindow) map[int]string {
	out := map[int]string{}
	for _, l := range strings.Split(w.Content, "\n") {
		m := quoteGutterRe.FindStringSubmatch(l)
		if m == nil {
			continue
		}
		n, err := strconv.Atoi(m[1])
		if err == nil {
			out[n] = m[2]
		}
	}
	return out
}

func pathMatches(header, window string) bool {
	h := strings.TrimLeft(strings.TrimSpace(header), "/")
	w := strings.TrimLeft(strings.TrimSpace(window), "/")
	if h == "" || w == "" {
		return false
	}
	return h == w || strings.HasSuffix(w, "/"+h) || strings.HasSuffix(h, "/"+w)
}

func (c CodeContext) windowFor(path string) (CodeWindow, bool) {
	for _, w := range c.Windows {
		if pathMatches(path, w.Path) {
			return w, true
		}
	}
	return CodeWindow{}, false
}

// ExpandQuotes — cevap metnindeki uygun çitleri yeniden kurar; diğer her
// şey bayt-bayt korunur. SAF.
func ExpandQuotes(answer string, cc CodeContext) string {
	if cc.Empty() || !strings.Contains(answer, "```") {
		return answer
	}
	lines := strings.Split(answer, "\n")
	var out []string
	fix := false // "Önerilen düzeltme" altındaki blok kaynak değil, öneridir
	for i := 0; i < len(lines); i++ {
		l := lines[i]
		if !strings.HasPrefix(strings.TrimSpace(l), "```") {
			if fixHeadRe.MatchString(l) {
				fix = true
			} else if anyHeadRe.MatchString(l) {
				fix = false
			}
			out = append(out, l)
			continue
		}
		// çit açıldı: kapanışı bul
		j := i + 1
		for j < len(lines) && !strings.HasPrefix(strings.TrimSpace(lines[j]), "```") {
			j++
		}
		if j >= len(lines) { // kapanmamış çit — aynen
			out = append(out, lines[i:]...)
			break
		}
		block := lines[i : j+1]
		if fix {
			out = append(out, block...)
		} else {
			out = append(out, expandBlock(block, cc)...)
		}
		i = j
	}
	return strings.Join(out, "\n")
}

// expandBlock — [çit, başlık, gövde…, çit] → genişletilmiş ya da aynen.
func expandBlock(block []string, cc CodeContext) []string {
	if len(block) < 3 {
		return block
	}
	m := quoteHdrRe.FindStringSubmatch(block[1])
	if m == nil {
		return block
	}
	a, _ := strconv.Atoi(m[2])
	b := a
	if m[3] != "" {
		b, _ = strconv.Atoi(m[3])
	}
	if a <= 0 || b < a || b-a+1 > quoteExpandMaxSpan {
		return block
	}
	w, ok := cc.windowFor(m[1])
	if !ok {
		return block
	}
	src := windowLines(w)
	if _, has := src[a]; !has {
		return block
	}
	hl := map[int]bool{}
	for _, l := range block[2 : len(block)-1] {
		if quoteMarkRe.MatchString(l) {
			if g := quoteGutterRe.FindStringSubmatch(l); g != nil {
				if n, err := strconv.Atoi(g[1]); err == nil {
					hl[n] = true
				}
			}
		}
	}
	if len(hl) == 0 {
		for n := a; n <= b; n++ {
			hl[n] = true
		}
	}
	from, to := a-1, b+1
	out := []string{block[0], block[1]}
	for n := from; n <= to; n++ {
		text, has := src[n]
		if !has {
			continue
		}
		prefix := ""
		if hl[n] {
			prefix = ">>> "
		}
		out = append(out, prefix+strconv.Itoa(n)+"| "+text)
	}
	out = append(out, block[len(block)-1])
	return out
}

const (
	findingQuoteContext = 4  // alıntılanan satırın iki yanında gösterilen satır
	findingQuoteMaxSpan = 20 // bulgunun andığı aralığın tavanı
)

// FindingQuote — SAF: bulgu cümlesinin andığı dosya:satır için kaynak bloğu
// (pencereden; satır numaralı, ilk satır `// <yol>:<a>-<b>`). Andığı satır
// okunan pencerelerde yoksa hata satırının penceresi kullanılır: uydurulan bir
// satır numarası ekrana başka kod getirmez. Operasyon penceresinde satır
// işaretlenmez (stack yok, "hata satırı" iddiası olmaz).
func (c CodeContext) FindingQuote(finding string) string {
	for _, m := range findingRefRe.FindAllStringSubmatch(finding, -1) {
		a, _ := strconv.Atoi(m[2])
		b := a
		if m[3] != "" {
			b, _ = strconv.Atoi(m[3])
		}
		if b < a || b-a+1 > findingQuoteMaxSpan {
			b = a
		}
		for _, w := range c.Windows {
			if !pathMatches(m[1], w.Path) {
				continue
			}
			if q := windowQuote(w, a, b); q != "" {
				return q
			}
		}
	}
	for _, w := range c.Windows {
		if w.Line > 0 && !w.Operation && !w.Resource {
			return windowQuote(w, w.Line, w.Line)
		}
	}
	return ""
}

func windowQuote(w CodeWindow, a, b int) string {
	src := windowLines(w)
	if _, ok := src[a]; !ok {
		return ""
	}
	from, to := a, a
	for n := a; n >= a-findingQuoteContext; n-- {
		if _, ok := src[n]; !ok {
			break
		}
		from = n
	}
	for n := a; n <= b+findingQuoteContext; n++ {
		if _, ok := src[n]; !ok {
			break
		}
		to = n
	}
	path := w.Path
	if i := strings.LastIndex(path, ":"); i >= 0 { // arama isabeti "depo:yol" taşır
		path = path[i+1:]
	}
	var sb strings.Builder
	sb.WriteString("```" + quoteLang(path) + "\n// " + path + ":" + strconv.Itoa(from) + "-" + strconv.Itoa(to) + "\n")
	for n := from; n <= to; n++ {
		if n >= a && n <= b && !w.Operation && !w.Pattern {
			sb.WriteString(">>> ")
		}
		sb.WriteString(strconv.Itoa(n) + "| " + src[n] + "\n")
	}
	sb.WriteString("```")
	return sb.String()
}

func quoteLang(path string) string {
	ext := strings.ToLower(path[strings.LastIndex(path, ".")+1:])
	switch ext {
	case "java", "xml", "sql", "go", "kt", "py", "ts", "js":
		return ext
	case "cs":
		return "csharp"
	}
	return ""
}
