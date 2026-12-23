package devops

// pattern_sites.go — v0.10.2683 (operatör: "CoSRE ilgili kodu arayıp bulsun ve
// StackOverflow'a sebep olan kodu çözebilsin"; docs/cosre/code-root-cause-audit.md
// §6). Yığında uygulama çerçevesi YOKKEN, yığının kendisi bir birikim deseni
// taşıyorsa (873 × Consumer.lambda$andThen) depoda aranacak metin ve isabetin
// gerçekten birikim yeri olup olmadığı. Bu dosya SAF; ağ pattern_code.go'da.

import (
	"regexp"
	"strings"

	"github.com/cilcenk/coremetry/internal/stackparse"
)

// StackPattern — tanınan yığın deseni.
type StackPattern struct {
	ID       string
	Searches []patternSearch // sırayla; sonraki yalnız öncekinin adayı yoksa
	Info     string          // modele giden DESEN BİLGİSİ
}

// patternSearch — tek Code Search sorgusu ve isabette aranan çağrı.
type patternSearch struct {
	Call string // metot adı
	// SelfAssign — çağrı ancak "x = x.metot(…)" biçiminde birikir (Function /
	// Consumer değişmezdir). false: alıcının KENDİSİ biriktirir (builder).
	SelfAssign bool
}

func (p patternSearch) query() string { return p.Call + " ext:java" }

// configureMessageConverters — Spring RestClient.Builder her çağrıda
// convertersConfigurer.andThen(...) yapar (DefaultRestClientBuilder kaynağından
// doğrulandı, 2026-12-23). Doğrulanmamış builder metodu buraya EKLENMEZ.
const builderPatternInfo = "Yığındaki andThen zinciri çağrı başına bir halka uzar. Spring RestClient.Builder.configureMessageConverters(...) öncekinin yerine geçmez, ÜSTÜNE eklenir; paylaşılan bir builder'da her istekte çağrılırsa zincir uzar ve sonunda build() sırasında yığın taşar. " +
	"Düzeltme seçenekleri: (1) istemciyi (RestClient) bir kez kur ve paylaş; (2) her istekte alan yerine builder.clone() üzerinde ayarla. Pod'u yeniden başlatmak zinciri sıfırlar ama sorun geri gelir."

const composePatternInfo = "Yığındaki birleştirme zinciri çağrı başına bir halka uzar: bir alan \"x = x.%s(...)\" ile her istekte kendi üstüne yazılıyorsa zincir hiç kısalmaz ve çalıştırılınca yığın taşar. " +
	"Düzeltme seçenekleri: (1) zinciri bir kez (kurucuda) kur; (2) her istekte yerel bir değişkende başlangıç değerinden kur, alana geri yazma."

// MatchStackPattern — SAF, tablo-testli: StackOverflowError VE yığına hâkim
// java.util.function birleştirme zinciri birlikte. Tetik bilerek dar: yanlış
// kod göstermek, kod göstermemekten pahalıdır.
func MatchStackPattern(stack string) (StackPattern, bool) {
	if !strings.Contains(stack, "StackOverflowError") {
		return StackPattern{}, false
	}
	iface, method, ok := stackparse.ComposeChain(stack)
	if !ok || (method != "andThen" && method != "compose") { // and/or aranamayacak kadar yaygın
		return StackPattern{}, false
	}
	self := patternSearch{Call: method, SelfAssign: true}
	if iface == "Consumer" && method == "andThen" {
		return StackPattern{ID: "consumer-andthen", Info: builderPatternInfo,
			Searches: []patternSearch{{Call: "configureMessageConverters"}, self}}, true
	}
	return StackPattern{ID: strings.ToLower(iface + "-" + method), Searches: []patternSearch{self}}, true
}

// infoFor — bulunan yerin arandığı sorguya uyan bilgi (builder isabeti ile
// kendi üstüne yazan alanın mekanizması farklıdır).
func (p StackPattern) infoFor(q patternSearch) string {
	if q.SelfAssign {
		return strings.Replace(composePatternInfo, "%s", q.Call, 1)
	}
	return p.Info
}

// PatternSite — dosyada bulunan birikim çağrısı.
type PatternSite struct {
	Line      int    // çağrının satırı (1-tabanlı)
	Field     string // paylaşılan alan
	FieldType string
	FieldLine int
	FieldDecl string
	Class     string
	Method    string
	Score     int
	anno      int // metot bildiriminin (anotasyon dahil) ofseti
	decl      int
}

var (
	classHeadRe    = regexp.MustCompile(`\b(?:class|record|enum|interface)\s+(\w+)`)
	freshChainRe   = regexp.MustCompile(`\.\s*(?:clone|mutate|builder|create|copy)\s*\(|\bnew\b`)
	chainRootRe    = regexp.MustCompile(`^(?:this\s*\.\s*)?([A-Za-z_$][\w$]*)\s*(?:\.|$)`)
	assignTargetRe = regexp.MustCompile(`(?:^|\s)(?:this\s*\.\s*)?([A-Za-z_$][\w$]*)\s*$`)
	declNameRe     = regexp.MustCompile(`([A-Za-z_$][\w$]*)\s*\(`)
	// Kurulum metotları: uygulama ömründe bir kez koşar, birikim yeri DEĞİL.
	setupAnnoRe = regexp.MustCompile(`@(?:[\w.]+\.)?(?:Bean|PostConstruct|Autowired|EventListener|BeforeAll|BeforeEach)\b`)
	setupNameRe = regexp.MustCompile(`^(?:afterPropertiesSet|customize|main|init|initialize|setup)$`)
	beanClassRe = regexp.MustCompile(`@(?:[\w.]+\.)?(?:Service|Component|RestController|Controller|Repository)\b`)
	configClsRe = regexp.MustCompile(`@(?:[\w.]+\.)?(?:Configuration|SpringBootApplication)\b`)
)

// openBraceBefore — off'u içeren en yakın '{' (yoksa -1). masked: maskJava.
func openBraceBefore(masked string, off int) int {
	depth := 0
	for i := off - 1; i >= 0; i-- {
		switch masked[i] {
		case '}':
			depth++
		case '{':
			if depth == 0 {
				return i
			}
			depth--
		}
	}
	return -1
}

// stmtStart — off'tan geriye deyimin / bildirimin başı: parantez dışındaki ilk
// ';' '{' '}' ya da eşleşmeyen '(' sonrası.
func stmtStart(masked string, off int) int {
	depth := 0
	for i := off - 1; i >= 0; i-- {
		switch c := masked[i]; {
		case c == ')':
			depth++
		case c == '(':
			if depth == 0 {
				return i + 1
			}
			depth--
		case depth == 0 && (c == ';' || c == '{' || c == '}'):
			return i + 1
		}
	}
	return 0
}

// lastAssign — parantez dışındaki son '=' (==, !=, <=, >=, -> değil); yoksa -1.
func lastAssign(s string) int {
	depth := 0
	for i := len(s) - 1; i >= 0; i-- {
		switch s[i] {
		case ')':
			depth++
		case '(':
			depth--
		case '=':
			if depth != 0 || (i+1 < len(s) && s[i+1] == '=') || (i > 0 && strings.IndexByte("=!<>+-*/|&", s[i-1]) >= 0) {
				continue
			}
			return i
		}
	}
	return -1
}

// fieldDecl — adın SINIF gövdesindeki alan bildirimi (yerel değişken değil).
func fieldDecl(masked, name string) (typ string, off int, ok bool) {
	re := regexp.MustCompile(`([A-Z][\w.$]*)(?:\s*<[^;=(){}]*>)?\s+` + regexp.QuoteMeta(name) + `\s*[;=]`)
	for _, m := range re.FindAllStringSubmatchIndex(masked, -1) {
		open := openBraceBefore(masked, m[0])
		if open < 0 || !classHeadRe.MatchString(masked[stmtStart(masked, open):open]) {
			continue
		}
		return masked[m[2]:m[3]], m[0], true
	}
	return "", 0, false
}

// FindPatternSites — SAF, tablo-testli: kaynakta BİRİKİM yeri olabilecek
// çağrılar. Üçü de ZORUNLU: alıcı paylaşılan bir ALAN, çevreleyen metot
// kurulum metodu değil, zincir taze bir kopyadan başlamıyor. Biri eksikse yer
// dönmez (puanla telafi edilmez: kurucuda bir kez ayarlanan builder doğru
// koddur). Puan yalnız sıralama.
func FindPatternSites(src string, q patternSearch) []PatternSite {
	src = strings.ReplaceAll(src, "\r\n", "\n")
	masked := maskJava(src)
	lines := splitSourceLines(src)
	re := regexp.MustCompile(`\.\s*` + regexp.QuoteMeta(q.Call) + `\s*\(`)
	var out []PatternSite
	for _, m := range re.FindAllStringIndex(masked, -1) {
		head := masked[stmtStart(masked, m[0]):m[0]]
		target := ""
		if eq := lastAssign(head); eq >= 0 {
			if t := assignTargetRe.FindStringSubmatch(head[:eq]); t != nil {
				target = t[1]
			}
			head = head[eq+1:]
		}
		chain := strings.TrimSpace(head)
		chain = strings.TrimSpace(strings.TrimPrefix(chain, "return "))
		root := chainRootRe.FindStringSubmatch(chain)
		if root == nil || freshChainRe.MatchString(chain) {
			continue
		}
		name := root[1]
		if q.SelfAssign && target != name {
			continue
		}
		typ, fOff, ok := fieldDecl(masked, name)
		if !ok {
			continue
		}
		site, ok := enclosingRequestMethod(masked, m[0], name, strings.HasPrefix(chain, "this"))
		if !ok {
			continue
		}
		site.Line = lineAt(src, m[0]+strings.Index(masked[m[0]:m[1]], q.Call))
		site.Field, site.FieldType, site.FieldLine = name, typ, lineAt(src, fOff)
		site.FieldDecl = strings.TrimSpace(lines[site.FieldLine-1])
		if strings.HasSuffix(typ, "Builder") {
			site.Score += 2
		}
		out = append(out, site)
	}
	return out
}

// enclosingRequestMethod — çağrıyı içeren metot; kurulum yolu ya da adı
// gölgeleyen parametre / yerel değişken varsa ok=false.
func enclosingRequestMethod(masked string, call int, field string, viaThis bool) (PatternSite, bool) {
	for at := call; ; {
		open := openBraceBefore(masked, at)
		if open < 0 {
			return PatternSite{}, false
		}
		start := stmtStart(masked, open)
		if classHeadRe.MatchString(masked[start:open]) {
			return PatternSite{}, false // alan ilklendiricisi
		}
		parent := openBraceBefore(masked, start)
		if parent < 0 {
			return PatternSite{}, false
		}
		ph := masked[stmtStart(masked, parent):parent]
		cls := classHeadRe.FindStringSubmatch(ph)
		if cls == nil {
			at = open // lambda / if / for gövdesi: bir üst blok
			continue
		}
		for start < open && strings.IndexByte(" \t\n", masked[start]) >= 0 {
			start++
		}
		decl := skipAnnotations(masked, start)
		if decl < start || decl >= open {
			return PatternSite{}, false
		}
		mn := declNameRe.FindStringSubmatch(masked[decl:open])
		if mn == nil { // static / instance ilklendirici blok
			return PatternSite{}, false
		}
		if mn[1] == cls[1] || setupNameRe.MatchString(mn[1]) || setupAnnoRe.MatchString(masked[start:decl]) || configClsRe.MatchString(ph) {
			return PatternSite{}, false
		}
		if !viaThis {
			shadow := regexp.MustCompile(`([\w>\]]+)\s+` + regexp.QuoteMeta(field) + `\s*[=;,):]`)
			for _, m := range shadow.FindAllStringSubmatch(masked[decl:call], -1) {
				if m[1] != "return" && m[1] != "throw" { // "return x;" bildirim değil
					return PatternSite{}, false
				}
			}
		}
		site := PatternSite{Class: cls[1], Method: mn[1], anno: start, decl: decl, Score: 5}
		if beanClassRe.MatchString(ph) {
			site.Score++
		}
		return site, true
	}
}

// patternWindowMaxLines — bundan uzun metotta pencere çağrının çevresidir.
const patternWindowMaxLines = 60

// PatternWindow — SAF: yerin kod penceresi. Kısa metot bütünüyle; uzun metotta
// çağrı satırı ORTADA (metodun başından kesmek çağrıyı düşürürdü).
func PatternWindow(src string, site PatternSite) (CodeWindow, bool) {
	src = strings.ReplaceAll(src, "\r\n", "\n")
	mw, ok := methodWindowFrom(src, maskJava(src), site.anno, site.decl, 0)
	if !ok {
		return CodeWindow{}, false
	}
	w := mw.Window
	if mw.Lines > patternWindowMaxLines {
		from, to := site.Line-patternWindowMaxLines/2, site.Line+patternWindowMaxLines/2-1
		if from < w.FromLine {
			from, to = w.FromLine, w.FromLine+patternWindowMaxLines-1
		} else if to > w.ToLine {
			from, to = w.ToLine-patternWindowMaxLines+1, w.ToLine
		}
		w.FromLine, w.ToLine, w.Content = from, to, numberedLines(splitSourceLines(src), from, to)
	}
	w.Pattern, w.CallLine, w.Frame = true, site.Line, site.Class+"."+site.Method
	if site.FieldLine < w.FromLine || site.FieldLine > w.ToLine {
		w.Signature, w.SignatureLine = site.FieldDecl, site.FieldLine
	}
	return w, true
}
