package api

// chat_metric_chart_series.go — döngü-önce metric_chart: TEK veri grafiği
// (servis başına bir çizgi), çizilen ölçünün adı ve hesaplanmış sayılar.
//
// Sohbet turu (2027-01): hata oranı sorusuna "HTTP 5xx oranı" başlığıyla
// hatalı span payı çizildi, cevapta hiç sayı yoktu, üç servislik kıyas üç ayrı
// grafik oldu. Metrik deposu olmayan kurulumda klasik demet yalnız çizim
// tarifi veriyordu. Burada seri sunucuda okunur; klasik yol değişmez.

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/mcptools"
)

const (
	lfAnswerChart lfAnswerKind = "metric_chart"
	// mcErrorRate — yalnız döngü-önce ailesi; klasik şablon kataloğunda yoktur.
	mcErrorRate      = "error_rate"
	chartSpanBudget  = 20 * time.Second
	chartSpanMinStep = 300 // ön özet kovası
)

// chartSpanReader — *chstore.Store (testte sahte).
type chartSpanReader interface {
	errRateBucketReader
	QuerySpanMetric(ctx context.Context, f chstore.SpanMetricFilter) ([]chstore.SpanMetricSeries, error)
}

var chartSpanReaderFn = func(s *Server) chartSpanReader {
	if s == nil || s.store == nil {
		return nil
	}
	return s.store
}

// chartSpanMeasure — SAF: span verisinden çizilen ölçünün adı, birimi, toplamı.
func chartSpanMeasure(template string) (title, unit, agg string, ok bool) {
	switch template {
	case mcErrorRate, mcHTTP5xx:
		return "Hatalı span payı (4xx dahil)", "%", "error_rate", true
	case mcHTTPRPS:
		return "Span hızı (span/sn)", "", "rate", true
	case mcHTTPP99:
		return "Span süresi p99", "ms", "p99", true
	case mcHTTPP95:
		return "Span süresi p95", "ms", "p95", true
	}
	return "", "", "", false
}

// chartSpanStep — SAF: 5 dk'nın katı, en çok metricChartMaxPoints nokta.
func chartSpanStep(rangeS int64) int64 {
	step := (rangeS + metricChartMaxPoints - 2) / (metricChartMaxPoints - 1)
	return max((step+chartSpanMinStep-1)/chartSpanMinStep, 1) * chartSpanMinStep
}

// errBucketSeries — SAF: 5 dk kovaları adıma toplar; oran toplamdan, span'siz kova düşer.
func errBucketSeries(bs []chstore.ErrorBucket, stepS int64) [][2]float64 {
	var out [][2]float64
	var t int64
	var spans, errs uint64
	flush := func() {
		if spans > 0 {
			out = append(out, [2]float64{float64(t * 1000), 100 * float64(errs) / float64(spans)})
		}
		spans, errs = 0, 0
	}
	for i, b := range bs {
		if bt := b.T - b.T%stepS; i == 0 || bt != t {
			flush()
			t = bt
		}
		spans, errs = spans+b.Spans, errs+b.Errors
	}
	flush()
	return out
}

// chartStatsLineTR — SAF: bir serinin sayıları, tek satır.
func chartStatsLineTR(s mcptools.EvChartSeries, loc *time.Location) string {
	st, ok := metricChartStats(s.Points)
	if !ok {
		return "- " + s.Name + ": veri noktası yok\n"
	}
	f := func(v float64) string {
		if s.Unit == "ms" {
			return evalLFNum(v) + " ms"
		}
		return fmtMetricChartValue(v, s.Unit)
	}
	return fmt.Sprintf("- %s: en yüksek %s (saat %s), ortalama %s, en düşük %s, son %s\n",
		s.Name, f(st.Max), time.UnixMilli(st.MaxAtMs).In(loc).Format("15:04"), f(st.Avg), f(st.Min), f(st.Last))
}

// chartSpanSeries — bir servisin span serisi; not = okumanın sınırı.
func chartSpanSeries(ctx context.Context, rd chartSpanReader, svc, env, agg, unit string, from, to time.Time, stepS int64) (mcptools.EvChartSeries, string, error) {
	out := mcptools.EvChartSeries{Name: svc, Unit: unit}
	note := ""
	if agg == "error_rate" {
		e := env
		if env != "" && !rd.EnvSummaryCovers(ctx, from) {
			e, note = "", fmt.Sprintf("%q ortamı ayrılamadı, sayılar bütün ortamların", env)
		}
		bs, err := rd.ServiceErrorBuckets5m(ctx, svc, e, from, to)
		if err != nil {
			return out, "", err
		}
		out.Points = errBucketSeries(bs, stepS)
		if r := bucketsRED(bs); r.Spans > 0 {
			note = strings.TrimPrefix(note+"; ", "; ") + fmt.Sprintf("%s pencere toplamı %%%s (%s span)", svc, evalLFNum(r.ErrorRate), fmtCountTR(r.Spans))
		}
		return out, note, nil
	}
	f := chstore.SpanMetricFilter{Filters: []chstore.FilterExpr{{Key: "service.name", Op: "=", Values: []string{svc}}},
		Aggregation: agg, From: from, To: to, StepSeconds: int(stepS)}
	if agg != "rate" {
		f.Field = "duration_ms"
	}
	if env != "" {
		f.Filters = append(f.Filters, chstore.FilterExpr{Key: "deployment.environment", Op: "=", Values: []string{env}})
	}
	raw, err := rd.QuerySpanMetric(ctx, f)
	if err != nil {
		return out, "", err
	}
	if ss, _ := metricChartSeries(raw, unit, svc); len(ss) > 0 {
		out.Points = ss[0].Points
	}
	return out, "", nil
}

// lfMetricChart — metric_chart (yapıştırılan PromQL hariç).
func (s *Server) lfMetricChart(ctx context.Context, cp *lfRecorder, route *guidedRoute, services []string, from, to time.Time, rangeS int64) (bool, error) {
	loc := viewerLocFrom(ctx)
	if loc == nil {
		loc = time.UTC
	}
	_, isVM := s.metricChartReaderFor()
	title, unit, agg, fromSpans := chartSpanMeasure(route.ChartTemplate)
	rd := chartSpanReaderFn(s)
	if !fromSpans || rd == nil || len(services) == 0 || (isVM && route.ChartTemplate != mcErrorRate) {
		return s.lfMetricChartStore(ctx, cp, route, services, from, to, rangeS, loc)
	}
	ctx, cancel := context.WithTimeout(ctx, chartSpanBudget)
	defer cancel()
	step := chartSpanStep(rangeS)
	n := emitGuidedStep(cp.emit, "metric_chart", fmt.Sprintf(`{"metric":%s,"services":%s,"range_s":%d}`, jsonStr(route.ChartTemplate), jsonStr(strings.Join(services, ", ")), rangeS))
	var series []mcptools.EvChartSeries
	var notes []string
	if route.ChartTemplate == mcHTTP5xx {
		notes = append(notes, "HTTP 5xx oranı ölçülemiyor (HTTP metriği yok); yerine hatalı span payı çizildi: her tür hatayı sayar, 5xx değildir")
	}
	for _, svc := range services {
		one, note, err := chartSpanSeries(ctx, rd, svc, route.Env, agg, unit, from, to, step)
		switch {
		case err != nil:
			notes = append(notes, svc+": okunamadı ("+err.Error()+"); veri yok demek değildir")
			continue
		case len(one.Points) == 0:
			notes = append(notes, svc+": bu pencerede veri yok")
			continue
		}
		if note != "" {
			notes = append(notes, note)
		}
		series = append(series, one)
	}
	if route.ChartGroupBy != "" {
		notes = append(notes, "kırılım ("+route.ChartGroupBy+") bu ölçüde yok; servis toplamı çizildi")
	}
	s.emitLFChart(ctx, cp, n, title, services, series, notes, from, to, rangeS, loc)
	cp.text += "\n" + chartSpanSourceTR
	return true, nil
}

// chartSpanSourceTR — kaynak yazılmayınca "emin misin" sorusunda model aynı
// span sayısını "VictoriaMetrics doğruluyor" diye ikinci kanıt sayıyordu.
const chartSpanSourceTR = "Kaynak: trace span'leri; metrik deposu okunmadı. Öteki araçların span sayılarıyla AYNI kaynaktır, onları bağımsız doğrulamaz. Kullanıcı doğrulama istemediyse kaynağı yazma."

// emitLFChart — tek grafik + modelin okuduğu sayılar.
func (s *Server) emitLFChart(ctx context.Context, cp *lfRecorder, step int, title string, services []string, series []mcptools.EvChartSeries, notes []string, from, to time.Time, rangeS int64, loc *time.Location) {
	var b strings.Builder
	fmt.Fprintf(&b, "%s, son %s: %s.\n", title, fmtAgoTR(rangeS), strings.Join(services, ", "))
	var chart *mcptools.EvChartPayload
	if len(series) > 0 {
		claimErrRateChart(ctx) // aynı cevaba ikinci hata oranı grafiği eklenmez
		b.WriteString("Grafik cevabın altında çizildi (grafik yazma, kaynağını anlatma). Sayılar:\n")
		for i, one := range series {
			if i == metricChartStatsMaxLines {
				fmt.Fprintf(&b, "(+%d çizgi daha)\n", len(series)-i)
				break
			}
			b.WriteString(chartStatsLineTR(one, loc))
		}
		head := title
		if len(services) == 1 {
			head = services[0] + " · " + title
		}
		href := ""
		if len(services) > 0 {
			href = linkWindowBetween(from, to).apply("/service?name=" + url.QueryEscape(services[0]))
			cp.links = append(cp.links, guidedAnswerLink{Label: services[0], Href: href})
		}
		chart = &mcptools.EvChartPayload{Title: head, DeepLink: href, Window: mcptools.EvBlockWindow{FromNs: from.UnixNano(), ToNs: to.UnixNano()}, Series: series}
	} else {
		b.WriteString("Grafik çizilmedi.\n")
	}
	for _, nt := range notes {
		b.WriteString("Not: " + nt + ".\n")
	}
	cp.text = strings.TrimSpace(b.String())
	nSeries := len(series)
	emitGuidedEvidenceResult(cp.emit, step, "metric_chart", cp.text, mcptools.ChatEvidence{Tool: "metric_chart",
		Window: mcptools.EvidenceWindow{FromMs: from.UnixMilli(), ToMs: to.UnixMilli()}, Series: &nSeries}, chart)
}

// lfMetricChartStore — metrik deposundan: tek servis bugünkü demet, çok
// servis aynı demetin serileri tek grafikte.
func (s *Server) lfMetricChartStore(ctx context.Context, cp *lfRecorder, route *guidedRoute, services []string, from, to time.Time, rangeS int64, loc *time.Location) (bool, error) {
	if len(services) < 2 {
		text, _, err := s.guidedMetricChartBundle(ctx, cp.emit, route, from, to, rangeS, loc)
		if err != nil {
			return false, err
		}
		cp.text, cp.links = chartTextForModel(text), guidedAnswerLinks(*route, linkWindowBetween(from, to))
		return true, nil
	}
	t, _ := metricChartTemplateByID(route.ChartTemplate)
	n := emitGuidedStep(cp.emit, "metric_chart", fmt.Sprintf(`{"metric":%s,"services":%s,"range_s":%d}`, jsonStr(route.ChartTemplate), jsonStr(strings.Join(services, ", ")), rangeS))
	var series []mcptools.EvChartSeries
	var notes []string
	for _, svc := range services {
		r, sub := *route, &lfRecorder{}
		r.Service = svc
		text, _, err := s.guidedMetricChartBundle(ctx, sub.emit, &r, from, to, rangeS, loc)
		if err != nil {
			notes = append(notes, svc+": okunamadı ("+err.Error()+")")
			continue
		}
		before := len(series)
		for _, e := range sub.events {
			b, ok := e.payload.(mcptools.EvidenceBlock)
			if !ok {
				continue
			}
			p, ok := b.Payload.(mcptools.EvChartPayload)
			if !ok {
				continue
			}
			for _, one := range p.Series {
				if len(series) >= metricChartMaxSeries {
					break
				}
				if one.Name != svc {
					one.Name = svc + " · " + one.Name
				}
				series = append(series, one)
			}
		}
		if len(series) == before {
			notes = append(notes, svc+": "+strings.Join(strings.Fields(chartTextForModel(text)), " "))
		}
	}
	s.emitLFChart(ctx, cp, n, t.Title, services, series, notes, from, to, rangeS, loc)
	return true, nil
}

// chartTextForModel — SAF: grafiğin kaynağını anlatan satırlar modele gitmez
// (kanıt çipinde durur); cevaba sızıyordu.
func chartTextForModel(text string) string {
	if !strings.Contains(text, "GRAFİK ÖZETİ") {
		return text // çizilemedi: nedeni söylenir
	}
	var out []string
	for _, l := range strings.Split(text, "\n") {
		if strings.HasPrefix(l, "Kaynak: ") || strings.HasPrefix(l, "PromQL: ") {
			continue
		}
		out = append(out, l)
	}
	return strings.Join(out, "\n")
}

// chartAskArgs — SAF: "X (ve Y) … grafiği": servisler soruda tam adıyla.
func chartAskArgs(q string, services []string, rangeS int) (mcptools.LFMetricChartArgs, bool) {
	toks := guidedTokens(normalizeGuidedMsg(q))
	named := explicitStateServices(q, services)
	if len(named) == 0 || !hasChartVerb(toks) || hasWhySignal(toks) || hasHowToShape(toks) || strings.ContainsAny(q, "{[") {
		return mcptools.LFMetricChartArgs{}, false
	}
	metric := pickMetricChartTemplateID(toks)
	if metric == "" && tokenHasPrefix(toks, "failure", "başarısız") {
		metric = mcErrorRate
	}
	if metric == mcHTTP5xx && !tokenHasPrefix(toks, "5xx") {
		metric = mcErrorRate
	}
	if metric == "" {
		return mcptools.LFMetricChartArgs{}, false
	}
	return mcptools.LFMetricChartArgs{Service: named[0], Others: named[1:], Metric: metric, GroupBy: metricChartGroupBy(toks), RangeS: rangeS}, true
}
