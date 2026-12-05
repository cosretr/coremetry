package notify

// open_hold_test.go — açılış bekletmesi (open_hold.go).
//
//   - TestOpenHoldDefaultSendsUnchanged (PIN): varsayılan politika (openHold =
//     shadow, 90 sn) ile açılış, yükselme, 30 sn içinde çözülme ve P1 açılış
//     dizileri kapıdan BİREBİR aynı sırayla geçer; işaret yazılmaz, konu
//     okunmaz, defter dolmaz; kapı SendProblemAlert'te tek bir `return`a
//     bağlı ve "problem değil" kapısıyla gölge kancası arasında.
//   - enforce: bekletme, katılma, bırakma, düşürme, P1 / notify-only /
//     yükselme muafiyeti, işaret yazılamazsa anında gönderim, YENİDEN
//     BAŞLATMA sonrası bırakma (süreç belleği boş, işaret kalıcı).

import (
	"context"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// holdRig — kalıcı işaret deposu + problems tablosu + gönderim kaydı taklidi.
type holdRig struct {
	mu      sync.Mutex
	marks   []chstore.OpenHoldMarker
	rows    map[string]chstore.Problem
	sent    []chstore.Problem
	failPut bool
}

func (r *holdRig) attach(n *Notifier) *Notifier {
	n.hold.sink = func(_ context.Context, e chstore.NotificationLog) error {
		r.mu.Lock()
		defer r.mu.Unlock()
		if r.failPut {
			return context.DeadlineExceeded
		}
		r.marks = append(r.marks, chstore.OpenHoldMarker{ProblemID: e.RelatedID, Code: e.Error, At: time.Now().UnixNano()})
		return nil
	}
	n.hold.thread = func(context.Context, string) (*chstore.NotifyThread, error) { return nil, nil }
	n.hold.markers = func(context.Context, time.Time) ([]chstore.OpenHoldMarker, error) {
		r.mu.Lock()
		defer r.mu.Unlock()
		return append([]chstore.OpenHoldMarker(nil), r.marks...), nil
	}
	n.hold.problems = func(_ context.Context, ids []string) ([]chstore.Problem, error) {
		r.mu.Lock()
		defer r.mu.Unlock()
		var out []chstore.Problem
		for _, id := range ids {
			if p, ok := r.rows[id]; ok {
				out = append(out, p)
			}
		}
		return out, nil
	}
	n.hold.send = func(ctx context.Context, p chstore.Problem) {
		// Gerçek SendProblemAlert gibi: öncelik, sonra kapı (bırakma bağlamı geçer).
		p = withPriority(p)
		if n.openHoldGate(ctx, p) {
			r.mu.Lock()
			r.sent = append(r.sent, p)
			r.mu.Unlock()
		}
	}
	return n
}

func (r *holdRig) codes(id string) []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []string
	for _, m := range r.marks {
		if m.ProblemID == id {
			out = append(out, m.Code)
		}
	}
	return out
}

func holdProblem(id string, age time.Duration) chstore.Problem {
	return chstore.Problem{ID: id, RuleID: "user-rule-1", RuleName: "r", Service: "svc-a", Metric: "error_rate",
		Value: 1.5, Threshold: 1, Severity: "warning", Status: "open", StartedAt: time.Now().Add(-age).UnixNano()}
}

func setHoldPolicy(t *testing.T, mode string, sec int) {
	t.Helper()
	p := chstore.DefaultNotifyPolicy()
	p.OpenHold, p.OpenHoldSec = mode, sec
	chstore.SetNotifyPolicy(p)
	t.Cleanup(func() { chstore.SetNotifyPolicy(chstore.DefaultNotifyPolicy()) })
}

// TestOpenHoldDefaultSendsUnchanged — PIN (madde 5).
func TestOpenHoldDefaultSendsUnchanged(t *testing.T) {
	chstore.SetNotifyPolicy(chstore.DefaultNotifyPolicy())
	if pol := chstore.CurrentNotifyPolicy(); pol.OpenHold != chstore.NotifyModeShadow || pol.OpenHoldSec != 90 {
		t.Fatalf("varsayılan değişti: %q %d", pol.OpenHold, pol.OpenHoldSec)
	}
	n := New(nil) // store nil: kapı herhangi bir okuma/yazma yapsa panik
	n.hold.sink = func(context.Context, chstore.NotificationLog) error {
		t.Fatal("varsayılanda işaret yazıldı")
		return nil
	}
	n.hold.thread = func(context.Context, string) (*chstore.NotifyThread, error) {
		t.Fatal("varsayılanda konu okundu")
		return nil, nil
	}

	open := holdProblem("p-open", 2*time.Second)
	esc := open
	esc.Severity = "critical" // yükselme: aynı kimlik, ciddiyet arttı
	short := holdProblem("p-short", time.Second)
	shortRes := short
	shortRes.Status = "resolved"
	r := time.Now().UnixNano()
	shortRes.ResolvedAt = &r // 30 sn içinde çözüldü
	p1 := holdProblem("p-p1", time.Second)
	p1.Severity, p1.Value = "critical", 10 // büyük ihlal → P1

	scenarios := map[string][]chstore.Problem{
		"open":               {open},
		"escalate":           {open, esc},
		"resolve-within-30s": {short, shortRes},
		"P1 open":            {p1},
	}
	for name, calls := range scenarios {
		var got, want []string
		for _, c := range calls {
			c = withPriority(c)
			want = append(want, c.ID+"/"+c.Status+"/"+c.Severity+"/"+c.Priority)
			if n.openHoldGate(context.Background(), c) {
				got = append(got, c.ID+"/"+c.Status+"/"+c.Severity+"/"+c.Priority)
			}
		}
		if strings.Join(got, ",") != strings.Join(want, ",") {
			t.Fatalf("%s: gönderim dizisi değişti\n got  %v\n want %v", name, got, want)
		}
	}
	if len(n.hold.held) != 0 || len(n.hold.sent) != 0 {
		t.Fatalf("varsayılanda defter doldu: %+v %+v", n.hold.held, n.hold.sent)
	}
	// Döngü: işaret yoksa hiçbir şey göndermez.
	reads := 0
	n.hold.markers = func(context.Context, time.Time) ([]chstore.OpenHoldMarker, error) { reads++; return nil, nil }
	n.hold.send = func(context.Context, chstore.Problem) { t.Fatal("döngü işaretsiz gönderdi") }
	n.openHoldTick(context.Background(), time.Now())
	n.openHoldTick(context.Background(), time.Now())
	if reads != 1 {
		t.Fatalf("varsayılanda döngü her tik okudu: %d (boot'ta bir kez beklenir)", reads)
	}

	// off ve holdSec=0 da aynı (enforce değil / süre yok).
	for _, c := range []struct {
		mode string
		sec  int
	}{{chstore.NotifyModeOff, 90}, {chstore.NotifyModeEnforce, 0}} {
		setHoldPolicy(t, c.mode, c.sec)
		if !n.openHoldGate(context.Background(), withPriority(holdProblem("p-x", time.Second))) {
			t.Fatalf("%s/%d tuttu", c.mode, c.sec)
		}
	}

	// Kablo (AST): `if !n.openHoldGate(ctx, p) { return }`, "problem değil"
	// kapısından SONRA, gölge kancasından ve enforceGate'ten ÖNCE.
	src, err := os.ReadFile("notify.go")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "notify.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	var body *ast.BlockStmt
	for _, d := range f.Decls {
		if fd, ok := d.(*ast.FuncDecl); ok && fd.Name.Name == "SendProblemAlert" {
			body = fd.Body
		}
	}
	gateAt, verdictAt, shadowAt, enforceAt := -1, -1, -1, -1
	for i, st := range body.List {
		text := string(src[fset.Position(st.Pos()).Offset:fset.Position(st.End()).Offset])
		switch {
		case strings.Contains(text, "openHoldGate"):
			ifs, ok := st.(*ast.IfStmt)
			if !ok || ifs.Init != nil || ifs.Else != nil || len(ifs.Body.List) != 1 {
				t.Fatalf("kapı biçimi: %s", text)
			}
			if _, ok := ifs.Body.List[0].(*ast.ReturnStmt); !ok {
				t.Fatalf("kapı gövdesi yalnız return olmalı: %s", text)
			}
			if gateAt >= 0 {
				t.Fatal("kapı iki kez")
			}
			gateAt = i
		case strings.Contains(text, "verdictSilenced") && verdictAt < 0:
			verdictAt = i
		case strings.Contains(text, "shadowNotifyPolicy") && shadowAt < 0:
			shadowAt = i
		case strings.Contains(text, "enforceGate") && enforceAt < 0:
			enforceAt = i
		}
	}
	if !(verdictAt >= 0 && gateAt > verdictAt && shadowAt > gateAt && enforceAt > shadowAt) {
		t.Fatalf("sıra: verdict=%d gate=%d shadow=%d enforce=%d", verdictAt, gateAt, shadowAt, enforceAt)
	}
}

func TestOpenHoldEnforceHoldThenRelease(t *testing.T) {
	setHoldPolicy(t, chstore.NotifyModeEnforce, 90)
	rig := &holdRig{rows: map[string]chstore.Problem{}}
	n := rig.attach(New(nil))
	p := withPriority(holdProblem("p-1", 5*time.Second))
	rig.rows[p.ID] = p
	if n.openHoldGate(context.Background(), p) {
		t.Fatal("ilk açılış bekletilmedi")
	}
	if got := rig.codes(p.ID); len(got) != 1 || got[0] != chstore.NotifyOpenHoldHeld {
		t.Fatalf("işaret: %v", got)
	}
	// Bekletme sürerken gelen çağrı (ör. ciddiyet salınımı) katılır, yeni işaret yok.
	if n.openHoldGate(context.Background(), p) || len(rig.codes(p.ID)) != 1 {
		t.Fatal("katılma")
	}
	// Bekletme sürüyor: döngü göndermez.
	n.openHoldTick(context.Background(), time.Now())
	if len(rig.sent) != 0 {
		t.Fatal("erken bırakıldı")
	}
	// 90 sn sonra Problem hâlâ açık → tek gönderim + released.
	n.openHoldTick(context.Background(), time.Now().Add(100*time.Second))
	if len(rig.sent) != 1 || rig.sent[0].ID != p.ID || rig.sent[0].Status != "open" {
		t.Fatalf("bırakma: %+v", rig.sent)
	}
	if got := rig.codes(p.ID); len(got) != 2 || got[1] != chstore.NotifyOpenHoldReleased {
		t.Fatalf("işaretler: %v", got)
	}
	// Sonraki tik yeniden göndermez; sonraki yükselme bekletilmez.
	n.openHoldTick(context.Background(), time.Now().Add(200*time.Second))
	esc := p
	esc.Severity = "critical"
	if len(rig.sent) != 1 || !n.openHoldGate(context.Background(), withPriority(esc)) {
		t.Fatal("bırakılmış açılış tekrar / yükselme bekletildi")
	}
}

func TestOpenHoldEnforceDropWhenResolvedInside(t *testing.T) {
	setHoldPolicy(t, chstore.NotifyModeEnforce, 90)
	rig := &holdRig{rows: map[string]chstore.Problem{}}
	n := rig.attach(New(nil))
	p := withPriority(holdProblem("p-2", time.Second))
	if n.openHoldGate(context.Background(), p) {
		t.Fatal("bekletilmedi")
	}
	res := p
	res.Status = "resolved"
	r := p.StartedAt + int64(30*time.Second)
	res.ResolvedAt = &r
	rig.rows[p.ID] = res
	n.openHoldTick(context.Background(), time.Now().Add(40*time.Second))
	if len(rig.sent) != 0 {
		t.Fatalf("bekletme içinde kapanan gönderildi: %+v", rig.sent)
	}
	if got := rig.codes(p.ID); len(got) != 2 || got[1] != chstore.NotifyOpenHoldDropped {
		t.Fatalf("işaretler: %v", got)
	}
}

// Bekletme bittikten SONRA ama döngü bırakmadan önce kapanan Problem de
// düşer (kapanmış Problem'in açılışı gönderilmez).
func TestOpenHoldEnforceDropWhenResolvedBeforeRelease(t *testing.T) {
	setHoldPolicy(t, chstore.NotifyModeEnforce, 90)
	rig := &holdRig{rows: map[string]chstore.Problem{}}
	n := rig.attach(New(nil))
	p := withPriority(holdProblem("p-late", 20*time.Minute)) // geriye tarihli
	if n.openHoldGate(context.Background(), p) {
		t.Fatal("bekletilmedi")
	}
	res := p
	res.Status = "resolved"
	r := time.Now().Add(95 * time.Second).UnixNano()
	res.ResolvedAt = &r
	rig.rows[p.ID] = res
	n.openHoldTick(context.Background(), time.Now().Add(100*time.Second))
	if len(rig.sent) != 0 {
		t.Fatalf("kapanmış Problem'in açılışı gönderildi: %+v", rig.sent)
	}
	if got := rig.codes(p.ID); len(got) != 2 || got[1] != chstore.NotifyOpenHoldDropped {
		t.Fatalf("işaretler: %v", got)
	}
}

// Yeniden başlatma: bekleten süreç öldü; yeni süreç (boş bellek) işareti
// okur ve bekletme bitince bırakır — kayıp yok.
func TestOpenHoldEnforceSurvivesRestart(t *testing.T) {
	setHoldPolicy(t, chstore.NotifyModeEnforce, 90)
	rig := &holdRig{rows: map[string]chstore.Problem{}}
	old := rig.attach(New(nil))
	p := withPriority(holdProblem("p-3", time.Second))
	rig.rows[p.ID] = p
	if old.openHoldGate(context.Background(), p) {
		t.Fatal("bekletilmedi")
	}
	fresh := rig.attach(New(nil)) // lider değişti / süreç yeniden başladı
	fresh.openHoldTick(context.Background(), time.Now().Add(95*time.Second))
	if len(rig.sent) != 1 || rig.sent[0].ID != p.ID {
		t.Fatalf("yeniden başlatma sonrası bırakılmadı: %+v", rig.sent)
	}
	// Kip enforce'tan çıkarılsa da bekleyen biter.
	q := withPriority(holdProblem("p-4", time.Second))
	rig.rows[q.ID] = q
	if fresh.openHoldGate(context.Background(), q) {
		t.Fatal("bekletilmedi")
	}
	setHoldPolicy(t, chstore.NotifyModeShadow, 90)
	fresh.openHoldTick(context.Background(), time.Now().Add(95*time.Second))
	if len(rig.sent) != 2 || rig.sent[1].ID != q.ID {
		t.Fatalf("kip değişince yetim kaldı: %+v", rig.sent)
	}
}

func TestOpenHoldEnforceExemptions(t *testing.T) {
	setHoldPolicy(t, chstore.NotifyModeEnforce, 90)
	rig := &holdRig{rows: map[string]chstore.Problem{}}
	n := rig.attach(New(nil))
	p1 := holdProblem("p-p1", time.Second)
	p1.Severity, p1.Value = "critical", 10
	inc := holdProblem("p-inc", time.Second)
	inc.RuleID, inc.Kind = "incident:abc", chstore.NotifyKindIncident
	ex := holdProblem("p-ex", time.Second)
	ex.RuleID = chstore.ExceptionGroupRulePrefix + "new"
	res := holdProblem("p-res", time.Second)
	res.Status = "resolved"
	for _, p := range []chstore.Problem{p1, inc, ex, res} {
		if !n.openHoldGate(context.Background(), withPriority(p)) {
			t.Errorf("%s bekletildi", p.ID)
		}
	}
	// Yeniden başlama (konu ≤ 24 sa önce çözüldü) bekletilmez; konu okunamazsa da.
	n.hold.thread = func(context.Context, string) (*chstore.NotifyThread, error) {
		return &chstore.NotifyThread{State: chstore.NotifyThreadResolved, ResolvedAt: time.Now().Add(-time.Hour).UnixNano()}, nil
	}
	if !n.openHoldGate(context.Background(), withPriority(holdProblem("p-reopen", time.Second))) {
		t.Error("YENİDEN BAŞLADI bekletildi")
	}
	n.hold.thread = func(context.Context, string) (*chstore.NotifyThread, error) { return nil, context.DeadlineExceeded }
	if !n.openHoldGate(context.Background(), withPriority(holdProblem("p-noread", time.Second))) {
		t.Error("konu okunamadı ama bekletildi")
	}
	if len(rig.marks) != 0 {
		t.Fatalf("muaf çağrılar işaret yazdı: %+v", rig.marks)
	}
	// Geriye tarihli (StartedAt 10 dk önce) ve StartedAt'siz açılış YİNE
	// bekletilir: referans bildirimcinin ilk görmesi.
	n.hold.thread = func(context.Context, string) (*chstore.NotifyThread, error) { return nil, nil }
	aged := withPriority(holdProblem("p-aged", 10*time.Minute))
	nostart := withPriority(holdProblem("p-nostart", 0))
	nostart.StartedAt = 0
	if n.openHoldGate(context.Background(), aged) || n.openHoldGate(context.Background(), nostart) {
		t.Fatal("geriye tarihli / StartedAt'siz açılış bekletilmedi")
	}
	rig.marks = nil
	// İşaret yazılamazsa bekletme yok (kalıcılık yoksa tutma yok).
	rig.failPut = true
	if !n.openHoldGate(context.Background(), withPriority(holdProblem("p-nowrite", time.Second))) {
		t.Error("işaret yazılamadı ama bekletildi")
	}
	// Bekletilen açılış P1'e çıkarsa kapıdan anında geçer, döngü ikinci kez göndermez.
	rig.failPut = false
	q := withPriority(holdProblem("p-up", time.Second))
	rig.rows[q.ID] = q
	if n.openHoldGate(context.Background(), q) {
		t.Fatal("bekletilmedi")
	}
	up := q
	up.Severity, up.Value = "critical", 10
	up = withPriority(up)
	if !n.openHoldGate(context.Background(), up) {
		t.Fatal("P1'e çıkan bekletilmiş açılış tutuldu")
	}
	rig.rows[q.ID] = up
	n.openHoldTick(context.Background(), time.Now().Add(95*time.Second))
	if len(rig.sent) != 0 {
		t.Fatalf("P1 bırakımı döngüde yinelendi: %+v", rig.sent)
	}
}
