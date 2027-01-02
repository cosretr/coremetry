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
	"os"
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
	notices  map[chstore.MaintenanceNotice]bool // satır kimliği gibi: Problem + atlanma anı
	rows     map[string]chstore.Problem
	wins     []chstore.MaintenanceWindow
	winErr   error
	clearErr error
	clears   [][2]int // her kapatma yazımı: kayıt sayısı, o ana dek giden mesaj
	last     map[string]int64
	funnel   []string // huniye giren Problem'ler
	log      []chstore.NotificationLog
	bodies   []string
	channels []chstore.NotificationChannel
	srv      *httptest.Server
}

func newMaintRig(t *testing.T, types ...string) *maintRig {
	r := &maintRig{notices: map[chstore.MaintenanceNotice]bool{}, rows: map[string]chstore.Problem{}, last: map[string]int64{}}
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
	n.maint.put = func(_ context.Context, ms []chstore.MaintenanceNotice) error {
		for _, m := range ms { // satır kimliği aynıysa üstüne yazılır
			other := m
			other.Lowered = !m.Lowered
			delete(r.notices, other)
			r.notices[m] = true
		}
		return nil
	}
	n.maint.clear = func(_ context.Context, ms []chstore.MaintenanceNotice) error {
		r.mu.Lock()
		defer r.mu.Unlock()
		if r.clearErr != nil {
			return r.clearErr
		}
		r.clears = append(r.clears, [2]int{len(ms), len(r.bodies)})
		for _, m := range ms {
			delete(r.notices, m)
		}
		return nil
	}
	n.maint.list = func(context.Context) ([]chstore.MaintenanceNotice, error) {
		var out []chstore.MaintenanceNotice
		for m := range r.notices {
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
	n.logSink = func(_ context.Context, e chstore.NotificationLog) error {
		if e.SentAt == 0 { // store gibi
			e.SentAt = time.Now().UnixNano()
		}
		r.log = append(r.log, e)
		return nil
	}
	n.shadow.traffic = func(context.Context, chstore.Problem, time.Time) *chstore.StdTraffic { return nil }
	n.shadow.verdict = func(context.Context) ([]chstore.ProblemVerdict, error) { return nil, nil }
	n.shadow.sens = func() chstore.AnomalySensitivityConfig { return chstore.AnomalySensitivityConfig{} }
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
		if ok, _ := n.enforceGate(ctx, p); !ok {
			return
		}
		ctx = n.prepareAlertView(ctx, p)
		for _, c := range r.channels {
			ok := maintCollectorOf(ctx) != nil
			if !ok {
				ok, _ = n.allowChannelSend(p.ID, c.ID, p.Status, p.Severity, p.StartedAt)
			}
			if ok {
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

func (r *maintRig) pending(id string) (chstore.MaintenanceNotice, bool) {
	for m := range r.notices {
		if m.ProblemID == id {
			return m, true
		}
	}
	return chstore.MaintenanceNotice{}, false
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
	// Gönderim yolu pencereye gerçek saatle de bakar: pencere koşu saatinden uzak seçilir.
	start := 2
	if time.Now().UTC().Hour() < 8 {
		start = 14
	}
	r.wins = []chstore.MaintenanceWindow{{ID: "r", Service: "*", Severity: "*", Recurrence: &chstore.Recurrence{
		Freq: chstore.RecurrenceDaily, From: fmt.Sprintf("%02d:00", start), To: fmt.Sprintf("%02d:00", start+2), TZ: "UTC", Since: "2027-01-01"}}}
	for day := 5; day <= 6; day++ {
		id := fmt.Sprintf("p-%d", day)
		at := func(h, m int) time.Time { return time.Date(2027, 1, day, h, m, 0, 0, time.UTC) }
		r.rows[id] = holdProblem(id, time.Second)
		r.notices[chstore.MaintenanceNotice{ProblemID: id, HeldAt: at(start+1, 0).UnixNano()}] = true
		n.maintNoticeRound(context.Background(), at(start+1, 59), leads)
		if len(r.funnel) != day-5 {
			t.Fatalf("gün %d: açılış sürerken gönderildi", day)
		}
		n.maintNoticeRound(context.Background(), at(start+2, 1), leads)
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
			if _, kept := r.pending("p-1"); kept != c.keep {
				t.Fatalf("kayıt kaldı=%v, want %v", kept, c.keep)
			}
		})
	}
}

// Çözülme kayıt yazmaz (yükselme: maintenance_escalation_test.go).
func TestMaintenanceNoticeNotForResolved(t *testing.T) {
	r := newMaintRig(t)
	n := r.attach(New(nil))
	r.wins = []chstore.MaintenanceWindow{r.window(-time.Hour, time.Hour)}
	res := holdProblem("cozulen", time.Hour)
	res.Status = "resolved"
	r.open(n, context.Background(), res)
	if len(r.notices) != 0 {
		t.Fatalf("kayıt yazıldı: %v", r.notices)
	}
}

// Bırakma anında başlayan yeni pencere: bildirim kaybolmaz, yeniden kaydedilir.
func TestMaintenanceNoticeReheldByNewWindow(t *testing.T) {
	r := newMaintRig(t, "slack")
	n := r.attach(New(nil))
	r.rows["p-1"] = holdProblem("p-1", time.Second)
	r.notices[chstore.MaintenanceNotice{ProblemID: "p-1", HeldAt: 1}] = true
	r.wins = []chstore.MaintenanceWindow{r.window(-time.Second, time.Hour)}
	n.maintNoticeRound(context.Background(), time.Now().Add(-time.Minute), leads) // karar pencereden önceki anla
	if m, ok := r.pending("p-1"); len(r.bodies) != 0 || !ok || m.HeldAt == 1 {
		t.Fatalf("gövde %d, kayıt %+v %v", len(r.bodies), m, ok)
	}
}

// openHold=enforce: bekletme atlanma anından sayılır, ikinci bir 90 sn yok.
func TestMaintenanceNoticeOpenHold(t *testing.T) {
	r := newMaintRig(t, "slack")
	n := r.attach(New(nil))
	setHoldPolicy(t, chstore.NotifyModeEnforce, 90)
	r.rows["p-1"] = holdProblem("p-1", time.Second)
	r.notices[chstore.MaintenanceNotice{ProblemID: "p-1", HeldAt: time.Now().Add(-30 * time.Second).UnixNano()}] = true
	r.tick(n, 0)
	if len(r.funnel) != 0 {
		t.Fatal("bekletme dolmadan bırakıldı")
	}
	clear(r.notices)
	r.notices[chstore.MaintenanceNotice{ProblemID: "p-1", HeldAt: time.Now().Add(-100 * time.Second).UnixNano()}] = true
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
			r.notices[chstore.MaintenanceNotice{ProblemID: id, HeldAt: 1}] = true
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
			if !strings.Contains(b, maintCounts{problems: c.count}.title()) {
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
	ctx := context.WithValue(context.Background(), maintReleaseKey{}, &maintRelease{col: col})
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
	n.flushMaintenance(context.Background(), col, time.Now(), func() bool { return false })
	if len(r.bodies) != 1+2 {
		t.Fatalf("mesaj sayısı: %d", len(r.bodies))
	}
}

func TestMaintenanceNoticeStopsWhenNotLeader(t *testing.T) {
	r := newMaintRig(t, "slack")
	n := r.attach(New(nil))
	r.rows["p-1"] = holdProblem("p-1", time.Second)
	r.notices[chstore.MaintenanceNotice{ProblemID: "p-1", HeldAt: 1}] = true
	n.maintNoticeRound(context.Background(), time.Now(), func() bool { return false })
	if len(r.funnel) != 0 || len(r.notices) != 1 {
		t.Fatal("liderliği yitiren süreç gönderdi ya da kaydı kapattı")
	}
}

func TestMaintenanceNoteByTemplate(t *testing.T) {
	rel := context.WithValue(context.Background(), maintReleaseKey{}, &maintRelease{})
	tr := withAlertView(rel, &alertView{})
	mail, hook := chstore.NotificationChannel{Type: "email"}, chstore.NotificationChannel{Type: "webhook"}
	kind := func(k string) context.Context {
		return context.WithValue(context.Background(), maintReleaseKey{}, &maintRelease{m: chstore.MaintenanceNotice{Kind: k}})
	}
	inc, exc := kind(chstore.NotifyKindIncident), kind(chstore.NotifyKindException)
	for _, c := range []struct {
		name string
		ctx  context.Context
		ch   chstore.NotificationChannel
		want string
	}{
		{"incident, legacy", inc, mail, "d " + maintNoteIncidentEN},
		{"incident, webhook", withAlertView(inc, &alertView{}), hook, "d " + maintNoteIncidentTR},
		{"hata, legacy", exc, mail, "d " + maintNoteExceptionEN},
		{"hata, webhook", withAlertView(exc, &alertView{}), hook, "d " + maintNoteExceptionTR},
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

// Kimliği sabit Problem (ölümcül exception, küme): StartedAt günler önce,
// önceki açılışın gönderimi var. Pencerede yeniden açılış yine bildirilir.
func TestMaintenanceNoticeFixedIDReopened(t *testing.T) {
	r := newMaintRig(t, "slack")
	n := r.attach(New(nil))
	r.wins = []chstore.MaintenanceWindow{r.window(-time.Hour, time.Hour)}
	r.open(n, context.Background(), holdProblem("fatal-exc:UnknownHost:svc-a", 7*24*time.Hour))
	r.last["fatal-exc:UnknownHost:svc-a"] = time.Now().Add(-3 * 24 * time.Hour).UnixNano()
	r.wins = nil
	r.tick(n, time.Second)
	if len(r.bodies) != 1 {
		t.Fatalf("yeniden açılış bildirilmedi: gövde %d, kalan kayıt %d", len(r.bodies), len(r.notices))
	}
}

// batch — eşiğin üstünde, ayrı servislerde bekleyen Problem'ler.
func (r *maintRig) batch(count int) {
	for i := range count {
		p := holdProblem(fmt.Sprintf("p-%02d", i), time.Second)
		p.Service, p.Severity, p.Value = fmt.Sprintf("svc-%02d", i), "critical", 100
		r.rows[p.ID] = p
		r.notices[chstore.MaintenanceNotice{ProblemID: p.ID, HeldAt: 1}] = true
	}
}

// Toplu bırakma: huni sırasında kayıt kapatılmaz; kapatma ilk mesajdan hemen
// önce tek yazımdır. Tur sonuçsuz kalırsa (kapanış, liderlik, yazım hatası)
// sonraki tur HEPSİNİ gönderir: tekrar tabanı, enforce defteri ve konu yutmaz.
func TestMaintenanceNoticeBatchAbortKeepsAll(t *testing.T) {
	const count = 2 * maintSummaryOver
	for name, abort := range map[string]func(r *maintRig, n *Notifier){
		"kapanış": func(_ *maintRig, n *Notifier) {
			ctx, cancel := context.WithCancel(context.Background())
			send, left := n.maint.send, count
			n.maint.send = func(sctx context.Context, p chstore.Problem) {
				send(sctx, p)
				if left--; left == 0 {
					cancel()
				}
			}
			n.maintNoticeRound(ctx, time.Now(), leads)
			n.maint.send = send
		},
		"liderlik": func(r *maintRig, n *Notifier) {
			n.maintNoticeRound(context.Background(), time.Now(), func() bool { return len(r.funnel) < count })
		},
		"yazım hatası": func(r *maintRig, n *Notifier) {
			r.clearErr = errors.New("ch")
			r.tick(n, 0)
			r.clearErr = nil
		},
	} {
		t.Run(name, func(t *testing.T) {
			r := newMaintRig(t, "slack")
			n := r.attach(New(nil))
			pol := chstore.DefaultNotifyPolicy()
			pol.Mode, pol.P3 = chstore.NotifyModeEnforce, chstore.NotifyP3Immediate // özet kuyruğu değil, gönderim + enforce defteri
			chstore.SetNotifyPolicy(pol)
			r.batch(count)
			abort(r, n)
			if len(r.funnel) != count || len(r.bodies) != 0 || len(r.notices) != count || len(n.threads.m) != 0 {
				t.Fatalf("huni %d, mesaj %d, kalan kayıt %d, konu %d", len(r.funnel), len(r.bodies), len(r.notices), len(n.threads.m))
			}
			if len(n.enf.last)+len(n.enf.sent) != 0 {
				t.Fatalf("enforce defteri geri alınmadı: %v %v", n.enf.last, n.enf.sent)
			}
			r.tick(n, 0)
			if len(r.bodies) != 1 || !strings.Contains(r.bodies[0], maintCounts{problems: count}.title()) || len(r.notices) != 0 {
				t.Fatalf("yeniden deneme: %d mesaj, kalan kayıt %d: %v", len(r.bodies), len(r.notices), r.bodies)
			}
			if len(n.enf.last) != count {
				t.Fatalf("enforce defteri: %d", len(n.enf.last))
			}
			if len(r.clears) != 1 || r.clears[0] != [2]int{count, 0} {
				t.Fatalf("kapatma gönderimden önce ve tek yazım olmalı: %v", r.clears)
			}
		})
	}
}

// İlk kanaldan sonra kapanış: kaydı kapatılmış Problem'lerin kalan kanalları
// tamamlanır (kayıtları artık yok, yeni lider gönderemez).
func TestMaintenanceNoticeStopFinishesSettled(t *testing.T) {
	r := newMaintRig(t, "slack", "mattermost")
	n := r.attach(New(nil))
	r.batch(maintSummaryOver + 1)
	n.maintNoticeRound(context.Background(), time.Now(), func() bool { return len(r.clears) == 0 })
	if len(r.bodies) != 2 || len(r.notices) != 0 {
		t.Fatalf("mesaj %d, kalan kayıt %d", len(r.bodies), len(r.notices))
	}
}

// Turun süresi dolarsa toplananlar gider, kalanlar sonraki tura kalır.
func TestMaintenanceNoticeTimeoutSendsCollected(t *testing.T) {
	r := newMaintRig(t, "slack")
	n := r.attach(New(nil))
	r.batch(2 * maintSummaryOver)
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	send := n.maint.send
	n.maint.send = func(sctx context.Context, p chstore.Problem) {
		send(sctx, p)
		if len(r.funnel) == maintSummaryOver+1 {
			<-ctx.Done()
		}
	}
	n.maintNoticeRound(ctx, time.Now(), leads)
	if len(r.funnel) != maintSummaryOver+1 || len(r.bodies) != 1 || len(r.notices) != maintSummaryOver-1 {
		t.Fatalf("huni %d, mesaj %d, kalan %d", len(r.funnel), len(r.bodies), len(r.notices))
	}
}

// Toplu bırakılırken başlayan yeni pencere: kayıt kapatılmaz.
func TestMaintenanceNoticeBatchReheld(t *testing.T) {
	r := newMaintRig(t, "slack")
	n := r.attach(New(nil))
	r.batch(maintSummaryOver + 1)
	r.wins = []chstore.MaintenanceWindow{r.window(-time.Second, time.Hour)}
	n.maintNoticeRound(context.Background(), time.Now().Add(-time.Minute), leads)
	if len(r.bodies) != 0 || len(r.notices) != maintSummaryOver+1 {
		t.Fatalf("mesaj %d, kalan %d", len(r.bodies), len(r.notices))
	}
}

// P3 özet kuyruğu da gönderimdir: kayıt kuyruktan önce kapanır, kapatılamazsa
// kuyruğa yazılmaz.
func TestMaintenanceNoticeBatchDigest(t *testing.T) {
	r := newMaintRig(t, "slack")
	n := r.attach(New(nil))
	withPolicyMode(t, chstore.NotifyModeEnforce)
	r.batch(maintSummaryOver + 1)
	for id, p := range r.rows {
		p.Severity, p.Value = "info", 1.01
		r.rows[id] = p
	}
	queued := 0
	n.enf.enqueue = func(_ context.Context, it chstore.DigestItem) error {
		if _, open := r.pending(it.ProblemID); open {
			t.Error("kayıt kapanmadan kuyruğa yazıldı")
		}
		queued++
		return nil
	}
	r.clearErr = errors.New("ch")
	r.tick(n, 0)
	if queued != 0 || len(r.notices) != maintSummaryOver+1 {
		t.Fatalf("kapatılamadı: kuyruk %d, kalan %d", queued, len(r.notices))
	}
	r.clearErr = nil
	r.tick(n, 0)
	if queued != maintSummaryOver+1 || len(r.notices) != 0 || len(r.bodies) != 0 {
		t.Fatalf("kuyruk %d, kalan %d, mesaj %d", queued, len(r.notices), len(r.bodies))
	}
}

// Ekip maili toplanırken AI özetini beklemez: bekleyen goroutine toplayıcıya o
// boşaltıldıktan sonra eklerdi.
func TestMaintenanceNoticeTeamMailDoesNotAwait(t *testing.T) {
	p := holdProblem("p-1", time.Second)
	p.Severity = "critical"
	with := func(col *maintCollector) context.Context {
		return context.WithValue(context.Background(), maintReleaseKey{}, &maintRelease{col: col})
	}
	if !teamMailAwaits(context.Background(), p) || !teamMailAwaits(with(nil), p) || teamMailAwaits(with(&maintCollector{}), p) {
		t.Error("yalnız toplanan gönderim beklememeli")
	}
	src, err := os.ReadFile("notify.go")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(funcBody(t, string(src), "func (n *Notifier) sendTeamMail("), "if !teamMailAwaits(ctx, p) {") {
		t.Error("sendTeamMail beklemeyi teamMailAwaits ile sormuyor")
	}
	if !strings.Contains(funcBody(t, string(src), "func (n *Notifier) SendProblemAlert("), "if maintCollectorOf(ctx) == nil {\n\t\t\tok, n2 = n.allowChannelSend(") {
		t.Error("kanal döngüsü toplanan gönderimde tekrar damgası vuruyor: yarım kalan tur yeniden denemeyi yutar")
	}
}

// Aynı kural + aynı servisteki Problem'ler tek konuyu paylaşır: iptalde konu
// hiç gönderilmemiş ara hâline değil ilk hâline (konu yok) döner; yoksa yeniden
// deneme AÇILDI yerine GÜNCELLEME der ve konu kalıcı yazılmazdı.
func TestMaintenanceNoticeBatchAbortSharedThread(t *testing.T) {
	r := newMaintRig(t, "slack")
	n := r.attach(New(nil))
	r.batch(maintSummaryOver + 1)
	for _, id := range []string{"p-01", "p-02"} {
		p := r.rows[id]
		p.Service = "svc-00"
		r.rows[id] = p
	}
	r.clearErr = errors.New("ch")
	r.tick(n, 0)
	if len(n.threads.m) != 0 {
		t.Fatalf("iptalden sonra %d konu kaldı", len(n.threads.m))
	}
	r.clearErr = nil
	r.tick(n, 0)
	if want := maintSummaryOver - 1; len(n.threads.m) != want || len(r.bodies) != 1 {
		t.Fatalf("konu %d, beklenen %d; mesaj %d", len(n.threads.m), want, len(r.bodies))
	}
}

// Tur eski kaydı okuduktan sonra aynı kimlik pencerede yeniden açılırsa eski
// kaydın kapanışı yenisini ezmez; birden çok kayıttan yalnız sonuncusu gider.
func TestMaintenanceNoticeReopenedWhileSettling(t *testing.T) {
	r := newMaintRig(t, "slack")
	n := r.attach(New(nil))
	r.wins = []chstore.MaintenanceWindow{r.window(-time.Hour, time.Hour)}
	p := holdProblem("fatal-exc:UnknownHost:svc-a", time.Second)
	r.open(n, context.Background(), p)
	read := n.maint.problems
	n.maint.problems = func(context.Context, []string) ([]chstore.Problem, error) {
		closed, at := p, time.Now().UnixNano()
		closed.Status, closed.ResolvedAt = "resolved", &at
		r.open(n, context.Background(), p)
		return []chstore.Problem{closed}, nil
	}
	r.tick(n, 0)
	n.maint.problems = read
	if len(r.notices) != 1 {
		t.Fatalf("yeniden açılış kaydı: %v", r.notices)
	}
	r.open(n, context.Background(), p)
	r.wins = nil
	r.tick(n, time.Second)
	r.tick(n, time.Minute)
	if len(r.bodies) != 1 || len(r.notices) != 0 {
		t.Fatalf("gövde %d, kalan %d", len(r.bodies), len(r.notices))
	}
}
