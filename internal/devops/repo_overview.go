package devops

// repo_overview.go — v0.10.2540 (operatör onayı 2026-12-04, kod inceleme
// teklifi): sohbetin repo_overview aracının DevOps yarısı.
//
// read_source_code TEK dosya okur; model depo ağacını göremez, bu yüzden
// "bu servisin yapısı ne?" sorusu dosya adı tahminiyle çözülmeye çalışılırdı.
// Özet SUNUCUDA, deterministik kurulur — modele gezinti bırakılmaz:
//
//  1. Zincir read_source_code'unkiyle AYNI: depo YALNIZ servisten
//     (çağıran ResolveRepo'dan verir), proje resolveProject (Ayarlar > pin >
//     önek > koleksiyon listesi), branş + ağaç resolveChain (10 dk cache'li
//     ağaç; yeni liste isteği yok). Sürüm yok: dal ucu.
//  2. Ağaçtan YALNIZ yol türetilir: diller (uzantı), üst paketler, giriş
//     noktaları (ad deseni), test dosyası sayısı. Sayılan / listelenen her
//     kaynak yol ClassifySourcePath'ten geçer: yapılandırma ya da kimlik
//     kokulu yol özette adıyla bile görünmez.
//  3. Bağımlılık dosyaları (pom.xml, build.gradle[.kts], package.json,
//     go.mod) en çok OverviewDepFilesMax tanesi okunur ve YALNIZ sunucuda
//     ayrıştırılır (dep_parse.go): dışarı koordinat (ad + sürüm) çıkar, ham
//     metin asla. Uygulama yapılandırması (application.yml, .properties,
//     .env …) hiç istenmez. Her dosya isteğinden ÖNCE çağıranın hız kapısı
//     (allowFetch) sorulur.
//  4. Ağaç tavana dayandıysa (TreeCapped) özet bunu söyler: sayılar okunan
//     bölümün sayılarıdır.

import (
	"context"
	"fmt"
	"sort"
	"strings"
)

const (
	// OverviewDepFilesMax — okunan en çok bağımlılık dosyası (sığdan derine).
	OverviewDepFilesMax = 3
	// overviewEntryMax — devops'un döndürdüğü en çok giriş noktası (biçimci
	// ayrıca keser; burası bellek tavanı).
	overviewEntryMax = 200
)

// OverviewRequest — RepoOverview girdisi; Repo ve Hint ÇAĞIRANIN servis →
// depo çözümünden gelir (model dokunamaz).
type OverviewRequest struct {
	Repo    string
	Hint    ProjectHint
	Service string
}

// LangCount — dil ve dosya sayısı.
type LangCount struct {
	Lang  string `json:"lang"`
	Files int    `json:"files"`
}

// DirCount — üst paket / dizin ve kaynak dosya sayısı.
type DirCount struct {
	Dir   string `json:"dir"`
	Files int    `json:"files"`
}

// EntryPoint — ad deseniyle bulunan giriş noktası.
type EntryPoint struct {
	Kind string `json:"kind"`
	Path string `json:"path"`
}

// DepFile — bulunan bağımlılık dosyası. Read=false → okunmadı (tavan ya
// da hız sınırı; Note söyler). Parsed=false (okundu) → ayrıştırılamadı.
type DepFile struct {
	Path   string  `json:"path"`
	Kind   DepKind `json:"kind"`
	Read   bool    `json:"read"`
	Parsed bool    `json:"parsed"`
	Note   string  `json:"note,omitempty"`
	Deps   []Dep   `json:"deps,omitempty"`
	Total  int     `json:"total,omitempty"`
}

// RepoOverview — özetin ürünü. Reason KOD İÇERMEZ.
type RepoOverview struct {
	Outcome     SourceOutcome
	Reason      string
	Repo        string
	Project     string
	Branch      string
	TreePaths   int
	TreeCapped  bool
	TreeNote    string
	SourceFiles int
	Languages   []LangCount
	Packages    []DirCount
	Modules     []string
	EntryPoints []EntryPoint
	EntryTotal  int
	TestFiles   int
	DepFiles    []DepFile
}

// RepoOverview — servisin deposunun deterministik özeti. allowFetch her
// bağımlılık dosyası isteğinden önce çağrılır; false → dosya okunmaz.
func (s *Service) RepoOverview(ctx context.Context, req OverviewRequest, allowFetch func() bool) RepoOverview {
	out := RepoOverview{Repo: strings.TrimSpace(req.Repo)}
	if s == nil || !s.Configured() {
		out.Outcome, out.Reason = SourceUnconfigured, "kod entegrasyonu yapılandırılmamış (Ayarlar → Kod entegrasyonu)"
		return out
	}
	if out.Repo == "" {
		out.Outcome, out.Reason = SourceRepoUnresolved, "servis için depo çözülemedi"
		return out
	}
	cfg := s.CurrentSettings()
	parent := ctx
	ctx, cancel := context.WithTimeout(ctx, s.fetchDeadline())
	defer cancel()
	cli := s.clientFor(cfg.InsecureSkipVerify)
	project, _, dead := s.resolveProject(ctx, cli, cfg, req.Hint, out.Repo)
	if dead != "" {
		out.Outcome, out.Reason = SourceProjectDeadEnd, dead
		return out
	}
	cfg.Project = project
	out.Project = project
	ch := s.resolveChain(ctx, parent, cli, cfg, out.Repo)
	out.Repo, out.Branch = ch.repo, ch.branch
	if ch.class != "" {
		out.Outcome, out.Reason = SourceBackendError, ch.reason
		if ch.class == CodeDeadline {
			out.Outcome = SourceDeadline
		}
		if o, r, ok := sourceParentOutcome(parent); ok {
			out.Outcome, out.Reason = o, r
		}
		return out
	}
	out.Reason = ch.note
	summarizeTree(&out, ch.paths)
	out.TreePaths, out.TreeCapped = len(ch.paths), ch.capped
	if ch.capped {
		out.TreeNote = cappedTreeNote(true, ch.cappedWhy, len(ch.paths), s.treePathCap(), nil, 0)
		out.TreeNote = strings.TrimSuffix(out.TreeNote, " — eşleşme kesik bölgede olabilir") + " — sayılar okunan bölümün"
	}
	ref := RefSpec{Kind: "branch", Name: ch.branch}
	for i := range out.DepFiles {
		df := &out.DepFiles[i]
		if i >= OverviewDepFilesMax {
			df.Note = "okunmadı (dosya tavanı)"
			continue
		}
		if allowFetch != nil && !allowFetch() {
			df.Note = "okunmadı (hız sınırı)"
			continue
		}
		body, err := fetchItemContentAt(ctx, cli, cfg, ch.ver, ch.repo, ref, df.Path)
		if err != nil {
			df.Note = "okunamadı"
			continue
		}
		df.Read = true
		body, _ = trimTruncatedBody(body, fileBodyCap)
		deps, total, ok := ParseDeps(df.Kind, body)
		df.Parsed, df.Deps, df.Total = ok, deps, total
		if !ok {
			df.Note = "ayrıştırılamadı"
		}
	}
	for i := range out.DepFiles {
		out.DepFiles[i].Path = strings.TrimPrefix(out.DepFiles[i].Path, "/")
	}
	out.Outcome = SourceOK
	return out
}

// overviewSkipDirs — sayılmayan dizinler (üretilmiş / indirilmiş içerik).
var overviewSkipDirs = map[string]bool{
	"node_modules": true, "vendor": true, "target": true, "build": true, "dist": true, "out": true,
	".git": true, ".gradle": true, ".idea": true, ".mvn": true, "bin": true, "obj": true, "generated": true,
}

// overviewLangs — uzantı → dil (sourceAllowExt kümesinin görünen adları).
var overviewLangs = map[string]string{
	"java": "Java", "kt": "Kotlin", "kts": "Kotlin", "scala": "Scala", "groovy": "Groovy", "cs": "C#",
	"go": "Go", "py": "Python", "js": "JavaScript", "jsx": "JavaScript", "ts": "TypeScript", "tsx": "TypeScript",
	"rb": "Ruby", "php": "PHP", "sql": "SQL", "xml": "MyBatis XML",
}

// overviewEntryKinds — giriş noktası ad sonekleri (öncelik sırası).
var overviewEntryKinds = []string{"Application", "Controller", "Resource", "Consumer", "Listener", "Job", "Scheduler"}

// overviewMainNames — ad deseniyle "main" giriş noktası sayılan dosyalar.
var overviewMainNames = map[string]bool{"main.go": true, "Main.java": true, "Main.kt": true, "main.py": true, "__main__.py": true}

// overviewGroupRoots — JVM dışı dillerde iki seviyeli gruplanan kök dizinler.
var overviewGroupRoots = map[string]bool{"internal": true, "pkg": true, "cmd": true, "src": true, "lib": true,
	"app": true, "apps": true, "packages": true, "services": true, "modules": true}

// overviewJVMRoots — JVM kaynak kökleri (paket yolu bunların altında başlar).
var overviewJVMRoots = []string{"src/main/java/", "src/main/kotlin/", "src/main/scala/", "src/main/groovy/"}

func overviewSkipped(p string) bool {
	for _, seg := range strings.Split(strings.Trim(p, "/"), "/") {
		if overviewSkipDirs[seg] {
			return true
		}
	}
	return false
}

// depPathSuspicious — SAF: bağımlılık dosyasının yolu kimlik kokulu bir
// parça (sourceDenyTokens) ya da .env dizini taşıyor mu? Uzantı yasağı
// burada uygulanmaz (package.json / pom.xml zaten ham okunmaz).
func depPathSuspicious(p string) bool {
	lower := strings.ToLower(p)
	for _, seg := range strings.Split(lower, "/") {
		if strings.HasPrefix(seg, ".env") {
			return true
		}
	}
	for _, tok := range sourceDenyTokens {
		if strings.Contains(lower, tok) {
			return true
		}
	}
	return false
}

// overviewTestPath — SAF: yol test kodu mu (dizin ya da ad deseni).
func overviewTestPath(p string) bool {
	lp := strings.ToLower(p)
	segs := strings.Split(strings.Trim(lp, "/"), "/")
	for _, seg := range segs[:len(segs)-1] {
		if seg == "test" || seg == "tests" || seg == "__tests__" || seg == "testdata" {
			return true
		}
	}
	base := segs[len(segs)-1]
	orig := p[strings.LastIndex(p, "/")+1:]
	switch {
	case strings.HasSuffix(base, "_test.go"), strings.HasPrefix(base, "test_") && strings.HasSuffix(base, ".py"),
		strings.Contains(base, ".test."), strings.Contains(base, ".spec."):
		return true
	}
	stem := orig
	if i := strings.Index(stem, "."); i > 0 {
		stem = stem[:i]
	}
	return strings.HasSuffix(stem, "Test") || strings.HasSuffix(stem, "Tests") || strings.HasSuffix(stem, "IT")
}

// entryKindOf — SAF: kaynak dosyanın giriş noktası türü ("" = değil).
func entryKindOf(p string) string {
	base := p[strings.LastIndex(p, "/")+1:]
	if overviewMainNames[base] {
		return "main"
	}
	stem := base
	if i := strings.Index(stem, "."); i > 0 {
		stem = stem[:i]
	}
	for _, k := range overviewEntryKinds {
		if strings.HasSuffix(stem, k) && len(stem) > len(k) {
			return k
		}
	}
	return ""
}

func entryRank(kind string) int {
	if kind == "main" {
		return 0
	}
	for i, k := range overviewEntryKinds {
		if k == kind {
			return i + 1
		}
	}
	return len(overviewEntryKinds) + 1
}

// jvmPackageDir — SAF: JVM kaynak kökünün altındaki paket dizini ("" = değil).
func jvmPackageDir(dir string) (string, bool) {
	d := strings.TrimPrefix(dir, "/") + "/"
	for _, r := range overviewJVMRoots {
		if i := strings.Index(d, r); i >= 0 && (i == 0 || d[i-1] == '/') {
			return strings.Trim(d[i+len(r):], "/"), true
		}
	}
	return "", false
}

// summarizeTree — SAF: ağaç yollarından diller, paketler, giriş noktaları,
// test sayısı ve bağımlılık dosyaları (okunmamış hâlde).
func summarizeTree(out *RepoOverview, paths []string) {
	langs := map[string]int{}
	var jvmDirs, otherDirs []string
	var entries []EntryPoint
	var depFiles []DepFile
	for _, p := range paths {
		if p == "" || strings.HasSuffix(p, "/") || overviewSkipped(p) {
			continue
		}
		if k, ok := DepFileKind(p); ok {
			if !depPathSuspicious(p) { // kimlik kokulu dizindeki bağımlılık dosyası istenmez
				depFiles = append(depFiles, DepFile{Path: p, Kind: k})
			}
			continue
		}
		if ok, _ := ClassifySourcePath(p); !ok {
			continue
		}
		ext := sourceExt(p[strings.LastIndex(p, "/")+1:])
		if overviewTestPath(p) {
			out.TestFiles++
			continue
		}
		out.SourceFiles++
		if l := overviewLangs[ext]; l != "" {
			langs[l]++
		}
		dir := ""
		if i := strings.LastIndex(p, "/"); i > 0 {
			dir = p[:i]
		}
		if pkg, ok := jvmPackageDir(dir); ok {
			jvmDirs = append(jvmDirs, pkg)
		} else {
			otherDirs = append(otherDirs, strings.Trim(dir, "/"))
		}
		if k := entryKindOf(p); k != "" {
			entries = append(entries, EntryPoint{Kind: k, Path: strings.TrimPrefix(p, "/")})
		}
	}
	for l, n := range langs {
		out.Languages = append(out.Languages, LangCount{Lang: l, Files: n})
	}
	sort.Slice(out.Languages, func(i, j int) bool {
		a, b := out.Languages[i], out.Languages[j]
		if a.Files != b.Files {
			return a.Files > b.Files
		}
		return a.Lang < b.Lang
	})
	out.Packages = packageGroups(jvmDirs, otherDirs)
	sort.SliceStable(entries, func(i, j int) bool {
		a, b := entries[i], entries[j]
		if ra, rb := entryRank(a.Kind), entryRank(b.Kind); ra != rb {
			return ra < rb
		}
		if len(a.Path) != len(b.Path) {
			return len(a.Path) < len(b.Path)
		}
		return a.Path < b.Path
	})
	out.EntryTotal = len(entries)
	if len(entries) > overviewEntryMax {
		entries = entries[:overviewEntryMax]
	}
	out.EntryPoints = entries
	sort.Slice(depFiles, func(i, j int) bool {
		di, dj := strings.Count(depFiles[i].Path, "/"), strings.Count(depFiles[j].Path, "/")
		if di != dj {
			return di < dj
		}
		return depFiles[i].Path < depFiles[j].Path
	})
	out.DepFiles = depFiles
	for _, df := range depFiles {
		d := strings.Trim(df.Path, "/")
		if i := strings.LastIndex(d, "/"); i > 0 && !overviewHas(out.Modules, d[:i]) {
			out.Modules = append(out.Modules, d[:i])
		}
	}
}

func overviewHas(xs []string, s string) bool {
	for _, x := range xs {
		if x == s {
			return true
		}
	}
	return false
}

// packageGroups — SAF: JVM paket dizinleri ortak önekin bir altında,
// diğerleri kök dizinde (internal/, src/ … altında iki seviye) gruplanır;
// dosya sayısı azalan.
func packageGroups(jvm, other []string) []DirCount {
	counts := map[string]int{}
	if len(jvm) > 0 {
		common := strings.Split(jvm[0], "/")
		for _, d := range jvm[1:] {
			segs := strings.Split(d, "/")
			n := 0
			for n < len(common) && n < len(segs) && common[n] == segs[n] {
				n++
			}
			common = common[:n]
		}
		for _, d := range jvm {
			segs := strings.Split(d, "/")
			k := len(common) + 1
			if k > len(segs) {
				k = len(segs)
			}
			key := strings.Join(segs[:k], ".")
			if key == "" {
				key = "(varsayılan paket)"
			}
			counts[key]++
		}
	}
	for _, d := range other {
		segs := strings.Split(d, "/")
		key := segs[0] + "/"
		if len(segs) > 1 && overviewGroupRoots[segs[0]] {
			key = segs[0] + "/" + segs[1] + "/"
		}
		if segs[0] == "" {
			key = "(kök)"
		}
		counts[key]++
	}
	out := make([]DirCount, 0, len(counts))
	for k, n := range counts {
		out = append(out, DirCount{Dir: k, Files: n})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Files != out[j].Files {
			return out[i].Files > out[j].Files
		}
		return out[i].Dir < out[j].Dir
	})
	return out
}

// RefLabel — özetin ref gösterimi ("release (dal)").
func (o RepoOverview) RefLabel() string {
	if o.Branch == "" {
		return ""
	}
	return fmt.Sprintf("%s (dal)", o.Branch)
}
