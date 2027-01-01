package ml

// unread_hold.go — kaynağı OKUNAMAYAN ML Problem'i (operatör kararı, 2027-01-01).
// Koşu zaten noDataHoldMax tutuluyordu ama Problem 15 dk sonra "anomali bitti"
// diye kapanıyordu (problem_end.go). Okuma hatasında satır koşuyla birlikte en çok
// 3 saat "ölçüm okunamıyor" notuyla açık kalır, sonra o gerekçeyle kapanır
// (chstore.StepProblemHold). Boş kova ve gerçekten biten anomali bugünkü gibi kapanır.

import (
	"context"
	"log"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// unreadService — servisin ML sinyali şu an okunamıyor mu: açık koşularının hepsi
// okunamıyor ya da (açık koşu yoksa) son kapanan koşu okunamadan süresini doldurdu.
// last: son geçerli görülme. known=false: servisin koşusu yok (yeniden başlatma).
func (t *tracker) unreadService(svc string) (last time.Time, unread, known bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	var closed *runInfo
	open := 0
	unread = true
	for _, r := range t.runs {
		if r.service != svc {
			continue
		}
		known = true
		if !r.closedAt.IsZero() {
			if closed == nil || r.closedAt.After(closed.closedAt) {
				closed = r
			}
			continue
		}
		open++
		unread = unread && r.unread
		if r.last.After(last) {
			last = r.last
		}
	}
	if open == 0 {
		if closed == nil {
			return time.Time{}, false, known
		}
		return closed.last, closed.noData && closed.unread, known
	}
	return last, unread, known
}

// serviceUnread — unreadService + yeniden başlatma: koşu yoksa servisin son
// 3 saatte açık kalmış kayıtlı olaylarına bakılır; hepsinin kaynağı bu tik
// okunamıyorsa satır bekler. Başka kaynağın arızası biten anomaliyi tutmaz.
// Kayıt da okunamazsa bekler (bilinmiyor).
func (r *Recorder) serviceUnread(svc string, recorded func(svc string) ([]chstore.MLEvent, error)) (last time.Time, unread bool) {
	last, unread, known := r.runs.unreadService(svc)
	if known {
		return last, unread
	}
	evs, err := recorded(svc)
	if err != nil {
		log.Printf("[ml] unread hold %s: olay kaydı okunamadı: %v", svc, err)
		return time.Time{}, true
	}
	unread = false
	for _, ev := range evs {
		if ev.Stage == chstore.MLStageClosed {
			continue
		}
		if !r.cov.unreadRecorded(ev) {
			return time.Time{}, false
		}
		unread = true
		if at := time.Unix(0, ev.LastSeen); at.After(last) {
			last = at
		}
	}
	return last, unread
}

// recordedEvents — servisin son ProblemHoldMax'ta görülen ML olayları.
func (r *Recorder) recordedEvents(ctx context.Context) func(string) ([]chstore.MLEvent, error) {
	return func(svc string) ([]chstore.MLEvent, error) {
		return r.store.ListMLEvents(ctx, chstore.MLEventsFilter{Service: svc, Since: time.Now().Add(-chstore.ProblemHoldMax)})
	}
}

// holdUnreadProblems — plan süzgeci. Okunamayan servise yeni satır AÇILMAZ (koşu
// süresi ölçüm gelmeden de dolar). Tazelenecek satır: okunuyorsa not düşer,
// okunamıyorsa notla yazılır. Kapanacak satır: okunamıyorsa "bitti" diye kapanmaz,
// bekler ya da süresi dolduysa gerekçesiyle kapanır (dönen liste).
func (r *Recorder) holdUnreadProblems(plan *groupProblemPlan, merged map[string]bool, recorded func(string) ([]chstore.MLEvent, error), now time.Time) (expired []chstore.Problem) {
	dropped := map[string]bool{}
	plan.Open = slices.DeleteFunc(plan.Open, func(p chstore.Problem) bool {
		_, unread, _ := r.runs.unreadService(p.Service)
		dropped[p.ID] = unread
		return unread
	})
	forget := func(_, id string) bool { return dropped[id] }
	maps.DeleteFunc(plan.LiveGroup, forget)
	maps.DeleteFunc(plan.LiveSvc, forget)

	step := func(p chstore.Problem) (chstore.Problem, bool) {
		last, unread := r.serviceUnread(p.Service, recorded)
		if !unread {
			p.Description = chstore.StripProblemHold(p.Description)
			return p, false
		}
		p.Description = stripResolveReason(p.Description)
		q, done := chstore.StepProblemHold(p, chstore.HoldUnread, last, now)
		if done {
			expired = append(expired, q)
		}
		return q, true
	}
	var refresh, resolve []chstore.Problem
	for _, p := range plan.Refresh {
		if !chstore.IsMLLiveProblem(p.RuleID) {
			refresh = append(refresh, p)
			continue
		}
		if q, _ := step(p); q.Status != "resolved" {
			refresh = append(refresh, q)
		}
	}
	for _, p := range plan.Resolve {
		if merged[p.ID] {
			resolve = append(resolve, p)
			continue
		}
		switch q, held := step(p); {
		case !held:
			resolve = append(resolve, q)
		case q.Status != "resolved":
			refresh = append(refresh, q)
		}
	}
	plan.Refresh, plan.Resolve = refresh, resolve
	return expired
}

// stripResolveReason — plan kapanış cümlesini açıklamaya eklemişti; bekleyen satırda olmaz.
func stripResolveReason(desc string) string {
	return strings.ReplaceAll(strings.ReplaceAll(desc, groupResolveReason, ""), svcResolveReason, "")
}
