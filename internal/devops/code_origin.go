package devops

import (
	"context"
	"fmt"
	"path"
	"strings"
)

// code_origin.go — 2026-12-30: span'in kod yeri → depodaki dosyanın linki.
//
// ResolveFrameLinks'in (stack frame → link) kardeşi; ayrı, çünkü girdi farklı:
// OTel `code.*` öznitelikleri çoğu zaman dosya ve satır TAŞIMAZ (Java ajanı
// yalnız sınıf + metot yazar) ve oradaki sınıflandırma satırsız frame'i eler.
// Zincir AYNI: ResolveRepo → resolveProject → sourceChain (dal + ağaç, sürüm →
// commit). Burada eklenen tek şey ağaçta eşleme kuralı.
//
// Aynı duruşlar: kod GÖVDESİ okunmaz ve dönmez; "Kodu da incele" sayaçları
// (RecordCodeOutcome) kıpırdamaz; katalog pini okunamazsa fail-closed.
// Eşleme TAHMİN ETMEZ: aynı iyilikte iki dosya varsa CodeOriginAmbiguous.

// CodeOriginAmbiguous — ağaçta aynı derecede uyan birden çok dosya var.
const CodeOriginAmbiguous CodeOutcome = "ambiguous"

// CodeLocation — span'den okunan kod yeri. File dosya adı ya da derleme
// makinesindeki tam yol olabilir (code.file.path); Class/File boş olabilir.
type CodeLocation struct {
	Class string
	File  string
	Line  int
}

// CodeOriginLink — çözüm. Outcome CodeOK iken URL dolu.
type CodeOriginLink struct {
	Outcome  CodeOutcome
	Repo     string
	Branch   string
	Path     string
	URL      string
	Revision *Revision
	// Reason — teknik gerekçe (kod içermez, PAT'tan arındırılmış).
	Reason string
}

// originClass — SAF: iç sınıf, tür parametresi ve dil ayraçları soyulmuş sınıf.
func originClass(class string) string {
	c := strings.NewReplacer("::", ".", `\`, ".").Replace(strings.TrimSpace(class))
	if i := strings.IndexAny(c, "$+`<"); i >= 0 {
		c = c[:i]
	}
	return strings.Trim(c, ".")
}

// MatchOriginPath — SAF, tablo-testli: kod yerini depo ağacının yollarıyla
// eşler. Dosya adı biliniyorsa o ad, yoksa sınıfın kısa adı (bilinen bir kaynak
// uzantısıyla) aranır. Adaylar dizin yakınlığıyla sıralanır: paket yolu ya da
// derleme yolunun dizinleri, sondan başa. En iyide eşitlik → ambiguous.
// Yalnız sınıf adıyla aranırken paket hiç tutmuyorsa eşleşme sayılmaz.
func MatchOriginPath(paths []string, loc CodeLocation) (best string, ambiguous bool) {
	file := strings.ReplaceAll(strings.TrimSpace(loc.File), `\`, "/")
	class := originClass(loc.Class)
	base, fileDir := path.Base(file), path.Dir(file)
	pkg, simple := "", class
	if i := strings.LastIndex(class, "."); i >= 0 {
		pkg, simple = strings.ReplaceAll(class[:i], ".", "/"), class[i+1:]
	}
	if file == "" && (simple == "" || strings.Contains(class, "/")) {
		return "", false
	}
	score, ties := -1, 0
	for _, p := range paths {
		name := path.Base(p)
		if file != "" {
			if name != base {
				continue
			}
		} else if ext := sourceExt(name); !sourceAllowExt[ext] || ext == "sql" || name[:len(name)-len(ext)-1] != simple {
			continue
		}
		// .NET'te dizin adı noktalı olabilir (Example.Orders/Services).
		dotted := strings.ReplaceAll(path.Dir(p), ".", "/") + "/x"
		sc := max(packageAffinity(p, pkg), packageAffinity(dotted, pkg))
		if file == "" && pkg != "" && sc == 0 {
			continue
		}
		if file != "" {
			sc = max(sc, packageAffinity(p, fileDir))
		}
		switch {
		case sc > score:
			best, score, ties = p, sc, 1
		case sc == score:
			ties++
		}
	}
	if ties > 1 {
		return "", true
	}
	return best, false
}

// ResolveCodeOrigin — kod yeri → DevOps dosya linki. Ağa yalnız depo çözülünce çıkar.
func (s *Service) ResolveCodeOrigin(ctx context.Context, service string, pin PinRead, loc CodeLocation, version string) CodeOriginLink {
	cfg := s.CurrentSettings()
	var out CodeOriginLink
	fail := func(c CodeOutcome, reason string) CodeOriginLink {
		out.Outcome, out.Reason = c, capRunes(sanitize(reason, cfg), frameReasonRuneCap)
		return out
	}
	if strings.TrimSpace(cfg.BaseURL) == "" {
		return fail(CodeUnconfigured, "")
	}
	if pin.Abort != "" {
		return fail(CodeCatalogError, pin.Abort)
	}
	res := ResolveRepo(service, pin.Repo, s.ResolveConfig())
	if res.Repo == "" {
		return fail(CodeRepoUnresolved, res.Reason)
	}
	out.Repo = res.Repo

	dl := s.frameLinkDeadline()
	parent := ctx
	ctx, cancel := context.WithTimeout(ctx, dl)
	defer cancel()
	project, _, dead := s.resolveProject(ctx, s.clientFor(cfg.InsecureSkipVerify), cfg, res.Project, res.Repo)
	if dead != "" {
		if deadlineHit(parent, ctx) {
			return fail(CodeDeadline, fmt.Sprintf("DevOps %s içinde yanıt vermedi", dl))
		}
		return fail(CodeProjectDeadEnd, dead)
	}
	cfg.Project = project

	sc := s.sourceChain(ctx, parent, cfg, res.Repo, service, version)
	if sc.chain.repo != "" {
		out.Repo = sc.chain.repo
	}
	out.Branch, out.Revision = sc.chain.branch, sc.rev
	if sc.chain.class != "" {
		return fail(sc.chain.class, sc.chain.reason)
	}
	p, ambiguous := MatchOriginPath(sc.paths, loc)
	switch {
	case ambiguous:
		return fail(CodeOriginAmbiguous, "")
	case p == "":
		return fail(CodeTreeMiss, cappedTreeNote(sc.capped, sc.why, len(sc.paths), s.treePathCap(), nil, 0))
	}
	out.URL = FileURLAt(cfg, project, out.Repo, sc.src, p, loc.Line)
	if out.URL == "" {
		return fail(CodeOther, "")
	}
	out.Outcome, out.Path = CodeOK, strings.TrimPrefix(p, "/")
	return out
}
