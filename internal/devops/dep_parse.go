package devops

// dep_parse.go — v0.10.2540 (operatör onayı 2026-12-04, kod inceleme teklifi
// karar 2): bağımlılık dosyalarının SUNUCU tarafı ayrıştırıcıları.
//
// pom.xml, build.gradle, build.gradle.kts, package.json ve go.mod
// read_source_code'un ret listesinde kalır (yapılandırma / kaynak dışı):
// modele HAM içerik hiçbir zaman gitmez. repo_overview bu dosyaları yalnız
// burada okur ve dışarı YALNIZ bağımlılık koordinatı (ad + sürüm) çıkarır.
// Koordinat sıkı bir karakter kümesinden geçer (depCoordRe): yorum, dize,
// URL ya da serbest metin koordinat kılığında modele taşınamaz — geçmeyen
// girdi sessizce düşer. Dosya çözülemezse sonuç "ayrıştırılamadı" olur;
// ham metin ASLA yankılanmaz.

import (
	"bufio"
	"bytes"
	"encoding/json"
	"encoding/xml"
	"regexp"
	"sort"
	"strings"
)

// DepKind — bağımlılık dosyası türü (dosyanın taban adından).
type DepKind string

const (
	DepMaven   DepKind = "maven"  // pom.xml
	DepGradle  DepKind = "gradle" // build.gradle / build.gradle.kts
	DepNPM     DepKind = "npm"    // package.json
	DepGoMod   DepKind = "gomod"  // go.mod
	depNameMax         = 120
	depVerMax          = 48
	// DepPerFileMax — bir dosyadan tutulan en çok bağımlılık (geri kalanı sayılır).
	DepPerFileMax = 40
)

// depFileKinds — taban ad → tür (harf-duyarlı: Maven / npm / Go adları sabittir).
var depFileKinds = map[string]DepKind{
	"pom.xml": DepMaven, "build.gradle": DepGradle, "build.gradle.kts": DepGradle,
	"package.json": DepNPM, "go.mod": DepGoMod,
}

// DepFileKind — SAF: yolun taban adı bir bağımlılık dosyası mı.
func DepFileKind(p string) (DepKind, bool) {
	base := p
	if i := strings.LastIndex(p, "/"); i >= 0 {
		base = p[i+1:]
	}
	k, ok := depFileKinds[base]
	return k, ok
}

// Dep — tek bağımlılık koordinatı.
type Dep struct {
	Name    string `json:"name"`
	Version string `json:"version,omitempty"`
}

// depCoordRe — koordinatın izinli karakterleri (Maven g:a, npm @scope/ad,
// Go modül yolu). Boşluk, tırnak, köşeli / açılı parantez yok.
var depCoordRe = regexp.MustCompile(`^[A-Za-z0-9@][A-Za-z0-9@/._:+~-]*$`)

// depVersionRe — sürüm: semver, aralık işaretleri, Maven ${özellik}.
var depVersionRe = regexp.MustCompile(`^[A-Za-z0-9^~<>=.*_+${}-][A-Za-z0-9^~<>=.*_+${}|, -]*$`)

// cleanDep — SAF: koordinat kapısı; geçmeyen girdi düşer (ok=false).
func cleanDep(name, version string) (Dep, bool) {
	name, version = strings.TrimSpace(name), strings.TrimSpace(version)
	if name == "" || len(name) > depNameMax || !depCoordRe.MatchString(name) {
		return Dep{}, false
	}
	if version != "" && (len(version) > depVerMax || !depVersionRe.MatchString(version)) {
		version = ""
	}
	return Dep{Name: name, Version: version}, true
}

// ParseDeps — SAF: dosya içeriğinden koordinatlar. ok=false → dosya
// ayrıştırılamadı (bozuk). Liste ad sırasında, tekil; total süzgeçten geçen
// bütün koordinatlar (liste DepPerFileMax'ta kesilir).
func ParseDeps(kind DepKind, body string) (deps []Dep, total int, ok bool) {
	var raw []Dep
	switch kind {
	case DepMaven:
		raw, ok = parsePom(body)
	case DepGradle:
		raw, ok = parseGradle(body)
	case DepNPM:
		raw, ok = parsePackageJSON(body)
	case DepGoMod:
		raw, ok = parseGoMod(body)
	}
	if !ok {
		return nil, 0, false
	}
	seen := map[string]bool{}
	for _, d := range raw {
		c, good := cleanDep(d.Name, d.Version)
		if !good || seen[c.Name] {
			continue
		}
		seen[c.Name] = true
		deps = append(deps, c)
	}
	sort.Slice(deps, func(i, j int) bool { return deps[i].Name < deps[j].Name })
	total = len(deps)
	if len(deps) > DepPerFileMax {
		deps = deps[:DepPerFileMax]
	}
	return deps, total, true
}

// parsePom — project/dependencies/dependency (dependencyManagement ve
// plugin bağımlılıkları DEĞİL: doğrudan bağımlılıklar). ${özellik} aynı
// dosyanın <properties> bloğundan ve project.version'dan çözülür;
// çözülemeyen yer tutucu olduğu gibi kalır.
func parsePom(body string) ([]Dep, bool) {
	var p struct {
		XMLName xml.Name `xml:"project"`
		Version string   `xml:"version"`
		Parent  struct {
			Version string `xml:"version"`
		} `xml:"parent"`
		Properties struct {
			Items []struct {
				XMLName xml.Name
				Value   string `xml:",chardata"`
			} `xml:",any"`
		} `xml:"properties"`
		Deps []struct {
			Group    string `xml:"groupId"`
			Artifact string `xml:"artifactId"`
			Version  string `xml:"version"`
		} `xml:"dependencies>dependency"`
	}
	dec := xml.NewDecoder(strings.NewReader(body))
	dec.Strict = true
	if err := dec.Decode(&p); err != nil {
		return nil, false
	}
	props := map[string]string{}
	for _, it := range p.Properties.Items {
		props[it.XMLName.Local] = strings.TrimSpace(it.Value)
	}
	pv := strings.TrimSpace(p.Version)
	if pv == "" {
		pv = strings.TrimSpace(p.Parent.Version)
	}
	if pv != "" {
		props["project.version"] = pv
	}
	out := make([]Dep, 0, len(p.Deps))
	for _, d := range p.Deps {
		g, a := strings.TrimSpace(d.Group), strings.TrimSpace(d.Artifact)
		if a == "" {
			continue
		}
		name := a
		if g != "" {
			name = g + ":" + a
		}
		out = append(out, Dep{Name: name, Version: resolvePomProp(strings.TrimSpace(d.Version), props)})
	}
	return out, true
}

// resolvePomProp — SAF: tek bir ${ad} yer tutucusu özellikten (bir adım).
func resolvePomProp(v string, props map[string]string) string {
	if strings.HasPrefix(v, "${") && strings.HasSuffix(v, "}") {
		if r, ok := props[v[2:len(v)-1]]; ok && r != "" && !strings.Contains(r, "${") {
			return r
		}
	}
	return v
}

// gradleDepRe — yapılandırma + "grup:ad[:sürüm]" dize gösterimi (Groovy ve
// Kotlin DSL: parantezli ya da değil, tek ya da çift tırnak).
var gradleDepRe = regexp.MustCompile(`^\s*(implementation|api|compileOnly|runtimeOnly|testImplementation|testRuntimeOnly|testCompileOnly|annotationProcessor|kapt|ksp|compile|testCompile|runtime)\s*\(?\s*["']([^"'\s:]+):([^"'\s:]+)(?::([^"'\s:@]+))?(?:@[^"'\s]+)?["']`)

// parseGradle — satır bazlı; platform(...) / project(...) / değişkenli
// gösterim tanınmaz (yanlış koordinat yerine hiç). Boş dosya bozuk değildir.
func parseGradle(body string) ([]Dep, bool) {
	if strings.ContainsRune(body, 0) {
		return nil, false
	}
	var out []Dep
	sc := bufio.NewScanner(strings.NewReader(body))
	sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
	for sc.Scan() {
		m := gradleDepRe.FindStringSubmatch(sc.Text())
		if m == nil {
			continue
		}
		out = append(out, Dep{Name: m[2] + ":" + m[3], Version: m[4]})
	}
	if sc.Err() != nil {
		return nil, false
	}
	return out, true
}

// parsePackageJSON — dependencies + devDependencies + peerDependencies.
func parsePackageJSON(body string) ([]Dep, bool) {
	var p struct {
		Deps map[string]any `json:"dependencies"`
		Dev  map[string]any `json:"devDependencies"`
		Peer map[string]any `json:"peerDependencies"`
	}
	dec := json.NewDecoder(bytes.NewReader([]byte(body)))
	if err := dec.Decode(&p); err != nil {
		return nil, false
	}
	var out []Dep
	for _, m := range []map[string]any{p.Deps, p.Dev, p.Peer} {
		for n, v := range m {
			s, _ := v.(string)
			out = append(out, Dep{Name: n, Version: s})
		}
	}
	return out, true
}

// parseGoMod — require satırları (tek satır ve blok). "module" satırı yoksa
// dosya go.mod değildir → bozuk.
func parseGoMod(body string) ([]Dep, bool) {
	var out []Dep
	module, inBlock := false, false
	for _, ln := range strings.Split(body, "\n") {
		if i := strings.Index(ln, "//"); i >= 0 {
			ln = ln[:i]
		}
		f := strings.Fields(ln)
		if len(f) == 0 {
			continue
		}
		switch {
		case inBlock && f[0] == ")":
			inBlock = false
		case inBlock:
			if len(f) >= 2 {
				out = append(out, Dep{Name: f[0], Version: f[1]})
			}
		case f[0] == "module" && len(f) >= 2:
			module = true
		case f[0] == "require" && len(f) == 2 && f[1] == "(":
			inBlock = true
		case f[0] == "require" && len(f) >= 3:
			out = append(out, Dep{Name: f[1], Version: f[2]})
		}
	}
	if !module || inBlock {
		return nil, false
	}
	return out, true
}
