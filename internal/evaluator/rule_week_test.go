package evaluator

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

func fptr(v float64) *float64 { return &v }

func condRule(when, base, metric string, edit func(*chstore.AlertRule)) chstore.AlertRule {
	r := chstore.AlertRule{ID: "c1", Name: "Kural", Service: "", Metric: metric, Comparator: "<", Threshold: 1, WindowSec: 600, Severity: "critical", Enabled: true,
		Target: &chstore.RuleTarget{Kind: chstore.RuleTargetCondition, Base: base, When: when, Service: "card-service"}}
	if base == chstore.RuleBaseService {
		r.Service = "card-service"
	}
	if edit != nil {
		edit(&r)
	}
	return r
}

func noDataRule() chstore.AlertRule {
	return condRule(chstore.RuleWhenNoData, chstore.RuleBaseService, "request_rate", nil)
}

func TestObserveRule(t *testing.T) {
	n := Normal{Value: 2, Days: 5}
	up, down := normalDefault(), normalDefault()
	down.Comparator, down.Metric, down.Threshold = "<", "request_rate", 1
	lowFloor := Normal{Value: 0.1, Days: 7}
	fixed := chstore.AlertRule{Metric: "error_rate", Comparator: ">", Threshold: 5, WindowSec: 300, MinSamples: 100}
	for _, c := range []struct {
		name  string
		r     chstore.AlertRule
		p     RulePoint
		n     Normal
		want  RuleObs
		limit float64
	}{
		{"normalin 3 katı aşıldı", up, RulePoint{V: fptr(6.1), N: fptr(500)}, n, RuleObsBreach, 6},
		{"sınırda değil", up, RulePoint{V: fptr(6), N: fptr(500)}, n, RuleObsClear, 6},
		{"alt sınır korur", up, RulePoint{V: fptr(1.9), N: fptr(500)}, lowFloor, RuleObsClear, 2},
		{"az istek", up, RulePoint{V: fptr(50), N: fptr(99)}, n, RuleObsSkip, 0},
		{"normal öğreniliyor", up, RulePoint{V: fptr(90), N: fptr(500)}, Normal{Value: 1, Days: 2}, RuleObsLearning, 0},
		{"okunamadı", up, RulePoint{Unread: true}, n, RuleObsHold, 0},
		{"düşüş", down, RulePoint{V: fptr(0.5), N: fptr(3)}, n, RuleObsBreach, 2.0 / 3},
		{"düşüşte az istek eksiklik değil", down, RulePoint{V: fptr(0), N: fptr(0)}, n, RuleObsBreach, 2.0 / 3},
		{"zaten sessiz saat", down, RulePoint{V: fptr(0), N: fptr(0)}, lowFloor, RuleObsQuiet, 0.1 / 3},
		{"veri var", noDataRule(), RulePoint{V: fptr(0.01)}, Normal{}, RuleObsClear, 0},
		{"veri yok", noDataRule(), RulePoint{V: fptr(0)}, Normal{}, RuleObsBreach, 0},
		{"veri yok, kaynak sustu", noDataRule(), RulePoint{V: fptr(0), Unread: true}, Normal{}, RuleObsHold, 0},
		{"kafka: boş kuyruk susmuş değil", condRule(chstore.RuleWhenNoData, chstore.RuleTargetKafkaClient, "kafka_lag_max", nil), RulePoint{V: fptr(0)}, Normal{}, RuleObsClear, 0},
		{"sabit sınır", fixed, RulePoint{V: fptr(5.1), N: fptr(100)}, Normal{}, RuleObsBreach, 5},
		{"sabit sınır, az istek", fixed, RulePoint{V: fptr(50), N: fptr(10)}, Normal{}, RuleObsSkip, 0},
	} {
		got, limit := observeRule(c.r, c.p, c.n)
		if got != c.want || limit < c.limit-1e-9 || limit > c.limit+1e-9 {
			t.Errorf("%s: %v sınır %v, beklenen %v %v", c.name, got, limit, c.want, c.limit)
		}
	}
}

// Önizleme = canlı: aynı rastgele ölçü dizisi, canlı yolun damga işlevleriyle
// (sustainPending, coolingDown) ve VictoriaMetrics yolunun durum makinesiyle aynı
// anlarda açılıp kapanmalı.
func TestSimulateRuleMatchesLive(t *testing.T) {
	rng := rand.New(rand.NewPCG(1, 2))
	for run := range 300 {
		r := chstore.AlertRule{ID: "r", Metric: chstore.VMRuleMetric, Comparator: ">", Threshold: 10, WindowSec: 300,
			ForSec: uint32(rng.IntN(5) * 60), CooldownSec: uint32(rng.IntN(6) * 60), Target: &chstore.RuleTarget{Kind: chstore.RuleTargetVMMetric, MetricName: "m"}}
		e := &Evaluator{breachSince: map[breachKey]time.Time{}, lastResolved: map[breachKey]time.Time{}}
		key := breachKey{RuleID: "r"}
		start := time.Unix(1_700_000_000, 0)
		var pts []RulePoint
		var live, vm []string
		var st VMRuleState
		hasOpen := false
		for i := range 120 {
			now := start.Add(time.Duration(i) * time.Minute)
			p := RulePoint{T: now.UnixNano()}
			if rng.IntN(12) > 0 {
				p.V = fptr(float64(6 + rng.IntN(9)))
			}
			pts = append(pts, p)
			var act VMRuleAction
			if st, act = StepVMRule(st, VMRuleSample{Present: p.V != nil, Value: deref(p.V)}, r, now); act == VMRuleOpen || act == VMRuleResolve {
				vm = append(vm, fmt.Sprint(i, act == VMRuleOpen))
			}
			if p.V == nil {
				e.clearBreach(context.Background(), key)
				continue
			}
			breached := compare(*p.V, r.Comparator, r.Threshold)
			pending := e.sustainPending(context.Background(), key, breached, hasOpen, r.ForSec, now)
			switch rt, seen := e.lastResolved[key]; {
			case breached && !hasOpen && !pending && !(r.CooldownSec > 0 && seen && coolingDown(rt, now, r.CooldownSec)):
				hasOpen, live = true, append(live, fmt.Sprint(i, true))
			case !breached && hasOpen:
				hasOpen, live, e.lastResolved[key] = false, append(live, fmt.Sprint(i, false)), now
			}
		}
		var sim []string
		for _, ev := range SimulateRule(pts, r, nil).Events {
			at := func(ns int64) int64 { return (ns - start.UnixNano()) / int64(time.Minute) }
			if sim = append(sim, fmt.Sprint(at(ev.From), true)); !ev.Open {
				sim = append(sim, fmt.Sprint(at(ev.To), false))
			}
		}
		if s := fmt.Sprint(sim); s != fmt.Sprint(live) || s != fmt.Sprint(vm) {
			t.Fatalf("koşu %d for=%d bekleme=%d\nbenzetim %v\ncanlı    %v\nVM       %v", run, r.ForSec, r.CooldownSec, sim, live, vm)
		}
	}
}

func deref(v *float64) float64 {
	if v == nil {
		return 0
	}
	return *v
}

// Açık Problem okunamayan dönemde bekler, ProblemHoldMax sonra kapanır.
func TestSimulateRuleHold(t *testing.T) {
	start := time.Unix(1_700_000_000, 0)
	mk := func(unread int) []RulePoint {
		pts := []RulePoint{{T: start.UnixNano(), V: fptr(0)}}
		for i := range unread {
			pts = append(pts, RulePoint{T: start.Add(time.Duration(i+1) * time.Minute).UnixNano(), V: fptr(0), Unread: true})
		}
		return pts
	}
	if got := SimulateRule(mk(60), noDataRule(), nil).Events; len(got) != 1 || !got[0].Open {
		t.Errorf("1 saat okunamadı: %+v", got)
	}
	if got := SimulateRule(mk(240), noDataRule(), nil).Events; len(got) != 1 || got[0].Open {
		t.Errorf("4 saat okunamadı: %+v", got)
	}
}

func hourly(start time.Time, days int, v func(day, hour int) float64) RuleSeries {
	s := RuleSeries{StepSec: 300, Source: "span"}
	for d := range days {
		for h := range 24 {
			for m := range 12 {
				x := v(d, h)
				s.Points = append(s.Points, RulePoint{T: start.Add(time.Duration(d*24*60+h*60+(m+1)*5) * time.Minute).UnixNano(), V: &x, N: fptr(1000)})
			}
		}
	}
	return s
}

func TestNormalBase(t *testing.T) {
	start := time.Date(2026, 3, 2, 0, 0, 0, 0, time.UTC) // pazartesi
	r := normalDefault()
	base := func(s RuleSeries, down ...RuleEvent) *NormalBase {
		return NewNormalBase(s, r, chstore.AnomalyCalendarConfig{}, time.UTC, down)
	}
	at := start.Add((8*24 + 10) * time.Hour).Add(30 * time.Minute) // ertesi salı 10:30
	hourOf := func(_, h int) float64 { return float64(h) }
	if got := base(hourly(start, 9, hourOf)).At(at, nil); got.Value != 10 || !got.known() {
		t.Errorf("o saatin normali: %+v", got)
	}
	// Kova sonu tam saatte biten nokta önceki saate aittir.
	if got := base(hourly(start, 9, hourOf)).At(start.Add(8*24*time.Hour+10*time.Hour), nil); got.Value != 9 {
		t.Errorf("10:00'da biten pencere 9'un normalidir: %+v", got)
	}
	// Salının tabanı iş günleridir (d1–d4, d7). Yalnız d6 ve d7'de veri: öğreniliyor.
	young := hourly(start.Add(6*24*time.Hour), 2, hourOf)
	if got := base(young).At(at, nil); got.known() || got.Days != 1 {
		t.Errorf("yeni servis: %+v", got)
	}
	// İlk ölçümden önceki sıfırlar geçmiş sayılmaz.
	zeros := hourly(start, 8, func(d, h int) float64 {
		if d < 6 {
			return 0
		}
		return 5
	})
	for i := range zeros.Points {
		if *zeros.Points[i].V == 0 {
			zeros.Points[i].N = fptr(0)
		}
	}
	rr := condRule(chstore.RuleWhenNormal, chstore.RuleBaseService, "request_rate", func(r *chstore.AlertRule) { r.Target.Factor = 3 })
	if got := NewNormalBase(zeros, rr, chstore.AnomalyCalendarConfig{}, time.UTC, nil).At(at, nil); got.known() {
		t.Errorf("servis 2 gündür var: %+v", got)
	}
	// Arıza tabana karışmaz: beş iş gününün üçü aynı saatte bozuk, dönemler biliniyor.
	bad := hourly(start, 9, func(d, h int) float64 {
		if h == 10 && d >= 3 {
			return 80
		}
		return 1
	})
	day := func(d int) RuleEvent {
		f := start.Add(time.Duration(d*24+10) * time.Hour)
		return RuleEvent{From: f.UnixNano(), To: f.Add(time.Hour).UnixNano()}
	}
	if got := base(bad).At(at, nil); got.Value != 80 {
		t.Errorf("dışlama yokken: %+v", got)
	}
	if got := base(bad, day(3), day(4)).At(at, nil); got.Value != 1 || got.Days != 3 {
		t.Errorf("bilinen arızalar dışlandı: %+v", got)
	}
	if got := base(bad).At(at, []RuleEvent{day(3), day(4)}); got.Value != 1 {
		t.Errorf("kuralın kendi dönemleri dışlandı: %+v", got)
	}
	if got := base(bad, day(3), day(4), day(7)).At(at, nil); got.known() {
		t.Errorf("üç temiz gün kalmadıysa normal yoktur: %+v", got)
	}
	// Günlerce açık duran kayıt tabanı silmez.
	long := RuleEvent{From: start.UnixNano(), To: at.UnixNano()}
	if got := base(hourly(start, 9, hourOf), long).At(at, nil); got.Value != 10 {
		t.Errorf("uzun kayıt: %+v", got)
	}
}

// fakeReader — condReader.
type fakeReader struct {
	now    RulePoint
	src    string
	err    error
	alive  bool
	aErr   error
	series RuleSeries
	sErr   error
	reads  int
}

func (f *fakeReader) Now(context.Context, chstore.AlertRule, time.Time) (RulePoint, string, error) {
	return f.now, f.src, f.err
}

func (f *fakeReader) Alive(context.Context, chstore.AlertRule, time.Time) (bool, error) {
	return f.alive, f.aErr
}

func (f *fakeReader) Series(context.Context, chstore.AlertRule, time.Time, time.Time) (RuleSeries, error) {
	f.reads++
	return f.series, f.sErr
}

func TestCondRuleRead(t *testing.T) {
	now := time.Date(2026, 3, 11, 10, 30, 0, 0, time.UTC)
	good := hourly(now.Add(-8*24*time.Hour).Truncate(24*time.Hour), 9, func(int, int) float64 { return 2 })
	for _, c := range []struct {
		name string
		r    chstore.AlertRule
		f    *fakeReader
		code string
		obs  RuleObs
		act  bool
	}{
		{"veri geliyor", noDataRule(), &fakeReader{now: RulePoint{V: fptr(3)}}, CondRuleOK, RuleObsClear, true},
		{"veri kesildi, başkaları geliyor", noDataRule(), &fakeReader{now: RulePoint{V: fptr(0)}, alive: true}, CondRuleOK, RuleObsBreach, true},
		{"alım durmuş", noDataRule(), &fakeReader{now: RulePoint{V: fptr(0)}}, CondRuleLate, RuleObsHold, false},
		{"canlılık okunamadı", noDataRule(), &fakeReader{now: RulePoint{V: fptr(0)}, aErr: errors.New("x")}, CondRuleUnread, RuleObsHold, false},
		{"ölçü okunamadı", noDataRule(), &fakeReader{err: errors.New("x")}, CondRuleUnread, RuleObsHold, false},
		{"normalin üstünde", normalDefault(), &fakeReader{now: RulePoint{V: fptr(7), N: fptr(900)}, src: "span", series: good}, CondRuleOK, RuleObsBreach, true},
		{"normal", normalDefault(), &fakeReader{now: RulePoint{V: fptr(5), N: fptr(900)}, src: "span", series: good}, CondRuleOK, RuleObsClear, true},
		{"öğreniliyor", normalDefault(), &fakeReader{now: RulePoint{V: fptr(90), N: fptr(900)}, src: "span", series: RuleSeries{StepSec: 300, Source: "span"}}, CondRuleLearning, RuleObsLearning, true},
		{"az istek", normalDefault(), &fakeReader{now: RulePoint{V: fptr(90), N: fptr(9)}, src: "span", series: good}, CondRuleFewSamples, RuleObsSkip, true},
		{"geçmiş başka kaynaktan", normalDefault(), &fakeReader{now: RulePoint{V: fptr(90), N: fptr(900)}, src: "vm", series: good}, CondRuleUnread, RuleObsHold, false},
		{"geçmiş okunamadı", normalDefault(), &fakeReader{now: RulePoint{V: fptr(90), N: fptr(900)}, src: "span", sErr: errors.New("x")}, CondRuleUnread, RuleObsHold, false},
		{"geçersiz", condRule("x", chstore.RuleBaseService, "error_rate", nil), &fakeReader{}, CondRuleInvalid, RuleObsHold, false},
	} {
		var s condRuleState
		got := s.readAll(context.Background(), c.f, nil, chstore.AnomalySensitivityConfig{}, []chstore.AlertRule{c.r}, now, time.Minute)
		st, obs, _, act := condVerdict(got[0])
		if st.Code != c.code || obs != c.obs || act != c.act {
			t.Errorf("%s: %+v obs=%v act=%v", c.name, st, obs, act)
		}
	}
}

// Geçmiş 6 saatte bir okunur, okunamayan 10 dakikada bir; kural değişince hemen.
func TestCondRuleHistoryCadence(t *testing.T) {
	now := time.Date(2026, 3, 11, 10, 30, 0, 0, time.UTC)
	f := &fakeReader{now: RulePoint{V: fptr(7), N: fptr(900)}, src: "span", series: hourly(now.Add(-8*24*time.Hour).Truncate(24*time.Hour), 9, func(int, int) float64 { return 2 })}
	var s condRuleState
	r := normalDefault()
	tick := func(at time.Duration) {
		s.readAll(context.Background(), f, nil, chstore.AnomalySensitivityConfig{}, []chstore.AlertRule{r}, now.Add(at), time.Minute)
	}
	for _, c := range []struct {
		at   time.Duration
		edit func()
		want int
	}{{0, nil, 1}, {time.Hour, nil, 1}, {7 * time.Hour, nil, 2}, {7*time.Hour + time.Minute, func() { r.Target.Factor = 5 }, 2},
		{7*time.Hour + 2*time.Minute, func() { r.WindowSec, f.sErr = 600, errors.New("x") }, 3}, {7*time.Hour + 5*time.Minute, nil, 3}, {7*time.Hour + 13*time.Minute, nil, 4}} {
		if c.edit != nil {
			c.edit()
		}
		if tick(c.at); f.reads != c.want {
			t.Errorf("%v: %d okuma, beklenen %d", c.at, f.reads, c.want)
		}
	}
	s.readAll(context.Background(), f, nil, chstore.AnomalySensitivityConfig{}, nil, now, time.Minute)
	if len(s.normals) != 0 {
		t.Error("silinen kuralın geçmişi bellekte kaldı")
	}
}

func TestCondRuleCeilings(t *testing.T) {
	rules := make([]chstore.AlertRule, CondRuleMaxRules+5)
	for i := range rules {
		rules[i] = noDataRule()
		rules[i].ID = fmt.Sprint(i)
	}
	var s condRuleState
	got := s.readAll(context.Background(), &fakeReader{now: RulePoint{V: fptr(1)}}, nil, chstore.AnomalySensitivityConfig{}, rules, time.Now(), time.Minute)
	over := 0
	for _, g := range got {
		if g.code == CondRuleOverLimit {
			over++
		}
	}
	if over != 5 {
		t.Errorf("%d kural tavanın dışında, beklenen 5", over)
	}
}

// Eski sürüm: tanımadığı hedef türünde hiçbir şey yapmaz. Bu sürümün dağıtıcısı aynı
// kod yolundan geçer; store nil olduğu için dokunsaydı panik olurdu.
func TestUnknownTargetKindIsSilent(t *testing.T) {
	r := noDataRule()
	r.Target.Kind = "gelecekteki-tur"
	(&Evaluator{}).evaluateTargetRule(context.Background(), r, nil)
	r.Target.Kind = chstore.RuleTargetCondition
	(&Evaluator{}).evaluateTargetRule(context.Background(), r, nil)
}

func TestCondRuleText(t *testing.T) {
	now := time.Now()
	nd := noDataRule()
	p, v := condProblemRule(nd, condRuleRead{rule: nd}, 0, &chstore.Problem{ID: "p", StartedAt: now.Add(-7 * time.Minute).UnixNano()}, now)
	if p.Metric != chstore.NoDataProblemMetric || p.Threshold != 0 || v != 17 {
		t.Errorf("%+v %v", p, v)
	}
	text := func(r chstore.AlertRule, v, n, limit float64) string {
		first, _, _ := strings.Cut(describeCondRule(r, condRuleRead{normal: Normal{Value: n, Days: 7}}, v, limit), "\n")
		return first
	}
	route := condRule(chstore.RuleWhenNoData, chstore.RuleTargetHTTPRoute, "http_route_rate", func(r *chstore.AlertRule) { r.Target.Route = "/v1/pay" })
	metric := condRule(chstore.RuleWhenNoData, chstore.RuleTargetVMMetric, chstore.VMRuleMetric, func(r *chstore.AlertRule) { r.Target.MetricName = "queue_depth" })
	up := normalDefault()
	up.Name = "Hata"
	for got, want := range map[string]string{
		text(nd, 10, 0, 0):     "card-service servisinden 10 dakikadır veri gelmiyor",
		text(route, 10, 0, 0):  "card-service /v1/pay endpoint'inden 10 dakikadır veri gelmiyor",
		text(metric, 10, 0, 0): "queue_depth metriğinden 10 dakikadır veri gelmiyor",
		text(condRule(chstore.RuleWhenNoData, chstore.RuleBaseLog, "log_query", nil), 10, 0, 0): "Log sorgusundan 10 dakikadır veri gelmiyor",
		text(up, 6.2, 1.1, 3.3): "Hata — checkout hata oranı %6.2, normalinin üstüne çıktı: bu saatin normali %1.1, sınır %3.3 (normalin 3 katı), son 5 dakika",
	} {
		if got != want {
			t.Errorf("\n got %s\nwant %s", got, want)
		}
	}
}

// fakeSeriesStore — ruleSeriesStore; servis ölçüsünü özetten verir.
type fakeSeriesStore struct {
	pts     func(from, to time.Time) []chstore.AlertMetricPoint
	errs    []error // sıradaki okumaların hatası
	spans   []time.Duration
	buckets func(from, to time.Time) map[int64]bool
}

func (f *fakeSeriesStore) read(from, to time.Time) ([]chstore.AlertMetricPoint, error) {
	f.spans = append(f.spans, to.Sub(from))
	if len(f.errs) > 0 {
		err := f.errs[0]
		if f.errs = f.errs[1:]; err != nil {
			return nil, err
		}
	}
	return f.pts(from, to), nil
}

func (f *fakeSeriesStore) AlertMetricSeries(_ context.Context, q chstore.AlertMetricSeriesQuery) ([]chstore.AlertMetricPoint, error) {
	return f.read(q.From, q.To)
}

func (f *fakeSeriesStore) AlertSampleCountSeries(_ context.Context, q chstore.AlertMetricSeriesQuery) ([]chstore.AlertMetricPoint, error) {
	var out []chstore.AlertMetricPoint
	for _, p := range f.pts(q.From, q.To) {
		out = append(out, chstore.AlertMetricPoint{T: p.T, V: fptr(1000)})
	}
	return out, nil
}

func (f *fakeSeriesStore) RouteMetricSeries(_ context.Context, _ chstore.RuleTarget, _ string, _, _ int, from, to time.Time) ([]chstore.AlertMetricPoint, error) {
	return f.read(from, to)
}

func (f *fakeSeriesStore) StatementMetricSeries(_ context.Context, _ chstore.RuleTarget, _ string, _ int, from, to time.Time) ([]chstore.AlertMetricPoint, error) {
	return f.read(from, to)
}

func (f *fakeSeriesStore) TraceRulePoints(_ context.Context, _ chstore.AlertRule, from, to time.Time, _ chstore.TraceRuleLimits) ([]chstore.TraceRulePoint, error) {
	pts, err := f.read(from, to)
	out := make([]chstore.TraceRulePoint, len(pts))
	for i, p := range pts {
		out[i] = chstore.TraceRulePoint{T: p.T, N: 10, V: p.V}
	}
	return out, err
}

func (f *fakeSeriesStore) IngestBuckets(_ context.Context, from, to time.Time) (map[int64]bool, error) {
	if f.buckets != nil {
		return f.buckets(from, to), nil
	}
	out := map[int64]bool{}
	for b := from.Unix() / 300 * 300; b < to.Unix(); b += 300 {
		out[b] = true
	}
	return out, nil
}

func every5(v func(t time.Time) *float64) func(from, to time.Time) []chstore.AlertMetricPoint {
	return func(from, to time.Time) (out []chstore.AlertMetricPoint) {
		for t := from.Add(5 * time.Minute); !t.After(to); t = t.Add(5 * time.Minute) {
			out = append(out, chstore.AlertMetricPoint{T: t.UnixNano(), V: v(t)})
		}
		return
	}
}

func TestRuleWeek(t *testing.T) {
	now := time.Date(2026, 3, 18, 12, 0, 0, 0, time.UTC)
	fixed := chstore.AlertRule{ID: "f", Service: "card-service", Metric: "error_rate", Comparator: ">", Threshold: 5, WindowSec: 300, ForSec: 300}
	// Her gün 10:00–11:00 arası hata %9; 14 gün önceki üç gün hariç normalde %1.
	noisy := func(at time.Time) *float64 {
		if h := at.Add(-time.Nanosecond).UTC().Hour(); h == 10 {
			return fptr(9)
		}
		return fptr(1)
	}
	build := func(st *fakeSeriesStore, r chstore.AlertRule) RuleWeekPreview {
		t.Helper()
		got, err := BuildRuleWeek(context.Background(), RuleReader{CH: st}, nil, chstore.AnomalySensitivityConfig{}, r, now)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	got := build(&fakeSeriesStore{pts: every5(noisy)}, fixed)
	if got.Code != RuleWeekOK || got.Opened != 7 || !got.Approx || got.Measured != got.Points || got.Events[0].Peak != 9 || time.Duration(got.To-got.From) != RuleWeek {
		t.Errorf("7 günde 7 açılış: %+v", summary(got))
	}
	// Aynı örüntü normale göre: her gün aynı saatte olan şey olağandır.
	up := normalDefault()
	up.Service, up.Target.Service = "card-service", "card-service"
	if got := build(&fakeSeriesStore{pts: every5(noisy)}, up); got.Code != RuleWeekOK || got.Opened != 0 || got.Learning != 0 {
		t.Errorf("her günkü artış alarm değildir: %+v", summary(got))
	}
	// Yeni servis: 2 günlük geçmiş → öğreniliyor.
	young := every5(func(at time.Time) *float64 {
		if now.Sub(at) > 48*time.Hour {
			return nil
		}
		return fptr(1)
	})
	if got := build(&fakeSeriesStore{pts: young}, up); got.Code != RuleWeekLearning || got.Opened != 0 {
		t.Errorf("yeni servis: %+v", summary(got))
	}
	// Gece trafiği olmayan servis: veri kesildi kuralı her gece çalar.
	night := every5(func(at time.Time) *float64 {
		if h := at.UTC().Hour(); h < 6 {
			return fptr(0)
		}
		return fptr(3)
	})
	if got := build(&fakeSeriesStore{pts: night}, noDataRule()); got.Code != RuleWeekOK || got.Opened != 7 || got.Measured == got.Points {
		t.Errorf("her gece sessiz servis: %+v", summary(got))
	}
	// Aynı gecelerde alım tümden durmuşsa okunamadı sayılır, çalmaz.
	outage := func(from, to time.Time) map[int64]bool {
		b := map[int64]bool{}
		for x := from.Unix() / 300 * 300; x < to.Unix(); x += 300 {
			if time.Unix(x, 0).UTC().Hour() >= 6 && time.Unix(x, 0).UTC().Hour() < 23 {
				b[x] = true
			}
		}
		return b
	}
	if got := build(&fakeSeriesStore{pts: night, buckets: outage}, noDataRule()); got.Opened != 0 || got.Unread == 0 {
		t.Errorf("alım durması servisin suçu değil: %+v", summary(got))
	}
	// Hiç ölçü yok → "hiç çalmazdı" denmez.
	if got := build(&fakeSeriesStore{pts: every5(func(time.Time) *float64 { return nil })}, fixed); got.Code != RuleWeekNoData {
		t.Errorf("ölçü yok: %+v", summary(got))
	}
	all := fixed
	all.Service = ""
	if got := build(&fakeSeriesStore{}, all); got.Code != RuleWeekNeedsService {
		t.Errorf("bütün servisler: %+v", summary(got))
	}
	// Süre tavanı → daha kısa aralık; başka hata → okunamadı, tek deneme.
	slow := &fakeSeriesStore{pts: every5(noisy), errs: []error{context.DeadlineExceeded}}
	if got := build(slow, fixed); got.Code != RuleWeekOK || time.Duration(got.To-got.From) != 24*time.Hour || len(slow.spans) != 2 {
		t.Errorf("kısalan aralık: %+v %v", summary(got), slow.spans)
	}
	broken := &fakeSeriesStore{pts: every5(noisy), errs: []error{errors.New("bağlantı yok")}}
	if got := build(broken, fixed); got.Code != CondRuleUnread || len(broken.spans) != 1 {
		t.Errorf("okunamadı: %+v %v", summary(got), broken.spans)
	}
}

func summary(w RuleWeekPreview) RuleWeekPreview { w.Series = nil; return w }

// Ham kayıttan okunan ölçü 7 gün taranmaz.
func TestRuleWeekSpans(t *testing.T) {
	trace := func(edit func(*chstore.AlertRule)) chstore.AlertRule {
		return traceEvalRule("a", chstore.TraceMetricErrorCount, edit)
	}
	for _, c := range []struct {
		name string
		r    chstore.AlertRule
		want time.Duration
	}{
		{"servis, özet", chstore.AlertRule{Metric: "error_rate", WindowSec: 300}, RuleWeek},
		{"servis, kısa pencere", chstore.AlertRule{Metric: "error_rate", WindowSec: 60}, 6 * time.Hour},
		{"ham ölçü", chstore.AlertRule{Metric: "http_p99_ms", WindowSec: 600}, 6 * time.Hour},
		{"log", chstore.AlertRule{Metric: "log_query", LogQuery: "x", WindowSec: 300}, 6 * time.Hour},
		{"süzgeçsiz trace", trace(func(*chstore.AlertRule) {}), RuleWeek},
		{"süzgeçli trace", trace(func(r *chstore.AlertRule) { r.Target.Env = "prod" }), 6 * time.Hour},
	} {
		if got := RuleWeekSpans(c.r); got[0] != c.want || got[len(got)-1] > 6*time.Hour {
			t.Errorf("%s: %v", c.name, got)
		}
	}
}

func TestThinRulePoints(t *testing.T) {
	in := make([]RuleWeekPoint, 5000)
	for i := range in {
		in[i] = RuleWeekPoint{T: int64(i), V: fptr(1)}
	}
	in[1234].V, in[2000].V = fptr(99), fptr(-5)
	has := func(pts []RuleWeekPoint, v float64) bool {
		for _, p := range pts {
			if *p.V == v {
				return true
			}
		}
		return false
	}
	if up := thinRulePoints(in, 1500, false); len(up) > 1500 || !has(up, 99) {
		t.Errorf("tepe kayboldu: %d", len(up))
	}
	if down := thinRulePoints(in, 1500, true); !has(down, -5) {
		t.Error("dip kayboldu")
	}
}

func TestWorstInWindow(t *testing.T) {
	from := time.Unix(1_700_000_040, 0)
	s := []chstore.SpanMetricSeries{{Points: []chstore.SpanMetricPoint{{Time: from.UnixNano(), Value: 7}, {Time: from.Add(3 * time.Minute).UnixNano(), Value: 2}}}}
	got := worstInWindow(s, from, from.Add(5*time.Minute), 60, 2*time.Minute)
	want := "7/1 7/1 - 2/1 2/1"
	var out []string
	for _, p := range got {
		if p.V == nil {
			out = append(out, "-")
			continue
		}
		out = append(out, fmt.Sprintf("%v/%v", *p.V, *p.N))
	}
	if strings.Join(out, " ") != want {
		t.Errorf("%v, beklenen %s", out, want)
	}
}
