package vmetrics

// alert_rule.go — alarm kuralının VictoriaMetrics sorgusu (chstore
// alert_target_vm.go). Süzgeç, etiket ve kaçış buildPromQL ile AYNI parçalardan
// gelir; farklı olan iki şey:
//
//   - Ad BİREBİR eşleşir. Grafik, OTel adının olası bütün yazımlarını dener
//     (names.go); alarm iki ayrı metriği tek değerde toplayamaz. Ad VM'in kendi
//     listesinden seçilir.
//   - Pencere ifadenin İÇİNDE. Bu yüzden değerlendirici (anlık sorgu) ile
//     önizleme (aralık sorgusu) aynı metni gönderir ve aynı sayıyı görür.
//
//	avg  → avg by (g) (avg_over_time(sel[W]))
//	max  → max by (g) (max_over_time(sel[W]))
//	min  → min by (g) (min_over_time(sel[W]))
//	rate → sum by (g) (rate(sel[W]))
//	sum  → avg_over_time((sum by (g) (sel))[W:60s])
//
// sum'da önce toplanır, sonra pencere ortalaması alınır: tersi yeniden başlayan
// sürecin eski serisini bütün pencere boyunca ikinci kez sayardı.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/promapi"
)

const alertSubqueryStep = "60s"

// ErrAlertTooManySeries — cevap kural başına seri tavanını aşıyor. Kesilmiş
// küme değerlendirilmez: eksik grupların Problem'i sessizce kaybolurdu.
var ErrAlertTooManySeries = errors.New("the rule matches more groups than allowed")

// AlertSample — bir grubun anlık değeri; Group, target.groupBy sırasıyla.
type AlertSample struct {
	Group []string
	Value float64
}

// AlertPoint — aralık sorgusunun noktası (unix saniye, değerlendirme anı).
type AlertPoint struct {
	T int64
	V float64
}

// AlertSeries — bir grubun aralık değerleri; ölçüm olmayan an listede yok.
type AlertSeries struct {
	Group  []string
	Points []AlertPoint
	// NonFinite — grubun cevapta olduğu ama değerinin sonlu olmadığı anlar (unix sn).
	NonFinite []int64
}

// BuildAlertExpr — SAF. Çağıran hedefi önce chstore.ValidateRuleTarget'tan geçirir.
func BuildAlertExpr(t chstore.RuleTarget, windowSec uint32) (string, error) {
	if t.MetricName == "" || windowSec == 0 {
		return "", fmt.Errorf("metric name and window required")
	}
	f := chstore.MetricQueryFilter{GroupBy: t.GroupBy}
	for _, mf := range t.MetricFilters {
		f.Filters = append(f.Filters, chstore.FilterExpr{Key: mf.Key, Op: mf.Op, Values: []string{mf.Value}})
	}
	extra, err := selectorMatchers(f)
	if err != nil {
		return "", err
	}
	sel := promSelector([]string{t.MetricName}, extra)
	labels := groupByLabels(t.GroupBy)
	sec := int(windowSec)
	switch t.Aggregation {
	case "avg", "max", "min":
		return aggregateExpr(t.Aggregation, labels, overWindow(t.Aggregation+"_over_time", sel, sec)), nil
	case "rate":
		return aggregateExpr("sum", labels, overWindow(rollupRate, sel, sec)), nil
	case "sum":
		return "avg_over_time((" + aggregateExpr("sum", labels, sel) + ")[" + strconv.Itoa(sec) + "s:" + alertSubqueryStep + "])", nil
	}
	return "", fmt.Errorf("aggregation %q is %w", t.Aggregation, ErrUnsupported)
}

// alertQuery — ortak okuma. Zaman aşımı VM'e de söylenir ki istemci
// vazgeçtikten sonra sorgu orada koşmaya devam etmesin.
func (s *Service) alertQuery(ctx context.Context, path string, params url.Values, maxSeries int) ([]promapi.Series, error) {
	cfg, err := s.ready()
	if err != nil {
		return nil, err
	}
	if dl, ok := ctx.Deadline(); ok {
		params.Set("timeout", strconv.Itoa(max(int(time.Until(dl)/time.Second), 1))+"s")
	}
	recordQuery(ctx, params.Get("query"))
	res, err := promapi.QuerySeriesMeta(ctx, s.requestCtx(ctx, path, params, cfg))
	switch {
	case errors.Is(err, promapi.ErrTooLarge):
		return nil, fmt.Errorf("%w (limit %d)", ErrAlertTooManySeries, maxSeries)
	case err != nil:
		return nil, err
	case res.Total > maxSeries:
		return nil, fmt.Errorf("%w (%d, limit %d)", ErrAlertTooManySeries, res.Total, maxSeries)
	case res.IsPartial:
		return nil, ErrPartial // eksik cevap "grup düzeldi" ya da "veri yok" sayılmaz
	}
	return res.Series, nil
}

// AlertInstant — kuralın `at` anındaki grupları. Değeri sonlu olmayan (±Inf, NaN) grup
// ölçülmüş sayılmaz ama yaşıyordur: nonFinite'ta ayrı döner.
func (s *Service) AlertInstant(ctx context.Context, t chstore.RuleTarget, windowSec uint32, at time.Time, maxSeries int) (samples []AlertSample, nonFinite [][]string, err error) {
	q, err := BuildAlertExpr(t, windowSec)
	if err != nil {
		return nil, nil, err
	}
	series, err := s.alertQuery(ctx, "/api/v1/query", url.Values{"query": {q}, "time": {promTime(at)}}, maxSeries)
	if err != nil {
		return nil, nil, err
	}
	samples = make([]AlertSample, 0, len(series))
	for _, sr := range series {
		group := seriesGroupKey(t.GroupBy, sr.Metric)
		if _, v, ok := promapi.Sample(sr.Value); ok {
			samples = append(samples, AlertSample{Group: group, Value: v})
		} else {
			nonFinite = append(nonFinite, group)
		}
	}
	return samples, nonFinite, nil
}

// AlertRange — aynı ifade, [from, to] içinde stepSec aralıkla.
func (s *Service) AlertRange(ctx context.Context, t chstore.RuleTarget, windowSec uint32, from, to time.Time, stepSec, maxSeries int) ([]AlertSeries, error) {
	q, err := BuildAlertExpr(t, windowSec)
	if err != nil {
		return nil, err
	}
	series, err := s.alertQuery(ctx, "/api/v1/query_range", url.Values{
		"query": {q}, "start": {promTime(from)}, "end": {promTime(to)}, "step": {strconv.Itoa(stepSec) + "s"},
	}, maxSeries)
	if err != nil {
		return nil, err
	}
	out := make([]AlertSeries, 0, len(series))
	for _, sr := range series {
		row := AlertSeries{Group: seriesGroupKey(t.GroupBy, sr.Metric)}
		for _, raw := range sr.Values {
			if ts, v, ok := promapi.Sample(raw); ok {
				row.Points = append(row.Points, AlertPoint{T: int64(ts), V: v})
			} else if len(raw) > 0 && json.Unmarshal(raw[0], &ts) == nil {
				row.NonFinite = append(row.NonFinite, int64(ts))
			}
		}
		out = append(out, row)
	}
	return out, nil
}

// AlertService — SAF: Problem'in servisi. Önce serinin service.name etiketi
// (gruplamadaysa), sonra "service.name = x" süzgeci. İkisi de yoksa "" — servisi
// olmayan log ve watcher kurallarıyla aynı.
// mapped: Ayarlar'daki servis etiketi ("" = yalnız service_name).
func AlertService(t chstore.RuleTarget, group []string, mapped string) string {
	isService := func(k string) bool {
		l := promLabel(k)
		return l == serviceLabel() || mapped != "" && l == mapped
	}
	for i, g := range t.GroupBy {
		if i < len(group) && group[i] != "" && isService(g) {
			return group[i]
		}
	}
	for _, f := range t.MetricFilters {
		if f.Op == "=" && isService(f.Key) {
			return f.Value
		}
	}
	return ""
}

// AlertCluster — SAF: grubun cluster'ı; "" = gruplamada cluster etiketi yok ya da
// seri onu taşımıyor. Etiket: Ayarlar'daki eşleme (mapped), sonra RoleCandidates.
func AlertCluster(t chstore.RuleTarget, group []string, mapped string) string {
	for _, l := range append([]string{mapped}, RoleCandidates(RoleCluster)...) {
		for i, g := range t.GroupBy {
			if i < len(group) && group[i] != "" && promLabel(g) == l {
				return group[i]
			}
		}
	}
	return ""
}

// Uyarı kodları; metni ekran yazar.
const (
	AlertWarnCounterNeedsRate = "counter_needs_rate" // birikimli metrikte avg / sum / max / min
	AlertWarnRateOnGauge      = "rate_on_gauge"
)

// AlertWarnings — SAF. catalogType: metrik listesinin tipi (sum = sayaç, gauge,
// histogram, summary; "" = bilinmiyor). Tip bilinmiyorsa ad eki karar verir;
// ek kesin kanıt olmadığı için bu bir uyarıdır, kural reddedilmez.
func AlertWarnings(t chstore.RuleTarget, catalogType string) []string {
	cumulative := catalogType == "sum" || catalogType == "histogram"
	if catalogType == "" {
		cumulative = hasAnySuffix(t.MetricName, []string{counterSuffix, bucketSuffix, histogramCountSuffix, histogramSumSuffix})
	}
	switch {
	case t.Aggregation != "rate" && cumulative:
		return []string{AlertWarnCounterNeedsRate}
	case t.Aggregation == "rate" && strings.EqualFold(catalogType, "gauge"):
		return []string{AlertWarnRateOnGauge}
	}
	return []string{}
}
