package devops

// source_related.go — okunan pencerenin çağırdığı proje içi sınıflar. Model
// yalnız açtığı dosyayı görüyordu; zaman aşımı, tekrar sayısı gibi davranış
// çağrılan sınıfta durur. Sunucu pencerenin çağırdığı tipleri aynı deponun ve
// aynı ref'in ağacında arar, en çok SourceRelatedMax tanımı ekler. Yalnız tipli
// diller; ad ağaçta tek dosyaya çözülmüyorsa tahmin edilmez.

import (
	"context"
	"fmt"
	"path"
	"regexp"
	"slices"
	"sort"
	"strings"
)

const (
	// SourceRelatedMax — bir okumaya eklenen en çok tanım.
	SourceRelatedMax      = 3
	relatedMaxRunes       = 900
	relatedWholeFileLines = 45
	relatedMethodLines    = 16
	relatedConstLines     = 6
)

// RelatedSource — pencerenin kullandığı sınıfın kısa tanımı (YALNIZ modele).
type RelatedSource struct {
	Path     string
	FromLine int
	ToLine   int
	Content  string // "N| kod"
}

// relatedRef — pencerede kullanılan tip ve çağrılan metotları.
type relatedRef struct {
	Type    string
	Methods []string
}

var (
	relatedExts   = map[string]bool{"java": true, "kt": true, "kts": true, "scala": true, "groovy": true, "cs": true, "ts": true, "tsx": true}
	relDeclRe     = regexp.MustCompile(`\b([A-Z]\w*)(?:\s*<[^;=(){}]*>)?\s+([a-z_]\w*)\s*[;=,)]`)
	relColonRe    = regexp.MustCompile(`\b([a-z_]\w*)\s*:\s*([A-Z]\w*)`)
	relCallRe     = regexp.MustCompile(`\b([A-Za-z_]\w*)\s*\.\s*([a-z_]\w*)\s*\(`)
	relNewRe      = regexp.MustCompile(`\bnew\s+([A-Z]\w*)`)
	relConstantRe = regexp.MustCompile(`\b(?:static\s+final|final\s+static|const|readonly)\b`)
)

// relatedTypeRefs — SAF, tablo-testli: [from,to] satırlarında metodu çağrılan
// ya da kurulan tipler; center > 0 ise ona yakın olan önce.
func relatedTypeRefs(body, ext string, from, to, center int) []relatedRef {
	if !relatedExts[ext] {
		return nil
	}
	masked := maskJava(strings.ReplaceAll(body, "\r\n", "\n"))
	typeOf := map[string]string{}
	for _, m := range relDeclRe.FindAllStringSubmatch(masked, -1) {
		if _, dup := typeOf[m[2]]; !dup {
			typeOf[m[2]] = m[1]
		}
	}
	for _, m := range relColonRe.FindAllStringSubmatch(masked, -1) {
		if _, dup := typeOf[m[1]]; !dup {
			typeOf[m[1]] = m[2]
		}
	}
	type use struct {
		typ, method  string
		line, column int
	}
	var uses []use
	for i, ln := range strings.Split(masked, "\n") {
		if n := i + 1; n >= from && n <= to {
			for _, m := range relCallRe.FindAllStringSubmatchIndex(ln, -1) {
				typ := ln[m[2]:m[3]]
				if c := typ[0]; c < 'A' || c > 'Z' {
					typ = typeOf[typ]
				}
				if typ != "" {
					uses = append(uses, use{typ, ln[m[4]:m[5]], n, m[0]})
				}
			}
			for _, m := range relNewRe.FindAllStringSubmatchIndex(ln, -1) {
				uses = append(uses, use{ln[m[2]:m[3]], "", n, m[0]})
			}
		}
	}
	dist := func(u use) int {
		if center <= 0 {
			return u.line
		}
		return max(u.line-center, center-u.line)
	}
	sort.SliceStable(uses, func(a, b int) bool {
		if da, db := dist(uses[a]), dist(uses[b]); da != db {
			return da < db
		}
		if uses[a].line != uses[b].line {
			return uses[a].line < uses[b].line
		}
		return uses[a].column < uses[b].column
	})
	var out []relatedRef
	at := map[string]int{}
	for _, u := range uses {
		i, ok := at[u.typ]
		if !ok {
			i = len(out)
			at[u.typ] = i
			out = append(out, relatedRef{Type: u.typ})
		}
		if u.method != "" && !slices.Contains(out[i].Methods, u.method) {
			out[i].Methods = append(out[i].Methods, u.method)
		}
	}
	return out
}

// relatedPathFor — SAF: tipin aynı ağaçtaki dosyası (aynı uzantı, okunabilir).
// Tek <Tip>Impl varsa o (arayüzün gövdesi yoktur); ad birden çok dosyadaysa
// yalnız çağıranla aynı dizindeki seçilir, değilse "".
func relatedPathFor(paths []string, self, typ string) string {
	ext := path.Ext(self)
	pick := func(name string) string {
		var all []string
		same := ""
		for _, p := range paths {
			if p == self || path.Base(p) != name+ext {
				continue
			}
			if ok, _ := ClassifySourcePath(p); !ok {
				continue
			}
			all = append(all, p)
			if path.Dir(p) == path.Dir(self) {
				same = p
			}
		}
		if len(all) == 1 {
			return all[0]
		}
		return same
	}
	p := pick(typ)
	if p == "" {
		return ""
	}
	if impl := pick(typ + "Impl"); impl != "" {
		return impl
	}
	return p
}

// relatedWindow — SAF: küçük dosya bütünüyle; büyükte sınıfın sabitleri (zaman
// aşımı, tekrar) ve çağrılan ilk metodun penceresi.
func relatedWindow(body string, methods []string, maxRunes int) RelatedSource {
	src := strings.TrimRight(strings.ReplaceAll(body, "\r\n", "\n"), "\n")
	lines := strings.Split(src, "\n")
	num := func(i int) string {
		ln := lines[i-1]
		if r := []rune(ln); len(r) > sourceLineMaxRunes {
			ln = string(r[:sourceLineMaxRunes]) + " …"
		}
		return fmt.Sprintf("%d| %s", i, ln)
	}
	from, to := 1, min(len(lines), relatedWholeFileLines)
	var rows []string
	if len(lines) > relatedWholeFileLines {
		masked := strings.Split(maskJava(src), "\n")
		to = 2 * relatedMethodLines
		if d := methodDeclLine(masked, methods); d > 0 {
			from, to = max(d-2, 1), min(d+relatedMethodLines, len(lines))
		}
		for i, ln := range masked {
			if n := i + 1; (n < from || n > to) && relConstantRe.MatchString(ln) && len(rows) < relatedConstLines {
				rows = append(rows, num(n))
			}
		}
	}
	for i := from; i <= to; i++ {
		rows = append(rows, num(i))
	}
	content := strings.Join(rows, "\n")
	if cut, last := cutToLineBoundary(content, maxRunes); cut != content {
		content, to = cut, last
	}
	return RelatedSource{FromLine: from, ToLine: to, Content: content}
}

// methodDeclLine — SAF: metotlardan birinin bildirim satırı; yoksa 0. Çağrı
// (önünde nokta, return, new) bildirim sayılmaz.
func methodDeclLine(masked, methods []string) int {
	for _, m := range methods {
		re := regexp.MustCompile(`^\s*(?:@\w+\s+)*(?:[\w<>\[\],.?]+\s+)+` + regexp.QuoteMeta(m) + `\s*\(`)
		for i, ln := range masked {
			t := strings.TrimSpace(ln)
			if re.MatchString(ln) && !strings.HasPrefix(t, "return ") && !strings.HasPrefix(t, "new ") && !strings.HasPrefix(t, "throw ") {
				return i + 1
			}
		}
	}
	return 0
}

// readRelated — pencerenin sınıflarını aynı ref'ten okur. Ağaçta bulunup
// okunmayanlar note'ta adıyla söylenir; asıl okumanın sonucu değişmez.
func readRelated(ctx context.Context, sc sourceChainResult, self, body string, w CodeWindow, limit int, allow func() bool) (out []RelatedSource, note string) {
	ctx, cancel := extraReadContext(ctx)
	defer cancel()
	ext := strings.TrimPrefix(path.Ext(self), ".")
	var skipped []string
	tried, seen := 0, map[string]bool{}
	for _, ref := range relatedTypeRefs(body, ext, w.FromLine, w.ToLine, w.Line) {
		p := relatedPathFor(sc.paths, self, ref.Type)
		if p == "" || seen[p] {
			continue
		}
		seen[p] = true
		if tried >= limit {
			skipped = append(skipped, path.Base(p))
			continue
		}
		tried++
		if ctx.Err() != nil || (allow != nil && !allow()) {
			skipped = append(skipped, path.Base(p))
			continue
		}
		src, err := sc.fetch(ctx, p)
		if err != nil || strings.TrimSpace(src) == "" {
			skipped = append(skipped, path.Base(p))
			continue
		}
		src, _ = trimTruncatedBody(src, fileBodyCap)
		rel := relatedWindow(src, ref.Methods, relatedMaxRunes)
		if rel.Content == "" {
			skipped = append(skipped, path.Base(p))
			continue
		}
		rel.Path = strings.TrimPrefix(p, "/")
		out = append(out, rel)
	}
	if len(skipped) > 0 {
		note = "kullanılan ama okunmayan sınıflar: " + strings.Join(skipped[:min(len(skipped), 5)], ", ")
	}
	return out, note
}
