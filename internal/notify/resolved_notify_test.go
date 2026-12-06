package notify

// resolved_notify_test.go — v0.10.2578 ÇÖZÜLDÜ döngüsü (resolved_notify.go).
//
//   - TestResolvedNotifyDefaultSendsUnchanged (PIN): varsayılan politika
//     (resolvedNotify = shadow) ile döngü HİÇBİR ŞEY göndermez — yalnız karar
//     işareti yazar; off kipinde hiçbir okuma yapmaz; SendProblemAlert hunisi
//     bu özelliğe hiç dokunmaz.
//   - enforce: açılışı gitmiş P2 kapanışı bir kez gönderilir; P3 / açılışı
//     gitmemiş / flap gönderilmez; yeniden başlatma sonrası işaret tekrar
//     gönderimi önler.

import (
	"context"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

type resRig struct {
	mu     sync.Mutex
	cands  []chstore.Problem
	others []chstore.Problem
	sends  map[string]chstore.ResolvedSendFacts
	marks  []chstore.OpenHoldMarker
	sent   []string
	reads  int
}

func (r *resRig) attach(n *Notifier) *Notifier {
	n.res.cands = func(context.Context, time.Time, time.Time) ([]chstore.Problem, error) {
		r.mu.Lock()
		defer r.mu.Unlock()
		r.reads++
		return append([]chstore.Problem(nil), r.cands...), nil
	}
	n.res.markers = func(context.Context, time.Time) ([]chstore.OpenHoldMarker, error) {
		r.mu.Lock()
		defer r.mu.Unlock()
		return append([]chstore.OpenHoldMarker(nil), r.marks...), nil
	}
	n.res.sends = func(context.Context, []string, time.Time) (map[string]chstore.ResolvedSendFacts, error) {
		return r.sends, nil
	}
	n.res.others = func(context.Context, []string, time.Time) ([]chstore.Problem, error) { return r.others, nil }
	n.res.sink = func(_ context.Context, e chstore.NotificationLog) error {
		r.mu.Lock()
		defer r.mu.Unlock()
		r.marks = append(r.marks, chstore.OpenHoldMarker{ProblemID: e.RelatedID, Code: e.Error, At: time.Now().UnixNano()})
		return nil
	}
	n.res.send = func(_ context.Context, p chstore.Problem) {
		r.mu.Lock()
		defer r.mu.Unlock()
		r.sent = append(r.sent, p.ID+"/"+p.Status)
	}
	return n
}

func (r *resRig) codes() map[string]string {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := map[string]string{}
	for _, m := range r.marks {
		out[m.ProblemID] = m.Code
	}
	return out
}

func resProblem(id, svc string, resolvedAgo time.Duration) chstore.Problem {
	p := holdProblem(id, 3*time.Hour)
	p.Service = svc
	r := time.Now().Add(-resolvedAgo).UnixNano()
	p.Status, p.ResolvedAt = "resolved", &r
	return p
}

func newResRig() *resRig {
	return &resRig{
		cands: []chstore.Problem{
			resProblem("p-sent", "svc-a", 20*time.Minute),
			resProblem("p-p3", "svc-b", 20*time.Minute),
			resProblem("p-quiet", "svc-c", 20*time.Minute),
			resProblem("p-flap", "svc-d", 20*time.Minute),
		},
		others: []chstore.Problem{func() chstore.Problem {
			q := holdProblem("p-flap-2", 10*time.Minute) // 10 dk önce yeniden açıldı (flap 15 dk içinde)
			q.Service = "svc-d"
			return q
		}()},
		sends: map[string]chstore.ResolvedSendFacts{
			"p-sent": {OK: 2, P2: 2}, "p-p3": {OK: 1, P3: 1}, "p-flap": {OK: 1, P1: 1},
		},
	}
}

func setResolvedPolicy(t *testing.T, mode string) {
	t.Helper()
	p := chstore.DefaultNotifyPolicy()
	p.ResolvedNotify = mode
	chstore.SetNotifyPolicy(p)
	t.Cleanup(func() { chstore.SetNotifyPolicy(chstore.DefaultNotifyPolicy()) })
}

// TestResolvedNotifyDefaultSendsUnchanged — PIN.
func TestResolvedNotifyDefaultSendsUnchanged(t *testing.T) {
	chstore.SetNotifyPolicy(chstore.DefaultNotifyPolicy())
	if pol := chstore.CurrentNotifyPolicy(); pol.ResolvedNotify != chstore.NotifyModeShadow || pol.ResolvedNotifyFlapMin != 15 {
		t.Fatalf("varsayılan değişti: %q %d", pol.ResolvedNotify, pol.ResolvedNotifyFlapMin)
	}
	rig := newResRig()
	n := rig.attach(New(nil))
	n.res.send = func(context.Context, chstore.Problem) { t.Fatal("varsayılan kipte ÇÖZÜLDÜ gönderildi") }
	n.resolvedNotifyTick(context.Background(), time.Now())
	n.resolvedNotifyTick(context.Background(), time.Now())
	got := rig.codes()
	want := map[string]string{
		"p-sent": chstore.NotifyResolvedWouldSend,
		"p-p3":   chstore.NotifyResolvedSkipP3,
		"p-flap": chstore.NotifyResolvedSkipFlap,
	}
	if len(got) != len(want) {
		t.Fatalf("işaretler: %v", got)
	}
	for id, c := range want {
		if got[id] != c {
			t.Fatalf("%s: %q, beklenen %q", id, got[id], c)
		}
	}
	if len(rig.marks) != 3 {
		t.Fatalf("ikinci tik yeniden işaret yazdı: %d", len(rig.marks))
	}

	// off: hiçbir okuma.
	setResolvedPolicy(t, chstore.NotifyModeOff)
	rig2 := newResRig()
	n2 := rig2.attach(New(nil))
	n2.resolvedNotifyTick(context.Background(), time.Now())
	if rig2.reads != 0 || len(rig2.marks) != 0 {
		t.Fatalf("off kipinde okuma/yazım: %d %d", rig2.reads, len(rig2.marks))
	}

	// Huni bu özelliğe dokunmaz: SendProblemAlert (notify.go) ÇÖZÜLDÜ
	// döngüsünü bilmez — bugünkü gönderimler bayt bayt aynı yoldan.
	src, err := os.ReadFile("notify.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, frag := range []string{"ResolvedNotify", "resolvedNotify", "n.res."} {
		if strings.Contains(string(src), frag) {
			t.Fatalf("notify.go %q içeriyor — ÇÖZÜLDÜ kapısı huniye girmemeli", frag)
		}
	}
}

func TestResolvedNotifyEnforce(t *testing.T) {
	setResolvedPolicy(t, chstore.NotifyModeEnforce)
	rig := newResRig()
	n := rig.attach(New(nil))
	n.resolvedNotifyTick(context.Background(), time.Now())
	n.resolvedNotifyTick(context.Background(), time.Now())
	if strings.Join(rig.sent, ",") != "p-sent/resolved" {
		t.Fatalf("gönderim: %v", rig.sent)
	}
	if c := rig.codes(); c["p-sent"] != chstore.NotifyResolvedSent || c["p-quiet"] != "" {
		t.Fatalf("işaretler: %v", c)
	}
	// Yeniden başlatma: süreç defteri boş, işaret kalıcı → tekrar yok.
	n2 := rig.attach(New(nil))
	n2.resolvedNotifyTick(context.Background(), time.Now())
	if len(rig.sent) != 1 {
		t.Fatalf("yeniden başlatma sonrası tekrar: %v", rig.sent)
	}
	// Flap süresi dolmamış kapanış bu turda işlenmez (okuma penceresi dışı
	// olsa bile karar "bekle").
	rig.cands = []chstore.Problem{resProblem("p-new", "svc-e", time.Minute)}
	rig.sends["p-new"] = chstore.ResolvedSendFacts{OK: 1, P1: 1}
	n2.resolvedNotifyTick(context.Background(), time.Now())
	if len(rig.sent) != 1 {
		t.Fatalf("flap süresi dolmadan gönderildi: %v", rig.sent)
	}
}
