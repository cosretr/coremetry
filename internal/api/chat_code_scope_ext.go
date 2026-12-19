package api

// chat_code_scope_ext.go — 2026-12-19 (operatör onayı "both"; spec
// docs/specs/cosre-code-scope-2026-12-19.md): kod turunun iki AÇIK-İSTEK
// genişlemesi. İkisi de YALNIZ kullanıcı o turda açıkça isterse ve YALNIZ
// açık kod turunda (ct.On, bağımsız sohbet; chat_code_turn.go kapıları —
// oturum kullanıcısı, DevOps, devops-code toolset, localOnly profil — aynen)
// devreye girer. İstek yoksa codeExt nil'dir ve katalog, prompt, kapsam,
// bütçe ve audit satırı bayt bayt eskisidir.
//
//  1. REFERANS DEPO (isReferencedRepoAsk / namedRepoMentions): kapsamdaki
//     servisin derleme dosyalarının (repo_overview'un sunucuda ayrıştırdığı
//     koordinatlar) işaret ettiği depolar AÇIK kuralla çözülür
//     (devops.RefRepoName + MatchReferencedRepos: artifactId / modül yolunun
//     son parçası / paket adı == depo adı, aynı proje; bulanık eşleşme yok).
//     Kullanıcının soruda ADIYLA andığı ve katalogda bulunan (öznenin kendi
//     deposu olmayan) depo da açılır; ad katalogda yoksa genişleme açılmaz.
//     Açılan her depo step etiketiyle listelenir; okunan her dosya da.
//  2. DERİN OKUMA (isDeepCodeAsk): turun kod bütçesi Ayarlar'daki
//     effectiveLookupLimit / effectiveCodeBudgetRunes'tan türetilir (dosya
//     ×2.5, karakter ×3, mutlak tavanlarla; varsayılan 6 → 15 dosya, 10 000 →
//     30 000 karakter). Bütçe defteri read_source_code'u sarar: dolunca araç
//     DevOps'a gitmeden açık hata döner. Döngünün çağrı tavanı bütçeye sığacak
//     kadar yükselir (deepCodeCallsCeiling).
//
// Hız sınırı (chat_source_rate.go) değişmez: her okuma ve her özet aynı
// kullanıcı kovasından düşer.

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"sync"

	"github.com/cilcenk/coremetry/internal/devops"
	"github.com/cilcenk/coremetry/internal/mcp"
	"github.com/cilcenk/coremetry/internal/mcptools"
)

const (
	// deepCodeFilesCeiling / deepCodeRunesCeiling — derin turun mutlak tavanları.
	deepCodeFilesCeiling = devops.MaxCodeLookupLimit
	deepCodeRunesCeiling = 60000
	// deepCodeCallsCeiling — derin turda döngünün çağrı tavanı en çok bu.
	deepCodeCallsCeiling = 24
	// codeExtRefsMax — bir turda açılan en çok referans depo.
	codeExtRefsMax = 8
	// codeExtBasesMax — tembel çözümde özeti okunan en çok temel servis.
	codeExtBasesMax = 3
	// codeExtBaseTries — tembel çözümde bir temel servisin özeti en çok kaç
	// kez denenir (hata / hız sınırında bir yeniden deneme).
	codeExtBaseTries = 2
	codeRefVia       = "reference"
	codeRefSource    = "reference"
)

// codeAskFold — SAF: küçük harf + Türkçe harflerin ASCII katlaması (tetik kalıpları ASCII).
func codeAskFold(s string) string {
	return strings.NewReplacer("ı", "i", "ş", "s", "ğ", "g", "ü", "u", "ö", "o", "ç", "c", "̇", "", "’", "'").
		Replace(strings.ToLower(strings.ReplaceAll(s, "İ", "i")))
}

// codeVerbTR / codeVerbEN — AÇIK eylem biçimleri (kök + sayılı ek listesi,
// tam sözcük). Gevşek kök eşleşmesi yok: "bakiye", "okul", "acil", "access",
// "actually", "digital" eylem DEĞİLDİR.
const (
	codeVerbTR = `bak(in|iniz|ar|abilir\w*|alim|ip|sana|sin|mali\w*|mak|iver)?` +
		`|oku(yun|yunuz|r|yabilir\w*|yalim|yup|sana|sun|mali\w*|mak)?` +
		`|incele(yin|yiniz|r|yebilir\w*|yelim|yip|sene|sin|meli\w*|mek)?` +
		`|goster(in|iniz|ir|ebilir\w*|elim|ip|sene|sin)?` +
		`|ac(in|iniz|ar|abilir\w*|alim|ip|sana)?`
	codeVerbEN = `look|looks|looking|check|checking|read|reading|inspect|inspecting|open|review|reviewing|examine|dig`
)

var (
	// codeExtVerbRe — bakma / okuma eylemi.
	codeExtVerbRe = regexp.MustCompile(`\b(` + codeVerbTR + `|` + codeVerbEN + `)\b`)
	// codeExtNegRe — olumsuz istek: olumsuz emir / ulaç ("bakma", "bakmayın",
	// "bakmayalım", "bakmadan", "bakmana gerek yok"), "gerek yok", "istemiyorum",
	// "demedim"; EN "don't", "do not", "no need", "without".
	codeExtNegRe = regexp.MustCompile(`\b(bak|oku|incele|goster|ac)(ma|me)(yin|yiniz|yalim|yelim|dan|den|na|ne|sin|yacak\w*|yi)?\b` +
		`|\b(gerek yok|gerekmez|gerek yoktur|istemiyorum|istemiyoruz|istemem|demedim|demiyorum)\b` +
		`|\b(don'?t|do not|no need|not needed|without)\b`)
	// refAskRe — referans / ortak / bağımlı depo-kütüphane ifadesi.
	// (Baştaki sınır boşluk / noktalama: "bank-common reposu" bir depo ADIDIR, ifade değil.)
	refAskRe = regexp.MustCompile(`(?:^|[\s,;:(])(ortak|paylasilan|paylasimli|shared|common)\s+(kutuphane|library|libraries|lib|modul|module|repo|depo)\w*` +
		`|\breferans(\s+verilen|\s+alinan|\s+edilen)?\s+(repo|depo|kutuphane|modul)\w*` +
		`|\bbagimli\s+(oldugu\s+)?(repo|depo|kutuphane|modul)\w*` +
		`|\bbagimlilik\w*\s+(repo|depo|kod)\w*` +
		`|\b(cagriyi|cagrilan|cagiran)\s+(yapan\s+)?(modul|kutuphane|repo|depo)\w*\s+kod\w*` +
		`|\b(referenced|dependency|dependent|upstream)\s+(repo|repos|repository|repositories|library|libraries|module|modules)\b` +
		`|\blibrary'?s?\s+code\b`)
	// deepTRRe — Türkçe derin kod okuma ifadesi (eylem açık biçimde).
	deepTRRe = regexp.MustCompile(`\b(derin|derinlemesine|detayli|detaylica|ayrintili|ayrintilica|kapsamli|kapsamlica)\s+(bir\s+)?(kod\s+)?(` + codeVerbTR + `|inceleme\w*)\b` +
		`|\b(tum|butun)\s+ilgili\s+dosya\w*\s+(` + codeVerbTR + `)\b`)
	// deepENRe — İngilizce derin okuma ifadesi; koda değinmeyen "detailed
	// analysis" / "deep dive" tek başına derin kod turu DEĞİL (codeMentionRe).
	deepENRe = regexp.MustCompile(`\b(deep|deeper|thorough|in-depth|in depth)\s+(look|dive|review|read)\b` +
		`|\b(look|dig|read|review)\s+(deeper|more deeply|thoroughly|in depth)\b`)
	deepENAllFilesRe = regexp.MustCompile(`\bread\s+all\s+(the\s+)?relevant\s+files\b`)
	codeMentionRe    = regexp.MustCompile(`\b(code|source|files?|repo\w*|class\w*|methods?)\b`)
	// namedRepoRe — "<ad> reposuna / deposuna / kütüphanesine", "<ad> repo".
	namedRepoRe = regexp.MustCompile(`([a-z0-9][a-z0-9._-]{1,99})(?:'[a-z]+)?\s+(repo|depo|repository|kutuphane|library)\w*`)
	// namedRepoStop — ad sayılmayan genel sözcükler.
	namedRepoStop = map[string]bool{"ortak": true, "paylasilan": true, "shared": true, "common": true, "referans": true, "bagimli": true,
		"bu": true, "su": true, "o": true, "the": true, "that": true, "this": true, "ayni": true, "diger": true, "other": true, "its": true,
		"verilen": true, "alinan": true, "edilen": true, "referenced": true, "dependency": true, "upstream": true, "kod": true, "code": true,
		"servisin": true, "servis": true, "service": true, "projenin": true, "uygulamanin": true}
)

// isReferencedRepoAsk — SAF: kullanıcı referans / ortak kütüphane deposuna
// bakılmasını AÇIKÇA istiyor mu (ifade + eylem, olumsuz istek yok).
func isReferencedRepoAsk(q string) bool {
	f := codeAskFold(q)
	return refAskRe.MatchString(f) && codeExtVerbRe.MatchString(f) && !codeExtNegRe.MatchString(f)
}

// isDeepCodeAsk — SAF: kullanıcı derin / ayrıntılı KOD okuması istiyor mu.
func isDeepCodeAsk(q string) bool {
	f := codeAskFold(q)
	if codeExtNegRe.MatchString(f) {
		return false
	}
	return deepTRRe.MatchString(f) || deepENAllFilesRe.MatchString(f) || (deepENRe.MatchString(f) && codeMentionRe.MatchString(f))
}

// namedRepoMentions — SAF: soruda ADIYLA anılan depo ADAYLARI ("bank-common
// reposuna da bak"); eylem yoksa ya da olumsuz istekse boş. Aday kendi başına
// genişlemeyi AÇMAZ: katalogda (öznenin kendi deposu dışında) bulunmalı
// (startCodeExt).
func namedRepoMentions(q string) []string {
	f := codeAskFold(q)
	if !codeExtVerbRe.MatchString(f) || codeExtNegRe.MatchString(f) {
		return nil
	}
	var out []string
	for _, m := range namedRepoRe.FindAllStringSubmatch(f, -1) {
		n := strings.Trim(m[1], ".-_")
		if n == "" || namedRepoStop[n] || containsString(out, n) {
			continue
		}
		out = append(out, n)
	}
	return out
}

// deepCodeLimits — SAF: derin turun dosya / karakter bütçesi (yürürlükteki
// ayar değerlerinden; 0 → varsayılan).
func deepCodeLimits(lookup, runes int) (files, maxRunes int) {
	if lookup <= 0 {
		lookup = devops.DefaultCodeLookupLimit
	}
	if runes <= 0 {
		runes = devops.DefaultCodeBudgetRunes
	}
	return min((lookup*5+1)/2, deepCodeFilesCeiling), min(runes*3, deepCodeRunesCeiling)
}

// codeExt — turun açık-istek genişlemeleri (nil = istek yok). Ömrü TEK tur.
type codeExt struct {
	Ref         bool     // referans depo kipi açık
	Named       []string // sorudaki ad adayları
	NamedOpened []string // katalogda bulunup açılan adlar
	Deep        bool
	Files       int // derin bütçe: en çok dosya
	Runes       int // derin bütçe: en çok kod karakteri

	emit  func(string, any)
	seeds []string // öznenin servisleri (ekran / hedef) — tembel çözümde önce

	mu        sync.Mutex
	refs      map[string]codeTarget // küçük harfli depo adı → hedef (kanonik ad içinde)
	order     []string              // açılış sırası (kanonik ad)
	tries     map[string]int        // temel servis → özet denemesi
	done      map[string]bool       // özeti başarıyla okunmuş temel servisler
	files     map[string]bool       // okunan repo/yol
	fileBases map[string]bool       // okunan dosyaların taban adı (yeniden okuma)
	reads     int
	runes     int
	denied    int
}

type codeExtKey struct{}

func withCodeExt(ctx context.Context, x *codeExt) context.Context {
	if x == nil {
		return ctx
	}
	return context.WithValue(ctx, codeExtKey{}, x)
}

func codeExtFrom(ctx context.Context) *codeExt {
	x, _ := ctx.Value(codeExtKey{}).(*codeExt)
	return x
}

// decideCodeExt — SAF: sorudan turun genişleme ADAYI; hiçbir istek yoksa nil.
// Ref yalnız ifadeden (isReferencedRepoAsk); adıyla anılan depo Ref'i ancak
// katalogda çözülünce açar (startCodeExt).
func decideCodeExt(q string, lookup, runes int) *codeExt {
	named := namedRepoMentions(q)
	ref := isReferencedRepoAsk(q)
	deep := isDeepCodeAsk(q)
	if !ref && !deep && len(named) == 0 {
		return nil
	}
	x := &codeExt{Ref: ref, Named: named, Deep: deep, refs: map[string]codeTarget{}, tries: map[string]int{},
		done: map[string]bool{}, files: map[string]bool{}, fileBases: map[string]bool{}}
	if deep {
		x.Files, x.Runes = deepCodeLimits(lookup, runes)
	}
	return x
}

func (x *codeExt) step(label string) {
	if x != nil && x.emit != nil {
		x.emit("step", map[string]string{"label": label})
	}
}

// target — açılmış referans depo hedefi (harf duyarsız; yoksa nil).
func (x *codeExt) target(key string) *codeTarget {
	if x == nil {
		return nil
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	if t, ok := x.refs[strings.ToLower(strings.TrimSpace(key))]; ok {
		return &t
	}
	return nil
}

// addRef — depoyu bu turun referans kümesine ekler; yeni eklendiyse true.
func (x *codeExt) addRef(r devops.ReferencedRepo, from string) bool {
	k := strings.ToLower(r.Repo)
	x.mu.Lock()
	if _, ok := x.refs[k]; ok || len(x.refs) >= codeExtRefsMax {
		x.mu.Unlock()
		return false
	}
	label := r.Repo + " ← " + from + " (" + r.Coord + ")"
	x.refs[k] = codeTarget{Key: r.Repo, Repo: r.Repo, Project: r.Project, Label: label, Via: codeRefVia}
	x.order = append(x.order, r.Repo)
	x.mu.Unlock()
	x.step("Referans depo açıldı (yalnız bu tur): " + label + " · proje " + r.Project)
	return true
}

// refTargetFor — ctx'teki açılmış referans depo (yoksa nil).
func refTargetFor(ctx context.Context, key string) *codeTarget {
	return codeExtFrom(ctx).target(key)
}

// refResolution — SAF: referans hedefinin depo çözümü (pin / konvansiyon yok).
func refResolution(t *codeTarget) devops.RepoResolution {
	return devops.RepoResolution{Repo: t.Repo, Source: codeRefSource, Project: devops.ProjectHint{Value: t.Project, Source: codeRefSource}}
}

// namedRefsOutsideOwn — SAF: katalogda çözülen adlardan öznenin KENDİ
// deposu / servis adı olanlar düşer (own küçük harfli).
func namedRefsOutsideOwn(refs []devops.ReferencedRepo, own map[string]bool) []devops.ReferencedRepo {
	var out []devops.ReferencedRepo
	for _, r := range refs {
		if !own[strings.ToLower(r.Repo)] {
			out = append(out, r)
		}
	}
	return out
}

// startCodeExt — turun başında: soruda adıyla anılan depoların katalog
// çözümü, kararın step'leri. Dönen nil → genişleme yok (yalnız çözülemeyen ad
// adayı vardı). seeds: öznenin servisleri (ekran / kod hedefi).
func (s *Server) startCodeExt(ctx context.Context, x *codeExt, emit func(string, any), seeds []string) *codeExt {
	if x == nil {
		return nil
	}
	x.emit, x.seeds = emit, seeds
	var named []devops.ReferencedRepo
	truncated, listErr := false, false
	if len(x.Named) > 0 && s.devops != nil && s.devops.Configured() {
		own := map[string]bool{}
		for _, sd := range seeds {
			own[strings.ToLower(sd)] = true
			if res, miss, _ := s.sourceRepoFor(ctx, sd); miss == "" && res.Repo != "" {
				own[strings.ToLower(res.Repo)] = true
			}
		}
		cands := make([]devops.RefCandidate, 0, len(x.Named))
		for _, n := range x.Named {
			cands = append(cands, devops.RefCandidate{Name: n, Coord: "soruda adı geçen depo"})
		}
		refs, trunc, err := s.devops.ReferencedRepos(ctx, cands, "", "")
		truncated, listErr = trunc, err != nil
		named = namedRefsOutsideOwn(refs, own)
		if len(named) > 0 {
			x.Ref = true
		}
	}
	if !x.Ref && !x.Deep {
		return nil
	}
	if x.Ref {
		x.step("Kod kapsamı (yalnız bu tur): referans / ortak kütüphane depoları açık (kullanıcı istedi) — yalnız derleme dosyasının işaret ettiği ya da soruda adı geçen katalog deposu")
	}
	if listErr {
		x.step("Referans depo: depo listesi okunamadı — soruda adı geçen depo açılmadı")
	}
	if truncated {
		x.step("Referans depo: koleksiyonun depo listesi tavanda kesik — bazı depolar görülmemiş olabilir")
	}
	for _, r := range named {
		if x.addRef(r, "soru") {
			x.mu.Lock()
			x.NamedOpened = append(x.NamedOpened, r.Repo)
			x.mu.Unlock()
		}
	}
	if x.Deep {
		x.step(fmt.Sprintf("Kod bütçesi (yalnız bu tur): derin inceleme (kullanıcı istedi) — en çok %d dosya / %d karakter", x.Files, x.Runes))
	}
	return x
}

// registerOverviewRefs — temel servisin özetinden referans depoları çözer ve
// açar; açılanların listesi (repo_overview zarfına girer). Yalnız başarılı
// özet temel servisi "tamam" işaretler.
func (s *Server) registerOverviewRefs(ctx context.Context, base string, ov devops.RepoOverview) []devops.ReferencedRepo {
	x := codeExtFrom(ctx)
	if x == nil || !x.Ref || ov.Outcome != devops.SourceOK || x.target(base) != nil {
		return nil
	}
	refs, trunc, err := s.devops.ReferencedRepos(ctx, devops.RefCandidatesFromOverview(ov), ov.Project, ov.Repo)
	if err != nil {
		x.step("Referans depo: depo listesi okunamadı — " + base + " bağımlılıkları açılmadı")
		return nil
	}
	x.mu.Lock()
	x.done[base] = true
	x.mu.Unlock()
	if trunc {
		x.step("Referans depo: koleksiyonun depo listesi tavanda kesik — bazı depolar görülmemiş olabilir")
	}
	var out []devops.ReferencedRepo
	for _, r := range refs {
		x.addRef(r, base)
		if x.target(r.Repo) != nil {
			out = append(out, r)
		}
	}
	return out
}

// refOverviewSeam — yalnız testte dolu: tembel çözümün özet okuması.
var refOverviewSeam func(ctx context.Context, base string) devops.RepoOverview

// orderedBases — SAF: tembel çözümün temel servis sırası: önce öznenin
// servisleri (seeds), sonra kapsamdaki öteki servisler; svc ve tekrar yok.
func orderedBases(seeds, scope []string, svc string) []string {
	var out []string
	for _, b := range append(append([]string(nil), seeds...), scope...) {
		if b != "" && b != svc && containsString(scope, b) && !containsString(out, b) {
			out = append(out, b)
		}
	}
	return out
}

// claimBase — temel servisin özeti şimdi denenebilir mi (tamam değil, deneme
// hakkı var); denenecekse sayar.
func (x *codeExt) claimBase(b string) bool {
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.done[b] || x.tries[b] >= codeExtBaseTries {
		return false
	}
	x.tries[b]++
	return true
}

// refScopeFor — kapsam dışı servis adı açılmış (ya da şimdi açılabilen) bir
// referans depo mu? Tembel: kapsamdaki temel servislerin özeti (öznenin
// servisleri önce, en çok codeExtBasesMax) okunur; hata / hız sınırında bir
// yeniden deneme hakkı kalır. İstek yoksa nil.
func (s *Server) refScopeFor(ctx context.Context, svc string, scope []string) *codeTarget {
	x := codeExtFrom(ctx)
	if x == nil || !x.Ref {
		return nil
	}
	if t := x.target(svc); t != nil {
		return t
	}
	if refOverviewSeam == nil && (s.devops == nil || !s.devops.Configured()) {
		return nil
	}
	n := 0
	for _, b := range orderedBases(x.seeds, scope, svc) {
		if n >= codeExtBasesMax {
			break
		}
		if x.target(b) != nil || !x.claimBase(b) {
			continue
		}
		n++
		var ov devops.RepoOverview
		if refOverviewSeam != nil {
			ov = refOverviewSeam(ctx, b)
		} else {
			res, miss, _ := s.sourceRepoFor(ctx, b)
			if miss != "" {
				continue
			}
			if ok, _ := s.sourceRateAllow(ctx, sourceRateRead); !ok {
				break
			}
			allow := func() bool {
				ok, _ := s.sourceRateAllow(ctx, sourceRateRead)
				return ok
			}
			ov = s.devops.RepoOverview(ctx, devops.OverviewRequest{Repo: res.Repo, Hint: res.Project, Service: b}, allow)
		}
		s.registerOverviewRefs(ctx, b, ov)
		if t := x.target(svc); t != nil {
			return t
		}
	}
	return nil
}

// list — SAF görünüm: kapsamdaki servisler (sıralı).
func (r *resolvedCodeScope) list() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]string, 0, len(r.set))
	for s := range r.set {
		out = append(out, s)
	}
	sort.Strings(out)
	return out
}

// codeFileBase — SAF: dosya argümanının / yolun taban adı (uzantısız):
// "src/a/LedgerService.java", "LedgerService.java",
// "com.bank.LedgerService" → "LedgerService".
func codeFileBase(f string) string {
	f = strings.TrimSpace(f)
	if i := strings.LastIndex(f, "/"); i >= 0 {
		f = f[i+1:]
	}
	parts := strings.Split(f, ".")
	if len(parts) >= 2 {
		last := parts[len(parts)-1]
		if last != "" && len(last) <= 5 && strings.ToLower(last) == last {
			return parts[len(parts)-2]
		}
		return last
	}
	return f
}

// codeBudgetDenied — derin bütçe okumadan ÖNCE doluysa: bu dal okuyucuyu hiç
// çağırmaz (istek gönderilmediği kod yoluyla garanti).
func codeBudgetDenied(files, runes, maxFiles, maxRunes int) error {
	return fmt.Errorf("derin kod bütçesi doldu (%d dosya / %d karakter okundu; tavan %d dosya / %d karakter) — bu çağrı okunmadı; okunanlarla cevapla ve neyin okunmadığını söyle",
		files, runes, maxFiles, maxRunes)
}

// wrapCodeExtReads — genişlemeli turda read_source_code'u sarar: okunan her
// dosya step'le listelenir; derin turda bütçe defteri uygulanır (toplam asla
// tavanı aşmaz: çağrının kod tavanı kalan bütçe; dosya tavanında yalnız
// okunmuş dosya yeniden okunur). x nil → dokunmaz.
func wrapCodeExtReads(byName map[string]mcp.ToolHandler, x *codeExt) {
	h := byName[mcptools.SourceCodeToolName]
	if x == nil || h == nil {
		return
	}
	byName[mcptools.SourceCodeToolName] = func(ctx context.Context, args json.RawMessage) (any, error) {
		var a struct {
			Service string `json:"service"`
			File    string `json:"file"`
		}
		_ = json.Unmarshal(args, &a)
		if x.Deep {
			x.mu.Lock()
			remaining := x.Runes - x.runes
			full := remaining <= 0 || (len(x.files) >= x.Files && !x.fileBases[codeFileBase(a.File)])
			files, runes := len(x.files), x.runes
			if full {
				x.denied++
			}
			x.mu.Unlock()
			if full {
				return nil, codeBudgetDenied(files, runes, x.Files, x.Runes)
			}
			ctx = mcptools.WithSourceCodeRuneCap(ctx, remaining)
		}
		res, err := h(ctx, args)
		if err != nil {
			return res, err
		}
		b, mErr := json.Marshal(res)
		if mErr != nil {
			return res, err
		}
		if dErr := x.noteRead(string(b), x.target(a.Service) != nil); dErr != nil {
			return nil, dErr
		}
		return res, err
	}
}

// noteRead — başarılı okumayı deftere yazar ve step'le listeler. Derin turda
// dosya tavanı dolmuşken YENİ bir yol çözüldüyse (taban adı eşleşmesi farklı
// dosyaya düştü) pencere modele verilmez.
func (x *codeExt) noteRead(content string, ref bool) error {
	repo, path, from, to, runes, ok := mcptools.SourceCodeReadStats(content)
	if !ok {
		return nil
	}
	key := repo + "/" + path
	x.mu.Lock()
	if x.Deep && !x.files[key] && len(x.files) >= x.Files {
		x.denied++
		x.mu.Unlock()
		return fmt.Errorf("derin kod bütçesi: dosya tavanı (%d) dolu — %s okundu ama modele verilmedi; okunanlarla cevapla", x.Files, key)
	}
	x.files[key] = true
	x.fileBases[codeFileBase(path)] = true
	x.reads++
	x.runes += runes
	label := fmt.Sprintf("Kod okundu: %s:%d-%d", key, from, to)
	if ref {
		label += " · referans depo"
	}
	if x.Deep {
		label += fmt.Sprintf(" · derin bütçe %d/%d dosya, %d/%d karakter", len(x.files), x.Files, x.runes, x.Runes)
	}
	x.mu.Unlock()
	x.step(label)
	return nil
}

// loopBudget — derin turda döngünün çağrı / tur tavanı bütçeye sığacak kadar
// yükselir (asla düşmez); öteki turlar aynen.
func (x *codeExt) loopBudget(calls, rounds int) (int, int) {
	if x == nil || !x.Deep {
		return calls, rounds
	}
	return max(calls, min(x.Files+3, deepCodeCallsCeiling)), max(rounds, min(rounds+2, deepToolRoundsCeiling))
}

// promptTR — döngü isteminin kısa eki; istek yoksa "".
func (x *codeExt) promptTR() string {
	if x == nil {
		return ""
	}
	var b strings.Builder
	if x.Ref {
		b.WriteString("REFERANS DEPO (kullanıcı istedi): ortak / bağımlı kütüphanenin koduna bakmak için önce repo_overview(servis) çağır; " +
			"sonucun referenced_repos listesindeki depo adını search_code / read_source_code'a service olarak ver. Listede olmayan depoya bakılmaz; " +
			"cevapta hangi bulgunun hangi depodan (servis deposu mu, referans depo mu) geldiğini dosya:satır ile yaz.")
		if names := x.openRefs(); len(names) > 0 {
			b.WriteString(" Şimdiden açık referans depolar: " + strings.Join(names, ", ") + ".")
		}
		b.WriteString("\n\n")
	}
	if x.Deep {
		fmt.Fprintf(&b, "DERİN KOD İNCELEMESİ (kullanıcı istedi): bu turda en çok %d dosya / %d karakter kod okuyabilirsin. "+
			"Hata yolundaki çağıran ve çağrılan sınıfları, ilgili yardımcıları ve testleri oku; yüzeysel tek dosyayla yetinme.\n\n", x.Files, x.Runes)
	}
	return b.String()
}

func (x *codeExt) openRefs() []string {
	x.mu.Lock()
	defer x.mu.Unlock()
	return append([]string(nil), x.order...)
}

// codeExtIf — SAF: koşul tutmazsa nil.
func codeExtIf(ok bool, x *codeExt) *codeExt {
	if !ok {
		return nil
	}
	return x
}

// withCodeExtAudit — SAF: copilot.code_turn ayrıntısına genişleme künyesi
// (istek yoksa girdi aynen).
func withCodeExtAudit(details string, x *codeExt) string {
	if x == nil {
		return details
	}
	m := map[string]any{}
	if json.Unmarshal([]byte(details), &m) != nil {
		return details
	}
	ext := map[string]any{"refRepos": x.Ref, "deep": x.Deep}
	if len(x.NamedOpened) > 0 {
		ext["named"] = x.NamedOpened
	}
	if x.Deep {
		ext["files"], ext["runes"] = x.Files, x.Runes
	}
	m["codeScopeExt"] = ext
	b, _ := json.Marshal(m)
	return string(b)
}

// finalAuditDetails — tur sonu copilot.code_scope_ext satırı: açılan
// referans depolar ve okunan dosyalar (kod yok, yalnız künye).
func (x *codeExt) finalAuditDetails() string {
	x.mu.Lock()
	defer x.mu.Unlock()
	files := make([]string, 0, len(x.files))
	for f := range x.files {
		files = append(files, f)
	}
	sort.Strings(files)
	m := map[string]any{"refRepos": append([]string{}, x.order...), "files": files, "reads": x.reads, "codeRunes": x.runes,
		"denied": x.denied, "ref": x.Ref, "deep": x.Deep}
	if x.Deep {
		m["maxFiles"], m["maxRunes"] = x.Files, x.Runes
	}
	b, _ := json.Marshal(m)
	return string(b)
}
