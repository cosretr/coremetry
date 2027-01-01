package evaluator

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/vmetrics"
)

func vmTestRule() chstore.AlertRule {
	return chstore.AlertRule{ID: "r1", Name: "Kuyruk", Metric: chstore.VMRuleMetric, Comparator: ">", Threshold: 10,
		WindowSec: 300, Severity: "warning", Enabled: true,
		Target: &chstore.RuleTarget{Kind: chstore.RuleTargetVMMetric, MetricName: "queue_depth", Aggregation: "max", GroupBy: []string{"service.name", "pod"}}}
}

// Her satır bir dakika: "." ölçüm yok, sayı değer. Beklenen: o dakikanın eylemi.
func TestStepVMRule(t *testing.T) {
	const none, open, refresh, hold, resolve = "-", "O", "R", "H", "X"
	name := map[VMRuleAction]string{VMRuleNone: none, VMRuleOpen: open, VMRuleRefresh: refresh, VMRuleHold: hold, VMRuleResolve: resolve}
	for _, c := range []struct {
		name          string
		forSec, cool  uint32
		noData        string
		comparator    string
		values, wants string
	}{
		{"hemen açılır, düzelince kapanır", 0, 0, "", ">", "5 11 12 10 5", "- O R X -"},
		{"for dolmadan açılmaz", 120, 0, "", ">", "11 11 11 11", "- - O R"},
		{"ara düzelme for'u sıfırlar", 120, 0, "", ">", "11 11 5 11 11 11", "- - - - - O"},
		{"veri boşluğu for'u sıfırlar", 120, 0, "", ">", "11 11 . 11 11 11", "- - - - - O"},
		{"veri yok: açık kalır", 0, 0, "", ">", "11 . . 11 5", "O H H R X"},
		{"veri yok: kapat", 0, 0, chstore.VMNoDataResolve, ">", "11 . . 11", "O X - O"},
		{"veri yokken açılmaz", 0, 0, "", "<", ". . .", "- - -"},
		{"bekleme süresi", 0, 180, "", ">", "11 5 11 11 11 11", "O X - - O R"},
		{"aşağı yönlü", 0, 0, "", "<=", "11 10 0 11", "- O R X"},
	} {
		r := vmTestRule()
		r.ForSec, r.CooldownSec, r.Comparator, r.Target.NoData = c.forSec, c.cool, c.comparator, c.noData
		st, now, got := VMRuleState{}, time.Unix(1_700_000_000, 0), []string{}
		for _, v := range strings.Fields(c.values) {
			var x float64
			_, err := fmt.Sscan(v, &x)
			var act VMRuleAction
			st, act = StepVMRule(st, VMRuleSample{Present: err == nil, Value: x}, r, now)
			got = append(got, name[act])
			now = now.Add(time.Minute)
		}
		if g := strings.Join(got, " "); g != c.wants {
			t.Errorf("%s\n got %s\nwant %s", c.name, g, c.wants)
		}
	}
}

func TestSimulateVMRule(t *testing.T) {
	r := vmTestRule()
	pts := func(vs ...float64) (out []vmetrics.AlertPoint) {
		for i, v := range vs {
			if v >= 0 {
				out = append(out, vmetrics.AlertPoint{T: 600 + int64(i)*60, V: v})
			}
		}
		return out
	}
	sim := SimulateVMRule([]vmetrics.AlertSeries{{Points: pts(11, 5, 11, 11)}, {Points: pts(0, 0, 11, 5)}, {Points: pts(11, -1, -1, -1)}}, r, "", time.Unix(600, 0), time.Unix(780, 0), 60)
	if sim.Opened != 4 || sim.OpenNow != 2 || sim.MaxOpen != 3 {
		t.Fatalf("toplam: %+v", sim)
	}
	if g := sim.Groups[0]; g.Opened != 2 || !g.OpenNow || g.OpenSec != 120 {
		t.Fatalf("grup 0: %+v", g)
	}
	if g := sim.Groups[2]; g.Opened != 1 || !g.OpenNow || g.OpenSec != 180 {
		t.Fatalf("veri kesilen grup açık kalmalı: %+v", g)
	}
}

// Değerlendirici tikleri ile simülasyon aynı diziden aynı sayıyı çıkarır.
type vmRuleBench struct {
	e        *Evaluator
	open     map[string]chstore.Problem
	all      map[string]chstore.Problem
	notified int
	fail     bool
}

func newVMRuleBench() *vmRuleBench {
	return &vmRuleBench{e: &Evaluator{breachSince: map[breachKey]time.Time{}, lastResolved: map[breachKey]time.Time{}, stamps: newFakeStampCache()},
		open: map[string]chstore.Problem{}, all: map[string]chstore.Problem{}}
}

func (b *vmRuleBench) tick(rd vmRuleRead, now time.Time) VMRuleStatus {
	sink := b.e.newVMRuleSink() // etiketler üretimdeki yoldan, yazım bellekte
	sink.upsert = func(_ context.Context, p chstore.Problem) error {
		if b.fail {
			return errors.New("ch down")
		}
		b.all[p.ID] = p
		delete(b.open, p.ID)
		if p.Status != "resolved" {
			b.open[p.ID] = p
		}
		return nil
	}
	sink.notify = func(chstore.Problem) { b.notified++ }
	sink.assignee = func(context.Context, string) string { return "" }
	ptrs := make([]*chstore.Problem, 0, len(b.open))
	for _, p := range b.open {
		ptrs = append(ptrs, &p)
	}
	return b.e.settleVMRule(context.Background(), sink, rd, openVMRuleProblems(ptrs)[rd.rule.ID], now)
}

func vmRead(r chstore.AlertRule, samples ...vmetrics.AlertSample) vmRuleRead {
	code := VMRuleOK
	if len(samples) == 0 {
		code = VMRuleNoData
	}
	return vmRuleRead{rule: r, samples: samples, code: code}
}

func sample(service, pod string, v float64) vmetrics.AlertSample {
	return vmetrics.AlertSample{Group: []string{service, pod}, Value: v}
}

func TestSettleVMRuleLifecycle(t *testing.T) {
	b, r, now := newVMRuleBench(), vmTestRule(), time.Unix(1_700_000_000, 0)
	next := func() time.Time { now = now.Add(time.Minute); return now }

	st := b.tick(vmRead(r, sample("orders", "p1", 11), sample("orders", "p2", 12), sample("orders", "p3", 1)), next())
	if len(b.open) != 2 || b.notified != 2 || st.Open != 2 || st.Breached != 2 || st.Series != 3 {
		t.Fatalf("aynı servisin iki pod'u iki Problem olmalı: açık=%d bildirim=%d %+v", len(b.open), b.notified, st)
	}
	for _, p := range b.open {
		if p.Service != "orders" || p.Metric != "vm:queue_depth" || p.RuleID != "r1" || p.Kind != chstore.ProblemKindService || !strings.Contains(p.Description, "pod=p") {
			t.Fatalf("Problem: %+v", p)
		}
	}
	// Tazeleme: yeni satır ve yeni bildirim yok. p1 düzeldi, p2 sürüyor.
	b.tick(vmRead(r, sample("orders", "p1", 1), sample("orders", "p2", 20)), next())
	if len(b.all) != 2 || len(b.open) != 1 || b.notified != 2 {
		t.Fatalf("toplam=%d açık=%d bildirim=%d", len(b.all), len(b.open), b.notified)
	}
	// Veri yok ve okuma hatası: açık kalır, satır yeniden yazılır, ek bir kez.
	for range 2 {
		b.tick(vmRead(r), next())
	}
	for _, p := range b.open {
		if strings.Count(p.Description, vmRuleNoDataSuffix) != 1 {
			t.Fatalf("açıklama: %s", p.Description)
		}
	}
	if st := b.tick(vmRuleRead{rule: r, code: VMRuleTimeout}, next()); st.Open != 1 || len(b.open) != 1 {
		t.Fatalf("zaman aşımı Problem kapatmamalı: %+v", st)
	}
	// Yeniden ihlal eden p1 yeni satır alır; eski bölüm ezilmez.
	b.tick(vmRead(r, sample("orders", "p1", 30), sample("orders", "p2", 30)), next())
	if len(b.all) != 3 || len(b.open) != 2 {
		t.Fatalf("toplam=%d açık=%d", len(b.all), len(b.open))
	}
	// Tanım değişti: eski gruplar artık ölçülmüyor, kapanır.
	changed := r
	tg := *r.Target
	tg.GroupBy = []string{"service.name"}
	changed.Target = &tg
	b.tick(vmRead(changed, vmetrics.AlertSample{Group: []string{"orders"}, Value: 1}), next())
	if len(b.open) != 0 {
		t.Fatalf("eski tanımın Problem'i açık kaldı: %+v", b.open)
	}
}

func TestSettleVMRuleClearsPendingWhenDataStops(t *testing.T) {
	b, r, now := newVMRuleBench(), vmTestRule(), time.Unix(1_700_000_000, 0)
	r.ForSec = 120
	at := func(min int) time.Time { return now.Add(time.Duration(min) * time.Minute) }
	b.tick(vmRead(r, sample("a", "p", 11)), at(0))
	b.tick(vmRead(r), at(1))
	b.tick(vmRead(r, sample("a", "p", 11)), at(2))
	b.tick(vmRead(r, sample("a", "p", 11)), at(3))
	if len(b.all) != 0 {
		t.Fatal("veri boşluğundan sonra for yeniden başlamalı")
	}
	b.fail = true
	if st := b.tick(vmRead(r, sample("a", "p", 11)), at(4)); st.Open != 0 || b.notified != 0 {
		t.Fatalf("yazılamayan Problem bildirilmemeli: %+v", st)
	}
	b.fail = false
	if b.tick(vmRead(r, sample("a", "p", 11)), at(5)); len(b.open) != 1 || b.notified != 1 {
		t.Fatal("sonraki tikte açılmalı")
	}
}

func TestEvaluatorMatchesPreview(t *testing.T) {
	r := vmTestRule()
	r.ForSec, r.CooldownSec = 120, 240
	from, vals := time.Unix(1_700_000_040, 0), []float64{11, 11, 11, 5, 11, 11, 11, 11, 11, -1, -1, 11, 5, 5, 5, 5, 11, 11, 11, 11}
	b, s := newVMRuleBench(), vmetrics.AlertSeries{}
	for i, v := range vals {
		now := from.Add(time.Duration(i) * time.Minute)
		if v < 0 {
			b.tick(vmRead(r), now)
			continue
		}
		s.Points = append(s.Points, vmetrics.AlertPoint{T: now.Unix(), V: v})
		b.tick(vmRead(r, sample("a", "p", v)), now)
	}
	sim := SimulateVMRule([]vmetrics.AlertSeries{s}, r, "", from, from.Add(time.Duration(len(vals)-1)*time.Minute), 60)
	if sim.Opened != len(b.all) || sim.Opened != 3 || sim.OpenNow != len(b.open) {
		t.Fatalf("önizleme %d açılış, değerlendirici %d", sim.Opened, len(b.all))
	}
}

func fakeVM(t *testing.T, h http.HandlerFunc) *vmetrics.Service {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	s := vmetrics.New()
	s.Configure(vmetrics.Settings{BaseURL: srv.URL})
	return s
}

const vmEmpty = `{"status":"success","data":{"resultType":"vector","result":[]}}`

func TestReadVMRulesLimits(t *testing.T) {
	var calls atomic.Int64
	vm := fakeVM(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		_ = r.ParseForm()
		switch q := r.Form.Get("query"); {
		case strings.Contains(q, "too_many"):
			rows := make([]string, VMRuleMaxSeries+1)
			for i := range rows {
				rows[i] = fmt.Sprintf(`{"metric":{"pod":"p%d"},"value":[1,"99"]}`, i)
			}
			fmt.Fprintf(w, `{"status":"success","data":{"resultType":"vector","result":[%s]}}`, strings.Join(rows, ","))
		case strings.Contains(q, "broken"):
			w.WriteHeader(http.StatusUnprocessableEntity)
		default:
			fmt.Fprint(w, vmEmpty)
		}
	})
	rules := make([]chstore.AlertRule, VMRuleMaxRules+2)
	for i := range rules {
		rules[i] = vmTestRule()
		rules[i].ID = fmt.Sprint("r", i)
	}
	set := func(i int, metric string) { tg := *rules[i].Target; tg.MetricName = metric; rules[i].Target = &tg }
	set(0, "too_many")
	set(1, "broken")
	set(2, "") // elle bozulmuş satır
	reads := readVMRules(context.Background(), vm, rules, time.Now(), time.Minute)
	for i, want := range map[int]string{0: VMRuleTooMany, 1: VMRuleFailed, 2: VMRuleInvalid, 3: VMRuleNoData, VMRuleMaxRules: VMRuleOverLimit, VMRuleMaxRules + 1: VMRuleOverLimit} {
		if reads[i].code != want {
			t.Errorf("kural %d: %s, beklenen %s (%s)", i, reads[i].code, want, reads[i].msg)
		}
	}
	if len(reads[0].samples) != 0 || calls.Load() != VMRuleMaxRules-1 {
		t.Errorf("örnek=%d sorgu=%d", len(reads[0].samples), calls.Load())
	}
	// Atlanan ilk kural sonraki tikte sıranın başında.
	e := &Evaluator{}
	e.advanceVMRules(reads)
	if got := rotateVMRules(rules, e.vmRuleNext)[0].ID; got != fmt.Sprint("r", VMRuleMaxRules) {
		t.Errorf("sıradaki kural %s", got)
	}
	if rd := readVMRules(context.Background(), nil, rules[:1], time.Now(), time.Minute); rd[0].code != VMRuleNoBackend {
		t.Errorf("VM yok: %s", rd[0].code)
	}
}

func TestReadVMRulesBudget(t *testing.T) {
	vm := fakeVM(t, func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(3 * time.Second):
		}
	})
	rules := make([]chstore.AlertRule, vmRuleParallel+3)
	for i := range rules {
		rules[i] = vmTestRule()
	}
	reads := readVMRules(context.Background(), vm, rules, time.Now(), 50*time.Millisecond)
	if reads[0].code != VMRuleTimeout || reads[len(reads)-1].code != VMRuleOverBudget {
		t.Fatalf("ilk=%s son=%s", reads[0].code, reads[len(reads)-1].code)
	}
}

// Eski kurallar bu yola girmez; bu türden kural yoksa hiçbir iş başlamaz.
func TestVMRulesOfLeavesOthersAlone(t *testing.T) {
	off := vmTestRule()
	off.Enabled = false
	old := []chstore.AlertRule{off,
		{ID: "a", Metric: "error_rate", Enabled: true},
		{ID: "b", Metric: "kafka_lag_max", Enabled: true, Target: &chstore.RuleTarget{Kind: chstore.RuleTargetKafkaClient, Service: "x"}},
		{ID: "c", Metric: "log_query", LogQuery: "x", Enabled: true}}
	if (&Evaluator{}).startVMRules(context.Background(), old, time.Now()) != nil {
		t.Fatal("eski kural metrik kuralı yoluna girdi")
	}
	(&Evaluator{}).finishVMRules(context.Background(), nil) // store'a dokunmaz
	if got := vmRulesOf(append(old, vmTestRule())); len(got) != 1 || got[0].ID != "r1" {
		t.Fatalf("%+v", got)
	}
}

func TestPublishVMRuleStatus(t *testing.T) {
	c := newFakeStampCache()
	e := &Evaluator{stamps: c}
	e.publishVMRuleStatus(context.Background(), VMRuleStatuses{At: 7, Rules: map[string]VMRuleStatus{"r1": {Code: VMRuleTooMany, Message: "m"}}})
	b, ok, _ := c.Get(context.Background(), VMRuleStatusKey)
	var got VMRuleStatuses
	if !ok || json.Unmarshal(b, &got) != nil || got.At != 7 || got.Rules["r1"].Code != VMRuleTooMany {
		t.Fatalf("durum: %s", b)
	}
}

// Ölçümsüz geçen süre "kesintisiz ihlal" sayılmaz; tek tiklik zaman aşımı sayacı bozmaz.
func TestVMRuleMeasurementGapRestartsFor(t *testing.T) {
	t0 := time.Unix(1_700_000_000, 0)
	at := func(m int) time.Time { return t0.Add(time.Duration(m) * time.Minute) }
	r := vmTestRule()
	r.ForSec = 300
	breach := func() vmRuleRead { return vmRead(r, sample("a", "p", 11)) }
	run := func(minutes int, between func(b *vmRuleBench, m int)) *vmRuleBench {
		b := newVMRuleBench()
		b.tick(breach(), at(0))
		for m := 1; m < minutes; m++ {
			between(b, m)
		}
		b.tick(breach(), at(minutes))
		return b
	}
	timeout := func(b *vmRuleBench, m int) { b.tick(vmRuleRead{rule: r, code: VMRuleTimeout}, at(m)) }
	if b := run(60, timeout); len(b.all) != 0 {
		t.Error("59 dakika ölçüm yokken geçen süre for'a sayıldı")
	}
	if b := run(48*60, func(*vmRuleBench, int) {}); len(b.all) != 0 {
		t.Error("kapalı geçen süre for'a sayıldı")
	}
	b := run(60, timeout)
	for m := 61; m <= 65; m++ {
		b.tick(breach(), at(m))
	}
	if len(b.open) != 1 {
		t.Error("ölçüm dönünce for yeniden dolup açılmalı")
	}
	if b := run(5, func(b *vmRuleBench, m int) {
		if m == 3 {
			timeout(b, m)
		} else {
			b.tick(breach(), at(m))
		}
	}); len(b.open) != 1 {
		t.Error("tek tiklik zaman aşımı sayacı sıfırlamamalı")
	}
}

// Tik anı birkaç saniye oynasa da for'a tam eşit ihlal önizlemedeki gibi açılır.
func TestVMRuleTickJitterMatchesPreview(t *testing.T) {
	r := vmTestRule()
	r.ForSec = 300
	from := time.Unix(1_700_000_040, 0)
	b, s := newVMRuleBench(), vmetrics.AlertSeries{}
	for i := range 6 {
		late := time.Second
		if i == 0 {
			late = 2 * time.Second
		}
		now := from.Add(time.Duration(i) * time.Minute)
		s.Points = append(s.Points, vmetrics.AlertPoint{T: now.Unix(), V: 11})
		b.tick(vmRead(r, sample("a", "p", 11)), now.Add(late))
	}
	sim := SimulateVMRule([]vmetrics.AlertSeries{s}, r, "", from, from.Add(5*time.Minute), 60)
	if sim.Opened != 1 || len(b.all) != 1 {
		t.Fatalf("önizleme %d, değerlendirici %d", sim.Opened, len(b.all))
	}
	r.ForSec = 30 // kısa süre ilk ihlalde açılmaya dönüşmez
	if _, act := StepVMRule(VMRuleState{}, VMRuleSample{Present: true, Value: 11, RuleData: true}, r, from); act != VMRuleNone {
		t.Error("for=30 ilk ihlalde açılmamalı")
	}
}

// Ölçümü olmayan Problem yaşla şiddet kazanmaz (yükseltme yeniden bildirirdi);
// ihlali ölçülen kazanır, öteki kurallar etkilenmez.
func TestVMRuleHoldIsNotEscalated(t *testing.T) {
	b, r, now := newVMRuleBench(), vmTestRule(), time.Unix(1_700_000_000, 0)
	next := func(rd vmRuleRead) chstore.Problem {
		now = now.Add(time.Minute)
		b.e.vmRuleBreaching = nil // finishVMRules'un tik başı
		b.tick(rd, now)
		for _, p := range b.open {
			return p
		}
		t.Fatal("Problem kapandı")
		return chstore.Problem{}
	}
	next(vmRead(r, sample("a", "old", 11)))
	if p := next(vmRead(r, sample("a", "old", 12))); b.e.vmRuleUnmeasured(p.ID) {
		t.Error("ihlali ölçülen Problem yükseltilebilmeli")
	}
	for name, rd := range map[string]vmRuleRead{
		"pod gitti":   vmRead(r, sample("a", "new", 1)),
		"veri yok":    vmRead(r),
		"zaman aşımı": {rule: r, code: VMRuleTimeout},
	} {
		if p := next(rd); !b.e.vmRuleUnmeasured(p.ID) || p.Severity != "warning" {
			t.Errorf("%s: ölçümsüz Problem yükseltilebiliyor (%s)", name, p.Severity)
		}
	}
	// Süpürmenin yükselttiği şiddeti tazeleme geri indirmez.
	p := next(vmRead(r, sample("a", "old", 12)))
	p.Severity = "critical"
	b.open[p.ID] = p
	if p = next(vmRead(r, sample("a", "old", 13))); p.Severity != "critical" {
		t.Errorf("tazeleme şiddeti indirdi: %s", p.Severity)
	}
	if b.e.vmRuleUnmeasured("abc123") {
		t.Error("başka kuralın Problem'i bu kapıya girmemeli")
	}
}

// Lider değişince for sayacı sürer; eski liderin bayat belleği kullanılmaz.
func TestVMRuleRunSurvivesFailover(t *testing.T) {
	ctx, t0, r := context.Background(), time.Unix(1_700_000_000, 0), vmTestRule()
	c := newFakeStampCache()
	a, b := &Evaluator{stamps: c}, &Evaluator{stamps: c}
	at := func(m int) time.Time { return t0.Add(time.Duration(m) * time.Minute) }
	publish := func(e *Evaluator) {
		run := e.vmRuleRuns[r.ID]
		e.publishVMRuleStatus(ctx, VMRuleStatuses{Rules: map[string]VMRuleStatus{r.ID: {Code: VMRuleOK, MeasuredFrom: run.From.UnixNano(), MeasuredAt: run.At.UnixNano()}}})
	}
	a.vmRuleMeasured(r.ID, at(0))
	publish(a)
	for m := 1; m <= 9; m++ {
		b.loadVMRuleRuns(ctx)
		if from := b.vmRuleMeasured(r.ID, at(m)); !from.Equal(at(0)) {
			t.Fatalf("yeni lider ölçümü %s'den başlattı", from)
		}
		publish(b)
	}
	a.loadVMRuleRuns(ctx)
	if from := a.vmRuleMeasured(r.ID, at(10)); !from.Equal(at(0)) {
		t.Fatalf("geri gelen lider ölçümü %s'den başlattı", from)
	}
}

// Kapatılan kuralın bekleyen ihlali silinir, başka kuralınki kalır.
func TestVMRuleDisabledDropsPending(t *testing.T) {
	b, r := newVMRuleBench(), vmTestRule()
	r.ForSec = 300
	b.tick(vmRead(r, sample("a", "p", 11)), time.Unix(1_700_000_000, 0))
	other := breachKey{RuleID: "x", Service: "a"}
	b.e.breachSince[other] = time.Unix(1, 0)
	b.e.finishVMRules(context.Background(), nil)
	if _, ok := b.e.breachSince[other]; !ok || len(b.e.breachSince) != 1 || len(b.e.vmRuleRuns) != 0 {
		t.Fatalf("damgalar: %v, ölçüm: %v", b.e.breachSince, b.e.vmRuleRuns)
	}
}

// Metnin biçimi arayüzde İngilizceye çevrilir: değişirse
// frontend/src/lib/metricRuleProblem.ts ve testi de değişir.
func TestDescribeVMRule(t *testing.T) {
	r := vmTestRule()
	r.Target.MetricFilters = []chstore.RuleMetricFilter{{Key: "env", Op: "=", Value: "prod"}, {Key: "zone", Op: "!=", Value: "b"}}
	want := "Kuyruk · service.name=orders · pod=p1 — queue_depth (en yüksek) 11, eşik > 10, 300 sn pencere · süzgeç: env=prod zone!=b"
	if got := describeVMRule(r, []string{"orders", "p1"}, 11); got != want {
		t.Errorf("\n got %s\nwant %s", got, want)
	}
	if vmRuleNoDataSuffix != " · şu an veri gelmiyor" || vmRuleClusterSuffix != " · cluster'dan metrik gelmiyor" || vmRuleGoneSuffix != " · 1 saattir ölçüm gelmiyor (pod kaldırılmış olabilir)" || vmRuleChangedSuffix != " · kural tanımı değişti, bu grup artık ölçülmüyor" {
		t.Error("ek metni değişti")
	}
}

// Kayıp grup: öteki gruplar ölçülürken 1 saat sonra kapanır. Her dakika bir harf:
// "x" grup kayıp, "0" kuralın tamamı verisiz, "e" okunamadı, "+" ihlal. Beklenen:
// Problem'in kapandığı dakika (-1 = açık kaldı). Önizleme aynı diziden aynı kararı verir.
func TestVMRuleGoneGroupExpires(t *testing.T) {
	x := func(n int) string { return strings.Repeat("x", n) }
	from := time.Unix(1_700_000_040, 0)
	for _, c := range []struct {
		name, noData, minutes string
		closedAt              int
		liveOnly              bool // okuma hatası önizlemede yok
	}{
		{"59 dakika yetmez", "", "+" + x(60), -1, false},
		{"1 saat dolunca kapanır", chstore.VMNoDataKeep, "+" + x(61), 61, false},
		{"grup geri gelirse süre baştan", "", "+" + x(59) + "+" + x(60), -1, false},
		{"kural verisiz: açık kalır", "", "+" + strings.Repeat("0", 200), -1, false},
		{"araya giren tam kesinti süreyi baştan başlatır", "", "+" + x(50) + "0" + x(60), -1, false},
		{"kesintiden sonra 1 saat", "", "+" + x(50) + "0" + x(61), 112, false},
		{"okunamıyor: son ölçümden 3 saat", "", "+" + x(30) + strings.Repeat("e", 200), 210, true},
		{"okunamıyor: 3 saat dolmadı", "", "+" + x(30) + strings.Repeat("e", 179), -1, true},
		{"uzun okuma kesintisi süreyi baştan başlatır", "", "+" + x(50) + strings.Repeat("e", 30) + x(60), -1, true},
		{"tek tiklik zaman aşımı süreyi bozmaz", "", "+" + x(30) + "e" + x(30), 61, true},
		{"kapat seçiliyse hemen", chstore.VMNoDataResolve, "+x", 1, false},
	} {
		r := vmTestRule()
		r.Target.NoData = c.noData
		b, lost, other, closedAt := newVMRuleBench(), vmetrics.AlertSeries{}, vmetrics.AlertSeries{}, -1
		for i, m := range c.minutes {
			now := from.Add(time.Duration(i) * time.Minute)
			rd := vmRead(r)
			switch m {
			case 'e':
				rd.code = VMRuleTimeout
			case '+':
				rd = vmRead(r, sample("a", "old", 11), sample("a", "new", 1))
				lost.Points = append(lost.Points, vmetrics.AlertPoint{T: now.Unix(), V: 11})
			case 'x':
				rd = vmRead(r, sample("a", "new", 1))
			}
			if m == '+' || m == 'x' {
				other.Points = append(other.Points, vmetrics.AlertPoint{T: now.Unix(), V: 1})
			}
			if st := b.tick(rd, now); st.Open != len(b.open) {
				t.Errorf("%s: durum %d açık diyor, %d var", c.name, st.Open, len(b.open))
			}
			if closedAt < 0 && len(b.open) == 0 {
				closedAt = i
			}
		}
		if closedAt != c.closedAt || len(b.all) != 1 {
			t.Errorf("%s: kapanış %d, beklenen %d (Problem %d)", c.name, closedAt, c.closedAt, len(b.all))
		}
		for _, p := range b.all {
			want := c.closedAt >= 0 && c.noData != chstore.VMNoDataResolve && c.closedAt != 210 // 210: okunamadı gerekçesi
			if strings.HasSuffix(p.Description, vmRuleGoneSuffix) != want || want && strings.Contains(p.Description, vmRuleNoDataSuffix) {
				t.Errorf("%s: açıklama %s", c.name, p.Description)
			}
		}
		if c.liveOnly {
			continue
		}
		g := SimulateVMRule([]vmetrics.AlertSeries{lost, other}, r, "", from, from.Add(time.Duration(len(c.minutes)-1)*time.Minute), 60).Groups[0]
		if g.Opened != 1 || g.OpenNow != (c.closedAt < 0) || c.closedAt >= 0 && g.OpenSec != int64(c.closedAt)*60 {
			t.Errorf("%s: önizleme %+v", c.name, g)
		}
	}
}

// Kayıp süresi lider değişiminde sürer; bayat ya da kayıp damga yalnız uzatır.
func TestVMRuleGoneSurvivesFailover(t *testing.T) {
	ctx, r, t0 := context.Background(), vmTestRule(), time.Unix(1_700_000_000, 0)
	at := func(m int) time.Time { return t0.Add(time.Duration(m) * time.Minute) }
	gone := vmRead(r, sample("a", "new", 1))
	breach := vmRead(r, sample("a", "old", 11), sample("a", "new", 1))
	tick := func(b *vmRuleBench, rd vmRuleRead, m int, publish bool) {
		b.e.loadVMRuleRuns(ctx)
		st := b.tick(rd, at(m))
		b.e.vmRuleRuns[r.ID].stamp(&st)
		if publish {
			b.e.publishVMRuleStatus(ctx, VMRuleStatuses{Rules: map[string]VMRuleStatus{r.ID: st}})
		}
	}
	start := func() *vmRuleBench {
		b := newVMRuleBench()
		tick(b, breach, 0, true)
		for m := 1; m <= 40; m++ {
			tick(b, gone, m, true)
		}
		return b
	}
	leader := func(b *vmRuleBench) {
		b.e = &Evaluator{breachSince: map[breachKey]time.Time{}, lastResolved: map[breachKey]time.Time{}, stamps: b.e.stamps}
	}
	closes := func(b *vmRuleBench, from int) int {
		for m := from; m < from+200; m++ {
			if tick(b, gone, m, true); len(b.open) == 0 {
				return m
			}
		}
		return -1
	}

	b := start()
	leader(b)
	if m := closes(b, 41); m != 61 {
		t.Errorf("yeni lider %d. dakikada kapattı, beklenen 61", m)
	}
	b = start()
	leader(b)
	b.e.stamps = newFakeStampCache() // durum kayboldu
	if m := closes(b, 41); m != 101 {
		t.Errorf("damga kaybolunca %d. dakikada kapandı, beklenen 101", m)
	}
	// Grup başka liderde ölçüldü ama durum yayımlanamadı: eski damga kullanılmaz.
	b = start()
	old := b.e
	leader(b)
	tick(b, breach, 41, false)
	b.e = old
	if m := closes(b, 42); m != 102 {
		t.Errorf("bayat damgayla %d. dakikada kapandı, beklenen 102", m)
	}
	// Kapanış yazılamazsa Problem açık kalır, sonraki tikte kapanır.
	b = start()
	for m := 41; m <= 60; m++ {
		tick(b, gone, m, true)
	}
	b.fail = true
	tick(b, gone, 61, true)
	b.fail = false
	if len(b.open) != 1 || closes(b, 62) != 62 {
		t.Error("yazılamayan kapanış sonraki tikte yinelenmeli")
	}
}

// Cevapta olan ama değeri sonlu olmayan grup yaşıyor: "pod kaldırılmış" sayılıp
// kapanmaz, önizleme de aynı kararı verir. Sahte VM iki sorguya aynı diziyi döner.
func TestVMRuleNonFiniteGroupIsNotGone(t *testing.T) {
	from := time.Unix(1_700_000_040, 0)
	for _, c := range []struct {
		name, bad string // "" = grup cevapta yok
		back      int    // bu dakikadan sonra grup cevapta yok
		closedAt  int
	}{
		{"+Inf", "+Inf", 200, -1},
		{"NaN", "NaN", 200, -1},
		{"cevapta yok", "", 200, 61},
		{"+Inf bitince süre baştan", "+Inf", 30, 90},
	} {
		const minutes = 120
		value := func(m int) string {
			switch {
			case m == 0:
				return "11"
			case m < c.back:
				return c.bad
			}
			return ""
		}
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			_ = req.ParseForm()
			row := `{"metric":{"service_name":"a","pod":%q},%s}`
			if strings.HasSuffix(req.URL.Path, "query_range") {
				var old, other []string
				for m := range minutes {
					ts := from.Unix() + int64(m)*60
					if v := value(m); v != "" {
						old = append(old, fmt.Sprintf(`[%d,%q]`, ts, v))
					}
					other = append(other, fmt.Sprintf(`[%d,"1"]`, ts))
				}
				fmt.Fprintf(w, `{"status":"success","data":{"resultType":"matrix","result":[`+row+`,`+row+`]}}`,
					"old", `"values":[`+strings.Join(old, ",")+`]`, "new", `"values":[`+strings.Join(other, ",")+`]`)
				return
			}
			var ts float64
			_, _ = fmt.Sscan(req.Form.Get("time"), &ts)
			rows := fmt.Sprintf(row, "new", fmt.Sprintf(`"value":[%.0f,"1"]`, ts))
			if v := value(int(int64(ts)-from.Unix()) / 60); v != "" {
				rows += "," + fmt.Sprintf(row, "old", fmt.Sprintf(`"value":[%.0f,%q]`, ts, v))
			}
			fmt.Fprintf(w, `{"status":"success","data":{"resultType":"vector","result":[%s]}}`, rows)
		}))
		vm := vmetrics.New()
		vm.Configure(vmetrics.Settings{BaseURL: srv.URL})
		b, r, closedAt := newVMRuleBench(), vmTestRule(), -1
		for m := range minutes {
			now := from.Add(time.Duration(m) * time.Minute)
			rd := readVMRule(context.Background(), vm, r, 0, now)
			if rd.code != VMRuleOK {
				t.Fatalf("%s: %s %s", c.name, rd.code, rd.msg)
			}
			b.tick(rd, now)
			if closedAt < 0 && len(b.open) == 0 {
				closedAt = m
			}
		}
		if closedAt != c.closedAt || len(b.all) != 1 {
			t.Errorf("%s: kapanış %d, beklenen %d (Problem %d)", c.name, closedAt, c.closedAt, len(b.all))
		}
		to := from.Add((minutes - 1) * time.Minute)
		series, err := vm.AlertRange(context.Background(), *r.Target, r.WindowSec, from, to, 60, 10)
		if err != nil {
			t.Fatal(err)
		}
		g := SimulateVMRule(series, r, "", from, to, 60).Groups[0]
		if g.Opened != 1 || g.OpenNow != (c.closedAt < 0) || c.closedAt >= 0 && g.OpenSec != int64(c.closedAt)*60 {
			t.Errorf("%s: önizleme %+v", c.name, g)
		}
		srv.Close()
	}
}

// Bilinen sınır (docs/DECISIONS.md): gruplamada cluster etiketi yoksa kesilen kaynak
// ayırt edilemez, kaybolan bütün grupların Problem'leri 1 saat sonra kapanır.
func TestVMRuleGoneClosesEveryLostGroup(t *testing.T) {
	b, r, t0 := newVMRuleBench(), vmTestRule(), time.Unix(1_700_000_000, 0)
	b.tick(vmRead(r, sample("a", "p1", 11), sample("a", "p2", 11), sample("b", "p3", 11)), t0)
	for m := 1; m <= 61; m++ {
		if len(b.open) != 3 {
			t.Fatalf("%d. dakikadan önce kapandı", m)
		}
		b.tick(vmRead(r, sample("b", "p3", 11)), t0.Add(time.Duration(m)*time.Minute))
	}
	if len(b.open) != 1 {
		t.Errorf("açık %d, beklenen yalnız ölçülen grup", len(b.open))
	}
}

func clusterRule() chstore.AlertRule {
	r := vmTestRule()
	r.Target.GroupBy = []string{"k8s.cluster.name", "pod"}
	return r
}

// Cluster'ın metriği kesilince Problem açık kalır, yenilenen pod'unki 1 saatte
// kapanır. Her dakika bir harf: "+" ihlal, "x" pod kayıp ve cluster ölçülüyor,
// "i" pod kayıp ve cluster'ın öteki grubu sonlu değil, "c" cluster kesik, "0"
// kuralın tamamı verisiz, "T" cevap seri tavanını aştı, "n" değer normale döndü.
// Önizleme aynı kararı verir. Etiket bilinen addan ya da Ayarlar'daki eşlemeden.
func TestVMRuleClusterLostKeepsProblem(t *testing.T) {
	for _, l := range []struct{ groupBy, mapped string }{{"k8s.cluster.name", ""}, {"site", "site"}} {
		t.Run(l.groupBy, func(t *testing.T) { testVMRuleClusterLost(t, l.groupBy, l.mapped) })
	}
}

func testVMRuleClusterLost(t *testing.T, groupBy, mapped string) {
	vm := vmetrics.New()
	vm.Configure(vmetrics.Settings{LabelMap: vmetrics.LabelMap{Cluster: mapped}})
	rep := strings.Repeat
	from := time.Unix(1_700_000_040, 0)
	for _, c := range []struct {
		name, cluster, noData, minutes string
		closedAt                       int
		suffix                         string
	}{
		{"cluster kesik: açık kalır", "c1", "", "+" + rep("c", 300), -1, vmRuleClusterSuffix},
		{"pod yenilendi: 1 saatte kapanır", "c1", "", "+" + rep("x", 61), 61, vmRuleGoneSuffix},
		{"sonlu olmayan grup cluster'ı yaşatır", "c1", "", "+" + rep("i", 61), 61, vmRuleGoneSuffix},
		{"cluster dönünce süre baştan", "c1", "", "+" + rep("x", 50) + rep("c", 5) + rep("x", 60), -1, vmRuleNoDataSuffix},
		{"cluster döndükten 1 saat sonra kapanır", "c1", "", "+" + rep("x", 50) + rep("c", 5) + rep("x", 61), 116, vmRuleGoneSuffix},
		{"tam kesinti genel metne döner", "c1", "", "+" + rep("c", 5) + "0", -1, vmRuleNoDataSuffix},
		{"kesilmiş cevap metni ve kararı değiştirmez", "c1", "", "+" + rep("c", 70) + rep("T", 200), -1, vmRuleClusterSuffix},
		{"pod geri gelirse ek kalkar", "c1", "", "+" + rep("c", 5) + "+", -1, "pencere"},
		{"normale dönerek kapanınca ek kalkar", "c1", "", "+" + rep("c", 5) + "n", 6, "pencere"},
		{"tam kesintiden normale dönünce ek kalkar", "c1", "", "+0n", 2, "pencere"},
		{"kapat seçiliyse hemen", "c1", chstore.VMNoDataResolve, "+c", 1, "pencere"},
		{"cluster etiketi boş: bugünkü davranış", "", "", "+" + rep("c", 61), 61, vmRuleGoneSuffix},
	} {
		r := clusterRule()
		r.Target.GroupBy[0], r.Target.NoData = groupBy, c.noData
		b, closedAt := newVMRuleBench(), -1
		b.e.vmetrics = vm
		lost := vmetrics.AlertSeries{Group: []string{c.cluster, "old"}}
		mate := vmetrics.AlertSeries{Group: []string{c.cluster, "new"}}
		other := vmetrics.AlertSeries{Group: []string{"c2", "p"}}
		for i, m := range c.minutes {
			now := from.Add(time.Duration(i) * time.Minute)
			var got []vmetrics.AlertSample
			add := func(s *vmetrics.AlertSeries, v float64) {
				s.Points = append(s.Points, vmetrics.AlertPoint{T: now.Unix(), V: v})
				got = append(got, vmetrics.AlertSample{Group: s.Group, Value: v})
			}
			if m != '0' && m != 'T' {
				add(&other, 1)
			}
			if m == '+' {
				add(&lost, 11)
			}
			if m == 'n' {
				add(&lost, 1)
			}
			if m == '+' || m == 'x' {
				add(&mate, 1)
			}
			rd := vmRead(r, got...)
			switch m {
			case 'i':
				mate.NonFinite = append(mate.NonFinite, now.Unix())
				rd.nonFinite = [][]string{mate.Group}
			case 'T':
				rd.code = VMRuleTooMany
			}
			b.tick(rd, now)
			if closedAt < 0 && len(b.open) == 0 {
				closedAt = i
			}
		}
		if closedAt != c.closedAt || len(b.all) != 1 || b.notified != 1 {
			t.Errorf("%s: kapanış %d, beklenen %d (Problem %d)", c.name, closedAt, c.closedAt, len(b.all))
		}
		for _, p := range b.all {
			if want := describeVMRule(r, lost.Group, 11) + strings.TrimPrefix(c.suffix, "pencere"); p.Description != want {
				t.Errorf("%s:\n got %s\nwant %s", c.name, p.Description, want)
			}
		}
		g := SimulateVMRule([]vmetrics.AlertSeries{lost, mate, other}, r, mapped, from, from.Add(time.Duration(len([]rune(c.minutes))-1)*time.Minute), 60).Groups[0]
		if g.Opened != 1 || g.OpenNow != (c.closedAt < 0) || c.closedAt >= 0 && g.OpenSec != int64(c.closedAt)*60 {
			t.Errorf("%s: önizleme %+v", c.name, g)
		}
	}
}

// Cluster kesikken lider değişir: yeni lider de açık tutar. Eski liderin kesintiden
// önceki kayıp damgası cluster dönünce kullanılmaz.
func TestVMRuleClusterLostSurvivesFailover(t *testing.T) {
	ctx, r, t0 := context.Background(), clusterRule(), time.Unix(1_700_000_000, 0)
	row := func(cluster, pod string, v float64) vmetrics.AlertSample {
		return vmetrics.AlertSample{Group: []string{cluster, pod}, Value: v}
	}
	cut := vmRead(r, row("c2", "p", 1))
	back := vmRead(r, row("c2", "p", 1), row("c1", "new", 1))
	b := newVMRuleBench()
	tick := func(rd vmRuleRead, m int) VMRuleStatus {
		b.e.loadVMRuleRuns(ctx)
		st := b.tick(rd, t0.Add(time.Duration(m)*time.Minute))
		b.e.vmRuleRuns[r.ID].stamp(&st)
		b.e.publishVMRuleStatus(ctx, VMRuleStatuses{Rules: map[string]VMRuleStatus{r.ID: st}})
		return st
	}
	tick(vmRead(r, row("c1", "old", 11), row("c2", "p", 1)), 0)
	for m := 1; m <= 40; m++ {
		tick(back, m)
	}
	old := b.e
	b.e = &Evaluator{breachSince: map[breachKey]time.Time{}, lastResolved: map[breachKey]time.Time{}, stamps: old.stamps}
	for m := 41; m <= 140; m++ {
		if st := tick(cut, m); len(st.Gone) != 0 || st.Open != 1 {
			t.Fatalf("%d. dakika: kesik cluster'ın grubu kayıp yayımlandı: %+v", m, st)
		}
	}
	b.e = old
	for m := 141; m <= 200; m++ {
		if st := tick(back, m); len(st.Gone) != 1 || len(b.open) != 1 {
			t.Fatalf("%d. dakika: süre cluster dönünce baştan sayılmalı: %+v", m, st)
		}
	}
	if tick(back, 201); len(b.open) != 0 {
		t.Error("cluster döndükten 1 saat sonra kapanmalı")
	}
}

// Grup, açıklamadan anahtarıyla doğrulanarak okunur; ad ve değer ayraç içerebilir.
func TestVMRuleGroupOf(t *testing.T) {
	r := clusterRule()
	r.Name = "A · k8s.cluster.name=x — queue_depth ("
	sig := chstore.VMRuleSignature(*r.Target)
	for _, g := range [][]string{{"c1", "p1"}, {"", "p1"}, {"c · pod=1", "p — queue_depth (1"}} {
		desc := describeVMRule(r, g, 11) + vmRuleNoDataSuffix
		if got := vmRuleGroupOf(desc, *r.Target, sig, chstore.VMRuleGroupKey(sig, g)); fmt.Sprint(got) != fmt.Sprint(g) {
			t.Errorf("got %q want %q", got, g)
		}
	}
	if got := vmRuleGroupOf("başka metin", *r.Target, sig, "x"); got != nil {
		t.Errorf("tanınmayan metin: %q", got)
	}
}
