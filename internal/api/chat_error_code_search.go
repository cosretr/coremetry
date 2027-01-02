package api

// chat_error_code_search.go — özgül hata kodu (ORA-00060) araması: servis
// verilmediyse BÜTÜN servislerde, istenen pencerede, hatalı span'lerde ve
// loglarda.
//
// Sohbet turu (2027-01): "ORA-00060 ne zaman başladı, hangi servislerde kaç
// kez?" sorusu "hangi takımdasın?" ile döndü; kod yalnız loglardaydı ve log
// araması servis istiyordu. Kod tek bir ifade olduğu için filo okuması
// sınırlı kalır: loglarda TEK boyut-0 toplama (servis kırılımı, 48 kova), ilk
// ve son satır için birer satırlık iki okuma (yalnız o kovanın içinde).
// Span tarafı geniş pencereyi kısa süre sınırıyla dener, olmazsa 1 saat.

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/logstore"
	"github.com/cilcenk/coremetry/internal/mcptools"
)

const (
	errCodeDefaultRangeS = 86400
	errCodeWideBudget    = 8 * time.Second
	errCodeLogBudget     = 12 * time.Second
	errCodeEdgeBudget    = 4 * time.Second
	errCodeBuckets       = 48
	errCodeServices      = 15
	// errCodeCHGroups — ClickHouse kırılımı en çok 20 servis döndürür, kalanı
	// seri olarak vermez: o sayıya gelince servis ve toplam alt sınırdır.
	errCodeCHGroups = 20
	// errCodeOther — ES servis kırılımının "kalanlar" serisi.
	errCodeOther = "OTHER"
)

// errCodeLogs — loglardaki sayım.
type errCodeLogs struct {
	Total       int64
	Services    []excNamedCount // azalan
	Other       int64
	First, Last int64  // ns
	Exact       bool   // ilk / son satırdan okundu (yoksa kova başlangıcı)
	Partial     string // kısmi yanıtın nedeni: sayı alt sınırdır, 0 "yok" değildir
	Err         error
	Off         bool // log deposu yok
}

// errCodeLogCounts — SAF: servis serileri → sayılar.
func errCodeLogCounts(series []logstore.LogSeries) errCodeLogs {
	var out errCodeLogs
	for _, s := range series {
		var n int64
		for _, p := range s.Points {
			if p.V <= 0 {
				continue
			}
			n += p.V
			if out.First == 0 || p.T < out.First {
				out.First = p.T
			}
			out.Last = max(out.Last, p.T)
		}
		out.Total += n
		switch {
		case n == 0:
		case s.Name == errCodeOther:
			out.Other += n
		default:
			out.Services = append(out.Services, excNamedCount{Name: s.Name, Count: uint64(n)})
		}
	}
	sort.SliceStable(out.Services, func(i, j int) bool { return out.Services[i].Count > out.Services[j].Count })
	return out
}

func (s *Server) readErrCodeLogs(ctx context.Context, code, service string, from, to time.Time) errCodeLogs {
	if s.logs == nil {
		return errCodeLogs{Off: true}
	}
	ctx, cancel := context.WithTimeout(ctx, errCodeLogBudget)
	defer cancel()
	step := max(int(to.Sub(from).Seconds())/errCodeBuckets, 60)
	f := logstore.Filter{Service: service, Search: `"` + code + `"`, From: from, To: to}
	partial := ""
	series, err := s.logs.Histogram(logstore.WithHistogramPartial(ctx, &partial), f, step, "service")
	if err != nil {
		return errCodeLogs{Err: err}
	}
	out := errCodeLogCounts(series)
	out.Partial = partial
	if out.Total == 0 {
		return out
	}
	// İlk ve son satırın saati: yalnız o kovanın içinde birer satır.
	ectx, ecancel := context.WithTimeout(ctx, errCodeEdgeBudget)
	defer ecancel()
	edge := func(bucket int64, asc bool) int64 {
		e := f
		e.From, e.To = time.Unix(0, bucket), time.Unix(0, bucket).Add(time.Duration(step)*time.Second)
		if e.From.Before(from) {
			e.From = from
		}
		if e.To.After(to) {
			e.To = to
		}
		e.Limit, e.Ascending, e.LeanSource = 1, asc, true
		page, err := s.logs.Search(ectx, e)
		if err != nil || page == nil || page.Partial || len(page.Logs) == 0 {
			return 0
		}
		return page.Logs[0].Timestamp
	}
	first, last := edge(out.First, true), edge(out.Last, false)
	if first > 0 && last > 0 {
		out.First, out.Last, out.Exact = first, last, true
	}
	return out
}

// errCodeSpans — geniş pencere, olmazsa filo tavanı.
func errCodeSpans(ctx context.Context, rd errSearchReader, code string, services []string, from, to time.Time) (chstore.ErrorMessageResult, error) {
	wctx, cancel := context.WithTimeout(ctx, errCodeWideBudget)
	res, err := rd.ErrorMessageSearch(wctx, chstore.ErrorMessageQuery{Services: services, Text: code, From: from, To: to, Wide: true})
	cancel()
	if err == nil || len(services) > 0 || ctx.Err() != nil {
		return res, err
	}
	return rd.ErrorMessageSearch(ctx, chstore.ErrorMessageQuery{Text: code, From: from, To: to})
}

// lfErrorCodeSearch — top_errors contains=<özgül kod>.
func (s *Server) lfErrorCodeSearch(ctx context.Context, cp *lfRecorder, service, code string, from, to time.Time) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, errSearchBudget)
	defer cancel()
	scope, services := "bütün servisler", []string(nil)
	if service != "" {
		scope, services = service, []string{service}
	}
	n := emitGuidedStep(cp.emit, "error_message_search", fmt.Sprintf(`{"contains":%s,"scope":%s}`, jsonStr(code), jsonStr(scope)))
	var (
		wg      sync.WaitGroup
		logs    errCodeLogs
		spans   chstore.ErrorMessageResult
		spanErr error
	)
	wg.Add(1)
	go func() { defer wg.Done(); logs = s.readErrCodeLogs(ctx, code, service, from, to) }()
	if rd := errSearchReadFn(s); rd != nil {
		spans, spanErr = errCodeSpans(ctx, rd, code, services, from, to)
	} else {
		spanErr = fmt.Errorf("span deposu yok")
	}
	wg.Wait()
	cp.text = renderErrorCodeTR(code, scope, logs, spans, spanErr, from, to, chatWindowLabel(ctx))
	cp.links = errSearchTraceLinks(spans)
	emitGuidedStepResult(cp.emit, n, "error_message_search", cp.text, nil)
	return true, nil
}

func errCodeNames(xs []excNamedCount) string {
	var out []string
	for i, x := range xs {
		if i == errCodeServices {
			out = append(out, fmt.Sprintf("+%d servis daha", len(xs)-i))
			break
		}
		out = append(out, x.Name+" "+fmtCountTR(x.Count))
	}
	return strings.Join(out, ", ")
}

// renderErrorCodeTR — SAF: okunamadı / geçmiyor / sayı ayrı yazılır.
func renderErrorCodeTR(code, scope string, l errCodeLogs, sp chstore.ErrorMessageResult, spErr error, from, to time.Time, win func(from, to time.Time) string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s araması: %s, %s.\n", code, scope, win(from, to))
	switch {
	case l.Off:
		b.WriteString("Log deposu bağlı değil; loglara bakılmadı.\n")
	case l.Err != nil:
		fmt.Fprintf(&b, "Loglar okunamadı (%v); loglarda olup olmadığı bilinmiyor.\n", l.Err)
	case l.Total == 0 && l.Partial != "":
		b.WriteString("Log araması tamamlanamadı (log deposu kısmi yanıt verdi); okunan kısımda çıkmadı, loglarda olup olmadığı bilinmiyor. Yok deme.\n")
	case l.Total == 0:
		b.WriteString("Loglarda geçmiyor.\n")
	default:
		cut := len(l.Services) >= errCodeCHGroups && l.Other == 0 || l.Partial != ""
		b.WriteString("Loglarda: ")
		if cut {
			b.WriteString("en az ")
		}
		fmt.Fprintf(&b, "%s log satırı", fmtCountTR(uint64(l.Total)))
		if l.Other > 0 || cut {
			fmt.Fprintf(&b, ", en az %d servis", len(l.Services))
		} else {
			fmt.Fprintf(&b, ", %d servis", len(l.Services))
		}
		approx := ""
		if !l.Exact {
			approx = "yaklaşık "
		}
		fmt.Fprintf(&b, "; %silk %s, son %s.\nServis başına log: %s", approx, excISO(l.First), excISO(l.Last), errCodeNames(l.Services))
		if l.Other > 0 {
			fmt.Fprintf(&b, ", diğer servisler %s", fmtCountTR(uint64(l.Other)))
		}
		b.WriteString(".\n")
		if l.Partial != "" {
			b.WriteString("Log araması tamamlanamadı (log deposu kısmi yanıt verdi): sayılar alt sınırdır, daha eski satır ya da başka servis olabilir.\n")
		}
		if time.Unix(0, l.First).Sub(from) < to.Sub(from)/errSearchEdgeFrac {
			b.WriteString("İlk satır pencerenin başında: daha eskiden başlamış olabilir.\n")
		}
	}
	switch {
	case spErr != nil:
		fmt.Fprintf(&b, "Hatalı span'ler okunamadı (%v).\n", spErr)
	case sp.Total == 0:
		b.WriteString("Hatalı span'lerde geçmiyor.\n")
	default:
		per, _ := errSearchTop(sp.Groups, func(g chstore.ErrorMessageGroup) string { return g.Service }, errCodeServices)
		fmt.Fprintf(&b, "Span'lerde: %s hatalı span; ilk %s, son %s. Servis başına span: %s.\n", fmtCountTR(sp.Total), excISO(sp.FirstSeen), excISO(sp.LastSeen), errCodeNames(per))
	}
	if spErr == nil && sp.Clamped {
		fmt.Fprintf(&b, "Span'lerde yalnız %s okundu.\n", win(sp.From, sp.To))
	}
	if l.Total > 0 && sp.Total > 0 {
		b.WriteString("Log ve span sayıları aynı olayı iki kez sayabilir; toplama.\n")
	}
	return strings.TrimSpace(b.String())
}

// errorCodeAsk — SAF: soru özgül kodun nerede / ne zaman / kaç kez olduğunu mu soruyor.
func errorCodeAsk(q string) (string, bool) {
	code := specificErrorCode(q)
	toks := guidedTokens(normalizeGuidedMsg(q))
	if code == "" || hasHowToShape(toks) || tokenHasPrefix(toks, "nasıl", "nedir", "anlam", "demek", "mean", "what", "how", "fix") {
		return "", false
	}
	return code, true
}

func (s *Server) errorCodeCall(ctx context.Context, in subjectPrefetchIn) (mcptools.LFTopErrorsArgs, bool) {
	code, ok := errorCodeAsk(in.Question)
	if !ok {
		return mcptools.LFTopErrorsArgs{}, false
	}
	a := mcptools.LFTopErrorsArgs{Contains: code, RangeS: namedRange(in, errCodeDefaultRangeS)}
	if named := explicitStateServices(in.Question, s.guidedServiceNames(ctx)); len(named) == 1 {
		a.Service = named[0]
	}
	return a, true
}
