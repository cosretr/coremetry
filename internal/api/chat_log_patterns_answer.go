package api

// chat_log_patterns_answer.go — top_errors breakdown=log_patterns: bir
// servisin EN SIK log desenleri (sayı, pay, ilk / son, önceki eşit pencere).
//
// Sohbet turu (2027-01): "loglarını analiz et" log_patterns aracına gitti; o
// yalnız yeni / artan deseni verir ve 30 dakikada tavanlıdır. 28 satırlık yeni
// desen, 66 ve 59 satırlık olağan desenlerin önüne geçti, istenen 1 saat
// okunmadı. Burada istenen pencere okunur, sıra sayıyladır. Okuma /logs desen
// paneliyle aynı örnekleme (en çok 2.000 satır, 500'lük sayfa); önceki pencere
// yalnız örnek tavanı dolmadıysa okunur.

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/logstore"
	"github.com/cilcenk/coremetry/internal/mcptools"
)

const (
	lfAnswerLogPatterns   lfAnswerKind = "log_patterns"
	logPatternsViewName                = "log_patterns"
	logPatternsBudget                  = 20 * time.Second
	logPatternsBaseBudget              = 8 * time.Second
	logPatternsSample                  = 2000
	logPatternsShown                   = 8
	logPatternsMaxBytes                = 2400
	logPatternsErrorFloor              = 17 // OTel ERROR
)

// logPatternsView — render girdisi.
type logPatternsView struct {
	Service   string
	From, To  time.Time
	Res       *logstore.PatternsResult
	HasBase   bool
	BaseErr   error
	AllLevels bool // hata düzeyinde satır yoktu; bütün düzeyler okundu
}

func (s *Server) lfLogPatterns(ctx context.Context, cp *lfRecorder, service string, from, to time.Time) (bool, error) {
	if s.logs == nil {
		return false, fmt.Errorf("log deposu yapılandırılmamış")
	}
	ctx, cancel := context.WithTimeout(ctx, logPatternsBudget)
	defer cancel()
	n := emitGuidedStep(cp.emit, "log_patterns", fmt.Sprintf(`{"service":%s}`, jsonStr(service)))
	f := logstore.Filter{Service: service, From: from, To: to, SeverityMin: logPatternsErrorFloor, SeverityByBand: true}
	v := logPatternsView{Service: service, From: from, To: to}
	res, err := logstore.GroupBySignatureN(ctx, s.logs, f, 50, logPatternsSample)
	if err == nil && res.Sampled == 0 {
		f.SeverityMin, f.SeverityByBand = 0, false
		if res, err = logstore.GroupBySignatureN(ctx, s.logs, f, 50, logPatternsSample); err == nil {
			v.AllLevels = res.Sampled > 0
		}
	}
	if err != nil {
		emitGuidedStepResult(cp.emit, n, "log_patterns", "", err)
		cp.text = fmt.Sprintf("%s logları okunamadı: %v. Bu, log ya da hata olmadığı anlamına gelmez.", service, err)
		return true, nil
	}
	if res.Sampled > 0 && res.Sampled < res.Cap {
		bctx, bcancel := context.WithTimeout(ctx, logPatternsBaseBudget)
		b := f
		b.From, b.To = from.Add(-to.Sub(from)), from
		base, berr := logstore.GroupBySignatureN(bctx, s.logs, b, 50, logPatternsSample)
		bcancel()
		switch {
		case berr != nil:
			v.BaseErr = berr
		case base.Sampled < base.Cap: // tavan dolduysa önceki sayı kıyaslanamaz
			logstore.JoinPatternBaseline(res, base)
			v.HasBase = true
		}
	}
	v.Res = res
	cp.text = renderFrequentPatternsTR(v)
	emitGuidedStepResult(cp.emit, n, "log_patterns", cp.text, nil)
	return true, nil
}

// renderFrequentPatternsTR — SAF: sıra sayıya göre azalan; sığmazsa sondan düşer.
func renderFrequentPatternsTR(v logPatternsView) string {
	out := logPatternsText(v, logPatternsShown)
	for n := logPatternsShown - 1; len(out) > logPatternsMaxBytes && n > 0; n-- {
		out = logPatternsText(v, n)
	}
	return out
}

func logPatternsText(v logPatternsView, shown int) string {
	var b strings.Builder
	r := v.Res
	fmt.Fprintf(&b, "%s logları, son %s", v.Service, fmtAgoTR(int64(v.To.Sub(v.From).Seconds())))
	if r == nil || r.Sampled == 0 {
		b.WriteString(": bu pencerede hata seviyesinde log satırı yok, başka düzeyde de yok.")
		return b.String()
	}
	kind := "hata logu"
	if v.AllLevels {
		kind = "log satırı"
		b.WriteString(" (hata seviyesinde log yok; bütün düzeyler okundu)")
	}
	if r.Sampled >= r.Cap {
		fmt.Fprintf(&b, ": satır çok olduğu için en yeni %s %s okundu (%s ile %s arası); sayılar ve paylar bu satırlarındır", fmtCountTR(uint64(r.Sampled)), kind, excISO(r.CoveredFromNs), excISO(r.CoveredToNs))
	} else {
		fmt.Fprintf(&b, ": %s %s", fmtCountTR(uint64(r.Sampled)), kind)
	}
	fmt.Fprintf(&b, ", %d desen. En sık görülenler, çoktan aza:\n", r.Distinct)
	gs := append([]logstore.SignatureGroup(nil), r.Groups...)
	sort.SliceStable(gs, func(i, j int) bool { return gs[i].Count > gs[j].Count })
	for i, g := range gs {
		if i == shown {
			break
		}
		text := g.Sample
		if text == "" {
			text = g.Template
		}
		fmt.Fprintf(&b, "%d. %q %s kez (%%%s); ilk %s, son %s", i+1, truncateRunes(strings.Join(strings.Fields(text), " "), 120),
			fmtCountTR(uint64(g.Count)), evalLFNum(100*float64(g.Count)/float64(r.Sampled)), excISO(g.FirstSeen), excISO(g.LastSeen))
		if v.HasBase {
			if g.PrevCount > 0 {
				fmt.Fprintf(&b, "; önceki eşit süre %s", fmtCountTR(uint64(g.PrevCount)))
			} else {
				b.WriteString("; önceki eşit sürede yok")
			}
		}
		b.WriteString("\n")
	}
	if v.BaseErr != nil {
		b.WriteString("Önceki eşit süre okunamadı; artış ya da yenilik için hüküm verme.\n")
	}
	if r.Partial {
		b.WriteString("Log deposu kısmi yanıt verdi; sayılar eksik olabilir.\n")
	}
	return strings.TrimSpace(b.String())
}

// logAnalysisAsk — SAF: tek servisin loglarını bütün olarak inceleme isteği.
func logAnalysisAsk(q string, services []string) string {
	toks := guidedTokens(normalizeGuidedMsg(q))
	if !hasLogSignal(toks) || !tokenHasPrefix(toks, "analiz", "analy", "incele", "desen", "pattern", "kalıp") || hasHowToShape(toks) {
		return ""
	}
	if named := explicitStateServices(q, services); len(named) == 1 {
		return named[0]
	}
	return ""
}

func (s *Server) logPatternsCall(ctx context.Context, in subjectPrefetchIn) (mcptools.LFTopErrorsArgs, bool) {
	svc := logAnalysisAsk(in.Question, s.guidedServiceNames(ctx))
	return mcptools.LFTopErrorsArgs{Service: svc, Breakdown: logPatternsViewName, RangeS: namedRange(in, subjectPrefetchDefault)}, svc != ""
}
