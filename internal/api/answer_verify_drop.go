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
	"time"
	"unicode"
	"unicode/utf8"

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

var (
	evDMYRe   = regexp.MustCompile(`\b(\d{1,2})([./])(\d{1,2})[./](20\d{2}|\d{2})\b`)
	evYMDRe   = regexp.MustCompile(`\b(20\d{2})(?:([/.])(\d{2})[/.](\d{2})|(\d{2})(\d{2}))(?:\b|[T_])`)
	evDMonRe  = regexp.MustCompile(`(?i)\b(\d{1,2})[/ -](jan|feb|mar|apr|may|jun|jul|aug|sep|oct|nov|dec)[a-z]*[/ -](\d{4}|\d{2})\b`)
	evMonDRe  = regexp.MustCompile(`(?i)\b(jan|feb|mar|apr|may|jun|jul|aug|sep|oct|nov|dec)[a-z]*\s+(\d{1,2})(?:,?(?:\s+\d{2}:\d{2}:\d{2}(?:\.\d+)?)?\s+(20\d{2}))?\b`)
	evRangeRe = regexp.MustCompile(`(?i)\b(\d{1,2})\s*(?:-|–|ile|ila|ve)\s*\d{1,2}\s+(ocak|şubat|mart|nisan|mayıs|haziran|temmuz|ağustos|eylül|ekim|kasım|aralık)(\s+\d{4})?`)
	askedDMRe = regexp.MustCompile(`(?:^|\s)(\d{1,2})[./](\d{1,2})(?:$|[\s,;?!'’])`)

	evMonths = map[string]int{"jan": 1, "feb": 2, "mar": 3, "apr": 4, "may": 5, "jun": 6, "jul": 7, "aug": 8, "sep": 9, "oct": 10, "nov": 11, "dec": 12}
)

// evidenceDates — SAF: log, sertifika ve erişim kaydındaki tarih yazımları.
// Tanınmayan yazım kanıtlı cümleyi sildirir. Yılsız tarih en son geçendir.
func evidenceDates(s string, now time.Time) []verifyDate {
	var out []verifyDate
	add := func(y, m, d int) {
		if m < 1 || m > 12 || d < 1 || d > 31 {
			return
		}
		switch {
		case y == 0:
			y = verifyYearOf(m, d, now)
		case y < 100:
			y += 2000
		}
		out = append(out, verifyDate{y: y, m: m, d: d})
	}
	n := func(s string) int { return atoiOr(strings.TrimSpace(s), 0) }
	for _, m := range evDMYRe.FindAllStringSubmatch(s, -1) {
		if n(m[3]) > 12 && m[2] == "/" { // 12/27/2026
			m[1], m[3] = m[3], m[1]
		}
		add(n(m[4]), n(m[3]), n(m[1]))
	}
	for _, m := range evYMDRe.FindAllStringSubmatch(s, -1) {
		add(n(m[1]), n(m[3]+m[5]), n(m[4]+m[6]))
	}
	for _, m := range evDMonRe.FindAllStringSubmatch(s, -1) {
		add(n(m[3]), evMonths[strings.ToLower(m[2])], n(m[1]))
	}
	for _, m := range evMonDRe.FindAllStringSubmatch(s, -1) {
		add(n(m[3]), evMonths[strings.ToLower(m[1])], n(m[2]))
	}
	for _, m := range evRangeRe.FindAllStringSubmatch(s, -1) {
		add(n(m[3]), verifyMonths[strings.ToLower(m[2])], n(m[1]))
	}
	return out
}

// askedDates — SAF: kullanıcının saatsiz "27.12" yazımı, kanıt metni olarak. Yalnız
// kullanıcı sözünde: araç çıktısında aynı biçim ondalık sayıdır.
func askedDates(s string) string {
	var out []string
	for _, m := range askedDMRe.FindAllStringSubmatch(s, -1) {
		for name, mo := range verifyMonths {
			if d := atoiOr(m[1], 0); mo == atoiOr(m[2], 0) && d >= 1 && d <= 31 {
				out = append(out, m[1]+" "+name)
			}
		}
	}
	return strings.Join(out, "\n")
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
	end := i + 1
	for i >= 0 && unicode.IsLetter(rs[i]) {
		i--
	}
	switch p := strings.ToLower(string(rs[i+1 : end])); {
	case p == "on" || p == "yüz": // "on binde 61"
		return string(rs[i+1 : start])
	case verifyNumberWords[p] > 1 || p == "yirmi" || p == "otuz" || p == "kırk" || p == "elli":
		return ""
	}
	return string(rs[start-len(w) : start])
}

var (
	verifyCountNounRe = regexp.MustCompile(`^(?i:çağrı|istek|isteğ|hata|span|trace|mesaj|kayıt|kayd|log|işlem)`)
	verifySumWordRe   = regexp.MustCompile(`(?i)(toplam|birlikte|hepsi|ikisi)`)
	verifyDiffWordRe  = regexp.MustCompile(`(?i)(fark|azal|art[ıtm]|fazla|eksi|daha az|düş|yüksel|kalan|geri kalan|başarılı|hatasız|sorunsuz)`)
	// verifyRateRe — sayının hemen önündeki birim zaman; "son 1 saatte" süre, oran değil.
	verifyRateRe = regexp.MustCompile(`(?i)(?:^|[^\d\s]\s+|[^\p{L}\d\s]\s*)(saniyede|dakikada|saatte|günde)\s+(?:ortalama\s+|yaklaşık\s+)*$`)
	verifySpanRe = regexp.MustCompile(`(?i)(?:son|bir|yarım|iki|üç|her|ilk|o|bu)\s+\p{L}+\s+(?:ortalama\s+|yaklaşık\s+)*$`)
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
	if before := string(rs[lo:start]); !verifySpanRe.MatchString(before) {
		if m := verifyRateRe.FindStringSubmatch(before); m != nil {
			n.rate = map[string]float64{"saniyede": 1, "dakikada": 60, "saatte": 3600, "günde": 86400}[strings.ToLower(m[1])]
		}
	}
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
	outageHedgeRe = regexp.MustCompile(`(?i)(değil|kesilme|kesilir|kesilse|kesikse|kopuksa|gelmiyorsa|akmıyorsa|durduysa|olabilir|belki|muhtemel|galiba|\?|(?:^|\s)m[ıi](?:\s|[.,]|$)|bilmiyor|söyleyeme|diyeme|söylenemez|denemez|iken(?:\s|,)|yken(?:\s|,)|[ıiuü]rken(?:\s|,)|[ıiuü]n[cç][ae](?:\s|,))`)
	// outageBackRe — kanıtın kendi kesinti yazımı; yasak cümlesi ("veri yok deme") değil.
	outageBackRe = regexp.MustCompile(`(?i)toplama boşluğu|son veri\s*:?\s*\d|veri göndermemiş|(?:veri|kayıt)\s+yok(?:\s*[.;,:)]|\s*$|\s*\n)`)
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
	return v.unreadOutageLocked(v.tier)
}

// unreadOutageLocked — bu kademede kesinti iddiasının dayanağı yok (v.mu tutulurken).
func (v *answerVerifyTurn) unreadOutageLocked(tier string) bool {
	if tier != verifyTierLoop || v.toolRead {
		return false
	}
	for _, t := range v.texts {
		if outageClaimRe.MatchString(t) || outageBackRe.MatchString(t) {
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
		if !seamSentenceOK(s[i:j]) || keepLine(s, i, j) {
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
	for _, sp := range dropSentences(s) {
		out := s[sp[0]:sp[1]]
		switch {
		case hit(sp[0], sp[1]):
			out = ""
		case outage && outageClaim(out) && seamSentenceOK(out) && !keepLine(s, sp[0], sp[1]):
			out = dropOutageClause(out)
		default:
			continue
		}
		n++
		before := s[last:sp[0]]
		last = sp[1]
		if out == "" && strings.Count(s[sp[0]:sp[1]], "**")%2 == 1 { // kalının yarısı gitti: eşi yerinde kalır
			out = "**"
			if line := s[strings.LastIndexByte(s[:sp[0]], '\n')+1 : sp[0]]; strings.Count(line, "**")%2 == 1 {
				before = strings.TrimRight(before, " ")
			} else {
				last += len(s[last:]) - len(strings.TrimLeft(s[last:], " "))
			}
		}
		b.WriteString(before)
		b.WriteString(out)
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

// dropSentences — SAF: cümle aralıkları; kısaltma noktası ("ör. 30 Aralık") ve
// küçük harfle süren nokta ("3. denemede") cümle sonu değildir.
func dropSentences(s string) [][2]int {
	var out [][2]int
	for _, sp := range seamSentences(s) {
		if n := len(out); n > 0 && !strings.Contains(s[out[n-1][1]:sp[0]], "\n") {
			next, _ := utf8.DecodeRuneInString(s[sp[0]:])
			if prev := s[out[n-1][0]:out[n-1][1]]; abbrevEndRe.MatchString(prev) || strings.HasSuffix(prev, ".") && unicode.IsLower(next) {
				out[n-1][1] = sp[1]
				continue
			}
		}
		out = append(out, sp)
	}
	return out
}

// keepLine — SAF: cümlenin satırı başlık ya da tablo satırı; silinirse altındaki
// değerler başka başlığın sanılır. İşaretli kalır.
func keepLine(s string, i, j int) bool {
	a, b := strings.LastIndexByte(s[:i], '\n')+1, len(s)
	if k := strings.IndexByte(s[j:], '\n'); k >= 0 {
		b = j + k
	}
	line := strings.TrimSpace(s[a:b])
	if strings.HasPrefix(line, "#") || strings.Contains(line, "|") || strings.HasSuffix(strings.Trim(line, "* "), ":") && strings.TrimSpace(s[j:b]) == "" {
		return true
	}
	return strings.HasPrefix(line, "**") && strings.HasSuffix(line, "**") && !strings.ContainsAny(line, ".!?…")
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
	abbrevEndRe   = regexp.MustCompile(`(?i)(?:^|[\s(])(?:ör|örn|bkz|yakl)\.$`)
	blankLinesRe  = regexp.MustCompile(`\n{3,}`)
)

// tidyDropped — boşalan madde satırı ve üst üste boş satır.
func tidyDropped(s string) string {
	s = emptyBulletRe.ReplaceAllString(strings.ReplaceAll(s, "****", ""), "")
	return strings.TrimSpace(blankLinesRe.ReplaceAllString(s, "\n\n"))
}

const allDroppedTR = "Bu sorunun cevabını bu turda okunan veriyle doğrulayamadım."

const droppedNotePrefix = "Not: okunan veride karşılığı olmayan "

func droppedNoteTR(n int) string {
	return droppedNotePrefix + strconv.Itoa(n) + " cümle çıkarıldı."
}
