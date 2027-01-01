package evaluator

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// 2027-01-01 — trace aramasına göre kural: okuma tavanları, durum kodu, benzetim.

func traceEvalRule(id, metric string, edit func(*chstore.AlertRule)) chstore.AlertRule {
	r := chstore.AlertRule{ID: id, Name: "kural " + id, Enabled: true, Metric: metric, Comparator: ">", Threshold: 5, Severity: "warning", WindowSec: 300,
		Target: &chstore.RuleTarget{Kind: chstore.RuleTargetTraceQuery, Service: "checkout"}}
	if edit != nil {
		edit(&r)
	}
	return r
}

func tp(min int, n uint64, v float64) chstore.TraceRulePoint {
	return chstore.TraceRulePoint{T: int64(min) * int64(time.Minute), N: n, V: &v}
}

type fakeTraceReader struct {
	mu      sync.Mutex
	pt      chstore.TraceRulePoint
	err     error
	names   []string
	nerr    error
	reads   []string
	actives int
}

func (f *fakeTraceReader) TraceRuleNow(_ context.Context, r chstore.AlertRule, _ time.Time) (chstore.TraceRulePoint, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reads = append(f.reads, r.ID)
	return f.pt, f.err
}

func (f *fakeTraceReader) ListActiveServiceNames(context.Context, time.Duration) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.actives++
	return f.names, f.nerr
}

func TestReadTraceRulesCodes(t *testing.T) {
	zero := tp(1, 0, 0)
	alive := []string{"checkout"}
	for _, c := range []struct {
		name string
		rule chstore.AlertRule
		rd   *fakeTraceReader
		want string
	}{
		{"ölçüldü", traceEvalRule("a", chstore.TraceMetricErrorCount, nil), &fakeTraceReader{pt: tp(1, 9, 9)}, TraceRuleOK},
		{"sıfır eşleşme, veri akıyor: değer 0", traceEvalRule("a", chstore.TraceMetricErrorCount, nil), &fakeTraceReader{pt: zero, names: alive}, TraceRuleOK},
		{"sıfır eşleşme, hiç veri yok", traceEvalRule("a", chstore.TraceMetricErrorCount, nil), &fakeTraceReader{pt: zero}, TraceRuleNoIngest},
		{"veri akışı okunamadı", traceEvalRule("a", chstore.TraceMetricErrorCount, nil), &fakeTraceReader{pt: zero, nerr: errors.New("x")}, TraceRuleFailed},
		{"oranda eşleşme yok", traceEvalRule("a", chstore.TraceMetricErrorRate, nil), &fakeTraceReader{pt: chstore.TraceRulePoint{}, names: alive}, TraceRuleNoMatch},
		{"en az örneğin altında", traceEvalRule("a", chstore.TraceMetricP95, func(r *chstore.AlertRule) { r.MinSamples = 20 }), &fakeTraceReader{pt: tp(1, 19, 900)}, TraceRuleFewSamples},
		{"ağırlık yok", traceEvalRule("a", chstore.TraceMetricErrorRate, nil), &fakeTraceReader{err: chstore.ErrTraceRuleSampling}, TraceRuleSampling},
		{"tavan", traceEvalRule("a", chstore.TraceMetricErrorCount, nil), &fakeTraceReader{err: fmt.Errorf("%w (158)", chstore.ErrTraceRuleTooMany)}, TraceRuleTooMany},
		{"zaman aşımı", traceEvalRule("a", chstore.TraceMetricErrorCount, nil), &fakeTraceReader{err: fmt.Errorf("q: %w", context.DeadlineExceeded)}, TraceRuleTimeout},
		{"okunamadı", traceEvalRule("a", chstore.TraceMetricErrorCount, nil), &fakeTraceReader{err: errors.New("x")}, TraceRuleFailed},
		{"bozuk tanım sorgulanmaz", traceEvalRule("a", chstore.TraceMetricErrorCount, func(r *chstore.AlertRule) { r.WindowSec = 3600 }), &fakeTraceReader{}, TraceRuleInvalid},
	} {
		got := readTraceRules(context.Background(), c.rd, []chstore.AlertRule{c.rule}, time.Now(), time.Second)
		if got[0].code != c.want {
			t.Errorf("%s: %s (%s), beklenen %s", c.name, got[0].code, got[0].msg, c.want)
		}
		if c.want == TraceRuleInvalid && len(c.rd.reads) != 0 {
			t.Errorf("%s: sorgu atıldı", c.name)
		}
	}
}

func TestReadTraceRulesLimits(t *testing.T) {
	var rules []chstore.AlertRule
	for i := range TraceRuleMaxRules + 2 {
		rules = append(rules, traceEvalRule(fmt.Sprint(i), chstore.TraceMetricErrorCount, nil))
	}
	rd := &fakeTraceReader{pt: tp(1, 0, 0), names: []string{"checkout"}}
	got := readTraceRules(context.Background(), rd, rules, time.Now(), time.Second)
	if len(rd.reads) != TraceRuleMaxRules || got[TraceRuleMaxRules].code != TraceRuleOverLimit || got[0].code != TraceRuleOK {
		t.Errorf("%d okuma, sondaki %s", len(rd.reads), got[TraceRuleMaxRules].code)
	}
	if rd.actives != 1 {
		t.Errorf("veri akışı tikte bir kez sorulur: %d", rd.actives)
	}
	rd = &fakeTraceReader{}
	if got = readTraceRules(context.Background(), rd, rules[:1], time.Now(), -time.Second); got[0].code != TraceRuleOverBudget || len(rd.reads) != 0 {
		t.Errorf("süre tavanı: %s, %d okuma", got[0].code, len(rd.reads))
	}
}

// Kural yokken hiçbir iş yapılmaz (store nil: dokunulsa panik olurdu).
func TestTraceRulesIdle(t *testing.T) {
	e := &Evaluator{}
	off := traceEvalRule("a", chstore.TraceMetricErrorCount, func(r *chstore.AlertRule) { r.Enabled = false })
	other := chstore.AlertRule{ID: "b", Enabled: true, Metric: "p95_ms"}
	ch := e.startTraceRules(context.Background(), []chstore.AlertRule{off, other}, time.Now())
	if ch != nil {
		t.Fatal("okuma başladı")
	}
	e.finishTraceRules(context.Background(), ch)
}

type simSum struct {
	opened  int
	openNow bool
	openSec int64
}

func sumEvents(evs []RuleEvent) (out simSum) {
	out.opened = len(evs)
	for _, e := range evs {
		out.openNow = out.openNow || e.Open
		out.openSec += (e.To - e.From) / int64(time.Second)
	}
	return
}

func traceSim(pts []chstore.TraceRulePoint, r chstore.AlertRule) simSum {
	return sumEvents(SimulateRule(tracePoints(pts), r, nil).Events)
}

func TestSimulateTraceRule(t *testing.T) {
	series := func(vals ...float64) (out []chstore.TraceRulePoint) {
		for i, v := range vals {
			out = append(out, tp(i, 50, v))
		}
		return
	}
	gap := func(pts []chstore.TraceRulePoint, at ...int) []chstore.TraceRulePoint {
		for _, i := range at {
			pts[i].V = nil
		}
		return pts
	}
	for _, c := range []struct {
		name       string
		pts        []chstore.TraceRulePoint
		forS, cool uint32
		opened     int
		openNow    bool
		openSec    int64
	}{
		{"ihlal yok", series(1, 2, 5), 0, 0, 0, false, 0},
		{"hemen açılır, kapanır", series(1, 9, 9, 1), 0, 0, 1, false, 120},
		{"for dolmadı", series(9, 9, 1), 120, 0, 0, false, 0},
		{"for doldu", series(9, 9, 9, 9), 120, 0, 1, true, 60},
		{"bekleme ikinciyi tutar", series(9, 1, 9, 9), 0, 300, 1, false, 60},
		{"bekleme doldu", series(9, 1, 9, 9), 0, 60, 2, true, 120},
		{"ölçüm yokken açılmaz", gap(series(9, 9, 9), 1), 60, 0, 0, false, 0},
		{"kısa boşluk kapatmaz", gap(series(9, 9, 9, 9, 9), 1, 2), 0, 0, 1, true, 240},
		{"uzun boşluk kapatır", gap(series(9, 9, 9, 9, 9, 9), 1, 2, 3, 4, 5), 0, 0, 1, false, 240},
	} {
		got := traceSim(c.pts, traceEvalRule("a", chstore.TraceMetricErrorRate, func(r *chstore.AlertRule) { r.ForSec, r.CooldownSec = c.forS, c.cool }))
		if got != (simSum{c.opened, c.openNow, c.openSec}) {
			t.Errorf("%s: %+v", c.name, got)
		}
	}
}

func TestDescribeTraceRule(t *testing.T) {
	r := traceEvalRule("a", chstore.TraceMetricErrorRate, func(r *chstore.AlertRule) { r.Name, r.Target.Operation = "Ödeme", "POST /pay" })
	got := describeTraceRule(r, tp(1, 240, 12.5))
	if got != "Ödeme — checkout · POST /pay: son 5 dakikada hata oranı %12.5, eşik > %5 (240 kayıt okundu)" {
		t.Error(got)
	}
	if got := describeTraceRule(traceEvalRule("a", chstore.TraceMetricP95, func(r *chstore.AlertRule) { r.Threshold = 800 }), tp(1, 9, 2500)); !strings.Contains(got, "istek süresi p95 2.50 s, eşik > 800 ms") {
		t.Error(got)
	}
}
