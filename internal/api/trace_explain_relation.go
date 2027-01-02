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
	// traceLogTargetRe — kayıt bir hedefi adıyla söylüyor ("with card-network",
	// "card-network ile"). IP sayılmaz: aynı hedefin başka yazımı olabilir.
	traceLogTargetRe = regexp.MustCompile(`\b(?:with|to|from|calling|reaching|upstream|host|peer|via)\s+[a-z][a-z0-9]*(?:[-.][a-z0-9]+)+|` +
		`\b[a-z][a-z0-9]*(?:[-.][a-z0-9]+)+\s+(?:ile|adresine|servisine)\b`)
	traceWordRe = regexp.MustCompile(`[\pL\pN]+`)

	traceControlNounRe = regexp.MustCompile(`sanction|fraud|\baml(?:\b|service|check|screen)|watch ?list|black ?list|\bkyc|compliance|embargo|` +
		`yaptirim|dolandiri|sahtecili|kara ?liste`)
	traceControlVerbRe = regexp.MustCompile(`declin|reject|\bden(?:y|ied)\b|\bblock(?:ed)?\b|\bmatch(?:ed)?\b|reddedil|reddet|engellen|eslesme`)
	traceNoMatchRe     = regexp.MustCompile(`\bno\b[^.;]{0,30}\bmatch|eslesme\S* (?:yok|bulunamadi)`)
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
// reddetti mi. name çağrının adı, msg kendi mesajı; arıza (timeout, bağlantı)
// ret değildir.
func traceControlRejected(name, msg string) bool {
	m := strings.ReplaceAll(traceFold(msg), "_", " ")
	return traceControlNounRe.MatchString(strings.ReplaceAll(traceFold(name), "_", " ")+" "+m) &&
		traceControlVerbRe.MatchString(m) && !traceNoMatchRe.MatchString(m) && !traceInfraText(msg)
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
	if !traceCauseRe.MatchString(traceFold(cause.String())) {
		return nil
	}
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

// of — SAF: kaydın hatayla bağı. body: servis öneki soyulmuş mesaj.
func (r *traceLogRelations) of(l *logstore.LogRecord, body string) traceLogRel {
	stack, _ := stackparse.FromLog(l.Attributes, l.Body)
	if traceLogSevClass(l) == 0 || l.ServiceName == "" || strings.TrimSpace(stack) != "" || l.Attributes["exception.type"] != "" ||
		l.Attributes["exception.message"] != "" || traceShareWord(traceWords(body), r.words) {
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
	if r.callers[l.ServiceName] && traceLogTargetRe.MatchString(traceFold(body)) {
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
	quoted := map[traceLogRel][]string{}
	seen := map[string]bool{}
	total := 0
	for _, l := range src.Logs {
		if l == nil {
			continue
		}
		body := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(logBodyMessage(l.Body)), l.ServiceName+":"))
		key := l.ServiceName + "\x00" + logstore.NormalizeSignature(body)
		if seen[key] {
			continue
		}
		seen[key] = true
		total++
		rel := r.of(l, body)
		quoted[rel] = append(quoted[rel], l.ServiceName+` kaydının ("`+strings.ReplaceAll(tracechain.OneLine(body, 140), `"`, "'")+`")`)
	}
	say := func(q []string) string {
		if len(q) > traceLogRelMax {
			return strings.Join(q[:traceLogRelMax], ", ") + fmt.Sprintf(" ve %d kaydın daha", len(q)-traceLogRelMax)
		}
		return strings.Join(q, " ve ")
	}
	no, maybe := quoted[traceLogUnrelated], quoted[traceLogUncertain]
	switch {
	case len(no) > 0 && len(no) == total:
		return traceLogRelHead + say(no) + " " + traceLogRelNone + traceLogRelOnly + " kaydı KARAR'da ve Sonraki adım'da anma.\n\n"
	case len(no) > 0:
		return traceLogRelHead + say(no) + " hatayla bağı görünmüyor; yorumlama, KARAR'da ve Sonraki adım'da anma.\n\n"
	case len(maybe) > 0:
		return traceLogRelHead + say(maybe) + " hatayla bağı kesin değil: hatanın çıktığı serviste yazılmış ama başka bir olayı anlatıyor. " +
			"LOGLAR'da bir cümleyle aktar; neden ya da Sonraki adım yapma.\n\n"
	}
	return ""
}
