package api

// trace_explain_relation.go — zincir biçiminde iki kanıt satırı daha
// (trace_explain_verdict.go'nun devamı):
//
//   - LOG BAĞI: küçük model, hatayla ilgisi olmayan tek log satırını uzun uzun
//     anlatıp "Sonraki adım"a koyuyordu. Bağı sunucu kanıttan hesaplar.
//     Kuşkuda satır YAZILMAZ: gerçek nedeni ilgisiz saymak en kötü hatadır.
//   - Kontrol reddi: yaptırım / dolandırıcılık / uyum kontrolü reddettiği hâlde
//     istek başarılı bittiyse bu "olağan" diye geçilmez.

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/logstore"
	"github.com/cilcenk/coremetry/internal/stackparse"
	"github.com/cilcenk/coremetry/internal/tracechain"
)

const (
	traceLogRelHead = "LOG BAĞI (sunucu hesapladı): "
	// Bütün kayıtlar ilgisizse LOGLAR'ın tek cümlesi bununla biter.
	traceLogRelNone = "hatayla bağı görünmüyor; karar span'lere dayanıyor."
	traceLogRelOnly = " LOGLAR'a yalnız bunu yaz;"
	traceLogRelMax  = 2 // satırda alıntılanan kayıt
)

// traceLogRel — küçük değer daha bağlı; aynı imzada en küçüğü geçerlidir.
type traceLogRel int

const (
	traceLogRelated   traceLogRel = iota // bağı var ya da kuşkulu: karışılmaz
	traceLogUncertain                    // hatanın çıktığı serviste yazılmış, başka bir olayı anlatıyor
	traceLogUnrelated                    // bağı görünmüyor
)

var (
	// traceCauseRe — span hatası nedeni kendisi söylüyor. "unavailable",
	// "internal error" gibi genel sözler neden sayılmaz.
	traceCauseRe = regexp.MustCompile(`time[ds]?[ -]?out|deadline exceeded|\bcics\b|\beci_|connection (?:refused|reset)|econnrefused|` +
		`no such host|unknown ?host|deadlock|\bora-\d+|out ?of ?memory|nullpointer|handshake|certificate|zaman asimi`)
	// traceTargetDownRe — hedef hiç cevap vermemiş: bunu üst servis bozmuş olamaz.
	// Zaman aşımında bütçeyi, TLS hatasında sertifikayı, NPE ya da ORA'da değeri
	// üst servis bozmuş olabilir; o nedenlerde üstteki kayıt hiç ilgisiz sayılmaz.
	traceTargetDownRe = regexp.MustCompile(`no_cics|\bcics\b[^.;\n]{0,40}(?:unavailable|not available|\bdown\b)|connection refused|econnrefused`)
	traceSharedRe     = regexp.MustCompile(`time[ds]?[ -]?out|deadline|handshake|certificate|zaman asimi`)
	// traceReachRe — kaydın kendisi ulaşamama / bekleme anlatıyor: aynı arızanın
	// başka sözle ya da başka host adıyla yazımı olabilir.
	traceReachRe = regexp.MustCompile(`time[ds]?[ -]?out|deadline|connect|refused|\breset\b|unavailable|unreachable|no route|not respond|no response|` +
		`\bdown\b|econn|broken pipe|\beof\b|\bcics|\beci_|circuit|breaker|no such host|unknown ?host|name resolution|` +
		`zaman asimi|baglant|erisile|ulasila|(?:yanit|cevap|hizmet)\pL* (?:ver|al|gel|yok|disi)`)
	// traceLogOtherRe — kayıt kendi, farklı nedenini açıkça söylüyor. "call to X
	// failed" söylemez: trace'teki hatanın başka adla yazımı olabilir.
	traceLogOtherRe   = regexp.MustCompile(`\btls\b|\bssl|certificate|cipher|sertifika`)
	traceLogErrAttrRe = regexp.MustCompile(`(?i)err|exception|message|msg|cause|reason|detail|fault|stack|throw|status`)
	// traceLogTargetRe — kayıt bir hedefi adıyla söylüyor ("with card-network",
	// "card-network ile"). IP sayılmaz: aynı hedefin başka yazımı olabilir.
	traceLogTargetRe = regexp.MustCompile(`\b(?:with|to|from|calling|reaching|upstream|host|peer|via)\s+[a-z][a-z0-9]*(?:[-.][a-z0-9]+)+|` +
		`\b[a-z][a-z0-9]*(?:[-.][a-z0-9]+)+\s+(?:ile|adresine|servisine)\b`)
	traceWordRe = regexp.MustCompile(`[\pL\pN]+`)

	traceControlNounRe = regexp.MustCompile(`sanction|fraud|\baml(?:\b|service|check|screen)|watch ?list|black ?list|\bkyc|compliance|embargo|` +
		`yaptirim|dolandiri|sahtecili|kara ?liste`)
	traceControlVerbRe = regexp.MustCompile(traceControlVerb + `|` + traceControlList + `[^.;\n]{0,40}` + traceControlMatch + `|` +
		traceControlMatch + `[^.;\n]{0,40}` + traceControlList)
	// traceControlSubjRe — neyin reddedildiği: işlem, taraf ya da kontrolün kararı.
	// "request rejected" bunu söylemez; kontrol çağrıyı da reddetmiş olabilir.
	traceControlSubjRe = regexp.MustCompile(`transaction|payment|transfer|customer|account|\bcard|\border|decision|\brule|\bscor|screening|` +
		`\b(?:fraud|sanctions?|aml|kyc|compliance) check|` + traceControlList + `|\bislem|odeme|havale|musteri|\bhesap|karar|\bkural`)
	traceControlBareRe = regexp.MustCompile(`^\W*(?:(?:` + traceControlVerb + `)\w*\W*)+$`)
	// Doğrulama ya da kayıt hatası: kontrol karar vermemiş.
	traceControlTechRe = regexp.MustCompile(`missing|schema|version|duplicate|invalid|malformed|validat|pars(?:e|ing)|format|\bfield|unsupported|audit|` +
		`updat|config|thread|blocked (?:on|waiting)|eksik|gecersiz|\balan\b|\bsema|surum|mukerrer|bicim|guncelle`)
	traceNotRejectedRe = regexp.MustCompile(`(?:\b(?:not|never|no|without|cannot|0|zero)\b|n't\b)[^.;,:\n]{0,30}(?:` + traceControlVerb + `|match)|` +
		`(?:reddedil|reddet|engellen|esles)m(?:e(?:di|z|mis|yen|yecek)|iyor)|eslesme\S* (?:yok|bulunamadi)|(?:below|under)\b[^.;\n]{0,20}threshold`)
)

const (
	traceControlVerb  = `declin|reject|\bden(?:y|ied)\b|\bblock(?:ed)?\b|reddedil|reddet|engellen`
	traceControlList  = `(?:watch ?list|black ?list|sanction|\bpep\b|yaptirim|kara ?liste)`
	traceControlMatch = `(?:\bmatch(?:ed|es)?\b|eslesme)`
)

// traceCommonWords — ortak olması bağ göstermeyen sözler.
var traceCommonWords = map[string]bool{}

func init() {
	for _, w := range strings.Fields("the and for not with from after over into was were has service servis server client api app gateway http https " +
		"post get put error err hata failed failure fail request response call status code null bir ile icin") {
		traceCommonWords[w] = true
	}
}

// traceControlRejected — SAF: uyum / yaptırım / dolandırıcılık kontrolü
// reddetti mi. name çağrının adı, msg kendi mesajı; arıza (timeout, bağlantı),
// doğrulama hatası ve olumsuz söz ("not declined") ret değildir. Kuşkuda false:
// cümle KARAR'a zorla girer.
func traceControlRejected(name, msg string) bool {
	m := strings.ReplaceAll(traceFold(msg), "_", " ")
	return traceControlNounRe.MatchString(strings.ReplaceAll(traceFold(name), "_", " ")+" "+m) &&
		traceControlVerbRe.MatchString(m) && (traceControlSubjRe.MatchString(m) || traceControlBareRe.MatchString(m)) &&
		!traceNotRejectedRe.MatchString(m) && !traceControlTechRe.MatchString(m) && !traceInfraText(msg)
}

// traceControlNote — SAF: kontrol reddine rağmen istek başarı kodu döndüyse
// kanıta giren cümleler; guard ilk cümleyi cevapta da arar.
func traceControlNote(spans []chstore.SpanRow, code string) string {
	for _, sp := range spans {
		if sp.StatusCode == "error" && traceControlRejected(sp.ServiceName+" "+sp.Name, traceSpanErrText(sp)) {
			return " Kontrol reddetti ama istek başarılı döndü (" + code + "); bu beklenen mi, doğrulanmalı. Bunu KARAR'da söyle; olağan ya da normal deme."
		}
	}
	return ""
}

func traceSpanErrText(sp chstore.SpanRow) string {
	f := tracechain.SpanFailure(sp)
	return strings.TrimSpace(f.ExType + " " + f.ExMsg + " " + sp.StatusMessage)
}

// traceWords — SAF: metnin ayırt edici sözleri (küçük harf, aksansız).
func traceWords(text string) map[string]bool {
	out := map[string]bool{}
	for _, w := range traceWordRe.FindAllString(traceFold(text), -1) {
		if len(w) >= 3 && !traceCommonWords[w] {
			out[w] = true
		}
	}
	return out
}

// traceShareWord — SAF: ortak söz var mı; biri ötekinin başıysa da (ekli
// yazım: "bakiye" / "bakiyesi") ortak sayılır.
func traceShareWord(a, b map[string]bool) bool {
	for x := range a {
		if b[x] {
			return true
		}
		for y := range b {
			if min(len(x), len(y)) >= 4 && (strings.HasPrefix(x, y) || strings.HasPrefix(y, x)) {
				return true
			}
		}
	}
	return false
}

// traceLogRelations — bir trace'in log bağı hesabının ortak girdisi.
type traceLogRelations struct {
	svcOf   map[string]string // span → servis
	at      map[string]bool   // hatanın kaynağı ve öteki ucu (span)
	near    map[string]bool   // kaynağın, öteki ucunun ve altlarının servisleri
	callers map[string]bool   // zincirde yalnız kaynağın üstündeki servisler
	words   map[string]bool   // trace'in bütün adları, hedefleri, hata metinleri
	down    bool              // neden hedefin ayakta olmaması: üstteki kayıt neden olamaz
}

// newTraceLogRelations — SAF: nil = nedeni span'ler açıkça söylemiyor ya da
// trace kuşkulu; hiçbir kayıt ilgisiz sayılamaz.
func newTraceLogRelations(src traceVerdictSrc) *traceLogRelations {
	if src.Partial || src.OkUnderFail || src.LogsUnread || len(src.Logs) == 0 || len(src.Logs) >= traceExplainLogFetch {
		return nil
	}
	hops := src.Chain.Hops
	r := &traceLogRelations{svcOf: map[string]string{}, at: map[string]bool{}, near: map[string]bool{}, callers: map[string]bool{}}
	onChain := map[string]bool{}
	for _, h := range hops {
		onChain[h.Span.SpanID] = true
	}
	origin := src.Chain.Origin.Span
	var text, cause strings.Builder
	for _, sp := range src.Spans {
		r.svcOf[sp.SpanID] = sp.ServiceName
		p := tracechain.PeerOf(sp)
		f := tracechain.SpanFailure(sp)
		fmt.Fprintf(&text, "%s %s %s %s %d %s\n", sp.ServiceName, sp.Name, p.Target, p.Path, f.HTTPCode, traceSpanErrText(sp))
		mirror := traceMirrorsHop(sp, hops)
		if sp.StatusCode == "error" && !onChain[sp.SpanID] && !mirror {
			return nil // nedeni ayrı ikinci hata: kayıt onu anlatıyor olabilir
		}
		if sp.SpanID == origin.SpanID || (mirror && traceMirrorsHop(sp, hops[:1])) {
			r.at[sp.SpanID], r.near[sp.ServiceName] = true, true
			cause.WriteString(traceSpanErrText(sp) + "\n")
		}
	}
	why := traceFold(cause.String())
	if !traceCauseRe.MatchString(why) {
		return nil
	}
	r.down = traceTargetDownRe.MatchString(why) && !traceSharedRe.MatchString(why)
	for _, sp := range src.Spans {
		if r.at[sp.ParentSpanID] {
			r.near[sp.ServiceName] = true
		}
	}
	for _, h := range hops[1:] {
		if s := h.Span.ServiceName; s != "" && !r.near[s] {
			r.callers[s] = true
		}
	}
	for _, o := range src.Oracle {
		text.WriteString(o.ErrorCode + " " + o.Body + "\n")
	}
	r.words = traceWords(text.String())
	return r
}

// traceLogFullText — SAF: kaydın bağ aramasına giren bütün metni: ham gövde
// (JSON ise mesaj dışı alanlarıyla) ve hata öznitelikleri. Kaydın kendi servis
// adı çıkarılır; o her zaman trace'te geçer, bağ göstermez.
func traceLogFullText(l *logstore.LogRecord) string {
	own := func(s string) string {
		s = strings.TrimPrefix(strings.TrimSpace(s), l.ServiceName+":")
		return strings.NewReplacer(`"`+l.ServiceName+`"`, " ", `"`+l.ServiceName+`:`, " ").Replace(s)
	}
	var b strings.Builder
	b.WriteString(own(l.Body))
	for k, v := range l.Attributes {
		if traceLogErrAttrRe.MatchString(k) {
			b.WriteString("\n" + own(v))
		}
	}
	return b.String()
}

// of — SAF: kaydın hatayla bağı. body: servis öneki soyulmuş mesaj.
func (r *traceLogRelations) of(l *logstore.LogRecord, body string) traceLogRel {
	full := traceLogFullText(l)
	stack, _ := stackparse.FromLog(l.Attributes, l.Body)
	if traceLogSevClass(l) == 0 || l.ServiceName == "" || strings.TrimSpace(stack) != "" || l.Attributes["exception.type"] != "" ||
		l.Attributes["exception.message"] != "" || traceShareWord(traceWords(body+"\n"+full), r.words) {
		return traceLogRelated
	}
	if r.at[l.SpanID] || (r.near[l.ServiceName] && l.SpanID == "") {
		// Hatanın çıktığı yerde yazılmış: yalnız bir kontrolün kararıysa ayrı bir olay
		// olduğu söylenir, ilgisiz denmez.
		if traceControlRejected("", body) {
			return traceLogUncertain
		}
		return traceLogRelated
	}
	if svc, known := r.svcOf[l.SpanID]; known && svc != l.ServiceName {
		return traceLogRelated
	}
	said := traceFold(body)
	if r.down && r.callers[l.ServiceName] && traceLogTargetRe.MatchString(said) && !traceReachRe.MatchString(traceFold(full)) &&
		(traceLogOtherRe.MatchString(said) || traceControlRejected("", body)) {
		return traceLogUnrelated
	}
	return traceLogRelated
}

// traceLogRelationLine — SAF: kanıta giren tek satır; "" = bütün kayıtlar
// bağlı ya da kuşkulu.
func traceLogRelationLine(src traceVerdictSrc) string {
	r := newTraceLogRelations(src)
	if r == nil {
		return ""
	}
	// Önce her kaydın bağı, sonra tekilleştirme: aynı imzadaki tek bağlı kayıt
	// bütün imzayı bağlı yapar (imza sayıları ve öznitelikleri göstermez).
	type sigGroup struct {
		rel   traceLogRel
		quote string
	}
	var groups []*sigGroup
	bySig := map[string]*sigGroup{}
	for _, l := range src.Logs {
		if l == nil {
			continue
		}
		body := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(logBodyMessage(l.Body)), l.ServiceName+":"))
		key, rel := l.ServiceName+"\x00"+logstore.NormalizeSignature(body), r.of(l, body)
		if g := bySig[key]; g != nil {
			g.rel = min(g.rel, rel)
			continue
		}
		g := &sigGroup{rel, l.ServiceName + ` kaydının ("` + strings.ReplaceAll(tracechain.OneLine(body, 140), `"`, "'") + `")`}
		bySig[key], groups = g, append(groups, g)
	}
	quoted := map[traceLogRel][]string{}
	for _, g := range groups {
		quoted[g.rel] = append(quoted[g.rel], g.quote)
	}
	say := func(q []string) string {
		if len(q) > traceLogRelMax {
			return strings.Join(q[:traceLogRelMax], ", ") + fmt.Sprintf(" ve %d kaydın daha", len(q)-traceLogRelMax)
		}
		return strings.Join(q, " ve ")
	}
	no, maybe := quoted[traceLogUnrelated], quoted[traceLogUncertain]
	switch {
	case len(no) > 0 && len(no) == len(groups):
		return traceLogRelHead + say(no) + " " + traceLogRelNone + traceLogRelOnly + " kaydı KARAR'da ve Sonraki adım'da anma.\n\n"
	case len(no) > 0:
		return traceLogRelHead + say(no) + " hatayla bağı görünmüyor; yorumlama, KARAR'da ve Sonraki adım'da anma.\n\n"
	case len(maybe) > 0 && len(maybe) == len(groups):
		return traceLogRelHead + say(maybe) + " hatayla bağı kesin değil: hatanın çıktığı serviste yazılmış ama başka bir olayı anlatıyor." +
			traceLogRelOnly + " neden ya da Sonraki adım yapma.\n\n"
	case len(maybe) > 0:
		return traceLogRelHead + say(maybe) + " hatayla bağı kesin değil: hatanın çıktığı serviste yazılmış ama başka bir olayı anlatıyor. " +
			"LOGLAR'da bir cümleyle aktar; neden ya da Sonraki adım yapma.\n\n"
	}
	return ""
}
