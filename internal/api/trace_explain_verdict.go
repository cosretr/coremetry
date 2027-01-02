package api

// trace_explain_verdict.go — zincir biçiminde TÜR'ü ve çelişen süreyi sunucu
// kanıttan hesaplar. Gerçek küçük model denemesi: ORA-20012 (yetersiz bakiye)
// "Bağımlılık hatası", HTTP 200 ile biten istek "Zaman aşımı", 65 ms süren
// çağrı "10 saniye bekledi" diye anlatıldı.
//
// Satırlar kanıtın başına girer (model ona göre anlatır); aynı satırdan
// kurulan copilot.TraceChainGuard cevaba işlenir, böylece çelişen model sözü
// ekrana çıkmaz. Kuşkuda satır YAZILMAZ: gerçek arızaya "iş hatası" demek,
// ipucu vermemekten kötüdür. Klasik biçimlerin kanıtı değişmez.

import (
	"context"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/copilot"
	"github.com/cilcenk/coremetry/internal/logstore"
	"github.com/cilcenk/coremetry/internal/tracechain"
)

const (
	// traceVerdictHead — satırın başı; ardından TÜR ve nokta gelir.
	traceVerdictHead  = "TÜR (sunucu saptadı): "
	traceNoLogsTR     = "Bu trace için log bulunamadı; karar yalnızca span'lere dayanıyor."
	traceLogsUnreadTR = "Loglar okunamadı; karar yalnızca span'lere dayanıyor."
	// traceToleratedMaxMs — bundan uzun süren başarılı istekte tür "Yavaşlık"
	// da olabilir; olgu yazılır, TÜR modele kalır.
	traceToleratedMaxMs = 3000
	// Mesajdaki süre ölçülenin en az bu katı ve bu kadar fazlasıysa çelişkidir.
	traceConflictRatio = 3
	traceConflictMinMs = 500
)

// traceVerdictSrc — kararın girdisi (hepsi önceden okunmuş; ek okuma yok).
type traceVerdictSrc struct {
	Spans       []chstore.SpanRow
	Chain       tracechain.Chain
	Logs        []*logstore.LogRecord
	Oracle      []chstore.OracleErrorRow
	LogEx       tracechain.Exception // logdan gelen exception
	OkUnderFail bool                 // alt çağrı başarılı, üst istek hatalı: neden span'de görünmüyor
	Partial     bool                 // kısmi trace
}

// traceVerdictLines — SAF: kanıtın başına giren satırlar ("\n\n" ile biter; "" = yok).
func traceVerdictLines(src traceVerdictSrc) string {
	if !src.Chain.OK {
		return ""
	}
	out := traceToleratedLine(src)
	if out == "" {
		if why := traceBusinessReason(src); why != "" {
			out = traceVerdictHead + "Business hata. " + why + "; trace'te 5xx, timeout ya da bağlantı hatası yok. " +
				"Sonraki adım ret nedenine ve istekteki değere bakar, bağımlılığın arızasına değil.\n\n"
		}
	}
	return out + traceDurationConflictLine(src.Chain)
}

// traceToleratedLine — SAF: kök başarılı bitti, alttaki hata isteği düşürmedi.
func traceToleratedLine(src traceVerdictSrc) string {
	hops := src.Chain.Hops
	root := hops[len(hops)-1]
	if len(hops) < 2 || root.Span.ParentSpanID != "" || traceSpanReqFailed(root.Span) || root.Fail.HTTPCode >= 400 {
		return ""
	}
	if g := traceGRPCCode(root.Span); g != "" && g != "OK" {
		return ""
	}
	ms := float64(tracechain.SpanDurNs(root.Span)) / 1e6
	res := tracechain.FmtMs(ms)
	if root.Fail.HTTPCode > 0 {
		res = fmt.Sprintf("HTTP %d, %s", root.Fail.HTTPCode, res)
	}
	fact := fmt.Sprintf("İstek başarılı bitti (%s); alttaki %s çağrısı hata aldı ama isteği düşürmedi.", res, traceHopName(src.Chain.Origin))
	note := " KARAR'ı bu cümleyle kur, çağrının hata mesajını ayrıca ver.\n\n"
	if ms >= traceToleratedMaxMs {
		return fact + note
	}
	return traceVerdictHead + "Başarılı. " + fact + note
}

func traceHopName(h tracechain.Hop) string {
	return tracechain.OneLine(h.Span.ServiceName+" · "+tracechain.HopLabel(h), 160)
}

var (
	// traceInfraRe — bunlardan biri görünüyorsa kök neden iş kuralı sayılmaz.
	traceInfraRe = regexp.MustCompile(`(?i)time[ds]?[ -]?out|deadline|connect|refused|\breset\b|unavailable|unreachable|not respond|` +
		`\bcics|\beci_|circuit|breaker|bulkhead|rate.?limit|throttl|too many|quota|overload|deadlock|resource busy|out of memory|outofmemory|` +
		`broken pipe|socket|\bssl|\btls|certificate|handshake|unauthori|forbidden|access denied|permission|privilege|\btoken\b|` +
		`internal (?:server )?error|unexpected|unhandled|system error|nullpointer|stackoverflow|classcast|outofbounds|illegalstate|typeerror|` +
		`panic|segfault|\boru-|unable to analyze|statistics are locked|` +
		`zaman aşımı|bağlant|erişile|ulaşıla|beklenme(?:yen|dik)|sistem(?:sel)? hata|yetki`)
	traceOraRe         = regexp.MustCompile(`ORA-(\d+)`)
	traceOraBusinessRe = regexp.MustCompile(`ORA-20\d{3}\b`)
	traceConcurrencyRe = regexp.MustCompile(`(?i)concurren|serializ|conflict|\block|retry|çakış|kilit`)
	traceMsgNoiseRe    = regexp.MustCompile(`(?i)\b\d{3}\b|\b(?:http|grpc|status|code|error|err|returned|request|response|call|failed|failure|with|client|from)\b|[:;,.\-–—()]`)
)

// traceBusinessHTTP — iş reddi olabilen kodlar. 404 yanlış yol da olabilir,
// 401/403 yetki hatasıdır: ikisi de burada yok.
var traceBusinessHTTP = map[int]bool{400: true, 402: true, 409: true, 412: true, 422: true}

var traceGRPCNames = []string{"OK", "CANCELLED", "UNKNOWN", "INVALID_ARGUMENT", "DEADLINE_EXCEEDED", "NOT_FOUND", "ALREADY_EXISTS",
	"PERMISSION_DENIED", "RESOURCE_EXHAUSTED", "FAILED_PRECONDITION", "ABORTED", "OUT_OF_RANGE", "UNIMPLEMENTED", "INTERNAL",
	"UNAVAILABLE", "DATA_LOSS", "UNAUTHENTICATED"}

func traceGRPCCode(sp chstore.SpanRow) string {
	v := strings.ToUpper(tracechain.SpanAttr(sp, "rpc.grpc.status_code"))
	if n, err := strconv.Atoi(v); err == nil && n >= 0 && n < len(traceGRPCNames) {
		return traceGRPCNames[n]
	}
	return v
}

// traceBusinessReason — SAF: kök neden uygulamanın kendi reddiyse gerekçesi.
func traceBusinessReason(src traceVerdictSrc) string {
	hops := src.Chain.Hops
	if src.OkUnderFail || src.Partial || !traceSpanReqFailed(hops[len(hops)-1].Span) {
		return ""
	}
	onChain := map[string]bool{}
	for _, h := range hops {
		onChain[h.Span.SpanID] = true
	}
	for _, sp := range src.Spans {
		f := tracechain.SpanFailure(sp)
		switch c := f.HTTPCode; {
		case c >= 500, c == 401, c == 403, c == 407, c == 408, c == 429:
			return ""
		}
		switch traceGRPCCode(sp) {
		case "DEADLINE_EXCEEDED", "PERMISSION_DENIED", "RESOURCE_EXHAUSTED", "UNIMPLEMENTED", "INTERNAL", "UNAVAILABLE", "DATA_LOSS", "UNAUTHENTICATED":
			return ""
		}
		if sp.StatusCode != "error" {
			continue
		}
		if traceInfraText(f.ExType + " " + f.ExMsg + " " + sp.StatusMessage) {
			return ""
		}
		if !onChain[sp.SpanID] && !traceMirrorsHop(sp, hops) {
			return "" // zincir dışında, nedeni ayrı bir hata
		}
	}
	for _, l := range src.Logs {
		if l != nil && (l.Severity == 0 || l.Severity >= 13) && traceInfraText(l.Body+" "+l.Attributes["exception.type"]+" "+
			l.Attributes["exception.message"]+" "+l.Attributes["exception.stacktrace"]) {
			return ""
		}
	}
	for _, o := range src.Oracle {
		if traceInfraText(o.ErrorCode + " " + o.Body) {
			return ""
		}
	}
	o := src.Chain.Origin
	msg := o.Fail.ExType + " " + o.Fail.ExMsg + " " + o.Span.StatusMessage
	if m := traceOraBusinessRe.FindString(msg); m != "" {
		return m + " uygulamanın kendi attığı iş kuralı hatası (ORA-20000..20999)"
	}
	switch g := traceGRPCCode(o.Span); g {
	case "ABORTED":
		if traceConcurrencyRe.MatchString(msg) {
			return ""
		}
		fallthrough
	case "FAILED_PRECONDITION":
		return "gRPC " + g + ": çağrılan servis ayakta, işlemi kendi kuralı gereği reddetti"
	}
	if !traceBusinessHTTP[o.Fail.HTTPCode] {
		return ""
	}
	said := traceSaysReason(src.LogEx.Msg)
	for _, h := range hops {
		said = said || traceSaysReason(h.Fail.ExMsg) || traceSaysReason(h.Span.StatusMessage)
	}
	if !said {
		return ""
	}
	return fmt.Sprintf("HTTP %d ve mesajı: servis ayakta, istek doğrulamaya ya da iş kuralına takıldı", o.Fail.HTTPCode)
}

// traceInfraText — SAF: metin arıza izi taşıyor mu. ORA-20000..20999 dışındaki
// her ORA kodu veritabanının kendi hatasıdır (ORA-06512 yalnız yığın satırı).
func traceInfraText(s string) bool {
	for _, m := range traceOraRe.FindAllStringSubmatch(s, -1) {
		if m[1] != "06512" && (len(m[1]) != 5 || !strings.HasPrefix(m[1], "20")) {
			return true
		}
	}
	return traceInfraRe.MatchString(s)
}

// traceSaysReason — SAF: mesaj durum kodunu yinelemekten fazlasını mı söylüyor.
func traceSaysReason(msg string) bool {
	for c := 400; c < 500; c++ {
		if t := http.StatusText(c); t != "" {
			msg = strings.ReplaceAll(msg, t, " ")
		}
	}
	return len(strings.Fields(traceMsgNoiseRe.ReplaceAllString(msg, " "))) >= 2
}

// traceMirrorsHop — SAF: span bir halkayla aynı çağrının öteki ucu mu (aynı
// ebeveyn, biri ötekini zamanda kapsıyor).
func traceMirrorsHop(sp chstore.SpanRow, hops []tracechain.Hop) bool {
	for _, h := range hops {
		a, b := sp, h.Span
		if a.ParentSpanID == b.ParentSpanID && tracechain.KindRank(a.Kind) != tracechain.KindRank(b.Kind) &&
			((a.StartTime <= b.StartTime && a.EndTime >= b.EndTime) || (b.StartTime <= a.StartTime && b.EndTime >= a.EndTime)) {
			return true
		}
	}
	return false
}

const traceWaitUnit = `(\d+(?:[.,]\d+)?)\s?(ms|msec|milliseconds?|millis|s|secs?|seconds?|sn|saniye|dk|dakika|min|minutes?)\b`

var (
	traceWaitAfterRe  = regexp.MustCompile(`(?i)(?:time[ds]?[ -]?out|deadline exceeded|no response|zaman aşımı)([^\d]{0,30}?)` + traceWaitUnit)
	traceWaitBeforeRe = regexp.MustCompile(`(?i)()` + traceWaitUnit + `[^\d]{0,40}?(?:time[ds]?[ -]?out|zaman aşımı)`)
	traceWaitOtherRe  = regexp.MustCompile(`(?i)retry|again|next|tekrar|yeniden`)
)

// traceDurationConflictLine — SAF: hata mesajındaki bekleme süresi, mesajı
// taşıyan çağrının ölçülen süresinden açıkça büyükse tek satır.
func traceDurationConflictLine(c tracechain.Chain) string {
	for _, h := range c.Hops {
		msg := h.Fail.ExMsg + " " + h.Span.StatusMessage
		m := traceWaitAfterRe.FindStringSubmatch(msg)
		if m == nil {
			m = traceWaitBeforeRe.FindStringSubmatch(msg)
		}
		if m == nil || traceWaitOtherRe.MatchString(m[0]) {
			continue
		}
		said, err := strconv.ParseFloat(strings.ReplaceAll(m[2], ",", "."), 64)
		if err != nil {
			continue
		}
		switch u := strings.ToLower(m[3]); {
		case strings.HasPrefix(u, "ms"), strings.HasPrefix(u, "milli"):
		case u == "dk", u == "dakika", strings.HasPrefix(u, "min"):
			said *= 60_000
		default:
			said *= 1000
		}
		got := float64(tracechain.SpanDurNs(h.Span)) / 1e6
		if got <= 0 || said < got*traceConflictRatio || said-got < traceConflictMinMs {
			continue
		}
		quoted := strings.TrimSpace(m[0][strings.Index(m[0], m[2]):])
		if i := strings.Index(quoted, m[3]); i >= 0 {
			quoted = quoted[:i+len(m[3])]
		}
		return fmt.Sprintf("SÜRE ÇELİŞKİSİ (sunucu hesapladı): %s mesajı %q diyor, çağrı %s sürdü; bu çağrıda o kadar beklenmedi. Bunu söyle, mesajdaki süreyi yaşanmış gibi anlatma.\n\n",
			traceHopName(h), quoted, tracechain.FmtMs(got))
	}
	return ""
}

var (
	traceVerdictLineRe = regexp.MustCompile(`(?m)^` + regexp.QuoteMeta(traceVerdictHead) + `([^.\n]+)\.`)
	traceToleratedRe   = regexp.MustCompile(`(?m)^(?:` + regexp.QuoteMeta(traceVerdictHead) + `Başarılı\. )?(İstek başarılı bitti \(.*hata aldı ama isteği düşürmedi\.)`)
	traceNoLogsRe      = regexp.MustCompile(`(?m)^LOGLAR: bu trace için log bulunamadı`)
	traceLogsUnreadRe  = regexp.MustCompile(`(?m)^LOGLAR: (?:log deposu|loglar) okunamadı`)
)

// traceChainGuardFrom — SAF: modele giden kanıt → cevaba işlenecek kesin
// parçalar. Karar satırı yalnız span listesinden ÖNCE aranır (log taklit edemez).
func traceChainGuardFrom(evidence string) copilot.TraceChainGuard {
	var g copilot.TraceChainGuard
	head := ""
	if m := traceIDInEvidenceRE.FindStringIndex(evidence); m != nil {
		head = evidence[:m[0]]
	}
	if m := traceVerdictLineRe.FindStringSubmatch(head); m != nil {
		g.Label = copilot.MatchTraceNarrativeLabel(m[1])
	}
	if m := traceToleratedRe.FindStringSubmatch(head); m != nil {
		g.Lead = m[1]
	}
	switch {
	case traceNoLogsRe.MatchString(evidence):
		g.NoLogs = traceNoLogsTR
	case traceLogsUnreadRe.MatchString(evidence):
		g.NoLogs = traceLogsUnreadTR
	}
	return g
}

// finishTraceChainAnswer — SAF: zincir cevabının sunucu son işlemi (üretim ve
// evalset aynı sırayı kullanır).
func finishTraceChainAnswer(evidence, answer string) string {
	out := traceChainGuardFrom(evidence).Apply(answer)
	out = copilot.TidyTraceChainLogIDs(out, traceChainLogRowNames(evidence))
	out = copilot.TidyTraceChainFaultDenial(out) // TÜR'le çelişen "arıza değil," girişi
	return copilot.TidyTraceChainInternalNames(out)
}

// guardTraceChainStream — akan zincir cevabının delta süzgeci; zincir dışında
// ve tamponlu yolda run aynen.
func guardTraceChainStream(ctx context.Context, run explainRun, evidence string) explainRun {
	if !traceNarrativeStyleFrom(ctx) || !traceExplainChainOn() {
		return run
	}
	return func(onDelta func(string)) (string, error) {
		if onDelta == nil {
			return run(nil)
		}
		write, done := traceChainGuardFrom(evidence).Stream(onDelta)
		out, err := run(write)
		done()
		return out, err
	}
}
