package notify

// Problem motoru v2 `on` iken eski ailelerin açılışı düşer ve kaydedilir
// (engine_gate.go). Pencere açık: kapıdan geçen Problem bakım kaydı bırakır.

import (
	"context"
	"errors"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

func gateRig(t *testing.T, mode string) (*maintRig, *Notifier, *[]chstore.EngineDropped) {
	t.Cleanup(chstore.SetProblemEngineModeForTest(mode))
	r := newMaintRig(t, "slack")
	n := r.attach(New(nil))
	r.wins = []chstore.MaintenanceWindow{r.window(-time.Hour, time.Hour)}
	var drops []chstore.EngineDropped
	n.engine.put = func(_ context.Context, d chstore.EngineDropped) error { drops = append(drops, d); return nil }
	return r, n, &drops
}

var gateRules = []string{"anomaly-auto:svc:orders", "exception-storm", "exception:shared-dependency:db", "monitor:m1", "anomaly:ext:kaynak-a",
	"u-123", "builtin-http-p99-5s", "slo:x", "self-channel-broken", "pm:error"}

func passed(t *testing.T, mode string) ([]string, []chstore.EngineDropped) {
	r, n, drops := gateRig(t, mode)
	for _, rule := range gateRules {
		p := holdProblem("p-"+rule, time.Second)
		p.RuleID = rule
		r.open(n, context.Background(), p)
	}
	var out []string
	for m := range maps.Keys(r.notices) {
		out = append(out, m.ProblemID[2:])
	}
	slices.Sort(out)
	return out, *drops
}

// Kullanıcı kuralı, SLO, öz sağlık ve exception grubunun kendi bildirimi `on`
// kipinde de aynen gider.
func TestEngineGateByFamily(t *testing.T) {
	all := slices.Sorted(slices.Values(gateRules))
	for _, mode := range []string{chstore.ProblemEngineOff, chstore.ProblemEngineShadowMode} {
		if got, drops := passed(t, mode); !slices.Equal(got, all) || len(drops) != 0 {
			t.Errorf("%s: geçen %v, düşen %v", mode, got, drops)
		}
	}
	got, drops := passed(t, chstore.ProblemEngineOn)
	want := slices.Sorted(slices.Values([]string{"u-123", "builtin-http-p99-5s", "slo:x", "self-channel-broken", "pm:error"}))
	if !slices.Equal(got, want) || len(drops) != len(all)-len(want) {
		t.Errorf("on: geçen %v, düşen %v", got, drops)
	}
	// Exception grubu bakım kaydı bırakmaz (kendi döngüsü yineler): kapı doğrudan.
	_, n, exDrops := gateRig(t, chstore.ProblemEngineOn)
	g := exceptionGroupProblem(chstore.ExceptionGroup{Fingerprint: "ab", Service: "orders"}, "new", "P1", "patlama")
	if !n.engineGate(context.Background(), g) || len(*exDrops) != 0 {
		t.Errorf("exception grubu %s kapıya takıldı", g.RuleID)
	}
}

func TestEngineGateRecordsOpeningOnce(t *testing.T) {
	r, n, drops := gateRig(t, chstore.ProblemEngineOn)
	p := holdProblem("p-1", time.Second)
	p.RuleID = "anomaly-auto:svc:orders"
	for range 3 { // açık Problem her tikte yeniden gelir
		r.open(n, context.Background(), p)
	}
	r.open(n, WithRefire(context.Background()), p) // yükseliş açılış değildir
	if len(*drops) != 1 || (*drops)[0].ProblemID != "p-1" || (*drops)[0].StartedAt != p.StartedAt {
		t.Fatalf("kayıt: %+v", *drops)
	}
	p.StartedAt++ // yeniden açıldı
	r.open(n, context.Background(), p)
	if len(*drops) != 2 {
		t.Errorf("yeni açılış kaydedilmedi: %+v", *drops)
	}
	resolved := p
	resolved.Status = "resolved"
	if !n.engineGate(context.Background(), resolved) {
		t.Error("ÇÖZÜLDÜ kapıya takıldı") // daha önce bildirilmiş satırın kapanışı gider
	}

	calls := 0
	n.engine.put = func(context.Context, chstore.EngineDropped) error { calls++; return errors.New("yok") }
	p.ID = "p-2"
	if n.engineGate(context.Background(), p) || calls != 3 {
		t.Errorf("yazılamayan kayıt: %d deneme", calls)
	}
	if n.engineGate(context.Background(), p); calls != 6 {
		t.Errorf("sonraki çağrı yeniden denemedi: %d", calls)
	}
}

// P2 → P1: ikisi de critical'dır; tekrar tabanı yükselişi yutmamalı.
func TestEngineRaisePassesRepeatFloor(t *testing.T) {
	r, n, _ := gateRig(t, chstore.ProblemEngineOn)
	p := holdProblem("pm:ab:1", time.Second)
	p.RuleID, p.Severity = "pm:error", "critical"
	send := func() bool {
		ok, _ := n.allowChannelSend(p.ID, "c0", p.Status, p.Severity, p.StartedAt)
		return ok
	}
	if !send() || send() {
		t.Fatal("tekrar tabanı beklenen gibi değil")
	}
	r.open(n, context.Background(), p)
	if send() {
		t.Error("yükseliş olmayan tekrar gitti")
	}
	r.open(n, WithRefire(context.Background()), p)
	if !send() {
		t.Error("P1'e yükseliş yutuldu")
	}
}

// Operatör kararı (2026-12-31): exception grubunun kendi bildirimi ve P1 maili `on`
// kipinde de bugünkü gibi gider; kapı ikisini de tutmaz, düşen açılış yazmaz.
func TestEngineOnKeepsExceptionAlerts(t *testing.T) {
	ctx := context.Background()
	now := time.Now()
	resolved := now.Add(-time.Hour).UnixNano()
	g := chstore.ExceptionGroup{Fingerprint: "a1b2c3d4", Type: "java.net.SocketTimeoutException", Service: "orders", Message: "zaman aşımı",
		Occurrences: 900, FirstSeen: now.Add(-5 * time.Minute).UnixNano(), LastSeen: now.UnixNano(), ResolvedAt: &resolved}
	for _, mode := range []string{chstore.ProblemEngineShadowMode, chstore.ProblemEngineOn} {
		r, n, drops := gateRig(t, mode)
		n.mwAt = now // bakım penceresi yok
		for _, c := range []struct{ state, prio, id string }{
			{chstore.ExStateNew, "P1", exceptionGroupID(g.Fingerprint, chstore.ExStateNew)},
			{chstore.ExStateNew, "P2", exceptionGroupID("ffee", chstore.ExStateNew)},
			{chstore.ExStateRegressed, "P2", exceptionGroupID(g.Fingerprint, chstore.ExStateRegressed)},
			{chstore.ExStateRegressed, "P1", exceptionRegressionP1ID(g.Fingerprint, g.ResolvedAt)},
			{chstore.ExStateNew, "P1", exceptionOracleP1ID(chstore.OracleGroupFingerprint("s", "ORA-00001", "op"))},
		} {
			p := exceptionGroupProblem(g, c.state, c.prio, "neden")
			p.ID = c.id
			before := len(r.bodies)
			if n.engineGate(ctx, p) { // SendProblemAlert sırası: kapı, sonra huni
				n.maint.send(ctx, p)
			}
			if len(r.bodies) != before+1 {
				t.Errorf("%s: %s %s kanala %d mesaj gitti", mode, c.state, c.prio, len(r.bodies)-before)
			}
		}
		// P1 maili: sendExceptionMail'in kurduğu Problem.
		mail, before := exceptionAsProblem(g), len(r.bodies)
		if err := n.sendOne(ctx, r.channels[0], mail, "exception", g.Fingerprint); err != nil || len(r.bodies) != before+1 || !n.engineGate(ctx, mail) {
			t.Errorf("%s: P1 maili gitmedi: %v", mode, err)
		}
		if len(*drops) != 0 {
			t.Errorf("%s: düşen açılış yazıldı: %v", mode, *drops)
		}
	}
	// Mail kapıdan geçmeden gider: exception yolu motor kipine hiç bakmaz.
	src, err := os.ReadFile("exception_notifier.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"engineGate", "EngineOwnsRule", "EngineDropsAlert", "ProblemEngine"} {
		if strings.Contains(string(src), s) {
			t.Errorf("exception_notifier.go %s kullanıyor", s)
		}
	}
}

// Bildirim anahtarı kapalı: eski aileler bugünkü gibi gider, pm: satırının ne
// açılışı ne kapanışı gider; yerine bir "gönderilirdi" kaydı düşer.
func TestEngineMutedKeepsOldAlerts(t *testing.T) {
	r, n, drops := gateRig(t, chstore.ProblemEngineOn)
	t.Cleanup(chstore.SetProblemEngineForTest(chstore.ProblemEngineSetting{Mode: chstore.ProblemEngineOn}))
	var rows []chstore.NotificationLog
	n.shadow.sink = func(_ context.Context, e chstore.NotificationLog) error { rows = append(rows, e); return nil }
	for _, rule := range gateRules {
		p := holdProblem("p-"+rule, time.Second)
		p.RuleID = rule
		if rule != "pm:error" {
			r.open(n, context.Background(), p)
		}
	}
	if len(r.notices) != len(gateRules)-1 || len(*drops) != 0 {
		t.Errorf("eski aileler: geçen %d, düşen %v", len(r.notices), *drops)
	}
	rows = nil
	p := holdProblem("pm:ab:1", time.Second)
	p.RuleID, p.RunbookURL = "pm:error", "https://runbook.example"
	n.SendProblemAlert(context.Background(), p)
	n.SendProblemAlert(WithRefire(context.Background()), p)
	p.Status = "resolved"
	n.SendProblemAlert(context.Background(), p)
	var codes []string
	for _, e := range rows {
		if e.ChannelKind != chstore.NotifyShadowChannelKind || e.OK || e.RelatedID != p.ID {
			t.Errorf("kayıt gönderim gibi duruyor: %+v", e)
		}
		codes = append(codes, e.Error)
	}
	if !slices.Equal(codes, []string{chstore.EngineWouldSend, chstore.EngineWouldRaise}) || len(r.bodies) != 0 {
		t.Errorf("kayıtlar %v, kanala giden %d", codes, len(r.bodies))
	}
}
