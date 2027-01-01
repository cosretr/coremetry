package anomaly

// unread_hold.go — okunamayan dedektörün açık satırı (operatör kararı,
// 2027-01-01): en çok 3 saat "ölçüm okunamıyor" notuyla açık kalır, sonra o
// gerekçeyle kapanır (chstore.StepProblemHold). Üyelikler sahibinin satırında
// yaşar, burada tutulmaz.

import (
	"context"
	"log"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// seriesUnread — SAF: (servis, metrik) serisi bu tik OKUNAMADI mı. VM serisi
// okunduysa span okumasının hatası önemsizdir; VM'in ısınma / bütçe beklemesi
// okuma hatası değildir (satır bugünkü gibi tazelenir).
func seriesUnread(spanUnread bool, used redSourceUsed) bool {
	if used.Hold {
		return strings.HasPrefix(used.Reason, redReasonVMError)
	}
	return spanUnread && !used.VM
}

// ownerInUse — satırın canlı üyesi var mı; okunamadıysa var sayılır (HoldResolve ile aynı yön).
func ownerInUse(ctx context.Context, st MemberLister, p chstore.Problem, now time.Time) bool {
	if !chstore.OwnerEligibleRule(p.RuleID) {
		return false
	}
	live, err := HasLiveMembers(ctx, st, p, now)
	if err != nil {
		log.Printf("[anomaly] unread hold %s: canlı üyeler okunamadı (bu tik kapatılmıyor): %v", p.ID, err)
	}
	return live || err != nil
}

// holdUnread — match eden açık satırlara bekletme adımı; bildirim göndermez.
func (d *Detector) holdUnread(ctx context.Context, match func(chstore.Problem) bool) {
	snap, err := d.store.OpenProblemsSnapshot(ctx)
	if err != nil {
		log.Printf("[anomaly] unread hold: %v", err)
		return
	}
	now := time.Now()
	for _, p := range snap.All() {
		if p == nil || !match(*p) {
			continue
		}
		q, expired := chstore.StepProblemHold(*p, chstore.HoldUnread, time.Time{}, now)
		if expired && ownerInUse(ctx, d.store, *p, now) {
			q, expired = *p, false // notuyla açık kalır, son üye bitince kapanır
		}
		if err := d.store.UpsertProblem(ctx, q); err != nil {
			log.Printf("[anomaly] unread hold %s: %v", p.ID, err)
			continue
		}
		if expired {
			log.Printf("[anomaly] RESOLVED %s · %s (unread for %s)", p.Service, p.RuleID, chstore.ProblemHoldMax)
		}
	}
}
