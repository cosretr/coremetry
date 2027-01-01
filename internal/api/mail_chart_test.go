package api

// Problem e-postasının grafiği: hangi aile hangi okuyucudan, hangi birim ve
// sınırla; eksik dakika boşluk, yarım seri hiç.

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/ml"
	"github.com/cilcenk/coremetry/internal/notify"
)

type fakeMailChartStore struct {
	fakeAlertRuleSeriesStore
	evs     []chstore.MLEvent
	spans   map[string][]chstore.SpanMetricSeries
	gotSpan chstore.SpanMetricBatchFilter
	db      *chstore.DBDetailTrend
	gotDB   []string
}

func (f *fakeMailChartStore) ProblemEvents(context.Context, chstore.Problem) ([]chstore.MLEvent, error) {
	return f.evs, f.err
}
func (f *fakeMailChartStore) QuerySpanMetricMulti(_ context.Context, q chstore.SpanMetricBatchFilter) (map[string][]chstore.SpanMetricSeries, int, error) {
	f.gotSpan = q
	return f.spans, 60, f.err
}
func (f *fakeMailChartStore) DBDetailTrendGrain(context.Context, time.Time, time.Time) chstore.DBTrendGrain {
	return chstore.DBTrendGrain{Table: "db_summary_10s", BucketSec: 10}
}
func (f *fakeMailChartStore) GetDBDetailTrend(_ context.Context, g chstore.DBTrendGrain, sys, inst, db string, _, _ time.Time) (*chstore.DBDetailTrend, error) {
	f.gotDB = []string{g.Table, sys, inst, db}
	return f.db, f.err
}

func TestProblemMailChart(t *testing.T) {
	now := time.Unix(1_798_795_620, 0) // tam dakika
	start := now.Add(-6 * time.Minute)
	from := start.Add(-30 * time.Minute)
	const n = 36
	at := func(i int) int64 { return from.Add(time.Duration(i) * time.Minute).UnixNano() }
	pts := func(v func(i int) float64) (out []chstore.SpanMetricPoint) {
		for i := range n {
			if x := v(i); !math.IsNaN(x) {
				out = append(out, chstore.SpanMetricPoint{Time: at(i), Value: x})
			}
		}
		return out
	}
	step := func(lo, hi float64) func(int) float64 {
		return func(i int) float64 {
			if i >= 30 {
				return hi
			}
			return lo
		}
	}
	vals := func(v func(int) float64) (out []float64) {
		for i := range n {
			out = append(out, v(i))
		}
		return out
	}
	prob := func(rule, metric string, th float64) chstore.Problem {
		return chstore.Problem{ID: "p", RuleID: rule, Service: "svc-a", Kind: chstore.ProblemKindService, Metric: metric, Comparator: ">", Value: 1, Threshold: th, Status: "open", StartedAt: start.UnixNano()}
	}
	record := func(det, agg, unit string, v, cnt []float64, exp float64) chstore.MLEvent {
		raw, _ := json.Marshal(ml.EventRecord{V: ml.RecordVersion, Series: ml.RecordSeries{Aggregation: agg, Unit: unit, StepSec: 60},
			Baseline: ml.RecordBaseline{Expected: exp}, Snapshot: ml.RecordSnapshot{T0: from.Unix(), StepSec: 60, Aggregation: agg, V: v, N: cnt}})
		return chstore.MLEvent{ID: "e", Detector: det, Service: "svc-a", Record: string(raw), PublishState: ml.PublishPublished}
	}
	spans := func(rate, errs func(int) float64) map[string][]chstore.SpanMetricSeries {
		return map[string][]chstore.SpanMetricSeries{"rate": {{Points: pts(rate)}}, "error_rate": {{Points: pts(errs)}}}
	}
	// Span dizisi 5 dakikalık pencerede 5 dakika adımlıdır.
	alert := func(v float64) (out []chstore.AlertMetricPoint) {
		for i := 0; i < n; i += 5 {
			out = append(out, chstore.AlertMetricPoint{T: at(i), V: &v})
		}
		return out
	}
	svcErr := chstore.MLSvcRulePrefix + "svc-a"
	db := &chstore.DBDetailTrend{BucketSec: 60}
	for i := range n {
		db.Points = append(db.Points, chstore.DBDetailTrendPoint{DBTrendPoint: chstore.DBTrendPoint{T: at(i), Rps: 2, ErrorRate: 5, P99Ms: 40}})
	}
	dbProb := func(metric string) chstore.Problem {
		p := prob(chstore.DBHealthRuleID("postgresql", "db-1", "siparis"), metric, 2)
		p.Kind, p.Service = chstore.ProblemKindDB, "postgresql@db-1/siparis"
		return p
	}
	disk := func(_ context.Context, host, drive string, _, _ time.Time, _ int) ([]chstore.SpanMetricPoint, error) {
		if host != "sunucu-1" || drive != "C:" {
			return nil, errors.New("yanlış sürücü")
		}
		return pts(step(70, 92)), nil
	}
	diskP := chstore.Problem{ID: "host-disk:sunucu-1:C:", RuleID: chstore.RuleHostDisk, RuleName: "disk", Metric: chstore.HostDiskMetric, Value: 92, Threshold: 80, Status: "open", StartedAt: start.UnixNano()}
	rule := &chstore.AlertRule{ID: "r1", Metric: "p99_ms", WindowSec: 300}
	gap := func(i int) float64 {
		if i == 12 {
			return 0
		}
		return 2400
	}

	type want struct {
		ok           bool
		unit, label  string
		ref          float64
		refLabel     string
		okAt, failed float64 // 32. nokta
		line         float64
		gapAt        int
	}
	for name, c := range map[string]struct {
		st   *fakeMailChartStore
		p    chstore.Problem
		want want
	}{
		"ML hata oranı: kayıttaki istekler": {&fakeMailChartStore{evs: []chstore.MLEvent{record("svc_error_rate", "err_ratio", "percent", vals(step(0.5, 15)), vals(gap), 0.5)}},
			prob(svcErr, "error_rate", 0.01), want{ok: true, unit: notify.MailUnitCount, label: "istek", okAt: 2040, failed: 360, gapAt: 12}},
		"kayıt yoksa giriş span'leri, aynı okumadan": {&fakeMailChartStore{spans: spans(step(40, 40), step(0, 10))},
			prob(svcErr, "error_rate", 0.01), want{ok: true, unit: notify.MailUnitCount, label: "istek", okAt: 2160, failed: 240, gapAt: -1}},
		"ML yanıt süresi": {&fakeMailChartStore{evs: []chstore.MLEvent{record("svc_response_time", "p90", "ms", vals(step(750, 2900)), vals(gap), 750)}},
			prob(svcErr, "p90_ms", 1750), want{ok: true, unit: notify.MailUnitMs, label: "Yanıt süresi", ref: 750, refLabel: "normal", line: 2900, gapAt: 12}},
		"dedektör p99": {&fakeMailChartStore{fakeAlertRuleSeriesStore: fakeAlertRuleSeriesStore{pts: alert(1450)}},
			prob("anomaly:svc-a:p99_ms", "p99_ms", 320), want{ok: true, unit: notify.MailUnitMs, label: "Yanıt süresi", ref: 320, refLabel: "normal", line: 1450, gapAt: -1}},
		"kural": {&fakeMailChartStore{fakeAlertRuleSeriesStore: fakeAlertRuleSeriesStore{rule: rule, pts: alert(900)}},
			prob("r1", "p99_ms", 500), want{ok: true, unit: notify.MailUnitMs, label: "Yanıt süresi", ref: 500, refLabel: "sınır", line: 900, gapAt: -1}},
		"kural okunamadı": {&fakeMailChartStore{fakeAlertRuleSeriesStore: fakeAlertRuleSeriesStore{rule: rule, err: errors.New("x")}}, prob("r1", "p99_ms", 500), want{}},
		"kural silinmiş":  {&fakeMailChartStore{fakeAlertRuleSeriesStore: fakeAlertRuleSeriesStore{ruleErr: errors.New("yok")}}, prob("r1", "p99_ms", 500), want{}},
		"yaygın yavaşlama": {&fakeMailChartStore{fakeAlertRuleSeriesStore: fakeAlertRuleSeriesStore{pts: alert(18200)}},
			prob(chstore.RuleSvcSlowdownPrefix+"svc-a", "p99_ms", 700), want{ok: true, unit: notify.MailUnitMs, label: "Yanıt süresi", ref: 5000, refLabel: "sınır", line: 18200, gapAt: -1}},
		"veritabanı hatası": {&fakeMailChartStore{db: db}, dbProb(chstore.DBHealthMetricErrorPct), want{ok: true, unit: notify.MailUnitCount, label: "çağrı", okAt: 114, failed: 6, gapAt: -1}},
		"veritabanı süresi": {&fakeMailChartStore{db: db}, dbProb(chstore.DBHealthMetricP99Ms), want{ok: true, unit: notify.MailUnitMs, label: "Yanıt süresi", ref: 2, refLabel: "sınır", line: 40, gapAt: -1}},
		"disk":              {&fakeMailChartStore{}, diskP, want{ok: true, unit: notify.MailUnitPercent, label: "Doluluk", ref: 80, refLabel: "sınır", line: 92, gapAt: -1}},
		"yarım seri":        {&fakeMailChartStore{spans: spans(func(i int) float64 { return map[bool]float64{true: 40, false: math.NaN()}[i < 20] }, step(0, 10))}, prob(svcErr, "error_rate", 0.01), want{}},
		"veri yok":          {&fakeMailChartStore{}, prob(svcErr, "error_rate", 0.01), want{}},
		"bellek":            {&fakeMailChartStore{}, prob(svcErr, "oom_killed", 3), want{}},
		"SLO":               {&fakeMailChartStore{}, prob("slo:1", "burn_rate_5m", 1), want{}},
	} {
		g, ok := problemMailChart(context.Background(), c.st, disk, c.p, from, now, now)
		w := c.want
		if ok != w.ok {
			t.Errorf("%s: ok=%v", name, ok)
			continue
		}
		if !ok {
			continue
		}
		if g.Unit != w.unit || g.Label != w.label || g.Ref != w.ref || g.RefLabel != w.refLabel || g.Step != 60 && g.Step != 300 {
			t.Errorf("%s: %+v", name, g)
		}
		if g.T0 != from.Unix() {
			t.Errorf("%s: ızgara başı %d, istenen %d", name, g.T0, from.Unix())
		}
		vs := g.Line
		if w.unit == notify.MailUnitCount {
			if len(g.Line) != 0 || math.Abs(g.OK[32]-w.okAt) > 1e-6 || math.Abs(g.Failed[32]-w.failed) > 1e-6 {
				t.Errorf("%s: başarılı %v hatalı %v", name, g.OK[32], g.Failed[32])
			}
			vs = g.OK
		} else if got := g.Line[32*60/int(g.Step)]; got != w.line {
			t.Errorf("%s: %v", name, got)
		}
		for i, v := range vs {
			if math.IsNaN(v) != (i == w.gapAt) {
				t.Errorf("%s: %d. dakika %v", name, i, v)
			}
		}
	}

	// İstek okuması yalnız giriş span'leri, iki ölçü tek çağrıda.
	st := &fakeMailChartStore{spans: spans(step(40, 40), step(0, 10))}
	_, _ = problemMailChart(context.Background(), st, nil, prob(svcErr, "error_rate", 0.01), from, now, now)
	if f := st.gotSpan; len(f.Aggs) != 2 || len(f.Filters) != 2 || f.Filters[1].Key != "kind" || len(f.Filters[1].Values) != 2 || f.StepSeconds != 60 {
		t.Errorf("span okuması: %+v", f)
	}
	// 10 sn'lik tablo yerine dakikalık.
	st = &fakeMailChartStore{db: db}
	_, _ = problemMailChart(context.Background(), st, nil, dbProb(chstore.DBHealthMetricErrorPct), from, now, now)
	if len(st.gotDB) != 4 || st.gotDB[0] != "db_summary_1m" || st.gotDB[1] != "postgresql" || st.gotDB[3] != "siparis" {
		t.Errorf("veritabanı okuması: %v", st.gotDB)
	}
}
