package notify

// Bakım penceresinde susan incident ve exception bildirimleri
// (maintenance_notice.go, exception_maintenance.go).

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// excRig — maintRig + exception grubu taklidi; öncelik g.Priority'den okunur.
type excRig struct {
	*maintRig
	n      *Notifier
	e      *ExceptionNotifier
	groups map[string]chstore.ExceptionGroup
	err    error
	muted  map[string]bool
	unread bool
}

func newExcRig(t *testing.T, types ...string) *excRig {
	x := &excRig{maintRig: newMaintRig(t, types...), groups: map[string]chstore.ExceptionGroup{}, muted: map[string]bool{}}
	x.n = x.attach(New(nil))
	x.e = &ExceptionNotifier{n: x.n, sent: map[string]int64{},
		prio:    func(g chstore.ExceptionGroup) (string, string) { return g.Priority, "neden" },
		ignored: func(_ context.Context, id string) (bool, error) { return x.muted[id], nil },
		groups: func(_ context.Context, fps []string) (map[string]chstore.ExceptionGroup, error) {
			out := map[string]chstore.ExceptionGroup{}
			for _, fp := range fps {
				if g, ok := x.groups[fp]; ok {
					out[fp] = g
				}
			}
			return out, x.err
		},
		oracleRef: func(chstore.ExceptionGroup) (OracleGroupRef, bool) {
			return OracleGroupRef{SourceID: "s", SourceName: "src-crm", Unread: x.unread}, true
		},
	}
	x.n.maint.exceptions = x.e.maintStates
	x.e.send = func(ctx context.Context, p chstore.Problem) { x.send(ctx, p) }
	return x
}

// send — GERÇEK huni, pencere açık.
func (x *excRig) send(ctx context.Context, p chstore.Problem) {
	p.RunbookURL = "https://runbook.example.test"
	x.n.mwMu.Lock()
	x.n.mwList, x.n.mwAt = x.wins, time.Now()
	x.n.mwMu.Unlock()
	x.n.SendProblemAlert(ctx, p)
}

func (x *excRig) group(fp, state, prio string) chstore.ExceptionGroup {
	now := time.Now()
	g := chstore.ExceptionGroup{Fingerprint: fp, Type: "TimeoutError", Message: "m-" + fp, Service: "svc-a", State: state, Priority: prio,
		Occurrences: 50, FirstSeen: now.Add(-2 * time.Hour).UnixNano(), LastSeen: now.UnixNano()}
	x.groups[fp] = g
	return g
}

// hold — kanal yolunun göndereceği Problem pencerede.
func (x *excRig) hold(g chstore.ExceptionGroup, id string) {
	p := exceptionGroupProblem(g, g.State, g.Priority, "neden")
	p.ID = id
	x.send(context.Background(), p)
}

func (x *excRig) maintenance() { x.wins = []chstore.MaintenanceWindow{x.window(-time.Hour, time.Hour)} }

func TestMaintenanceExceptionOnceAfterWindow(t *testing.T) {
	x := newExcRig(t, "slack")
	x.maintenance()
	g := x.group("aa11", chstore.ExStateNew, "P2")
	x.hold(g, exceptionGroupID("aa11", chstore.ExStateNew))
	if len(x.notices) != 1 {
		t.Fatalf("kayıt: %v", x.notices)
	}
	x.tick(x.n, time.Second)
	if len(x.funnel) != 0 || len(x.notices) != 1 {
		t.Fatal("pencere sürerken bırakıldı")
	}
	x.wins = nil // elle silindi; ilk görülme 2 sa önce: "yeni grup" yaşı aranmaz
	x.err = errors.New("ch")
	x.tick(x.n, time.Second)
	if len(x.funnel) != 0 || len(x.notices) != 1 {
		t.Fatal("grup okunamazken karar verildi")
	}
	x.err = nil
	x.tick(x.n, time.Second)
	x.tick(x.n, 2*time.Second)
	if len(x.bodies) != 1 || !strings.Contains(x.bodies[0], maintNoteExceptionTR) || len(x.notices) != 0 {
		t.Fatalf("tek bildirim + cümle beklenir: %v, kalan %v", x.bodies, x.notices)
	}
	if e := x.log[0]; e.RelatedKind != "exception" || e.RelatedID != "exception-group:aa11" {
		t.Fatalf("kanal yolunun tekilleştirme kaydı: %+v", e)
	}
}

// Tür okunamazsa yalnız o tür bekler: Problem bildirimi durmaz.
func TestMaintenanceReadErrorIsPerKind(t *testing.T) {
	x := newExcRig(t, "slack")
	x.maintenance()
	x.open(x.n, context.Background(), holdProblem("p-1", time.Second))
	x.hold(x.group("aa11", chstore.ExStateNew, "P1"), "exception-group:aa11")
	x.wins, x.err = nil, errors.New("ch")
	x.tick(x.n, time.Second)
	if len(x.funnel) != 1 || x.funnel[0] != "p-1" || len(x.notices) != 1 {
		t.Fatalf("huni %v, kalan %v", x.funnel, x.notices)
	}
}

func TestHeldExceptionConditions(t *testing.T) {
	at := time.Now().Add(-time.Hour).UnixNano()
	ora := chstore.OracleGroupFingerprint("s", "ORA-00001", "OP_A")
	up := exceptionRegressionP1ID("aa11", &at)
	for name, c := range map[string]struct {
		fp, state, prio, id string
		mutate              func(x *excRig, g *chstore.ExceptionGroup)
		sent, kept          bool
	}{
		"yeni, sürüyor":                {"aa11", chstore.ExStateNew, "P2", "exception-group:aa11", nil, true, false},
		"yeni, P1 oldu":                {"aa11", chstore.ExStateNew, "P1", "exception-group:aa11", nil, true, false},
		"çözüldü":                      {"aa11", chstore.ExStateResolved, "P2", "exception-group:aa11", nil, false, false},
		"yok sayıldı":                  {"aa11", chstore.ExStateIgnored, "P1", "exception-group:aa11", nil, false, false},
		"üstlenildi":                   {"aa11", chstore.ExStateAcknowledged, "P1", "exception-group:aa11", nil, false, false},
		"P3'e indi":                    {"aa11", chstore.ExStateNew, "P3", "exception-group:aa11", nil, false, false},
		"sustu":                        {"aa11", chstore.ExStateNew, "P1", "exception-group:aa11", func(_ *excRig, g *chstore.ExceptionGroup) { g.LastSeen -= int64(20 * time.Minute) }, false, false},
		"geri döndü":                   {"aa11", chstore.ExStateRegressed, "P2", "exception-group:aa11:regressed", nil, true, false},
		"geri döndü, P1 olağan yoldan": {"aa11", chstore.ExStateRegressed, "P1", "exception-group:aa11:regressed", nil, false, false},
		"geri döndü P1":                {"aa11", chstore.ExStateRegressed, "P1", up, nil, true, false},
		"başka dönüşün P1'i":           {"aa11", chstore.ExStateRegressed, "P1", up + "9", nil, false, false},
		"geri döndü P1, taban susturulmuş": {"aa11", chstore.ExStateRegressed, "P1", up,
			func(x *excRig, _ *chstore.ExceptionGroup) { x.muted["exception-group:aa11:regressed"] = true }, false, false},
		"Oracle P1":         {ora, chstore.ExStateNew, "P1", exceptionOracleP1ID(ora), nil, true, false},
		"Oracle P2'ye indi": {ora, chstore.ExStateRegressed, "P2", exceptionOracleP1ID(ora), nil, true, false},
		"Oracle P2'ye indi, bu dönüşü susturulmuş": {ora, chstore.ExStateRegressed, "P2", exceptionOracleP1ID(ora),
			func(x *excRig, _ *chstore.ExceptionGroup) { x.muted["exception-group:"+ora+":regressed"] = true }, false, false},
		"Oracle durdu, soğuma sürüyor": {ora, chstore.ExStateNew, "P1", exceptionOracleP1ID(ora),
			func(_ *excRig, g *chstore.ExceptionGroup) { g.LastSeen -= int64(20 * time.Minute) }, false, true},
		"Oracle okunamadı": {ora, chstore.ExStateNew, "P3", exceptionOracleP1ID(ora), func(x *excRig, _ *chstore.ExceptionGroup) { x.unread = true }, false, true},
		"Oracle susturulmuş": {ora, chstore.ExStateNew, "P1", exceptionOracleP1ID(ora),
			func(x *excRig, _ *chstore.ExceptionGroup) { x.muted["exception-group:"+ora] = true }, false, false},
	} {
		t.Run(name, func(t *testing.T) {
			x := newExcRig(t, "slack")
			g := x.group(c.fp, c.state, c.prio)
			g.ResolvedAt = &at
			if c.mutate != nil {
				c.mutate(x, &g)
			}
			x.groups[c.fp] = g
			x.notices[chstore.MaintenanceNotice{ProblemID: c.id, HeldAt: at, Kind: chstore.NotifyKindException}] = true
			x.tick(x.n, 0)
			if (len(x.bodies) == 1) != c.sent || (len(x.notices) == 1) != c.kept {
				t.Fatalf("mesaj %d, kalan %d", len(x.bodies), len(x.notices))
			}
		})
	}
}

// Pencere sürerken çözülen grup kapatılmaz: pencere bitmeden yeniden dönerse
// kanal yolu aynı kimliği ikinci kez kaydetmez.
func TestMaintenanceExceptionResolvedInsideWindowWaits(t *testing.T) {
	x := newExcRig(t, "slack")
	x.wins = []chstore.MaintenanceWindow{x.window(-2*time.Hour, time.Hour)}
	x.wins[0].Severity = "critical"
	g := x.group("aa11", chstore.ExStateResolved, "P3")
	x.notices[chstore.MaintenanceNotice{ProblemID: "exception-group:aa11:regressed", HeldAt: 1, Kind: chstore.NotifyKindException}] = true
	x.tick(x.n, 0)
	if len(x.notices) != 1 {
		t.Fatal("pencere sürerken kapatıldı")
	}
	g.State, g.Priority = chstore.ExStateRegressed, "P2"
	x.groups["aa11"], x.wins = g, nil
	x.tick(x.n, 0)
	if len(x.bodies) != 1 || len(x.notices) != 0 {
		t.Fatalf("mesaj %d, kalan %d", len(x.bodies), len(x.notices))
	}
}

// Bir grubun P2 ve P1 kaydı birlikte bekliyorsa tek mesaj gider.
func TestMaintenanceExceptionNewestPerGroup(t *testing.T) {
	x := newExcRig(t, "slack")
	g := x.group("aa11", chstore.ExStateRegressed, "P2")
	up := exceptionRegressionP1ID("aa11", g.ResolvedAt)
	for i, id := range []string{"exception-group:aa11:regressed", up} {
		x.notices[chstore.MaintenanceNotice{ProblemID: id, HeldAt: int64(i + 1), Kind: chstore.NotifyKindException}] = true
	}
	x.tick(x.n, 0)
	if len(x.funnel) != 1 || x.funnel[0] != up || len(x.notices) != 0 {
		t.Fatalf("huni %v, kalan %v", x.funnel, x.notices)
	}
}

// Kaynak özeti pencerede susarsa üyeler kaydedilir; bitince tek özet gider.
func TestMaintenanceOracleRollup(t *testing.T) {
	x := newExcRig(t, "slack")
	x.maintenance()
	x.wins[0].Service = chstore.OracleGroupFallbackService("src-crm") // yalnız özetin servisi: üyelerinki dışarıda
	var cands []oracleP1Cand
	for i := range exOracleP1RollupMin + 1 {
		fp := chstore.OracleGroupFingerprint("s", "ORA-00001", fmt.Sprintf("OP_%d", i))
		cands = append(cands, oracleP1Cand{g: x.group(fp, chstore.ExStateNew, "P1"), state: chstore.ExStateNew})
	}
	x.e.routeOracleP1(context.Background(), time.Now(), cands, 0)
	if len(x.notices) != len(cands) {
		t.Fatalf("üye kayıtları: %v", x.notices)
	}
	x.tick(x.n, time.Second)
	if len(x.funnel) != 0 {
		t.Fatal("özeti susturan pencere sürerken üyeler gönderildi")
	}
	x.wins = nil
	x.tick(x.n, time.Second)
	if len(x.bodies) != 1 || !strings.Contains(x.bodies[0], "Bakım sırasında açılan 6 hata hâlâ açık") || len(x.notices) != 0 {
		t.Fatalf("özet: %v, kalan %d", x.bodies, len(x.notices))
	}
}

func (x *excRig) incidents(rows map[string]chstore.Problem) {
	x.n.maint.incidents = func(_ context.Context, ids []string) ([]chstore.Problem, error) {
		var out []chstore.Problem
		for _, id := range ids {
			if p, ok := rows[id]; ok {
				out = append(out, p)
			}
		}
		return out, nil
	}
}

func TestMaintenanceIncident(t *testing.T) {
	inc := chstore.Incident{ID: "i-1", Title: "checkout", Severity: "critical", Service: "svc-a", Status: "open", StartedAt: 1}
	events := []chstore.IncidentEvent{{Kind: "created", Actor: "operator"}, {Kind: "note", Actor: "x"}}
	p := incidentNow(inc, events)
	if p.Status != "open" || !strings.Contains(p.Description, "actor: operator") {
		t.Fatalf("%+v", p)
	}
	for status, sent := range map[string]bool{"open": true, "acknowledged": false, "resolved": false} {
		x := newExcRig(t, "slack")
		x.maintenance()
		x.send(context.Background(), p)
		if len(x.notices) != 1 {
			t.Fatalf("kayıt: %v", x.notices)
		}
		now := inc
		now.Status = status
		if status == "resolved" {
			at := time.Now().Add(time.Second).UnixNano()
			now.ResolvedAt = &at
		}
		x.incidents(map[string]chstore.Problem{"i-1": incidentNow(now, events)})
		x.wins = nil
		x.tick(x.n, time.Second)
		if (len(x.bodies) == 1) != sent || len(x.notices) != 0 {
			t.Fatalf("%s: mesaj %d, kalan %d", status, len(x.bodies), len(x.notices))
		}
		if sent && !strings.Contains(x.bodies[0], maintNoteIncidentTR) {
			t.Fatalf("cümle yok: %s", x.bodies[0])
		}
	}
	// Yükselme açılış değildir; Incidents kapalıyken okunan incident yoktur.
	x := newExcRig(t)
	x.maintenance()
	x.send(WithRefire(context.Background()), p)
	if len(x.notices) != 0 {
		t.Fatal("yükselme kaydedildi")
	}
	if ps, err := New(nil).readOpenIncidents(context.Background(), []string{"i-1"}); ps != nil || err != nil {
		t.Fatalf("Incidents kapalı: %v %v", ps, err)
	}
}

// Problem ve incident'ı birlikte bırakılınca penceresiz hâldeki gibi birer
// mesaj; türlerin toplamı 5'i geçerse kanal başına tek özet.
func TestMaintenanceMixedKinds(t *testing.T) {
	for _, c := range []struct {
		problems, exceptions, messages int
		title                          string
	}{
		{1, 0, 2, ""},
		{3, 1, 5, ""},
		{3, 2, 1, "Bakım sırasında açılan 3 Problem, 1 incident ve 2 hata hâlâ açık"},
	} {
		x := newExcRig(t, "slack")
		x.maintenance()
		inc := incidentNow(chstore.Incident{ID: "i-1", Title: "checkout", Severity: "warning", Service: "svc-a", Status: "open", StartedAt: 1}, nil)
		x.send(context.Background(), inc)
		x.incidents(map[string]chstore.Problem{"i-1": inc})
		for i := range c.problems {
			x.open(x.n, context.Background(), holdProblem(fmt.Sprintf("p-%d", i), time.Second))
		}
		for i := range c.exceptions {
			fp := fmt.Sprintf("aa%d", i)
			x.hold(x.group(fp, chstore.ExStateNew, "P1"), "exception-group:"+fp)
		}
		x.wins = nil
		x.tick(x.n, time.Second)
		if len(x.bodies) != c.messages || len(x.notices) != 0 || !strings.Contains(x.bodies[0], c.title) {
			t.Fatalf("%+v: %d mesaj, kalan %d: %v", c, len(x.bodies), len(x.notices), x.bodies)
		}
		if len(x.log) != 1+c.problems+c.exceptions {
			t.Fatalf("gönderim kaydı: %d", len(x.log))
		}
	}
}

func TestMaintSummaryTexts(t *testing.T) {
	for want, c := range map[string]maintCounts{
		"6 Problem": {problems: 6}, "7 hata": {exceptions: 7}, "4 Problem ve 3 hata": {problems: 4, exceptions: 3},
		"4 Problem, 2 incident ve 3 hata": {4, 2, 3},
	} {
		if c.String() != want {
			t.Errorf("%q, want %q", c.String(), want)
		}
	}
	if got := (maintCounts{problems: 6}).intro(); got != "Bu Problem'ler bakım penceresi sırasında açıldı; bildirimleri bu yüzden gecikti." {
		t.Errorf("Problem özeti değişti: %s", got)
	}
	if got := (maintCounts{exceptions: 6}).intro(); got != "Bu hatalar bakım penceresi sırasında görüldü; bildirimleri bu yüzden gecikti." {
		t.Errorf("hata özeti: %s", got)
	}
}

// Pencerede P1 iken susan Oracle grubu pencere bitince durmuşsa kayıt soğuma
// boyunca bekler: defter olağan yolu o süre kapatır, yeniden P1 olursa kayıt gider.
func TestMaintenanceOracleReburstInsideCooldown(t *testing.T) {
	x := newExcRig(t, "slack")
	x.maintenance()
	fp := chstore.OracleGroupFingerprint("s", "ORA-00001", "OP_A")
	g := x.group(fp, chstore.ExStateNew, "P1")
	cand := []oracleP1Cand{{g: g, state: chstore.ExStateNew}}
	x.e.routeOracleP1(context.Background(), time.Now(), cand, 0)
	x.wins = nil
	at := func(after time.Duration, seenAgo time.Duration) {
		g.LastSeen = time.Now().Add(after - seenAgo).UnixNano()
		x.groups[fp] = g
		x.tick(x.n, after)
	}
	at(time.Hour, 30*time.Minute)
	if len(x.bodies) != 0 || len(x.notices) != 1 {
		t.Fatalf("durmuş grup: mesaj %d, kalan %d", len(x.bodies), len(x.notices))
	}
	if n := x.e.routeOracleP1(context.Background(), time.Now().Add(2*time.Hour), cand, 0); n != 0 {
		t.Fatal("olağan yol soğumada da gönderdi: bekleyen kayıt ikinci mesaj olurdu")
	}
	at(2*time.Hour, 0)
	at(2*time.Hour+time.Minute, 0)
	if len(x.bodies) != 1 || len(x.notices) != 0 {
		t.Fatalf("yeniden P1: mesaj %d, kalan %d", len(x.bodies), len(x.notices))
	}
	// Soğuma dolunca olağan yol açık: durmuş grubun kaydı kapanır.
	y := newExcRig(t, "slack")
	g.LastSeen = time.Now().UnixNano()
	y.groups[fp] = g
	y.notices[chstore.MaintenanceNotice{ProblemID: exceptionOracleP1ID(fp), HeldAt: time.Now().UnixNano(), Kind: chstore.NotifyKindException}] = true
	y.tick(y.n, exOracleP1Cooldown+time.Minute)
	if len(y.bodies) != 0 || len(y.notices) != 0 {
		t.Fatalf("soğuma doldu: mesaj %d, kalan %d", len(y.bodies), len(y.notices))
	}
}

// Atlandıktan sonra olağan yoldan giden grup ikinci kez gitmez; P2'de grubun
// taban kimliğinin gönderimi de sayılır (P1'de sayılmaz: yükselme ayrı bildirim).
func TestMaintenanceExceptionAlreadySent(t *testing.T) {
	ora := chstore.OracleGroupFingerprint("s", "ORA-00001", "OP_A")
	for name, c := range map[string]struct {
		fp, prio, id, sentID string
		messages             int
	}{
		"aynı kimlik":     {"aa11", "P2", "exception-group:aa11", "exception-group:aa11", 0},
		"P2, taban gitti": {ora, "P2", exceptionOracleP1ID(ora), "exception-group:" + ora, 0},
		"P1, taban gitti": {ora, "P1", exceptionOracleP1ID(ora), "exception-group:" + ora, 1},
	} {
		x := newExcRig(t, "slack")
		x.group(c.fp, chstore.ExStateNew, c.prio)
		held := time.Now().Add(-time.Hour).UnixNano()
		x.notices[chstore.MaintenanceNotice{ProblemID: c.id, HeldAt: held, Kind: chstore.NotifyKindException}] = true
		// Gerçek sorgu gibi: yalnız sorulan kimlikler döner.
		x.n.maint.sends = func(_ context.Context, ms []chstore.MaintenanceNotice) (map[string]int64, error) {
			out := map[string]int64{}
			for _, m := range ms {
				if m.ProblemID == c.sentID {
					out[c.sentID] = held + 1
				}
			}
			return out, nil
		}
		x.tick(x.n, 0)
		if len(x.bodies) != c.messages || len(x.notices) != 0 {
			t.Errorf("%s: mesaj %d, kalan %d", name, len(x.bodies), len(x.notices))
		}
	}
}

// Gecikme payı (5 dk) dolmuş kayıt okuma hatasında "grup yok" sayılıp kapatılmaz.
func TestMaintenanceExceptionOldNoticeSurvivesReadError(t *testing.T) {
	x := newExcRig(t, "slack")
	x.group("aa11", chstore.ExStateNew, "P1")
	x.notices[chstore.MaintenanceNotice{ProblemID: "exception-group:aa11", HeldAt: time.Now().Add(-time.Hour).UnixNano(), Kind: chstore.NotifyKindException}] = true
	x.err = errors.New("ch")
	x.tick(x.n, 0)
	if len(x.bodies) != 0 || len(x.notices) != 1 {
		t.Fatalf("mesaj %d, kalan %d", len(x.bodies), len(x.notices))
	}
}

func TestNewExceptionNotifierWiresMaintenance(t *testing.T) {
	n := New(nil)
	NewExceptionNotifier(nil, n, nil, nil)
	if n.maint.exceptions == nil {
		t.Fatal("bağlantı yok: bekleyen hata bildirimleri hiç gitmezdi")
	}
}

// Pencerede yalnız incident açılışı kaydedilir; yükselme ve çözülme değil.
func TestMaintenanceIncidentLifecycleKinds(t *testing.T) {
	inc := chstore.Incident{ID: "i-1", Title: "checkout", Severity: "critical", Service: "svc-a", Status: "open", StartedAt: 1}
	for kind, want := range map[string]int{"created": 1, "severity_raised": 0, "resolved": 0} {
		x := newExcRig(t)
		x.maintenance()
		ctx, p := incidentAlert(inc, chstore.IncidentEvent{Kind: kind})
		x.send(ctx, p)
		if len(x.notices) != want {
			t.Errorf("%s: %d kayıt, beklenen %d", kind, len(x.notices), want)
		}
	}
}
