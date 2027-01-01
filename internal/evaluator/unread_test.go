package evaluator

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/anomaly"
	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/logstore"
	"github.com/cilcenk/coremetry/internal/vmetrics"
)

func TestSweepStep(t *testing.T) {
	t0 := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	e := &Evaluator{unread: newUnreadSet()}
	e.markUnreadRule("log-1", chstore.HoldUnread)
	e.markUnreadRule("kafka-1", chstore.HoldNoData)
	e.markUnreadPair("err", "orders-api", false)
	e.markUnreadPair("lat", "orders-api", true)
	e.markUnreadPrefix("slo:")
	vm := "p99 = 900 · kaynak: VictoriaMetrics (örneklenmemiş)"

	for name, c := range map[string]struct {
		rule, svc, desc string
		age             time.Duration
		want            string // "" = kapanır "source silent"
	}{
		"log kuralı okunamadı":           {"log-1", "", "log", 4 * time.Minute, "ölçüm okunamıyor"},
		"Kafka verisi kesildi":           {"kafka-1", "orders-api", "lag", 4 * time.Minute, "ölçüm gelmiyor"},
		"karma kural, okunamayan servis": {"err", "orders-api", "x", 4 * time.Minute, "ölçüm okunamıyor"},
		"karma kural, gerçekten giden":   {"err", "cart-api", "x", 4 * time.Minute, ""},
		"VM satırı, VM okunamadı":        {"lat", "orders-api", vm, 4 * time.Minute, "ölçüm okunamıyor"},
		"span satırı, VM okunamadı":      {"lat", "orders-api", "x", 4 * time.Minute, ""},
		"önek":                           {"slo:s1:critical", "orders-api", "x", 4 * time.Minute, "ölçüm okunamıyor"},
		"silinen ya da kapatılan kural":  {"deleted", "orders-api", "x", 4 * time.Minute, ""},
		"3 saat doldu":                   {"log-1", "", "log", 3 * time.Hour, "ölçüm 3 saattir okunamıyor"},
		"Kafka 3 saat doldu":             {"kafka-1", "", "lag", 3 * time.Hour, "3 saattir ölçüm gelmiyor"},
	} {
		p := chstore.Problem{ID: "p", RuleID: c.rule, Service: c.svc, Status: "open", Description: c.desc, UpdatedAt: t0.Add(-c.age)}
		got, closed := e.unread.sweepStep(p, t0)
		expired := c.age >= chstore.ProblemHoldMax
		if c.want == "" {
			if !closed || got.Description != appendStaleSuffix(c.desc) {
				t.Errorf("%s: %v %q", name, closed, got.Description)
			}
			continue
		}
		if closed != expired || !strings.Contains(got.Description, c.want) || strings.Contains(got.Description, "source silent") {
			t.Errorf("%s: kapandı=%v %q", name, closed, got.Description)
		}
	}

	// Yeni lider: set boş başlar ama damga satırda; kural sonra silinirse bugünkü kapanış.
	p := chstore.Problem{ID: "p", RuleID: "log-1", Status: "open", Description: "log", UpdatedAt: t0}
	p, _ = e.unread.sweepStep(p, t0.Add(4*time.Minute))
	e2 := &Evaluator{unread: newUnreadSet()}
	if got, closed := e2.unread.sweepStep(p, t0.Add(time.Hour)); !closed || got.Description != appendStaleSuffix("log") {
		t.Errorf("silinen kuralın notlu satırı: %v %q", closed, got.Description)
	}
	e2.markUnreadRule("log-1", chstore.HoldUnread)
	p.UpdatedAt = t0.Add(3 * time.Hour)
	if _, closed := e2.unread.sweepStep(p, t0.Add(3*time.Hour+time.Minute)); !closed {
		t.Error("süre yeni liderde baştan başladı")
	}
	// Hiçbir şey değerlendirilmeyen tik: her bayat satır bekler.
	e2.markUnreadPrefix("")
	if _, closed := e2.unread.sweepStep(chstore.Problem{RuleID: "x", Status: "open", UpdatedAt: t0}, t0.Add(4*time.Minute)); closed {
		t.Error("kural listesi okunamadıysa satır kapanmaz")
	}
}

func TestUnmeasuredIsNotEscalated(t *testing.T) {
	e := &Evaluator{unread: newUnreadSet()}
	p := chstore.Problem{ID: "p", RuleID: "r", Service: "orders-api", Status: "open", Description: "x"}
	if e.unmeasured(p) {
		t.Error("ölçülen satır yükseltilebilmeli")
	}
	e.markUnreadPair("r", "orders-api", false)
	if !e.unmeasured(p) {
		t.Error("bu tik okunamayan satır yükseltilmez")
	}
	e.unread = newUnreadSet()
	p, _ = chstore.StepProblemHold(p, chstore.HoldUnread, time.Time{}, time.Now())
	if !e.unmeasured(p) {
		t.Error("notlu satır yükseltilmez")
	}
}

func TestLowerBoundVerdict(t *testing.T) {
	for _, c := range []struct {
		cmp            string
		breached, want bool
	}{{">", true, true}, {">", false, false}, {">=", true, true}, {"<", true, false}, {"<", false, true}, {"==", true, false}} {
		if got := lowerBoundVerdict(c.cmp, c.breached); got != c.want {
			t.Errorf("%s ihlal=%v: %v", c.cmp, c.breached, got)
		}
	}
}

func TestVMRuleUnreadHold(t *testing.T) {
	b, r, now := newVMRuleBench(), vmTestRule(), time.Unix(1_800_000_000, 0)
	tick := func(rd vmRuleRead, d time.Duration) chstore.Problem {
		now = now.Add(d)
		b.e.vmRuleBreaching = nil
		b.tick(rd, now)
		for _, p := range b.all {
			return p
		}
		return chstore.Problem{}
	}
	tick(vmRead(r, sample("a", "x", 11)), time.Minute)
	open := tick(vmRead(r, sample("a", "x", 11)), time.Minute)
	if open.Status != "open" {
		t.Fatalf("açılmadı: %+v", open)
	}
	failed := vmRuleRead{rule: r, code: VMRulePartial}
	if p := tick(failed, time.Minute); p.Status != "open" || !chstore.ProblemHeld(p.Description) {
		t.Fatalf("kısmi cevapta: %s %q", p.Status, p.Description)
	}
	if p := tick(vmRead(r, sample("a", "x", 12)), time.Minute); p.Status != "open" || chstore.ProblemHeld(p.Description) {
		t.Fatalf("ölçüm gelince not düşmeli: %q", p.Description)
	}
	tick(failed, time.Minute)
	p := tick(failed, 3*time.Hour)
	if p.Status != "resolved" || !strings.Contains(p.Description, "3 saattir okunamıyor") || b.notified != 1 {
		t.Fatalf("3 saat: %s %q bildirim=%d", p.Status, p.Description, b.notified)
	}
}

func TestSvcSlowSettleHold(t *testing.T) {
	now := time.Now()
	row := chstore.Problem{ID: "p", Service: "orders-api", Status: "open", Description: "yavaş"}
	member := chstore.Problem{ID: "m", Service: "cart-api", Status: "open", Description: "üye"}
	isM := func(p chstore.Problem) bool { return p.ID == "m" }
	a := svcSlowActions{Keep: []chstore.Problem{row, member}}
	a.settleHold(true, isM, now)
	if len(a.Keep) != 2 || !chstore.ProblemHeld(a.Keep[0].Description) || a.Keep[1].Description != "üye" {
		t.Fatalf("okunamadı: %+v", a.Keep)
	}
	a.settleHold(true, isM, now.Add(chstore.ProblemHoldMax+time.Minute))
	if len(a.Keep) != 1 || len(a.Resolve) != 1 || a.Resolve[0].Status != "resolved" {
		t.Fatalf("süre sonu: %+v", a)
	}
	held, _ := chstore.StepProblemHold(row, chstore.HoldUnread, now, now)
	a = svcSlowActions{Keep: []chstore.Problem{held}}
	a.settleHold(false, isM, now)
	if a.Keep[0].Description != "yavaş" {
		t.Errorf("ölçüldü, not kaldı: %q", a.Keep[0].Description)
	}
}

func TestHoldUnreadWritesRows(t *testing.T) {
	now := time.Now()
	old, _ := chstore.StepProblemHold(chstore.Problem{ID: "old", Status: "open", Description: "a"}, chstore.HoldUnread, now.Add(-3*time.Hour+time.Minute), now.Add(-time.Hour))
	got := map[string]chstore.Problem{}
	n := (&Evaluator{}).holdUnread(context.Background(), func(_ context.Context, p chstore.Problem) error { got[p.ID] = p; return nil },
		[]chstore.Problem{{ID: "new", Status: "open", Description: "b"}, old}, time.Time{}, now.Add(time.Minute))
	if n != 1 || got["new"].Status != "open" || got["old"].Status != "resolved" {
		t.Errorf("açık=%d %+v", n, got)
	}
}

// fakeLogs — yalnız Search; öteki çağrılar nil arayüzde düşer.
type fakeLogs struct {
	logstore.Store
	page *logstore.Page
	err  error
}

func (f fakeLogs) Backend() string { return "elasticsearch" }
func (f fakeLogs) Search(context.Context, logstore.Filter) (*logstore.Page, error) {
	return f.page, f.err
}

func TestLogQueryUnread(t *testing.T) {
	for name, c := range map[string]struct {
		cmp string
		f   fakeLogs
	}{
		"hata":                {">", fakeLogs{err: errors.New("timeout")}},
		"kısmi, eşik altı":    {">", fakeLogs{page: &logstore.Page{Total: 1, Partial: true}}},
		"kısmi, < ihlal gibi": {"<", fakeLogs{page: &logstore.Page{Total: 1, Partial: true}}},
	} {
		e := &Evaluator{unread: newUnreadSet(), logs: c.f}
		e.evaluateLogQuery(context.Background(), chstore.AlertRule{ID: "r", Metric: "log_query", Comparator: c.cmp, Threshold: 5, LogQuery: "hata"})
		if reason, ok := e.unread.of(chstore.Problem{RuleID: "r"}); !ok || reason != chstore.HoldUnread {
			t.Errorf("%s: işaret yok", name)
		}
	}
}

func TestKafkaTargetUnread(t *testing.T) {
	points := func(ages ...time.Duration) string {
		var vs []string
		for _, a := range ages {
			vs = append(vs, fmt.Sprintf(`[%d,"1"]`, time.Now().Add(-a).Unix()))
		}
		return `{"status":"success","data":{"resultType":"matrix","result":[{"metric":{},"values":[` + strings.Join(vs, ",") + `]}]}}`
	}
	for name, c := range map[string]struct {
		status int
		body   string
		want   chstore.HoldReason
	}{
		"VM hatası":                       {500, "", chstore.HoldUnread},
		"kısmi cevap":                     {200, `{"status":"success","isPartial":true,"data":{"resultType":"matrix","result":[]}}`, chstore.HoldUnread},
		"veri gelmiyor":                   {200, `{"status":"success","data":{"resultType":"matrix","result":[]}}`, chstore.HoldNoData},
		"akış kesildi, pencere boşalıyor": {200, points(5*time.Minute, 4*time.Minute), chstore.HoldNoData},
		"seyrek ama süren akış":           {200, points(4*time.Minute, time.Minute), ""},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(c.status)
			_, _ = w.Write([]byte(c.body))
		}))
		t.Cleanup(srv.Close)
		vm := vmetrics.New()
		vm.Configure(vmetrics.Settings{Enabled: true, BaseURL: srv.URL})
		e := &Evaluator{unread: newUnreadSet(), vmetrics: vm, breachSince: map[breachKey]time.Time{}, lastResolved: map[breachKey]time.Time{}}
		r := chstore.AlertRule{ID: "k", Metric: "kafka_lag_max", Comparator: ">", Threshold: 100, WindowSec: 300, MinSamples: 3,
			Target: &chstore.RuleTarget{Kind: chstore.RuleTargetKafkaClient, Service: "orders-api", ClientID: "c1"}}
		e.evaluateKafkaTargetRule(vmetrics.WithStrictPartial(context.Background()), r, chstore.NewOpenProblems(nil))
		if reason, ok := e.unread.of(chstore.Problem{RuleID: "k"}); ok != (c.want != "") || reason != c.want {
			t.Errorf("%s: %q %v", name, reason, ok)
		}
	}
}

// Ölçüm kesilirken damga silinir; ihlalle dönen ölçüm açık satırı bekletmeden
// tazeler, açık satır yoksa for süresi baştan sayılır.
func TestSustainPending(t *testing.T) {
	ctx, t0, key := context.Background(), time.Now(), breachKey{RuleID: "k", Service: "orders-api"}
	e := &Evaluator{breachSince: map[breachKey]time.Time{}, stamps: newFakeStampCache()}
	for _, c := range []struct {
		name                    string
		breached, hasOpen, want bool
		at                      time.Duration
	}{
		{"ilk ihlal bekler", true, false, true, 0},
		{"süre içinde bekler", true, false, true, 4 * time.Minute},
		{"süre doldu, açılır", true, false, false, 5 * time.Minute},
		{"düzeldi", false, true, false, 6 * time.Minute},
		{"damgasız ihlal, satır açık", true, true, false, 7 * time.Minute},
		{"satır elle kapatıldı", true, false, true, 8 * time.Minute},
	} {
		if got := e.sustainPending(ctx, key, c.breached, c.hasOpen, 300, t0.Add(c.at)); got != c.want {
			t.Errorf("%s: %v", c.name, got)
		}
	}
	if e.sustainPending(ctx, key, true, false, 0, t0) {
		t.Error("for süresi yoksa beklenmez")
	}
}

func TestBlindRecovery(t *testing.T) {
	vmRow := chstore.Problem{Description: "p99 = 900 · kaynak: VictoriaMetrics (örneklenmemiş)"}
	down := anomaly.AlertSource{Reason: "VictoriaMetrics okunamadı (okunamadı ≠ yok): timeout"}
	for name, c := range map[string]struct {
		src  anomaly.AlertSource
		row  chstore.Problem
		want bool
	}{
		"VM okundu":                   {anomaly.AlertSource{VM: true}, vmRow, false},
		"VM okunamadı, VM satırı":     {down, vmRow, true},
		"VM okunamadı, span satırı":   {down, chstore.Problem{Description: "x"}, false},
		"VM ayarla kapalı, VM satırı": {anomaly.AlertSource{Reason: "kapalı"}, vmRow, false},
	} {
		if got := blindRecovery(c.src, c.row); got != c.want {
			t.Errorf("%s: %v", name, got)
		}
	}
}

func TestWatcherRetryDue(t *testing.T) {
	t0 := time.Now()
	if watcherRetryDue(t0, t0.Add(4*time.Minute)) || !watcherRetryDue(t0, t0.Add(5*time.Minute-time.Second)) {
		t.Error("bekleyen watch 5 dakikada bir yeniden okunur")
	}
}

// Kablolama (repo deseni): her okuma-hatası dalı işaret bırakır ya da bekletir.
func TestUnreadWiring(t *testing.T) {
	for file, want := range map[string]map[string]int{
		"evaluator.go":          {"e.holdAllStale(tickCtx)": 1, "e.markUnreadRule(r.ID, chstore.HoldUnread)": 3, "blindRecovery(m.src, *open)": 1, "e.unread = newUnreadSet()": 1, "e.markUnreadPair(r.ID, service, ": 2},
		"alert_target.go":       {"e.markUnreadRule(r.ID, chstore.HoldUnread)": 2, "e.markUnreadRule(r.ID, chstore.HoldNoData)": 1},
		"alert_target_route.go": {"e.markUnreadRule(r.ID, chstore.HoldUnread)": 1},
		"fatal_exception.go":    {"e.markUnreadRule(fatalExcRuleID, ": 1},
		"app_oom.go":            {"e.markUnreadRule(chstore.RuleAppOOM, ": 2, "e.markUnreadRule(chstore.RuleDBMissing, ": 1},
		"shared_exception.go":   {"e.markUnreadRule(sharedBurstRuleID, ": 1},
		"selfhealth.go":         {"e.markUnreadRule(id, chstore.HoldUnread)": 2},
		"runtime_dotnet.go":     {"e.markUnreadPrefix(dotnetRulePrefix)": 1, "e.markUnreadPair(p.RuleID, p.Service, false)": 1},
		"runtime_pods.go":       {"e.markUnread": 3},
		"slo_burn.go":           {"e.markUnread": 3},
		"db_capacity.go":        {"e.markUnread": 3},
		"db_slow_statement.go":  {"e.markUnread": 2},
		"host_disk.go":          {"e.holdUnread(": 1, "e.markUnreadRule(chstore.RuleHostDisk, ": 1},
		"host_service.go":       {"e.holdUnread(": 1, "e.markUnreadRule(chstore.RuleHostService, ": 1},
		"iis_pool.go":           {"e.holdUnread(": 1, "e.markUnreadRule(chstore.RuleIISPool, ": 1},
	} {
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for call, n := range want {
			if got := strings.Count(string(b), call); got != n {
				t.Errorf("%s: %q %d kez, beklenen %d", file, call, got, n)
			}
		}
	}
}
