package evaluator

// rule_series.go — alarm kuralının ölçtüğü değer zaman içinde, tek yerden: canlı
// değerlendirme (koşullu kurallar), "o saatin normali" ve 7 günlük önizleme aynı
// okuyucuyu kullanır. Her nokta kuralın penceresidir.
//
// KAYNAK. Özet tablolar ve VictoriaMetrics. Ham kayıttan yalnız bugün de ham
// okunan ölçüler okunur ve aralığı RuleSeriesMaxSpan ile sınırlıdır: 5 dakikadan
// kısa pencere, http_* / db_* / rpc_* ölçüleri ve süzgeçli trace araması 6 saat,
// log sorgusu 6 saat.

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/anomaly"
	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/logstore"
	"github.com/cilcenk/coremetry/internal/vmetrics"
)

// ruleSeriesStore — okuyucunun ClickHouse yüzü (test dikişi).
type ruleSeriesStore interface {
	AlertMetricSeries(ctx context.Context, q chstore.AlertMetricSeriesQuery) ([]chstore.AlertMetricPoint, error)
	AlertSampleCountSeries(ctx context.Context, q chstore.AlertMetricSeriesQuery) ([]chstore.AlertMetricPoint, error)
	RouteMetricSeries(ctx context.Context, t chstore.RuleTarget, metric string, windowSec, stepSec int, from, to time.Time) ([]chstore.AlertMetricPoint, error)
	StatementMetricSeries(ctx context.Context, t chstore.RuleTarget, metric string, windowSec int, from, to time.Time) ([]chstore.AlertMetricPoint, error)
	TraceRulePoints(ctx context.Context, r chstore.AlertRule, from, to time.Time, lim chstore.TraceRuleLimits) ([]chstore.TraceRulePoint, error)
	IngestBuckets(ctx context.Context, from, to time.Time) (map[int64]bool, error)
}

// RuleReader — VM, AlertVM ve Logs nil olabilir.
type RuleReader struct {
	CH      ruleSeriesStore
	VM      *vmetrics.Service
	AlertVM *anomaly.AlertVMReader
	Logs    logstore.Store
}

// RuleSeries — Source: "span", "vm", "log". Normal ile canlı ölçü aynı kaynaktan
// olmalıdır: örneklenmiş ve örneklenmemiş sayı karşılaştırılmaz.
type RuleSeries struct {
	Points  []RulePoint
	StepSec int
	Source  string
}

var (
	// ErrRuleNoSource — ölçünün kaynağı bu kurulumda yok.
	ErrRuleNoSource = errors.New("the source of this rule is not configured")
	// errRuleUnread — kaynak seçili ama okunamadı.
	errRuleUnread = errors.New("the source could not be read")
)

const (
	rawSeriesSpan    = 6 * time.Hour
	fineSeriesSpan   = 6 * time.Hour // bu aralığa kadar 1 dakikalık adım
	RuleSeriesStep   = 300
	kafkaPointSec    = 60
	logHistogramSec  = 60
	RuleWeek         = 7 * 24 * time.Hour
	ruleNormalRead   = (normalDays + 1) * 24 * time.Hour
	ruleVMMaxSeries  = 1
	ruleVMIngestLag  = 2 * time.Minute // anomaly vmIngestLag ile aynı
	ruleAliveWindow  = 330 * time.Second
	ruleVMAliveSec   = 300
	ruleLogTimeout   = 30 * time.Second
	ruleVMReadBudget = 20 * time.Second
)

// RuleSeriesMaxSpan — SAF: bu ölçü en çok ne kadar geriye okunur.
func RuleSeriesMaxSpan(r chstore.AlertRule) time.Duration {
	m := chstore.MeasuredRule(r)
	switch chstore.RuleBase(r) {
	case chstore.RuleBaseService:
		if sp, err := chstore.AlertMetricSeriesSpec(m.Metric, int(m.WindowSec)); err != nil || sp.RawSpans {
			return rawSeriesSpan
		}
	case chstore.RuleBaseLog:
		return rawSeriesSpan
	case chstore.RuleTargetTraceQuery:
		if !chstore.TraceRuleFromSummary(m) {
			return rawSeriesSpan
		}
	}
	return RuleWeek + ruleNormalRead
}

// Series — (from, to] içindeki pencereler, StepSec aralıkla; from ve to adıma
// hizalıdır. Ölçü olmayan an V nil taşır.
func (rd RuleReader) Series(ctx context.Context, r chstore.AlertRule, from, to time.Time) (RuleSeries, error) {
	step := RuleSeriesStep
	if to.Sub(from) <= fineSeriesSpan {
		step = 60
	}
	return rd.read(ctx, r, from, to, step)
}

// Now — canlı ölçü: aynı okumanın son noktası.
func (rd RuleReader) Now(ctx context.Context, r chstore.AlertRule, now time.Time) (RulePoint, string, error) {
	m := chstore.MeasuredRule(r)
	base := chstore.RuleBase(r)
	if base == chstore.RuleTargetTraceQuery {
		now = chstore.TraceRuleEnd(*m.Target, now)
	}
	to := now.UTC().Truncate(time.Minute)
	from, step := to.Add(-time.Minute), 60
	if five := base == chstore.RuleTargetDBStatement || base == chstore.RuleBaseService && m.WindowSec >= RuleSeriesStep; five {
		// 5 dakikalık özet: dolmakta olan kova da okunur, değerlendiricinin kapsaması.
		from, to, step = now.UTC().Truncate(5*time.Minute), now.UTC().Truncate(5*time.Minute).Add(5*time.Minute), RuleSeriesStep
	}
	s, err := rd.readAt(ctx, r, from, to, step, now)
	if err != nil {
		return RulePoint{}, "", err
	}
	if len(s.Points) == 0 {
		return RulePoint{}, "", errRuleUnread
	}
	return s.Points[len(s.Points)-1], s.Source, nil
}

func (rd RuleReader) read(ctx context.Context, r chstore.AlertRule, from, to time.Time, step int) (RuleSeries, error) {
	return rd.readAt(ctx, r, from, to, step, time.Time{})
}

// readAt — live dolu ise canlı ölçü: servis kuralının VM okuması kova sınırına
// değil o ana hizalanır.
func (rd RuleReader) readAt(ctx context.Context, r chstore.AlertRule, from, to time.Time, step int, live time.Time) (RuleSeries, error) {
	m, base := chstore.MeasuredRule(r), chstore.RuleBase(r)
	window := int(m.WindowSec)
	out := RuleSeries{StepSec: step, Source: "span"}
	var err error
	switch base {
	case chstore.RuleBaseService:
		return rd.service(ctx, r, m, from, to, live)
	case chstore.RuleTargetHTTPRoute:
		var pts []chstore.AlertMetricPoint
		pts, err = rd.CH.RouteMetricSeries(ctx, *m.Target, m.Metric, window, step, from, to)
		out.Points = metricPoints(pts)
	case chstore.RuleTargetDBStatement:
		out.StepSec = RuleSeriesStep
		var pts []chstore.AlertMetricPoint
		pts, err = rd.CH.StatementMetricSeries(ctx, *m.Target, m.Metric, window, from.Truncate(5*time.Minute), to)
		out.Points = metricPoints(pts)
	case chstore.RuleTargetTraceQuery:
		out.StepSec = 60
		var pts []chstore.TraceRulePoint
		silence := chstore.RuleCondition(r) == chstore.RuleWhenNoData
		if silence { // saklanan kayıt var mı: örnekleme ağırlığı istemeyen ölçü yeter
			m.Metric = chstore.TraceMetricErrorCount
		}
		pts, err = rd.CH.TraceRulePoints(ctx, m, from, to, chstore.TraceRulePreviewLimits)
		if out.Points = tracePoints(pts); silence {
			for i := range out.Points {
				out.Points[i].V = out.Points[i].N
			}
		}
	case chstore.RuleTargetKafkaClient:
		out.Source = "vm"
		out.Points, err = rd.kafka(ctx, m, from, to, step)
	case chstore.RuleTargetVMMetric:
		out.Source = "vm"
		out.Points, err = rd.metric(ctx, m, from, to, step)
	case chstore.RuleBaseLog:
		out.Source = "log"
		out.Points, err = rd.logs(ctx, m, from, to, live)
		out.StepSec = logHistogramSec
	default:
		err = fmt.Errorf("unknown rule kind %q", base)
	}
	return out, err
}

func metricPoints(in []chstore.AlertMetricPoint) []RulePoint {
	out := make([]RulePoint, len(in))
	for i, p := range in {
		out[i] = RulePoint{T: p.T, V: p.V, N: p.N}
	}
	return out
}

func tracePoints(in []chstore.TraceRulePoint) []RulePoint {
	out := make([]RulePoint, len(in))
	for i, p := range in {
		n := float64(p.N)
		out[i] = RulePoint{T: p.T, V: p.V, N: &n}
	}
	return out
}

// service — servis ölçüsü değerlendiricinin kaynağından: VictoriaMetrics seçiliyse
// oradan, değilse span özetinden. Sabit sınırlı kural VM okunamayınca span'e düşer
// (canlı değerlendirici de öyle yapar); koşullu kural düşmez, okunamadı sayılır.
func (rd RuleReader) service(ctx context.Context, r, m chstore.AlertRule, from, to, live time.Time) (RuleSeries, error) {
	sp, err := chstore.AlertMetricSeriesSpec(m.Metric, int(m.WindowSec))
	if err != nil {
		return RuleSeries{}, err
	}
	step := time.Duration(sp.StepSec) * time.Second
	from, to = from.Truncate(step), to.Truncate(step)
	out := RuleSeries{StepSec: sp.StepSec, Source: "span"}
	vmFrom, vmTo := from, to
	if !live.IsZero() {
		vmTo = live.Add(-ruleVMIngestLag).Truncate(time.Minute)
		vmFrom = vmTo.Add(-step)
	}
	when := chstore.RuleCondition(r)
	vmPts, src, used := rd.AlertVM.Series(ctx, m.Service, m.Metric, int(m.WindowSec), vmFrom, vmTo, sp.StepSec)
	if !used && when != "" && src.ReadFailed() {
		return out, fmt.Errorf("%w: %s", errRuleUnread, src.Reason)
	}
	if used && when != chstore.RuleWhenNoData {
		out.Points, out.Source = metricPoints(vmPts), "vm"
		return out, nil
	}
	now := live
	if now.IsZero() {
		now = time.Now()
	}
	q := chstore.AlertMetricSeriesQuery{Metric: m.Metric, Service: m.Service, WindowSec: int(m.WindowSec), From: from, To: to, Now: now}
	pts, err := rd.CH.AlertMetricSeries(ctx, q)
	if err != nil {
		return out, err
	}
	if when == chstore.RuleWhenNoData {
		// Servis, iki kaynaktan biri ölçüyorsa susmuş değildir.
		out.Points = anyTraffic(metricPoints(pts), vmPts)
		return out, nil
	}
	if ruleUsesFloor(r) {
		cs, err := rd.CH.AlertSampleCountSeries(ctx, q)
		if err != nil {
			return out, err
		}
		n := make(map[int64]*float64, len(cs))
		for _, c := range cs {
			n[c.T] = c.V
		}
		for i := range pts {
			pts[i].N = n[pts[i].T]
		}
	}
	out.Points = metricPoints(pts)
	return out, nil
}

// anyTraffic — SAF: span noktalarına, aynı ana ya da (canlı okumada tek nokta) ona
// en yakın VM noktasındaki trafiği ekler.
func anyTraffic(pts []RulePoint, vm []chstore.AlertMetricPoint) []RulePoint {
	byT := make(map[int64]float64, len(vm))
	for _, p := range vm {
		if p.N != nil {
			byT[p.T] = *p.N
		}
	}
	for i := range pts {
		n, ok := byT[pts[i].T]
		if !ok && len(vm) == 1 && len(pts) == 1 && vm[0].N != nil {
			n = *vm[0].N
		}
		if n > 0 && (pts[i].V == nil || *pts[i].V <= 0) {
			pts[i].V = &n
		}
	}
	return pts
}

// kafka — kuralın ölçüsü penceredeki dakikaların en kötüsüdür, en az örnek de
// dakika sayar (kafkaTargetValue). Uzun aralıkta dakika yerine adım okunur.
func (rd RuleReader) kafka(ctx context.Context, m chstore.AlertRule, from, to time.Time, step int) ([]RulePoint, error) {
	if rd.VM == nil || !rd.VM.Configured() {
		return nil, ErrRuleNoSource
	}
	km, ok := vmetrics.KafkaMetricByName(chstore.KafkaTargetMetricName(m.Metric))
	if !ok {
		return nil, fmt.Errorf("metric %q is not in the catalogue", m.Metric)
	}
	window := max(time.Duration(m.WindowSec)*time.Second, time.Minute)
	f, err := vmetrics.KafkaQuery(km, vmetrics.KafkaScope{Services: []string{m.Target.Service}, Topic: m.Target.Topic, ClientID: m.Target.ClientID,
		From: from.Add(-window), To: to}, nil)
	if err != nil {
		return nil, err
	}
	f.StepSeconds, f.MaxDataPoints = step, int(to.Sub(f.From).Seconds())/step+1
	series, err := rd.VM.QueryMetric(ctx, f)
	if err != nil {
		return nil, err
	}
	return worstInWindow(series, from, to, step, max(window, time.Duration(step)*time.Second)), nil
}

// worstInWindow — SAF: ızgaranın her anında penceredeki en yüksek değer ve kaç
// dakikanın ölçüldüğü.
func worstInWindow(series []chstore.SpanMetricSeries, from, to time.Time, step int, window time.Duration) []RulePoint {
	worst := map[int64]float64{}
	for _, s := range series {
		for _, p := range s.Points {
			k := p.Time / int64(time.Second) / int64(step)
			if v, ok := worst[k]; !ok || p.Value > v {
				worst[k] = p.Value
			}
		}
	}
	var out []RulePoint
	for t := from.Unix() + int64(step); t <= to.Unix(); t += int64(step) {
		pt, n := RulePoint{T: t * int64(time.Second)}, 0.0
		for b := t - int64(window/time.Second); b < t; b += int64(step) {
			if v, ok := worst[b/int64(step)]; ok {
				if n += float64(step) / kafkaPointSec; pt.V == nil || v > *pt.V {
					pt.V = &v
				}
			}
		}
		pt.N = &n
		out = append(out, pt)
	}
	return out
}

func (rd RuleReader) metric(ctx context.Context, m chstore.AlertRule, from, to time.Time, step int) ([]RulePoint, error) {
	if !rd.VM.Available() {
		return nil, ErrRuleNoSource
	}
	qctx, cancel := context.WithTimeout(ctx, ruleVMReadBudget)
	defer cancel()
	first := from.Add(time.Duration(step) * time.Second)
	series, err := rd.VM.AlertRange(qctx, *m.Target, m.WindowSec, first, to, step, ruleVMMaxSeries)
	if err != nil {
		return nil, err
	}
	at := map[int64]float64{}
	for _, s := range series {
		for _, p := range s.Points {
			at[p.T] = p.V
		}
	}
	var out []RulePoint
	for t := first.Unix(); t <= to.Unix(); t += int64(step) {
		pt := RulePoint{T: t * int64(time.Second)}
		if v, ok := at[t]; ok {
			pt.V = &v
		}
		out = append(out, pt)
	}
	return out, nil
}

// logs — canlı ölçü tek sayım, geçmiş dakikalık histogramdır. Kısmi cevap eksik
// sayıdır: okunamadı.
func (rd RuleReader) logs(ctx context.Context, m chstore.AlertRule, from, to, live time.Time) ([]RulePoint, error) {
	if rd.Logs == nil {
		return nil, ErrRuleNoSource
	}
	ctx, cancel := context.WithTimeout(ctx, ruleLogTimeout)
	defer cancel()
	window := max(time.Duration(m.WindowSec)*time.Second, time.Minute)
	if !live.IsZero() {
		n, err := rd.countLogs(ctx, m.LogQuery, live.Add(-window), live)
		if err != nil {
			return nil, err
		}
		return []RulePoint{{T: live.UnixNano(), V: &n}}, nil
	}
	series, err := rd.Logs.Histogram(ctx, logstore.Filter{Search: m.LogQuery, From: from.Add(-window), To: to}, logHistogramSec, "")
	if err != nil {
		return nil, err
	}
	perMin := map[int64]float64{}
	for _, s := range series {
		for _, p := range s.Points {
			perMin[p.T/int64(time.Minute)] += float64(p.V)
		}
	}
	var out []RulePoint
	for t := from.Unix()/60 + 1; t <= to.Unix()/60; t++ {
		n := 0.0
		for b := t - int64(window/time.Minute); b < t; b++ {
			n += perMin[b]
		}
		out = append(out, RulePoint{T: t * int64(time.Minute), V: &n})
	}
	return out, nil
}

func (rd RuleReader) countLogs(ctx context.Context, query string, from, to time.Time) (float64, error) {
	page, err := rd.Logs.Search(ctx, logstore.Filter{Search: query, From: from, To: to, Limit: 1})
	switch {
	case err != nil:
		return 0, err
	case page.Partial && page.Total == 0:
		return 0, fmt.Errorf("%w: %d shards did not answer", errRuleUnread, page.ShardsFailed)
	}
	return float64(page.Total), nil
}

// Alive — bu ölçünün kaynağına şu anda veri geliyor mu. Yalnız "veri kesilirse"
// kuralı sıfır gördüğünde sorulur: kaynak susmuşsa sıfır, öznenin sustuğunu
// göstermez. Cevap verilemiyorsa false; kural çalmaz, okunamadı sayılır.
func (rd RuleReader) Alive(ctx context.Context, r chstore.AlertRule, now time.Time) (bool, error) {
	m := chstore.MeasuredRule(r)
	switch base := chstore.RuleBase(r); base {
	case chstore.RuleBaseLog:
		n, err := rd.countLogs(ctx, "", now.Add(-ruleAliveWindow), now)
		return n > 0, err
	case chstore.RuleTargetKafkaClient, chstore.RuleTargetVMMetric:
		if !rd.VM.Available() {
			return false, ErrRuleNoSource
		}
		name := m.Target.MetricName
		if base == chstore.RuleTargetKafkaClient {
			name = chstore.KafkaTargetMetricName(m.Metric)
		}
		// Aynı metriği gönderen başkası var mı; yoksa VictoriaMetrics'in hemen her
		// kurulumda bulunan iki serisi.
		for _, n := range []string{name, "up", "target_info"} {
			qctx, cancel := context.WithTimeout(ctx, vmRuleQueryTimeout)
			s, nonFinite, err := rd.VM.AlertInstant(qctx, chstore.RuleTarget{MetricName: n, Aggregation: "max"}, ruleVMAliveSec, now, ruleVMMaxSeries)
			cancel()
			if err != nil {
				return false, err
			}
			if len(s)+len(nonFinite) > 0 {
				return true, nil
			}
		}
		return false, nil
	}
	b, err := rd.CH.IngestBuckets(ctx, now.Add(-ruleAliveWindow), now)
	return len(b) > 0, err
}

// dropIngestGaps — SAF: hiçbir servisten veri gelmeyen 5 dakikalarda biten
// pencereler okunamadı sayılır (canlıda Alive'ın verdiği cevap).
func dropIngestGaps(pts []RulePoint, buckets map[int64]bool) []RulePoint {
	for i := range pts {
		end := pts[i].T / int64(time.Second)
		alive := false
		for b := (end - 1) / 300 * 300; b > end-int64(ruleAliveWindow/time.Second)-300; b -= 300 {
			alive = alive || buckets[b]
		}
		pts[i].Unread = !alive
	}
	return pts
}

func finite(v *float64) bool { return v != nil && !math.IsNaN(*v) && !math.IsInf(*v, 0) }

// shortErr — hata metni kullanıcıya gösterilir: ilk satır, kısa.
func shortErr(err error) string {
	first, _, _ := strings.Cut(err.Error(), "\n")
	return firstRunes(first, 200)
}
