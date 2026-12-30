package notify

// Bakım penceresinde açılan Problem'in geciken bildirimi (maintenance_notice.go).

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// maintRig — kalıcı kayıt + pencere listesi + problems tablosu taklidi; HTTP
// kanalları gerçek gönderim yolundan geçer.
type maintRig struct {
	mu       sync.Mutex
	notices  map[string]chstore.MaintenanceNotice
	rows     map[string]chstore.Problem
	wins     []chstore.MaintenanceWindow
	winErr   error
	clearErr error
	last     map[string]int64
	funnel   []string // huniye giren Problem'ler
	log      []chstore.NotificationLog
	bodies   []string
	channels []chstore.NotificationChannel
	srv      *httptest.Server
}

func newMaintRig(t *testing.T, types ...string) *maintRig {
	r := &maintRig{notices: map[string]chstore.MaintenanceNotice{}, rows: map[string]chstore.Problem{}, last: map[string]int64{}}
	r.srv = httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, req *http.Request) {
		b, _ := io.ReadAll(req.Body)
		r.mu.Lock()
		defer r.mu.Unlock()
		r.bodies = append(r.bodies, string(b))
	}))
	t.Cleanup(r.srv.Close)
	chstore.SetNotifyPolicy(chstore.DefaultNotifyPolicy())
	t.Cleanup(func() { chstore.SetNotifyPolicy(chstore.DefaultNotifyPolicy()) })
	for i, typ := range types {
		cfg, _ := json.Marshal(map[string]any{"webhookUrl": r.srv.URL, "url": r.srv.URL})
		r.channels = append(r.channels, chstore.NotificationChannel{ID: fmt.Sprintf("c%d", i), Name: typ, Type: typ, Config: cfg})
	}
	return r
}

func (r *maintRig) attach(n *Notifier) *Notifier {
	n.maint.put = func(_ context.Context, m chstore.MaintenanceNotice) error { r.notices[m.ProblemID] = m; return nil }
	n.maint.clear = func(_ context.Context, m chstore.MaintenanceNotice) error {
		if r.clearErr != nil {
			return r.clearErr
		}
		delete(r.notices, m.ProblemID)
		return nil
	}
	n.maint.list = func(context.Context) ([]chstore.MaintenanceNotice, error) {
		var out []chstore.MaintenanceNotice
		for _, m := range r.notices {
			out = append(out, m)
		}
		return out, nil
	}
	n.maint.windows = func(context.Context) ([]chstore.MaintenanceWindow, error) { return r.wins, r.winErr }
	n.maint.problems = func(_ context.Context, ids []string) ([]chstore.Problem, error) {
		var out []chstore.Problem
		for _, id := range ids {
			if p, ok := r.rows[id]; ok {
				out = append(out, p)
			}
		}
		return out, nil
	}
	n.maint.sends = func(context.Context, []chstore.MaintenanceNotice) (map[string]int64, error) { return r.last, nil }
	n.logSink = func(_ context.Context, e chstore.NotificationLog) error { r.log = append(r.log, e); return nil }
	n.hold.sink = func(context.Context, chstore.NotificationLog) error { return nil }
	n.hold.thread = func(context.Context, string) (*chstore.NotifyThread, error) { return nil, nil }
	n.maint.send = func(ctx context.Context, p chstore.Problem) { // huninin store istemeyen adımları, aynı sırayla
		p = withPriority(p)
		r.funnel = append(r.funnel, p.ID)
		if n.maintenanceSilenced(ctx, p.Service, p.Severity) {
			n.holdForMaintenance(ctx, p)
			return
		}
		if !n.openHoldGate(ctx, p) {
			return
		}
		ctx = withAlertView(ctx, &alertView{Life: LifeOpened, Std: chstore.StandardizeProblem(p, chstore.StdFacts{Now: time.Now()}),
			Now: time.Now(), Maint: maintReleaseOf(ctx) != nil})
		if chstore.CurrentNotifyPolicy().Template == chstore.NotifyTemplateLegacy {
			ctx = withAlertView(ctx, nil)
		}
		for _, c := range r.channels {
			if ok, _ := n.allowChannelSend(p.ID, c.ID, p.Status, p.Severity, p.StartedAt); ok {
				_ = n.sendOne(ctx, c, p, problemRelatedKind(p), p.ID)
			}
		}
	}
	return n
}

func (r *maintRig) window(from, to time.Duration) chstore.MaintenanceWindow {
	now := time.Now()
	return chstore.MaintenanceWindow{ID: "w", Service: "*", Severity: "*", StartAt: now.Add(from).UnixNano(), EndAt: now.Add(to).UnixNano()}
}

// open — Problem'i GERÇEK SendProblemAlert'ten geçirir (pencere açık: store'a
// giden adımlara varmadan döner).
func (r *maintRig) open(n *Notifier, ctx context.Context, p chstore.Problem) {
	p.RunbookURL = "https://runbook.example.test"
	r.rows[p.ID] = p
	n.mwMu.Lock()
	n.mwList, n.mwAt = r.wins, time.Now()
	n.mwMu.Unlock()
	n.SendProblemAlert(ctx, p)
}

func leads() bool { return true }

func (r *maintRig) tick(n *Notifier, after time.Duration) {
	n.maintNoticeRound(context.Background(), time.Now().Add(after), leads)
}

func TestMaintenanceNoticeOnceAfterWindow(t *testing.T) {
	r := newMaintRig(t, "slack")
	n := r.attach(New(nil))
	r.wins = []chstore.MaintenanceWindow{r.window(-time.Hour, time.Hour)}
	r.open(n, context.Background(), holdProblem("p-1", time.Second))
	if len(r.notices) != 1 {
		t.Fatalf("atlanan açılış kaydedilmedi: %v", r.notices)
	}
	r.tick(n, 0)
	if len(r.bodies) != 0 {
		t.Fatal("pencere sürerken gönderildi")
	}
	// Elle erken kapatma: pencere listeden düşer; huninin önbelleği hâlâ eski.
	r.wins = nil
	r.tick(n, time.Second)
	if len(r.bodies) != 1 || !strings.Contains(r.bodies[0], maintNoteTR) {
		t.Fatalf("pencere bitince tek bildirim + cümle beklenir: %v", r.bodies)
	}
	r.tick(n, time.Minute)
	r.tick(r.attach(New(nil)), time.Minute) // yeniden başlayan süreç / yeni lider
	if len(r.bodies) != 1 {
		t.Fatalf("ikinci kez gönderildi: %d", len(r.bodies))
	}
}

// Gecikmiş replika kapatılmış kaydı yeniden gösterse de ikinci gönderim yok.
func TestMaintenanceNoticeStaleListDoesNotResend(t *testing.T) {
	r := newMaintRig(t, "slack")
	n := r.attach(New(nil))
	r.rows["p-1"] = holdProblem("p-1", time.Second)
	m := chstore.MaintenanceNotice{ProblemID: "p-1", HeldAt: time.Now().UnixNano()}
	n.maint.list = func(context.Context) ([]chstore.MaintenanceNotice, error) {
		return []chstore.MaintenanceNotice{m}, nil
	}
	r.tick(n, time.Second)
	r.tick(n, 2*time.Second)
	if len(r.funnel) != 1 {
		t.Fatalf("huniye %d kez girdi", len(r.funnel))
	}
	m.HeldAt++ // aynı kimlikle yeni açılış (sonraki pencere) ayrı kayıttır
	r.tick(n, 3*time.Second)
	if len(r.funnel) != 2 {
		t.Fatal("yeni açılış eski kayıt sanıldı")
	}
}

func TestMaintenanceNoticeTouchingWindows(t *testing.T) {
	r := newMaintRig(t, "slack")
	n := r.attach(New(nil))
	a := r.window(-time.Hour, time.Hour)
	b := r.window(time.Hour, 2*time.Hour)
	b.StartAt = a.EndAt
	r.wins = []chstore.MaintenanceWindow{a, b}
	r.open(n, context.Background(), holdProblem("p-1", time.Second))
	r.tick(n, 90*time.Minute)
	if len(r.funnel) != 0 {
		t.Fatal("ilk pencerenin sonunda gönderildi")
	}
	r.tick(n, 121*time.Minute)
	if len(r.funnel) != 1 {
		t.Fatalf("son pencerenin sonunda: %v", r.funnel)
	}
}

func TestMaintenanceNoticeRecurringEachOccurrence(t *testing.T) {
	r := newMaintRig(t, "slack")
	n := r.attach(New(nil))
	r.wins = []chstore.MaintenanceWindow{{ID: "r", Service: "*", Severity: "*", Recurrence: &chstore.Recurrence{
		Freq: chstore.RecurrenceDaily, From: "02:00", To: "04:00", TZ: "UTC", Since: "2027-01-01"}}}
	for day := 5; day <= 6; day++ {
		id := fmt.Sprintf("p-%d", day)
		at := func(h, m int) time.Time { return time.Date(2027, 1, day, h, m, 0, 0, time.UTC) }
		r.rows[id] = holdProblem(id, time.Second)
		r.notices[id] = chstore.MaintenanceNotice{ProblemID: id, HeldAt: at(3, 0).UnixNano()}
		n.maintNoticeRound(context.Background(), at(3, 59), leads)
		if len(r.funnel) != day-5 {
			t.Fatalf("gün %d: açılış sürerken gönderildi", day)
		}
		n.maintNoticeRound(context.Background(), at(4, 1), leads)
		if len(r.funnel) != day-4 {
			t.Fatalf("gün %d: açılış bitince gönderilmedi", day)
		}
	}
}

func TestMaintenanceNoticeNotSent(t *testing.T) {
	resolvedAt := time.Now().Add(time.Second).UnixNano()
	for name, c := range map[string]struct {
		mutate func(r *maintRig, p *chstore.Problem)
		keep   bool // kayıt kalır (sonraki tur yeniden bakar)
	}{
		"kapandı":             {func(_ *maintRig, p *chstore.Problem) { p.Status, p.ResolvedAt = "resolved", &resolvedAt }, false},
		"üstlenildi":          {func(_ *maintRig, p *chstore.Problem) { p.Status = "acknowledged" }, false},
		"zaten bildirildi":    {func(r *maintRig, p *chstore.Problem) { r.last[p.ID] = time.Now().UnixNano() }, false},
		"başka aktif pencere": {func(r *maintRig, _ *chstore.Problem) { r.wins = append(r.wins, r.window(-time.Minute, 9*time.Hour)) }, true},
		"pencere okunamadı":   {func(r *maintRig, _ *chstore.Problem) { r.winErr = errors.New("ch") }, true},
		"kayıt kapatılamadı":  {func(r *maintRig, _ *chstore.Problem) { r.clearErr = errors.New("ch") }, true},
	} {
		t.Run(name, func(t *testing.T) {
			r := newMaintRig(t, "slack")
			n := r.attach(New(nil))
			r.wins = []chstore.MaintenanceWindow{r.window(-time.Hour, time.Hour)}
			r.open(n, context.Background(), holdProblem("p-1", time.Second))
			p := r.rows["p-1"]
			c.mutate(r, &p)
			r.rows["p-1"] = p
			r.tick(n, 2*time.Hour)
			if len(r.funnel) != 0 {
				t.Fatal("gönderildi")
			}
			if _, kept := r.notices["p-1"]; kept != c.keep {
				t.Fatalf("kayıt kaldı=%v, want %v", kept, c.keep)
			}
		})
	}
}

// Kayıt yalnız AÇILIŞ için: yükselme, çözülme, incident ve exception grubu yazmaz.
func TestMaintenanceNoticeOnlyOpenings(t *testing.T) {
	r := newMaintRig(t)
	n := r.attach(New(nil))
	r.wins = []chstore.MaintenanceWindow{r.window(-time.Hour, time.Hour)}
	r.open(n, WithRefire(context.Background()), holdProblem("yukselme", time.Hour))
	res := holdProblem("cozulen", time.Hour)
	res.Status = "resolved"
	r.open(n, context.Background(), res)
	inc := holdProblem("inc", time.Second)
	inc.Kind = chstore.NotifyKindIncident
	r.open(n, context.Background(), inc)
	exc := holdProblem("exc", time.Second)
	exc.RuleID = chstore.ExceptionGroupRulePrefix + "x"
	r.open(n, context.Background(), exc)
	if len(r.notices) != 0 {
		t.Fatalf("kayıt yazıldı: %v", r.notices)
	}
}

// Bırakma anında başlayan yeni pencere: bildirim kaybolmaz, yeniden kaydedilir.
func TestMaintenanceNoticeReheldByNewWindow(t *testing.T) {
	r := newMaintRig(t, "slack")
	n := r.attach(New(nil))
	r.rows["p-1"] = holdProblem("p-1", time.Second)
	r.notices["p-1"] = chstore.MaintenanceNotice{ProblemID: "p-1", HeldAt: 1}
	r.wins = []chstore.MaintenanceWindow{r.window(-time.Second, time.Hour)}
	n.maintNoticeRound(context.Background(), time.Now().Add(-time.Minute), leads) // karar pencereden önceki anla
	if m, ok := r.notices["p-1"]; len(r.bodies) != 0 || !ok || m.HeldAt == 1 {
		t.Fatalf("gövde %d, kayıt %+v %v", len(r.bodies), m, ok)
	}
}

// openHold=enforce: bekletme atlanma anından sayılır, ikinci bir 90 sn yok.
func TestMaintenanceNoticeOpenHold(t *testing.T) {
	r := newMaintRig(t, "slack")
	n := r.attach(New(nil))
	setHoldPolicy(t, chstore.NotifyModeEnforce, 90)
	r.rows["p-1"] = holdProblem("p-1", time.Second)
	r.notices["p-1"] = chstore.MaintenanceNotice{ProblemID: "p-1", HeldAt: time.Now().Add(-30 * time.Second).UnixNano()}
	r.tick(n, 0)
	if len(r.funnel) != 0 {
		t.Fatal("bekletme dolmadan bırakıldı")
	}
	r.notices["p-1"] = chstore.MaintenanceNotice{ProblemID: "p-1", HeldAt: time.Now().Add(-100 * time.Second).UnixNano()}
	r.tick(n, 0)
	if len(r.bodies) != 1 {
		t.Fatalf("bekletme dolmuşken gönderim: %d", len(r.bodies))
	}
}

func TestMaintenanceNoticeSummaryAboveThreshold(t *testing.T) {
	for _, c := range []struct{ count, messages int }{{maintSummaryOver, maintSummaryOver}, {maintSummaryOver + 1, 1}, {maintSummaryLines + 4, 1}} {
		r := newMaintRig(t, "slack", "teams", "webhook")
		n := r.attach(New(nil))
		n.SetPublicURL("https://coremetry.example.test")
		for i := range c.count {
			id := fmt.Sprintf("p-%02d", i)
			r.rows[id] = holdProblem(id, time.Duration(i+1)*time.Second)
			r.notices[id] = chstore.MaintenanceNotice{ProblemID: id, HeldAt: 1}
		}
		r.tick(n, 0)
		if len(r.bodies) != c.messages*3 {
			t.Fatalf("%d Problem, 3 kanal: %d mesaj, want %d", c.count, len(r.bodies), c.messages*3)
		}
		// Özet de olsa kanal × Problem başına bir gönderim kaydı.
		if len(r.log) != c.count*3 {
			t.Fatalf("%d Problem: %d kayıt", c.count, len(r.log))
		}
		for _, e := range r.log {
			if !e.OK || e.RelatedKind != "problem" || r.rows[e.RelatedID].ID == "" {
				t.Fatalf("kayıt: %+v", e)
			}
		}
		if c.messages > 1 {
			continue
		}
		for _, b := range r.bodies {
			if !strings.Contains(b, maintSummaryTitle(c.count)) {
				t.Fatalf("özet başlığı yok: %s", b)
			}
			if more := fmt.Sprintf("… ve %d Problem daha", c.count-maintSummaryLines); (c.count > maintSummaryLines) != strings.Contains(b, more) {
				t.Fatalf("kalan sayısı: %s", b)
			}
		}
	}
}

// Eşik kanal başınadır: süzgeci az Problem geçiren kanal özet değil tek tek alır.
func TestMaintenanceNoticeThresholdPerChannel(t *testing.T) {
	n := New(nil)
	r := newMaintRig(t, "slack", "mattermost")
	r.attach(n)
	col := &maintCollector{}
	ctx := context.WithValue(context.Background(), maintReleaseKey{}, &maintRelease{heldAt: 1, col: col})
	for i := range maintSummaryOver + 1 {
		p := withPriority(holdProblem(fmt.Sprintf("p-%d", i), time.Second))
		_ = n.sendOne(ctx, r.channels[0], p, "problem", p.ID)
		if i < 2 {
			_ = n.sendOne(ctx, r.channels[1], p, "problem", p.ID)
		}
	}
	if len(r.bodies) != 0 || len(r.log) != 0 {
		t.Fatal("toplanırken gönderildi")
	}
	n.flushMaintenance(col, time.Now())
	if len(r.bodies) != 1+2 {
		t.Fatalf("mesaj sayısı: %d", len(r.bodies))
	}
}

func TestMaintenanceNoticeStopsWhenNotLeader(t *testing.T) {
	r := newMaintRig(t, "slack")
	n := r.attach(New(nil))
	r.rows["p-1"] = holdProblem("p-1", time.Second)
	r.notices["p-1"] = chstore.MaintenanceNotice{ProblemID: "p-1", HeldAt: 1}
	n.maintNoticeRound(context.Background(), time.Now(), func() bool { return false })
	if len(r.funnel) != 0 || len(r.notices) != 1 {
		t.Fatal("liderliği yitiren süreç gönderdi ya da kaydı kapattı")
	}
}

func TestMaintenanceNoteByTemplate(t *testing.T) {
	rel := context.WithValue(context.Background(), maintReleaseKey{}, &maintRelease{})
	tr := withAlertView(rel, &alertView{})
	mail, hook := chstore.NotificationChannel{Type: "email"}, chstore.NotificationChannel{Type: "webhook"}
	for _, c := range []struct {
		name string
		ctx  context.Context
		ch   chstore.NotificationChannel
		want string
	}{
		{"olağan bildirim", context.Background(), mail, "d"},
		{"legacy", rel, mail, "d " + maintNoteEN},
		{"Türkçe: ayrı alan", tr, mail, "d"},
		{"webhook", tr, hook, "d " + maintNoteTR},
	} {
		if got := maintDescription(c.ctx, c.ch, "d"); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}
