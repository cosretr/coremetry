package notify

// Operatör 2026-12-31: bakım penceresinde P1'e yükselen Problem, pencere bitince
// hâlâ açık ve P1 ise bir kez bildirilir. Önceki hâl: yükselme pencerede susar,
// sonra da hiç gitmezdi (v1.0.25 yalnız açılışı kaydediyordu).

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// risen — holdProblem'in kritik ve eşiğin 10 katı hâli (P1).
func risen(id string) chstore.Problem {
	p := holdProblem(id, time.Hour)
	p.Severity, p.Value = "critical", 10
	return p
}

// escalate — pencereden önce açılıp bildirilmiş Problem'in pencerede susan yükselmesi.
func escalate(t *testing.T, r *maintRig, n *Notifier, id string) {
	t.Helper()
	r.last[id] = time.Now().Add(-50 * time.Minute).UnixNano() // açılışın gönderimi
	if len(r.wins) == 0 {
		r.wins = []chstore.MaintenanceWindow{r.window(-time.Minute, time.Hour)}
	}
	r.open(n, WithRefire(context.Background()), risen(id))
	if m, ok := r.pending(id); !ok || !m.Escalated {
		t.Fatalf("susan yükselme kaydedilmedi: %+v %v", m, ok)
	}
}

func TestMaintenanceEscalationOnceAfterWindow(t *testing.T) {
	r := newMaintRig(t, "slack", "webhook")
	n := r.attach(New(nil))
	escalate(t, r, n, "p-1")
	r.tick(n, 59*time.Minute)
	if len(r.funnel) != 0 {
		t.Fatal("pencere sürerken gönderildi")
	}
	// Yeniden başlayan süreç / yeni lider: kayıt kalıcı.
	n = r.attach(New(nil))
	r.wins = nil
	r.tick(n, 61*time.Minute)
	if len(r.bodies) != 2 {
		t.Fatalf("kanal başına bir bildirim beklenir: %v", r.bodies)
	}
	for _, b := range r.bodies {
		if !strings.Contains(b, "P1'e yükseldi; bildirimi bu yüzden gecikti") || strings.Contains(b, maintNoteTR) || !strings.Contains(b, "P1") {
			t.Fatalf("metin: %s", b)
		}
	}
	r.tick(n, 62*time.Minute)
	r.tick(r.attach(New(nil)), 63*time.Minute)
	if len(r.bodies) != 2 || len(r.notices) != 0 {
		t.Fatalf("ikinci kez gönderildi: %d, kalan kayıt %d", len(r.bodies), len(r.notices))
	}
}

func TestMaintenanceEscalationNotSent(t *testing.T) {
	resolvedAt := time.Now().Add(time.Minute).UnixNano()
	for name, change := range map[string]func(r *maintRig, p *chstore.Problem){
		"kapandı":          func(_ *maintRig, p *chstore.Problem) { p.Status, p.ResolvedAt = "resolved", &resolvedAt },
		"üstlenildi":       func(_ *maintRig, p *chstore.Problem) { p.Status = "acknowledged" },
		"önceliği düştü":   func(_ *maintRig, p *chstore.Problem) { p.Severity = "warning" },
		"zaten bildirildi": func(r *maintRig, p *chstore.Problem) { r.last[p.ID] = time.Now().Add(time.Minute).UnixNano() },
	} {
		t.Run(name, func(t *testing.T) {
			r := newMaintRig(t, "slack")
			n := r.attach(New(nil))
			escalate(t, r, n, "p-1")
			p := r.rows["p-1"]
			change(r, &p)
			r.rows["p-1"] = p
			r.tick(n, 61*time.Minute)
			if len(r.funnel) != 0 || len(r.notices) != 0 {
				t.Fatalf("huni %v, kalan kayıt %d", r.funnel, len(r.notices))
			}
		})
	}
}

// Yükselmeden hemen sonra biten pencere: gecikmiş replika satırı eski
// önceliğiyle gösterirse kayıt kapatılmaz.
func TestMaintenanceEscalationStaleRow(t *testing.T) {
	r := newMaintRig(t, "slack")
	n := r.attach(New(nil))
	escalate(t, r, n, "p-1")
	fresh := r.rows["p-1"]
	r.rows["p-1"] = holdProblem("p-1", time.Hour)
	r.wins = nil
	r.tick(n, 30*time.Second)
	if len(r.funnel) != 0 || len(r.notices) != 1 {
		t.Fatalf("huni %v, kayıt %d", r.funnel, len(r.notices))
	}
	r.rows["p-1"] = fresh
	r.tick(n, time.Minute)
	if len(r.bodies) != 1 {
		t.Fatalf("gövde %d", len(r.bodies))
	}
}

func TestMaintenanceEscalationOverlappingWindows(t *testing.T) {
	r := newMaintRig(t, "slack")
	n := r.attach(New(nil))
	r.wins = []chstore.MaintenanceWindow{r.window(-time.Hour, time.Hour), r.window(-time.Minute, 2*time.Hour)}
	escalate(t, r, n, "p-1")
	r.tick(n, 90*time.Minute)
	if len(r.funnel) != 0 {
		t.Fatal("ilk pencerenin sonunda gönderildi")
	}
	r.tick(n, 121*time.Minute)
	if len(r.funnel) != 1 {
		t.Fatalf("son pencerenin sonunda: %v", r.funnel)
	}
}

// Pencerede hem açılıp hem yükselen Problem: tek bildirim, güncel öncelikle.
func TestMaintenanceEscalationCoveredByOpening(t *testing.T) {
	r := newMaintRig(t, "slack")
	n := r.attach(New(nil))
	r.wins = []chstore.MaintenanceWindow{r.window(-time.Hour, time.Hour)}
	r.open(n, context.Background(), holdProblem("p-1", time.Second))
	r.open(n, WithRefire(context.Background()), risen("p-1"))
	r.open(n, WithRefire(context.Background()), risen("p-1")) // iki süreç aynı yükselmeyi bildirdi
	if len(r.notices) != 3 {
		t.Fatalf("kayıt: %v", r.notices)
	}
	r.wins = nil
	r.tick(n, 61*time.Minute)
	if len(r.funnel) != 1 || len(r.bodies) != 1 || len(r.notices) != 0 || !strings.Contains(r.bodies[0], maintNoteTR) || !strings.Contains(r.bodies[0], "P1") {
		t.Fatalf("huni %v, kalan kayıt %d, gövde: %v", r.funnel, len(r.notices), r.bodies)
	}
}

// Pencerede açılıp yükselen, sonra P1'den inen Problem'in açılışı yine bildirilir.
func TestMaintenanceEscalationFellOpeningStays(t *testing.T) {
	r := newMaintRig(t, "slack")
	n := r.attach(New(nil))
	r.wins = []chstore.MaintenanceWindow{r.window(-time.Hour, time.Hour)}
	r.open(n, context.Background(), holdProblem("p-1", time.Second))
	r.open(n, WithRefire(context.Background()), risen("p-1"))
	r.rows["p-1"] = holdProblem("p-1", time.Second)
	r.wins = nil
	r.tick(n, 61*time.Minute)
	if len(r.bodies) != 1 || len(r.notices) != 0 {
		t.Fatalf("gövde %d, kalan kayıt %d", len(r.bodies), len(r.notices))
	}
}

// Açılışı kayıttan sonra ama yükselmeden önce başka yoldan bildirildi: açılış
// kaydı kapanır, yükselme yutulmaz.
func TestMaintenanceEscalationAfterNotifiedOpening(t *testing.T) {
	r := newMaintRig(t, "slack")
	n := r.attach(New(nil))
	at := func(ago time.Duration) int64 { return time.Now().Add(-ago).UnixNano() }
	r.rows["p-1"] = risen("p-1")
	r.notices[chstore.MaintenanceNotice{ProblemID: "p-1", HeldAt: at(30 * time.Minute)}] = true
	r.notices[chstore.MaintenanceNotice{ProblemID: "p-1", HeldAt: at(10 * time.Minute), Escalated: true}] = true
	r.last["p-1"] = at(20 * time.Minute)
	r.tick(n, 0)
	if len(r.bodies) != 1 || len(r.notices) != 0 || !strings.Contains(r.bodies[0], "P1'e yükseldi") {
		t.Fatalf("kalan kayıt %d, gövde: %v", len(r.notices), r.bodies)
	}
}

// Bırakılırken başlayan yeni pencere: yükselme yine yükselme olarak kaydedilir.
func TestMaintenanceEscalationReheldByNewWindow(t *testing.T) {
	r := newMaintRig(t, "slack")
	n := r.attach(New(nil))
	r.rows["p-1"] = risen("p-1")
	r.notices[chstore.MaintenanceNotice{ProblemID: "p-1", HeldAt: 1, Escalated: true}] = true
	r.wins = []chstore.MaintenanceWindow{r.window(-time.Second, time.Hour)}
	n.maintNoticeRound(context.Background(), time.Now().Add(-time.Minute), leads)
	if m, ok := r.pending("p-1"); len(r.bodies) != 0 || !ok || m.HeldAt == 1 || !m.Escalated {
		t.Fatalf("gövde %d, kayıt %+v %v", len(r.bodies), m, ok)
	}
}

// Açılışı bildirilmiş kanalda yükselme tekrar tabanına takılmaz; olağan
// yükselmedeki gibi ikinci kez aynı şiddet gitmez.
func TestMaintenanceEscalationPassesChannelDedup(t *testing.T) {
	r := newMaintRig(t, "slack")
	n := r.attach(New(nil))
	p := holdProblem("p-1", time.Hour)
	if ok, _ := n.allowChannelSend(p.ID, "c0", p.Status, p.Severity, p.StartedAt); !ok {
		t.Fatal("açılış")
	}
	r.wins = []chstore.MaintenanceWindow{r.window(-time.Minute, time.Hour)}
	p.Severity, p.Value = "critical", 10
	r.open(n, WithRefire(context.Background()), p)
	r.wins = nil
	r.tick(n, 61*time.Minute)
	if len(r.bodies) != 1 {
		t.Fatalf("yükselme gitmedi: %d", len(r.bodies))
	}
	if ok, _ := n.allowChannelSend(p.ID, "c0", "open", "critical", p.StartedAt); ok {
		t.Fatal("aynı şiddet ikinci kez geçti")
	}
}

func TestMaintenanceEscalationSummary(t *testing.T) {
	for name, c := range map[string]struct {
		opened, raised int
		title, intro   string
	}{
		"yalnız yükselen": {0, 6, "Bakım sırasında P1'e yükselen 6 Problem hâlâ açık", "sırasında P1'e yükseldi; bildirimleri"},
		"karışık":         {4, 3, "Bakım sırasında açılan ya da P1'e yükselen 7 Problem hâlâ açık", "açıldı ya da P1'e yükseldi; bildirimleri"},
	} {
		t.Run(name, func(t *testing.T) {
			r := newMaintRig(t, "slack")
			n := r.attach(New(nil))
			for i := range c.opened + c.raised {
				id := fmt.Sprintf("p-%02d", i)
				r.rows[id] = risen(id)
				r.notices[chstore.MaintenanceNotice{ProblemID: id, HeldAt: 1, Escalated: i >= c.opened}] = true
			}
			r.tick(n, 0)
			if len(r.bodies) != 1 || len(r.notices) != 0 || !strings.Contains(r.bodies[0], c.title) || !strings.Contains(r.bodies[0], c.intro) {
				t.Fatalf("kalan kayıt %d, gövde: %v", len(r.notices), r.bodies)
			}
			if len(r.log) != c.opened+c.raised {
				t.Fatalf("Problem başına gönderim kaydı: %d", len(r.log))
			}
		})
	}
}

// Incident'ın yükselmesi eskisi gibi kaydedilmez.
func TestMaintenanceEscalationIncidentNotHeld(t *testing.T) {
	ctx := WithRefire(context.Background())
	inc := chstore.Problem{ID: "i-1", RuleID: "incident:i-1", Kind: "incident", Status: "open", Severity: "critical"}
	if ms := maintNoticesOf(ctx, inc, time.Now()); len(ms) != 0 {
		t.Fatalf("incident: %v", ms)
	}
}

func TestMaintenanceEscalationNoteLegacy(t *testing.T) {
	ctx := context.WithValue(context.Background(), maintReleaseKey{}, &maintRelease{m: chstore.MaintenanceNotice{Escalated: true}})
	if got := maintDescription(ctx, chstore.NotificationChannel{Type: "email"}, "d"); got != "d "+maintNoteEscalatedEN {
		t.Fatalf("%q", got)
	}
}
