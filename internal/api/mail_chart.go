package api

// mail_chart.go — Problem e-postasındaki grafiğin serisi (çizim:
// notify/mail_chart.go). Yeni sorgu yazılmaz; Problem sayfasının grafikleriyle
// aynı okuyucular ve aynı kaynak seçimi kullanılır:
//
//   - ML Problem'i: bağlı olayın kaydındaki seri (ProblemEvents, sayfanın ilk
//     grafiği). Kayıt sorunun sonuna yetişmiyorsa alttaki canlı okumalar.
//   - hata oranı: istek sayısı ve hata oranı TEK okumadan (değerlendiricinin VM
//     sayacı, yoksa giriş span'leri), başarılı / hatalı istek olarak.
//   - süre ve öteki kural ölçüleri: kural grafiğinin serisi (alertSeriesWithSource).
//   - veritabanı: veritabanı sayfasının trendi · disk: dedektörün ölçüsü (VM).
//
// Seri sorunun başını ya da sonunu kapsamıyorsa ok=false: yarım grafik yanıltır.

import (
	"context"
	"math"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/ml"
	"github.com/cilcenk/coremetry/internal/notify"
)

const (
	mailChartFineMax = 3 * time.Hour    // bu pencereye kadar dakikalık adım
	mailChartLate    = 11 * time.Minute // serinin sonu bundan eskiyse grafik yok
	mailChartWindow  = 300              // dedektör satırında kayan pencere (sn)
)

type mailChartStore interface {
	alertRuleSeriesStore
	ProblemEvents(ctx context.Context, p chstore.Problem) ([]chstore.MLEvent, error)
	QuerySpanMetricMulti(ctx context.Context, f chstore.SpanMetricBatchFilter) (map[string][]chstore.SpanMetricSeries, int, error)
	DBDetailTrendGrain(ctx context.Context, from, to time.Time) chstore.DBTrendGrain
	GetDBDetailTrend(ctx context.Context, g chstore.DBTrendGrain, system, instance, dbName string, from, to time.Time) (*chstore.DBDetailTrend, error)
}

type mailDiskReader func(ctx context.Context, host, drive string, from, to time.Time, stepSec int) ([]chstore.SpanMetricPoint, error)

// ProblemMailChart — notify.MailChartReader.
func (s *Server) ProblemMailChart(ctx context.Context, p chstore.Problem, from, to time.Time) (notify.MailChart, bool) {
	var disk mailDiskReader
	if s.vmetrics != nil && s.vmetrics.Configured() {
		disk = s.vmetrics.HostDiskSeries
	}
	return problemMailChart(ctx, s.store, disk, p, from, to, time.Now())
}

var mailDiskIDRe = regexp.MustCompile(`^` + chstore.RuleHostDisk + `:(.+):([A-Za-z]:.*)$`)

func problemMailChart(ctx context.Context, st mailChartStore, disk mailDiskReader, p chstore.Problem, from, to, now time.Time) (notify.MailChart, bool) {
	std := chstore.StandardizeProblem(p, chstore.StdFacts{Now: now})
	step := 60
	if to.Sub(from) > mailChartFineMax {
		step = 300
	}
	var c notify.MailChart
	ok := false
	switch {
	case std.Kind == "db_health":
		c, ok = mailDBChart(ctx, st, p, from, to)
	case std.Kind == "runtime.host_disk":
		if m := mailDiskIDRe.FindStringSubmatch(p.ID); m != nil && disk != nil {
			if pts, err := disk(ctx, m[1], m[2], from, to, step); err == nil {
				c, ok = mailGrid(pts, int64(step)), true
				c.Label, c.Unit, c.Ref, c.RefLabel = "Doluluk", notify.MailUnitPercent, p.Threshold, "sınır"
			}
		}
	case p.Service == "" || p.Kind != "" && p.Kind != chstore.ProblemKindService:
	default:
		if strings.HasPrefix(p.RuleID, chstore.PromotedAnomalyRulePrefix) {
			c, ok = mailEventChart(ctx, st, std, p, from, to)
		}
		if !ok && std.Lag == nil {
			c, ok = mailSignalChart(ctx, st, std, p, from, to, now, step)
		}
	}
	return c, ok && mailChartCovers(c, p, from, to)
}

// mailChartCovers — SAF: seri sorunun başını ve pencerenin sonunu görüyor mu.
func mailChartCovers(c notify.MailChart, p chstore.Problem, from, to time.Time) bool {
	vs := c.Line
	if len(c.OK) > 0 {
		vs = c.OK
	}
	first, last := int64(-1), int64(-1)
	for i, v := range vs {
		if !math.IsNaN(v) {
			if t := c.T0 + int64(i)*c.Step; first < 0 {
				first, last = t, t
			} else {
				last = t
			}
		}
	}
	return first >= 0 && first <= max(p.StartedAt/1e9, from.Unix())+2*c.Step && last+c.Step >= to.Add(-mailChartLate).Unix()
}

// mailGrid — SAF: nokta listesi → eşit adımlı ızgara; eksik adım NaN.
func mailGrid(pts []chstore.SpanMetricPoint, step int64) notify.MailChart {
	c := notify.MailChart{Step: step}
	if len(pts) == 0 {
		return c
	}
	c.T0 = pts[0].Time / 1e9
	for _, p := range pts {
		i := int((p.Time/1e9 - c.T0 + step/2) / step)
		if i < 0 || i > 2000 {
			continue
		}
		for len(c.Line) <= i {
			c.Line = append(c.Line, math.NaN())
		}
		if !math.IsInf(p.Value, 0) {
			c.Line[i] = p.Value
		}
	}
	return c
}

// mailSplit — SAF: aynı ızgarada toplam ve hata yüzdesi → başarılı / hatalı.
// Toplamı olmayan dakika boşluktur, sıfır değil.
func mailSplit(t0, step int64, total, errPct []float64) notify.MailChart {
	c := notify.MailChart{T0: t0, Step: step, Label: "istek", Unit: notify.MailUnitCount, OK: make([]float64, len(total)), Failed: make([]float64, len(total))}
	for i, n := range total {
		c.OK[i], c.Failed[i] = math.NaN(), math.NaN()
		if i < len(errPct) && n > 0 && !math.IsInf(n, 0) && !math.IsNaN(errPct[i]) {
			bad := n * min(max(errPct[i], 0), 100) / 100
			c.OK[i], c.Failed[i] = n-bad, bad
		}
	}
	return c
}

func mailDBChart(ctx context.Context, st mailChartStore, p chstore.Problem, from, to time.Time) (notify.MailChart, bool) {
	sys, inst, db, ok := chstore.ParseDBHealthRuleID(p.RuleID)
	if !ok {
		return notify.MailChart{}, false
	}
	g := st.DBDetailTrendGrain(ctx, from, to)
	if g.BucketSec < 60 { // 10 sn'lik kovalar mailde gürültüdür ve "dakikada" yazılır
		g = chstore.DBTrendGrain{Table: "db_summary_1m", BucketSec: 60}
	}
	tr, err := st.GetDBDetailTrend(ctx, g, sys, inst, db, from, to)
	if err != nil || tr == nil {
		return notify.MailChart{}, false
	}
	var n, e, p99 []chstore.SpanMetricPoint
	for _, x := range tr.Points {
		if x.T+int64(tr.BucketSec)*1e9 > to.UnixNano() {
			continue // dolmakta olan kova
		}
		n = append(n, chstore.SpanMetricPoint{Time: x.T, Value: x.Rps * 60})
		e = append(e, chstore.SpanMetricPoint{Time: x.T, Value: x.ErrorRate})
		p99 = append(p99, chstore.SpanMetricPoint{Time: x.T, Value: x.P99Ms})
	}
	step := int64(tr.BucketSec)
	if p.Metric == chstore.DBHealthMetricP99Ms {
		c := mailGrid(p99, step)
		c.Label, c.Unit, c.Ref, c.RefLabel = "Yanıt süresi", notify.MailUnitMs, p.Threshold, "sınır"
		return c, true
	}
	total := mailGrid(n, step)
	c := mailSplit(total.T0, step, total.Line, mailGrid(e, step).Line)
	c.Label = "çağrı"
	return c, true
}

// mailEventChart — bağlı ML olayının kaydındaki seri: pencereyi gören en yeni
// olay. Kayıt ölçülmeyen dakikayı önceki değerle doldurur (ml.lagGrid); hacim
// sütunu olan kayıtta çağrısız dakika yeniden boşluk yapılır.
func mailEventChart(ctx context.Context, st mailChartStore, std chstore.ProblemStandard, p chstore.Problem, from, to time.Time) (notify.MailChart, bool) {
	evs, err := st.ProblemEvents(ctx, p)
	if err != nil {
		return notify.MailChart{}, false
	}
	isErr := p.Metric == "error_rate"
	for i := len(evs) - 1; i >= 0; i-- { // en yeni önce
		ev := evs[i]
		if std.Lag == nil && isErr {
			if rv := ml.RequestsRecordView(&ev); rv != nil {
				sn := rv.Snapshot
				n := len(sn.V)
				if rv.EndedAt == 0 && rv.Requests != nil && rv.Requests.Minute > 0 { // dolmamış dakikalar çizilmez (sayfayla aynı)
					for n > 1 && sn.T0+int64(n-1)*int64(sn.StepSec) > rv.Requests.Minute {
						n--
					}
				}
				if c := mailSplit(sn.T0, int64(sn.StepSec), sn.N[:n], sn.V[:n]); mailChartCovers(c, p, from, to) {
					return c, true
				}
				continue
			}
		}
		rv := ml.CardRecordView(&ev, ml.CardInput{})
		if rv == nil || len(rv.Snapshot.V) == 0 || rv.Snapshot.StepSec == 0 {
			continue
		}
		c := notify.MailChart{T0: rv.Snapshot.T0, Step: int64(rv.Snapshot.StepSec), Line: mailCounted(rv.Snapshot.V, rv.Snapshot.N), Ref: rv.Baseline.Expected, RefLabel: "normal"}
		switch topic, lag := ml.LagEventTopic(ev); {
		case std.Lag != nil:
			if !lag || topic != std.Lag.Topic || rv.Series.Unit != "records" {
				continue
			}
			c.Label, c.Unit = "Bekleyen mesaj", notify.MailUnitCount
		case rv.Series.Unit == "ms" && (p.Metric == rv.Series.Aggregation+"_ms" || !chstore.IsMLSvcProblem(p.RuleID) && strings.HasSuffix(p.Metric, "_ms")):
			c.Label, c.Unit = "Yanıt süresi", notify.MailUnitMs
		case rv.Series.Unit == "percent" && isErr && strings.HasSuffix(ev.Detector, "error_rate"):
			c.Label, c.Unit = "Hata oranı", notify.MailUnitPercent
		default:
			continue
		}
		if mailChartCovers(c, p, from, to) {
			return c, true
		}
	}
	return notify.MailChart{}, false
}

// mailCounted — SAF: hacim sütunu varsa çağrısız dakikalar NaN.
func mailCounted(v, n []float64) []float64 {
	out := slices.Clone(v)
	if len(n) != len(v) {
		return out
	}
	for i := range out {
		if n[i] <= 0 {
			out[i] = math.NaN()
		}
	}
	return out
}

// mailSignalChart — canlı okuma: kuralın ya da dedektörün servis ölçüsü.
func mailSignalChart(ctx context.Context, st mailChartStore, std chstore.ProblemStandard, p chstore.Problem, from, to, now time.Time, step int) (notify.MailChart, bool) {
	win, minSamples, synthetic := mailChartWindow, 0, false
	ref, refLabel := 0.0, ""
	switch {
	case strings.HasPrefix(std.Kind, "rule."):
		rule, err := st.GetAlertRule(ctx, p.RuleID)
		if err != nil || alertRuleSeriesUnsupported(rule) != "" {
			return notify.MailChart{}, false
		}
		win, minSamples = int(rule.WindowSec), int(rule.MinSamples)
		ref, refLabel = p.Threshold, "sınır"
	case strings.HasPrefix(std.Kind, "svc_slowdown"):
		rule := alertRuleSeriesSynthetic(p.RuleID, p.Metric, st.AnomalySensitivity().ServiceSlowdown.MinP99Ms)
		if rule == nil {
			return notify.MailChart{}, false
		}
		synthetic, win = true, int(rule.WindowSec)
		ref, refLabel = rule.Threshold, "sınır" // kural grafiğinin çizgisi; Problem'in eşiği bir operasyonun tabanıdır
	case strings.HasPrefix(std.Kind, "anomaly."), chstore.IsMLSvcProblem(p.RuleID):
		ref, refLabel = p.Threshold, "normal"
	case chstore.IsEngineProblem(p.RuleID): // eşik bazen olağan değer bazen sınır: çizgi yok
	default:
		return notify.MailChart{}, false
	}
	if p.Metric == "error_rate" {
		return mailRequestsChart(ctx, st, p.Service, win, from, to, step)
	}
	c := notify.MailChart{Ref: ref, RefLabel: refLabel}
	switch {
	case strings.HasSuffix(p.Metric, "_ms"):
		c.Label, c.Unit = "Yanıt süresi", notify.MailUnitMs
	case p.Metric == "request_rate":
		c.Label, c.Unit = "Saniyedeki istek", notify.MailUnitRate
	case strings.HasSuffix(p.Metric, "error_rate"):
		c.Label, c.Unit = "Hata oranı", notify.MailUnitPercent
	case p.Metric == "error_count":
		c.Label, c.Unit = "Hata sayısı", notify.MailUnitCount
	default:
		return notify.MailChart{}, false
	}
	spec, err := chstore.AlertMetricSeriesSpec(p.Metric, win)
	if err != nil {
		return notify.MailChart{}, false
	}
	f, t, ok := snapAlertRuleSeriesWindow(from, to, now, spec)
	if !ok {
		return notify.MailChart{}, false
	}
	// Adım yalnız VM okumasını ilgilendirir (span dizisi spec'in adımıyla gelir):
	// VM dakikalık çizilir, kısa Problem birkaç noktaya inmesin.
	pts, src, err := alertSeriesWithSource(ctx, st, chstore.AlertMetricSeriesQuery{Metric: p.Metric, Service: p.Service, WindowSec: win, From: f, To: t, Now: now},
		min(step, spec.StepSec), synthetic, minSamples)
	if err != nil {
		return notify.MailChart{}, false
	}
	var xs []chstore.SpanMetricPoint
	for _, x := range pts {
		if x.V != nil {
			xs = append(xs, chstore.SpanMetricPoint{Time: x.T, Value: *x.V})
		}
	}
	if src.VM {
		spec.StepSec = min(step, spec.StepSec)
	}
	g := mailGrid(xs, int64(spec.StepSec))
	c.T0, c.Step, c.Line = g.T0, g.Step, g.Line
	return c, true
}

// mailRequestsChart — dakikada başarılı / hatalı istek. İki sayı da aynı
// okumadan gelir: VM sayacı (pencere ortalaması) ya da giriş span'leri.
func mailRequestsChart(ctx context.Context, st mailChartStore, service string, win int, from, to time.Time, step int) (notify.MailChart, bool) {
	if pts, _, used := alertVMReaderPtr.Load().Series(ctx, service, "error_rate", win, from, to, step); used {
		total, pct := make([]float64, len(pts)), make([]float64, len(pts))
		for i, x := range pts {
			pct[i] = math.NaN()
			if x.N != nil && x.V != nil {
				total[i], pct[i] = *x.N*60/float64(win), *x.V
			}
		}
		if len(pts) == 0 {
			return notify.MailChart{}, false
		}
		return mailSplit(pts[0].T/1e9, int64(step), total, pct), true
	}
	m, got, err := st.QuerySpanMetricMulti(ctx, chstore.SpanMetricBatchFilter{
		Filters: []chstore.FilterExpr{{Key: "service.name", Op: "=", Values: []string{service}}, {Key: "kind", Op: "IN", Values: []string{"server", "consumer"}}},
		From:    from, To: to, StepSeconds: step,
		Aggs: []chstore.SpanMetricAggSpec{{Name: "rate", Aggregation: "rate"}, {Name: "error_rate", Aggregation: "error_rate"}},
	})
	if err != nil || len(m["rate"]) != 1 || len(m["error_rate"]) != 1 || got <= 0 {
		return notify.MailChart{}, false
	}
	var n []chstore.SpanMetricPoint
	for _, x := range m["rate"][0].Points {
		if x.Time+int64(got)*1e9 <= to.UnixNano() {
			n = append(n, chstore.SpanMetricPoint{Time: x.Time, Value: x.Value * 60})
		}
	}
	total := mailGrid(n, int64(got))
	pct := make([]float64, len(total.Line))
	for i := range pct {
		pct[i] = math.NaN()
	}
	for _, x := range m["error_rate"][0].Points {
		if i := int((x.Time/1e9 - total.T0) / int64(got)); i >= 0 && i < len(pct) && x.Time/1e9 >= total.T0 {
			pct[i] = x.Value
		}
	}
	return mailSplit(total.T0, int64(got), total.Line, pct), true
}
