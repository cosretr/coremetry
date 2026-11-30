package api

// ai_evalset_unknown.go — v0.10.2506: değerlendirmenin "uydurma ad" sayımı.
//
// Aday üretimi ve "gösterildi mi" tanımı paylaşılan tarayıcınındır
// (rca.ScanUnknownEntities + rca.AddShownTokens): cevapta geçen, bilinen
// kümede ve modele gösterilen metinde OLMAYAN tireli küçük harfli jeton.
// Tarayıcı çalışma zamanı kalkanlarının da makinesidir ve burada DEĞİŞMEZ.
//
// Değerlendirme o adayları ayrıca süzer; çünkü vaka tavanı çoğunlukla 0'dır
// ve sıradan bir tireli sözcük vakayı yanlış nedenle kaldırır (prod koşusu:
// `retry-window`, `to-u`). Aday ancak şu iki koşulu birlikte sağlayan bir
// geçişi varsa sayılır:
//
//  1. Bütün sözcük: jetonun iki yanı harf / rakam değildir (ASCII tarayıcının
//     Türkçe harfli ya da tireli bir sözcüğün ortasından kestiği parça
//     — "uç-to-uç" → `to-u` — varlık değildir).
//  2. Varlık işareti, en az biri:
//     a. kod olarak alıntılanmış: `ad` (ters tırnak içinde tek başına);
//     b. varlık biçimi: son parçası iş yükü rolü (-service, -api, -gateway …;
//     ortam soneki atlanır), `svc-` öneki ya da pod adı biçimi;
//     c. varlık bağlamı: hemen ardından varlık türü adı gelir ("… servisi",
//     "… pod'u", "… namespace").
//
// Süzgeç yalnız DARALTIR: eski sayımın saymadığı hiçbir ad sayılmaz
// (TestEvalUnknownNamesOnlyNarrows). RCA hakemi vakası kalkanın kendi
// sonucunu okur (scoreRCACase) ve bu dosyadan etkilenmez.

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/cilcenk/coremetry/internal/entity/wlkind"
	"github.com/cilcenk/coremetry/internal/rca"
)

// evalEntityRoleWords — adın SON parçası olarak bir iş yükünü gösteren roller.
// Bilinçli olarak dar: "job", "app", "core", "web" gibi sıradan birleşiklerde
// de geçen sözcükler yok (onlar kod alıntısı ya da bağlamla yakalanır).
var evalEntityRoleWords = map[string]bool{
	"service": true, "svc": true, "api": true, "gateway": true, "gw": true, "bff": true,
	"worker": true, "server": true, "db": true, "proxy": true, "consumer": true, "producer": true,
	"writer": true, "reader": true, "listener": true, "scheduler": true, "adapter": true, "exporter": true,
}

// evalEnvSuffixes — rol parçasının ardına eklenen ortam sonekleri
// ("orders-api-prod" → rol "api").
var evalEnvSuffixes = map[string]bool{
	"prod": true, "production": true, "preprod": true, "staging": true, "stage": true, "stg": true,
	"uat": true, "test": true, "qa": true, "dev": true, "canary": true,
}

// evalEntityNounStems — jetonun hemen ardından gelen sözcüğün ÖNEKİ: varlık
// modelinin türleri ve veri bağımlılıkları, Türkçe ve İngilizce ("servisi",
// "services", "pod'u", "kümesinde", "kuyruğu").
var evalEntityNounStems = []string{
	"servis", "servic", "mikroservis", "microservic", "pod", "deployment", "namespace", "cluster", "küme",
	"host", "node", "sunucu", "topic", "kuyru", "queue", "veritaban", "database", "dashboard",
	"konteyner", "container", "workload",
}

// evalUnknownNames — SAF: cevaptaki uydurma varlık adları (ilk görülme sırası).
// known = vakanın bilinen adları, shown = modele gösterilen metin (kanıt).
func evalUnknownNames(known []string, shown, answer string) []string {
	set := rca.LowerKnownSet(known...)
	rca.AddShownTokens(set, shown)
	low := strings.ToLower(answer)
	var out []string
	for _, tok := range rca.ScanUnknownEntities(set, answer) {
		if evalEntityMention(low, tok) {
			out = append(out, tok)
		}
	}
	return out
}

// evalEntityMention — SAF: low (küçük harfli cevap) içinde tok'un varlık
// olarak anıldığı bir geçiş var mı.
func evalEntityMention(low, tok string) bool {
	if tok == "" {
		return false
	}
	shaped := evalEntityShaped(tok)
	for from := 0; from < len(low); {
		i := strings.Index(low[from:], tok)
		if i < 0 {
			return false
		}
		i += from
		j := i + len(tok)
		from = j
		if !evalWholeWord(low, i, j) {
			continue
		}
		if shaped || evalCodeQuoted(low, i, j) || evalEntityNounFollows(low[j:]) {
			return true
		}
	}
	return false
}

func evalWordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsMark(r) || r == '_'
}

// evalWholeWord — SAF: low[i:j] iki yanından sözcüğe yapışık değil mi. Solda
// tire de yapışıktır (daha uzun bir tireli zincirin ya da "--bayrak"ın
// parçası); sağda tire yalnız ardından sözcük sürüyorsa.
func evalWholeWord(low string, i, j int) bool {
	if i > 0 {
		if r, _ := utf8.DecodeLastRuneInString(low[:i]); evalWordRune(r) || r == '-' {
			return false
		}
	}
	if j < len(low) {
		r, n := utf8.DecodeRuneInString(low[j:])
		if evalWordRune(r) {
			return false
		}
		if r == '-' && j+n < len(low) {
			if next, _ := utf8.DecodeRuneInString(low[j+n:]); evalWordRune(next) {
				return false
			}
		}
	}
	return true
}

// evalCodeQuoted — SAF: geçiş ters tırnak içinde TEK BAŞINA mı (`ad`). Daha
// uzun bir kod parçasının (komut, yapılandırma satırı) içindeki sözcük
// sayılmaz; onu biçim ya da bağlam yakalar.
func evalCodeQuoted(low string, i, j int) bool {
	return i > 0 && j < len(low) && low[i-1] == '`' && low[j] == '`'
}

// evalEntityNounFollows — SAF: jetonun hemen ardından (kapanış imi ve boşluk
// atlanarak, aynı satırda) varlık türü adı geliyor mu.
func evalEntityNounFollows(rest string) bool {
	rest = strings.TrimLeft(rest, "`*_\"'’”) \t")
	end := 0
	for end < len(rest) {
		r, n := utf8.DecodeRuneInString(rest[end:])
		if !unicode.IsLetter(r) {
			break
		}
		end += n
	}
	word := rest[:end]
	if word == "" {
		return false
	}
	for _, stem := range evalEntityNounStems {
		if strings.HasPrefix(word, stem) {
			return true
		}
	}
	return false
}

// evalEntityShaped — SAF: jetonun kendisi varlık adı biçiminde mi.
func evalEntityShaped(tok string) bool {
	segs := strings.Split(tok, "-")
	if len(segs) < 2 {
		return false
	}
	last := segs[len(segs)-1]
	if len(segs) >= 3 && evalEnvSuffixes[last] {
		last = segs[len(segs)-2]
	}
	if evalEntityRoleWords[last] || segs[0] == "svc" {
		return true
	}
	return evalPodShaped(tok)
}

// evalPodShaped — SAF: pod adı biçimi (wlkind.FromPod). Deployment pod'u
// (<ad>-<hash>-<rand5>) her zaman; tek rasgele sonekli ad yalnız sonek hem
// harf hem rakam taşıyorsa ("over-https" gibi sesli harfsiz sözcükler ve
// "kod-30518" gibi sayılar pod değildir). Sıra numaralı ad (<ad>-0) sayılmaz.
func evalPodShaped(tok string) bool {
	kind, _, ok := wlkind.FromPod(tok)
	if !ok {
		return false
	}
	switch kind {
	case wlkind.Deployment:
		return true
	case wlkind.Derived:
		suffix := tok[strings.LastIndexByte(tok, '-')+1:]
		return strings.ContainsAny(suffix, "0123456789") && strings.ContainsFunc(suffix, unicode.IsLetter)
	}
	return false
}
