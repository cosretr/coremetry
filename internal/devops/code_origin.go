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
// Aynı duruşlar: "Kodu da incele" sayaçları (RecordCodeOutcome) kıpırdamaz;
// katalog pini okunamazsa fail-closed. Eşleme TAHMİN ETMEZ: aynı iyilikte iki
// dosya varsa CodeOriginAmbiguous.
//
// 2026-12-31: yer KESİNSE satır ±1 de döner (originSnippet), dosyanın tamamı
// asla. Kesin değilse satır yok, nedeni NoCode'da; link yine döner.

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
	// Uncertain — dosya bulundu ama tam yolu doğrulanamadı: dizinin yalnız sonu
	// tuttu ya da eksik okunan ağaçta yalnız adıyla bulundu.
	Uncertain bool
	// Capped — depo ağacı tavana takıldı, dosyaların tamamına bakılmadı.
	Capped bool
	// Reason — teknik gerekçe (kod içermez, PAT'tan arındırılmış).
	Reason string
	// Code — kod satırları; nil ise neden NoCode'da.
	Code   *CodeSnippet
	NoCode string
}

// CodeSnippet — Line ve ±originSnippetRadius komşusu; From ilk satırın numarası.
type CodeSnippet struct {
	From  int
	Line  int
	Lines []string
}

const originSnippetRadius = 1

// NoCode* — dosya bulundu ama satır gösterilmiyor.
const (
	NoCodeLine    = "line"    // satır bilinmiyor, dosyada yok ya da boş
	NoCodeVersion = "version" // çalışan sürümün commit'i kesin değil: satır kaymış olabilir
	NoCodePath    = "path"    // dosyanın o dosya olduğu kesin değil
	NoCodeDenied  = "denied"  // kaynak kod değil (yapılandırma, sır)
	NoCodeRead    = "read"    // dosya okunamadı
)

// originNoCode — SAF: satırlar neden gösterilemez ("" = dosya okunabilir).
// Yol span özniteliğinden gelir, onu telemetri gönderen herkes yazabilir:
// yapılandırma ve sır dosyaları kaynak okuma listesiyle elenir.
func originNoCode(rev *Revision, m OriginMatch, capped bool, p string, line int) string {
	if ok, _ := ClassifySourcePath(p); !ok {
		return NoCodeDenied
	}
	switch {
	case line <= 0:
		return NoCodeLine
	case rev == nil || !rev.Verified:
		return NoCodeVersion
	case m != OriginExact || capped: // eksik okunan ağaçta eşit aday görülmemiş olabilir
		return NoCodePath
	}
	return ""
}

// originSnippet — SAF: satır ve ±1 komşusu; satır dosyada yoksa ya da boşsa nil
// (o satırda hata çıkmış olamaz).
func originSnippet(body string, line int) *CodeSnippet {
	body, truncated := trimTruncatedBody(body, fileBodyCap)
	lines := strings.Split(strings.ReplaceAll(body, "\r\n", "\n"), "\n")
	if n := len(lines); truncated || lines[n-1] == "" { // yarım kalan ya da sondaki boş parça
		lines = lines[:n-1]
	}
	if line <= 0 || line > len(lines) || strings.TrimSpace(lines[line-1]) == "" {
		return nil
	}
	from, to := max(line-originSnippetRadius, 1), min(line+originSnippetRadius, len(lines))
	out := &CodeSnippet{From: from, Line: line}
	for _, l := range lines[from-1 : to] {
		if r := []rune(l); len(r) > sourceLineMaxRunes {
			l = string(r[:sourceLineMaxRunes]) + " …"
		}
		out.Lines = append(out.Lines, l)
	}
	return out
}

// originClass — SAF: iç sınıf, tür parametresi ve dil ayraçları soyulmuş sınıf.
func originClass(class string) string {
	c := strings.NewReplacer("::", ".", `\`, ".").Replace(strings.TrimSpace(class))
	if i := strings.IndexAny(c, "$+`<"); i >= 0 {
		c = c[:i]
	}
	return strings.Trim(c, ".")
}

// OriginMatch — eşlemenin ne kadar sağlam olduğu.
type OriginMatch int

const (
	OriginMiss      OriginMatch = iota
	OriginAmbiguous             // aynı derecede uyan birden çok dosya
	OriginNameOnly              // dizin bilinmiyor, dosya adı tek
	OriginPartial               // dizinin yalnız sonu tutuyor
	OriginExact                 // paket ya da dizin tam tutuyor
)

// originPackage — SAF: sınıfın dizin yolu ve kısa adı. Go'nun modül yolunda
// ("github.com/x/repo/pkg.(*T)") dizin son "/" parçasının ilk noktasına kadardır.
func originPackage(class string) (pkg, simple string, modulePath bool) {
	if i := strings.LastIndex(class, "/"); i >= 0 {
		last, _, _ := strings.Cut(class[i+1:], ".")
		return class[:i+1] + last, "", true
	}
	if i := strings.LastIndex(class, "."); i >= 0 {
		return strings.ReplaceAll(class[:i], ".", "/"), class[i+1:], false
	}
	return "", class, false
}

// isDependencyPath — SAF: dosya bir kitaplık kurulum dizininde; servisin
// deposunda aranırsa aynı adlı ilgisiz dosya çıkar (index.js).
func isDependencyPath(file string) bool {
	return strings.Contains(file, "node_modules/") || strings.Contains(file, "site-packages/")
}

// MatchOriginPath — SAF, tablo-testli: kod yerini depo ağacının yollarıyla
// eşler. Dosya adı biliniyorsa o ad, yoksa sınıfın kısa adı (bilinen bir kaynak
// uzantısıyla) aranır; adaylar dizin yakınlığıyla sıralanır. En iyide eşitlik →
// OriginAmbiguous.
//
// Paket ya da dizin biliniyorsa hiç tutmayan aday eşleşme DEĞİLDİR (aynı adlı
// ilgisiz dosya). Java, Scala ve Groovy'de paket dizine bire bir düşer: tamamı
// tutmalı. Kotlin ortak kökü atlayabilir, .NET'te dizin ad alanından ayrı
// olabilir: orada sonu tutan aday OriginPartial döner, çağıran bunu söyler.
func MatchOriginPath(paths []string, loc CodeLocation) (string, OriginMatch) {
	file := strings.ReplaceAll(strings.TrimSpace(loc.File), `\`, "/")
	pkg, simple, modulePath := originPackage(originClass(loc.Class))
	base, fileDir := path.Base(file), strings.Trim(path.Dir(file), "./")
	if (file == "" && simple == "") || isDependencyPath(file) {
		return "", OriginMiss
	}
	best, match, score, ties := "", OriginMiss, -1, 0
	for _, p := range paths {
		name := path.Base(p)
		ext := sourceExt(name)
		if file != "" {
			if name != base {
				continue
			}
		} else if !sourceAllowExt[ext] || ext == "sql" || name[:len(name)-len(ext)-1] != simple {
			continue
		}
		m, sc := originAffinity(p, ext, pkg, fileDir, modulePath)
		if m == OriginMiss {
			continue
		}
		switch {
		case m > match || (m == match && sc > score):
			best, match, score, ties = p, m, sc, 1
		case m == match && sc == score:
			ties++
		}
	}
	if ties > 1 {
		return "", OriginAmbiguous
	}
	return best, match
}

// originAffinity — SAF: adı tutan bir adayın dizini ne kadar tutuyor.
func originAffinity(p, ext, pkg, fileDir string, modulePath bool) (OriginMatch, int) {
	if pkg == "" && fileDir == "" {
		return OriginNameOnly, 0
	}
	// .NET'te dizin adı noktalı olabilir (Example.Orders/Services).
	dotted := strings.ReplaceAll(path.Dir(p), ".", "/") + "/x"
	byPkg := max(packageAffinity(p, pkg), packageAffinity(dotted, pkg))
	exact := pkg != "" && byPkg == len(splitNonEmpty(pkg, "/"))
	if pkg != "" && (ext == "java" || ext == "scala" || ext == "groovy") {
		if !exact {
			return OriginMiss, 0
		}
		return OriginExact, byPkg
	}
	// Derleme yolu ve Go modül yolu depo kökünü de içerir: adayın dizininin
	// tamamı tutuyorsa kesindir.
	depth := len(splitNonEmpty(path.Dir(p), "/"))
	byDir := packageAffinity(p, fileDir)
	exact = exact || (modulePath && byPkg > 0 && byPkg == depth) ||
		(byDir > 0 && (byDir == depth || byDir == len(splitNonEmpty(fileDir, "/"))))
	sc := max(byPkg, byDir)
	switch {
	case sc == 0:
		return OriginMiss, 0
	case exact:
		return OriginExact, sc
	}
	return OriginPartial, sc
}

// ResolveCodeOrigin — kod yeri → DevOps dosya linki ve satırları. Ağa yalnız depo çözülünce çıkar.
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
	out.Capped = sc.capped
	p, match := MatchOriginPath(sc.paths, loc)
	switch match {
	case OriginAmbiguous:
		return fail(CodeOriginAmbiguous, "")
	case OriginMiss:
		return fail(CodeTreeMiss, cappedTreeNote(sc.capped, sc.why, len(sc.paths), s.treePathCap(), nil, 0))
	}
	out.URL = FileURLAt(cfg, project, out.Repo, sc.src, p, loc.Line)
	if out.URL == "" {
		return fail(CodeOther, "")
	}
	out.Uncertain = match == OriginPartial || (match == OriginNameOnly && sc.capped)
	out.Outcome, out.Path = CodeOK, strings.TrimPrefix(p, "/")
	if out.NoCode = originNoCode(sc.rev, match, sc.capped, p, loc.Line); out.NoCode != "" {
		return out
	}
	body, err := sc.fetch(ctx, p)
	if err != nil {
		out.NoCode = NoCodeRead
		return out
	}
	if out.Code = originSnippet(body, loc.Line); out.Code == nil {
		out.NoCode = NoCodeLine
	}
	return out
}
