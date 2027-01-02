package api

// answer_verify_drop.go — kanıtı olmayan iddianın cevaptan çıkarılması ve sayı
// denetiminin muafiyetleri.
//
// "†" işareti yanlış yuvarlanmış bir ölçüm için yeter: okur sayının
// doğrulanmadığını görür. Uydurma Problem kimliği ya da tarih için yetmez,
// cümlenin bütünü o kimliğe dayanır. Bu cümleler çıkarılır ve kaç cümlenin
// çıktığı söylenir. Ölçüm taşıyan cümle yerinde işaretli kalır (karar 6).
//
// Aynı kural araç çağrılmadan yazılan "telemetri kesik" iddiası için de geçer:
// sayı taşımadığından eski denetim onu görmüyordu.

import (
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// verifyProblemIDRe — "P-3f9a2": büyük P; "p-value" terimi kimlik değildir.
var verifyProblemIDRe = regexp.MustCompile(`\bP-[0-9a-z]{4,7}\b`)

func isProblemIDClaim(s string) bool {
	return verifyProblemIDRe.FindString(s) == s && chstore.IsProblemDisplayID(s) && !strings.HasPrefix(s, "P-valu")
}

// verifyAlwaysOnRe — "7/24 çalışır" kalıbı; "7/24 çağrı" bir orandır, denetlenir.
var verifyAlwaysOnRe = regexp.MustCompile(`(^|[^\d/.,])7/24((?:['’]\p{L}+)?(?:\s*$|\s*[.,;:)!?]|\s+(?:çalış|açık|kesintisiz|hizmet|destek|işle|kullan|yap|gönder|aktif|izle|eriş|sürekli|boyunca)))`)

// verifyCommandRe — ters tırnak içinde kabuk komutu ya da SQL: çalıştırılacak
// metin, kaynaktan alıntı değil.
var verifyCommandRe = regexp.MustCompile(`^\s*(?:\$\s+)?(?:(?:oc|kubectl|helm|curl|docker|podman|git|grep|jq|ssh|systemctl|journalctl|jcmd|jstack|jmap|java|kafka-[a-z-]+(?:\.sh)?|redis-cli|clickhouse-client)\s+\S|(?:SELECT|ALTER|INSERT|SHOW|EXPLAIN)\s+\S)`)

var (
	verifyExampleRe    = regexp.MustCompile(`(?i)(örneğin|örnek|mesela|örn\.)[\s:,]*$`)
	verifySourceWordRe = regexp.MustCompile(`(?i)(log|hata|mesaj|exception|trace|span|kayıt)`)
	// verifyTargetRe — hedef kipi: "isteklerin %99'u başarılı olsun".
	verifyTargetRe = regexp.MustCompile(`(?i)(olsun|olmalı|kalsın|kalmalı|atsın|gelsin)[\s.!]*$`)
)

// verifyExampleQuote — SAF: tırnağın hemen önünde "örneğin" var ve aynı
// cümlede bir kaynak (log, hata, mesaj …) anılmıyor.
func verifyExampleQuote(before string) bool {
	if !verifyExampleRe.MatchString(before) {
		return false
	}
	before = verifyExampleRe.ReplaceAllString(before, "")
	if i := strings.LastIndexAny(before, ".!?\n"); i >= 0 {
		before = before[i+1:]
	}
	return !verifySourceWordRe.MatchString(before)
}

// verifyMagnitudeRe — kanıttaki "10 bin", "10binden", "1,2 milyon".
var verifyMagnitudeRe = regexp.MustCompile(`(?i)(\d[\d.,]*)\s*(bin(?:den|i|e|in|lik)?|milyon\p{L}*|milyar\p{L}*)([^\p{L}]|$)`)

// evidenceMagnitudes — SAF: büyüklük sözcüğüyle yazılmış kanıt sayıları.
func evidenceMagnitudes(s string) []float64 {
	var out []float64
	for _, m := range verifyMagnitudeRe.FindAllStringSubmatch(s, -1) {
		mag, _ := magnitudeAt([]rune(m[2]), 0)
		for _, v := range evidenceNumbers(strings.TrimRight(m[1], ".,")) {
			out = append(out, v*mag)
		}
	}
	return out
}

// permilleBefore — sayının önündeki binde işareti: "‰", "binde " ya da "".
// "10 binde 3" gibi bir büyüklüğün kuyruğu binde değildir.
func permilleBefore(rs []rune, start int) string {
	if start > 0 && rs[start-1] == '‰' {
		return "‰"
	}
	const w = "binde "
	if start < len(w) || !strings.EqualFold(string(rs[start-len(w):start]), w) {
		return ""
	}
	i := start - len(w) - 1
	if i >= 0 && unicode.IsLetter(rs[i]) {
		return ""
	}
	for i >= 0 && rs[i] == ' ' {
		i--
	}
	if i >= 0 && unicode.IsDigit(rs[i]) {
		return ""
	}
	return string(rs[start-len(w) : start])
}

var (
	verifyCountNounRe = regexp.MustCompile(`^(?i:çağrı|istek|isteğ|hata|span|trace|mesaj|kayıt|kayd|log|işlem)`)
	verifySumWordRe   = regexp.MustCompile(`(?i)(toplam|birlikte|hepsi|ikisi)`)
	verifyDiffWordRe  = regexp.MustCompile(`(?i)(fark|azal|art[ıtm]|fazla|eksi|daha az|düş|yüksel|kalan|geri kalan)`)
)

// noteCount — sayı bir adet mi, cümlesi toplam ya da fark mı söylüyor.
func (n *verifyNum) noteCount(rs []rune, start, end int) {
	rest := string(rs[skipSpace(rs, end):min(len(rs), end+12)])
	unit := n.text
	if i := strings.LastIndexByte(unit, ' '); i >= 0 {
		unit = unit[i+1:]
	}
	if !verifyCountNounRe.MatchString(rest) && !strings.HasPrefix(strings.ToLower(unit), "span") {
		return
	}
	lo, hi := start, end
	for lo > 0 && !strings.ContainsRune("\n;!?", rs[lo-1]) && !(rs[lo-1] == ' ' && lo > 1 && rs[lo-2] == '.') {
		lo--
	}
	for hi < len(rs) && !strings.ContainsRune("\n;!?", rs[hi]) && !(rs[hi] == '.' && (hi+1 == len(rs) || rs[hi+1] == ' ')) {
		hi++
	}
	clause := string(rs[lo:hi])
	n.count, n.sum, n.diff = true, verifySumWordRe.MatchString(clause), verifyDiffWordRe.MatchString(clause)
}

// ── çıkarılan cümle ──────────────────────────────────────────────────────

func (v *answerVerifyTurn) noteToolRead() {
	v.mu.Lock()
	v.toolRead = true
	v.mu.Unlock()
}

// outageClaimRe — "telemetri akışı kesik", "veri gelmiyor", "loglar durmuş".
// Olumsuz ("kesik değil"), koşul ("kesilirse") ve olasılık biçimi iddia değildir.
var (
	outageClaimRe = regexp.MustCompile(`(?i)(telemetri|veri|span|trace|metrik|log)(ler|lar)?[iıuü]?n?\s+(akış\p{L}*\s+)?(kesik|kesil\p{L}*|kopuk|kopmuş|koptu|durmuş|durdu|gelmiyor|akmıyor)`)
	outageHedgeRe = regexp.MustCompile(`(?i)(değil|kesilme|kesilir|kesilse|kesikse|kopuksa|gelmiyorsa|akmıyorsa|durduysa|olabilir|belki|muhtemel|galiba|\?)`)
)

func outageClaim(s string) bool { return outageClaimRe.MatchString(s) && !outageHedgeRe.MatchString(s) }

// unreadOutage — döngü cevabı, hiçbir araç koşmadan ve önceki turun kanıtında
// geçmeden verinin kesildiğini mi söylüyor.
func (v *answerVerifyTurn) unreadOutage(answer string) bool {
	if v == nil || !outageClaimRe.MatchString(answer) {
		return false
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.tier != verifyTierLoop || v.toolRead {
		return false
	}
	for _, t := range v.texts {
		if outageClaimRe.MatchString(t) {
			return false
		}
	}
	return true
}

// dropClaim — cümlesiyle birlikte çıkan iddia türü.
func dropClaim(c verifyClaim) bool {
	return c.Kind == verifyKindDate || c.Kind == verifyKindName && isProblemIDClaim(c.Text)
}

// dropUnbackedSentences — SAF: kanıtsız kimlik / tarih taşıyan cümleleri (ve
// outage ise kesinti iddiası taşıyan cümlecikleri) çıkarır. Tablo satırı ve kod
// bloğu bölünmez, işaretli kalır. Dönüş: kalan metin, metinde kalan
// uyuşmazlıklar, çıkan cümle sayısı.
func dropUnbackedSentences(s string, mm []verifyClaim, outage bool) (string, []verifyClaim, int) {
	var toks []string
	for _, c := range mm {
		if dropClaim(c) {
			toks = append(toks, c.Text)
		}
	}
	if len(toks) == 0 && !outage {
		return s, mm, 0
	}
	prot := seamProtected(s)
	hit := func(i, j int) bool {
		for _, p := range prot {
			if i < p[1] && j > p[0] && strings.Contains(s[p[0]:p[1]], "```") {
				return false
			}
		}
		if !seamSentenceOK(s[i:j]) || strings.HasPrefix(strings.TrimSpace(s[i:j]), "#") {
			return false
		}
		for _, t := range toks {
			for from := i; ; {
				k := strings.Index(s[from:j], t)
				if k < 0 {
					break
				}
				if seamTokenBounded(s, from+k, from+k+len(t)) {
					return true
				}
				from += k + len(t)
			}
		}
		return false
	}
	var b strings.Builder
	n, last := 0, 0
	for _, sp := range seamSentences(s) {
		out := s[sp[0]:sp[1]]
		switch {
		case hit(sp[0], sp[1]):
			out = ""
		case outage && outageClaim(out) && seamSentenceOK(out):
			out = dropOutageClause(out)
		default:
			continue
		}
		n++
		b.WriteString(s[last:sp[0]])
		b.WriteString(out)
		last = sp[1]
	}
	if n == 0 {
		return s, mm, 0
	}
	b.WriteString(s[last:])
	text := tidyDropped(b.String())
	if text == "" {
		text = allDroppedTR
	}
	var kept []verifyClaim
	for _, c := range mm {
		if strings.Contains(text, c.Text) {
			kept = append(kept, c)
		}
	}
	return text, kept, n
}

// dropOutageClause — cümlenin yalnız kesinti iddiası taşıyan ";" parçası çıkar.
func dropOutageClause(s string) string {
	var keep []string
	for _, p := range strings.Split(s, ";") {
		if !outageClaim(p) {
			keep = append(keep, strings.TrimSpace(p))
		}
	}
	out := strings.Join(keep, "; ")
	if out != "" && !strings.ContainsAny(out[len(out)-1:], ".!?") {
		out += "."
	}
	return out
}

var (
	emptyBulletRe = regexp.MustCompile(`(?m)^[ \t]*(?:[-*•]|\d+[.)])?[ \t]*$`)
	blankLinesRe  = regexp.MustCompile(`\n{3,}`)
)

// tidyDropped — boşalan madde satırı ve üst üste boş satır.
func tidyDropped(s string) string {
	s = emptyBulletRe.ReplaceAllString(s, "")
	return strings.TrimSpace(blankLinesRe.ReplaceAllString(s, "\n\n"))
}

const allDroppedTR = "Bu sorunun cevabını bu turda okunan veriyle doğrulayamadım."

const droppedNotePrefix = "Not: okunan veride karşılığı olmayan "

func droppedNoteTR(n int) string {
	return droppedNotePrefix + strconv.Itoa(n) + " cümle çıkarıldı."
}
