package devops

// search_hit_lines.go — kod araması isabetinin satır numarası ve metni. Şirket
// içi Azure DevOps sürümleri isabette çoğu zaman yalnız karakter konumu döner;
// satırsız isabetle model dosyayı tahmini satırdan okuyordu. Satır dosyanın
// kendisinden bulunur: sınırlı sayıda dosya, yalnız ClassifySourcePath'in izin
// verdiği türler, kendi süre tavanı. Okunamayan dosya aramayı düşürmez.

import (
	"context"
	"regexp"
	"strings"
	"time"
)

// CodeHitLine — isabetin tek satırı.
type CodeHitLine struct {
	Line int    `json:"line"`
	Text string `json:"text"`
}

const (
	hitLinesPerFile = 3
	hitLineMaxRunes = 160
	// extraReadBudget — asıl sonucun yanına eklenen okumaların toplam süresi.
	extraReadBudget = 5 * time.Second
)

// extraReadContext — ek okumalar asıl sonucu düşürmesin: kalan sürenin en çok
// yarısı, tavan extraReadBudget.
func extraReadContext(ctx context.Context) (context.Context, context.CancelFunc) {
	d := extraReadBudget
	if dl, ok := ctx.Deadline(); ok {
		d = min(d, time.Until(dl)/2)
	}
	return context.WithTimeout(ctx, d)
}

// HitLineTarget — satırı aranacak isabet. Project boşsa ipucundan çözülür.
type HitLineTarget struct {
	Project string
	Repo    string
	Hit     *ServiceCodeHit
}

// FillHitLines — satırı olmayan isabetleri dosyadan doldurur; en çok maxFiles
// dosya, her istekten önce allow. Dönen: satırı okunmadan kalan kaynak dosyası.
func (s *Service) FillHitLines(ctx context.Context, hint ProjectHint, targets []HitLineTarget, query string, maxFiles int, allow func() bool) (unread int) {
	if s == nil || !s.Configured() {
		return 0
	}
	base := s.CurrentSettings()
	cli := s.clientFor(base.InsecureSkipVerify)
	ctx, cancel := extraReadContext(ctx)
	defer cancel()
	type repoRef struct {
		cfg         Settings
		ver, branch string
		ok          bool
	}
	refs := map[string]repoRef{}
	read := 0
	for _, t := range targets {
		if t.Hit == nil || t.Hit.Line > 0 {
			continue
		}
		if ok, _ := ClassifySourcePath(t.Hit.Path); !ok {
			continue
		}
		if read >= maxFiles || ctx.Err() != nil || (allow != nil && !allow()) {
			unread++
			continue
		}
		read++
		key := t.Project + "\x00" + t.Repo
		r, seen := refs[key]
		if !seen {
			r.cfg = base
			if r.cfg.Project = t.Project; r.cfg.Project == "" {
				r.cfg.Project, _, _ = s.resolveProject(ctx, cli, base, hint, t.Repo)
			}
			if r.cfg.Project != "" {
				var err error
				r.ver, r.branch, err = s.resolveBranch(ctx, cli, r.cfg, t.Repo)
				r.ok = err == nil
			}
			refs[key] = r
		}
		if !r.ok {
			unread++
			continue
		}
		branch := r.branch
		if t.Hit.Branch != "" {
			branch = t.Hit.Branch
		}
		body, err := fetchItemContent(ctx, cli, r.cfg, r.ver, t.Repo, branch, "/"+strings.TrimPrefix(t.Hit.Path, "/"))
		if err != nil {
			unread++
			continue
		}
		if ls := matchHitLines(body, query, hitLinesPerFile); len(ls) > 0 {
			t.Hit.Line, t.Hit.Snippet = ls[0].Line, ls[0].Text
			if len(ls) > 1 {
				t.Hit.Lines = ls
			}
		}
	}
	return unread
}

var codeTermPrefixRe = regexp.MustCompile(`^([a-z]+):(.+)$`)

// hitQueryTerms — SAF: Code Search sorgusundan dosyada aranacak metinler.
// whole: kod ögesi terimi (ref / def / class …) tam sözcük olarak aranır.
func hitQueryTerms(query string) (terms []string, whole bool) {
	q := strings.TrimSpace(query)
	if len(q) > 2 && q[0] == '"' && strings.Count(q, `"`) == 2 && strings.HasSuffix(q, `"`) {
		return []string{strings.ToLower(q[1 : len(q)-1])}, false
	}
	for _, w := range strings.Fields(strings.ReplaceAll(q, `"`, "")) {
		if m := codeTermPrefixRe.FindStringSubmatch(w); m != nil {
			if !codeElementKinds[CodeQueryKind(m[1])] {
				continue // ext:, path: … süzgeçtir, metin değil
			}
			w, whole = m[2], true
		}
		if w == "AND" || w == "OR" || w == "NOT" {
			continue
		}
		terms = append(terms, strings.ToLower(w))
	}
	return terms, whole
}

func containsTerm(line, term string, whole bool) bool {
	for at := 0; ; {
		i := strings.Index(line[at:], term)
		if i < 0 {
			return false
		}
		i += at
		end := i + len(term)
		if !whole || (i == 0 || !isIdentByte(line[i-1])) && (end == len(line) || !isIdentByte(line[end])) {
			return true
		}
		at = i + 1
	}
}

// matchHitLines — SAF, tablo-testli: sorgunun geçtiği ilk max satır. İçe aktarma
// satırı yalnız başka satır yoksa verilir (kullanım yeri değildir).
func matchHitLines(body, query string, max int) []CodeHitLine {
	terms, whole := hitQueryTerms(query)
	if len(terms) == 0 {
		return nil
	}
	var out, imports []CodeHitLine
	for i, ln := range strings.Split(strings.ReplaceAll(body, "\r\n", "\n"), "\n") {
		low, hit := strings.ToLower(ln), true
		for _, t := range terms {
			if !containsTerm(low, t, whole) {
				hit = false
				break
			}
		}
		if !hit {
			continue
		}
		txt := strings.TrimSpace(ln)
		l := CodeHitLine{Line: i + 1, Text: txt}
		if r := []rune(txt); len(r) > hitLineMaxRunes {
			l.Text = string(r[:hitLineMaxRunes]) + "…"
		}
		if strings.HasPrefix(txt, "import ") || strings.HasPrefix(txt, "using ") || strings.HasPrefix(txt, "package ") {
			imports = append(imports, l)
			continue
		}
		if out = append(out, l); len(out) == max {
			return out
		}
	}
	if len(out) == 0 && len(imports) > 0 {
		return imports[:min(len(imports), max)]
	}
	return out
}
