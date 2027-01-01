package evaluator

// unread.go — bu tikte ÖLÇÜLEMEYEN kural / özneler (operatör kararı, 2027-01-01).
//
// Okuması hata, zaman aşımı ya da kısmi cevapla biten dedektör açık satırına
// dokunmaz, yalnız buraya yazar. Kararı tek yer verir: sweepStaleProblems bayat
// satırı burada bulursa kapatmaz, chstore.StepProblemHold ile en çok 3 saat
// bekletir ("ölçüm okunamıyor"). Burada olmayan bayat satır bugünkü gibi kapanır:
// silinen / kapatılan kural değerlendirilmez, gerçekten giden servisin okuması
// başarılıdır; ikisi de işaretlenmez.
//
// Satırını kendisi her tik yazan dedektörler (db-health, svc-slowdown, host-*,
// iis-pool, metrik kuralı, watcher) süpürmeye hiç düşmez; aynı adımı holdUnread
// ile kendileri atar. Süre satırdaki nottan okunur: bu set tik başına sıfırlanır,
// lider değişimi ve yeniden başlatma süreyi uzatmaz.

import (
	"context"
	"log"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/anomaly"
	"github.com/cilcenk/coremetry/internal/chstore"
)

// unreadMark — neden ölçülemedi.
type unreadMark struct {
	reason chstore.HoldReason
	// vmOnly — yalnız VictoriaMetrics ölçüsüyle açılmış satır için geçerli: VM
	// okunamazken örneklenmiş span ölçüsü o satırı "düzeldi" diye kapatmaz.
	vmOnly bool
}

// unreadSet — tik başına; yalnız tik goroutine'i yazar ve okur.
type unreadSet struct {
	rules    map[string]unreadMark
	pairs    map[breachKey]unreadMark
	prefixes map[string]unreadMark
}

func newUnreadSet() *unreadSet {
	return &unreadSet{rules: map[string]unreadMark{}, pairs: map[breachKey]unreadMark{}, prefixes: map[string]unreadMark{}}
}

// markUnread… — nil set (tik dışı çağrı, test) yazımı yutar.
func (e *Evaluator) markUnreadRule(ruleID string, reason chstore.HoldReason) {
	if e.unread != nil {
		e.unread.rules[ruleID] = unreadMark{reason: reason}
	}
}

func (e *Evaluator) markUnreadPair(ruleID, service string, vmOnly bool) {
	if e.unread != nil {
		e.unread.pairs[breachKey{RuleID: ruleID, Service: service}] = unreadMark{reason: chstore.HoldUnread, vmOnly: vmOnly}
	}
}

func (e *Evaluator) markUnreadPrefix(prefix string) {
	if e.unread != nil {
		e.unread.prefixes[prefix] = unreadMark{reason: chstore.HoldUnread}
	}
}

// holdAllStale — hiçbir kural değerlendirilemedi (kural ya da servis listesi
// okunamadı): bayatlayan her satır ölçülemedi sayılır ve 3 saat kuralıyla bekler.
// Bu arada silinen kuralın satırı ilk değerlendirilen tikte bugünkü gibi kapanır.
func (e *Evaluator) holdAllStale(ctx context.Context) {
	e.markUnreadPrefix("")
	e.sweepStaleProblems(ctx)
}

// of — SAF: satır bu tikte ölçülemedi mi.
func (u *unreadSet) of(p chstore.Problem) (chstore.HoldReason, bool) {
	if u == nil {
		return "", false
	}
	if m, ok := u.rules[p.RuleID]; ok {
		return m.reason, true
	}
	if m, ok := u.pairs[breachKey{RuleID: p.RuleID, Service: p.Service}]; ok && (!m.vmOnly || openedOnVM(p)) {
		return m.reason, true
	}
	for pre, m := range u.prefixes {
		if strings.HasPrefix(p.RuleID, pre) {
			return m.reason, true
		}
	}
	return "", false
}

// openedOnVM — SAF: satırın kanıtı VictoriaMetrics ölçüsü mü.
func openedOnVM(p chstore.Problem) bool {
	src, _ := chstore.ParseEvidenceSource(p.Description)
	return src == chstore.StdSourceVM
}

// blindRecovery — SAF: satırı açan kaynak (VM) okunamadı, düzelme yalnız span
// yedeğinden geliyor: düzelme kanıtı değildir.
func blindRecovery(src anomaly.AlertSource, open chstore.Problem) bool {
	return src.ReadFailed() && openedOnVM(open)
}

// unmeasured — satır ölçülmüyor: yaşla şiddet kazanmaz (yükseltme bildirimi
// ölçülmemiş bir satır için gitmesin).
func (e *Evaluator) unmeasured(p chstore.Problem) bool {
	if chstore.ProblemHeld(p.Description) || e.vmRuleUnmeasured(p.ID) {
		return true
	}
	_, ok := e.unread.of(p)
	return ok
}

// sweepStep — SAF: bayat satırın kararı. unread → en çok 3 saat bekler, sonra
// gerekçesiyle kapanır; değilse bugünkü "source silent" kapanışı.
func (u *unreadSet) sweepStep(p chstore.Problem, now time.Time) (out chstore.Problem, closed bool) {
	if reason, ok := u.of(p); ok {
		return chstore.StepProblemHold(p, reason, p.UpdatedAt, now)
	}
	chstore.MarkResolved(&p, now.UnixNano())
	// Mark the resolution reason inline so an operator auditing /problems sees
	// why this row closed without a corresponding threshold-crossing event.
	p.Description = appendStaleSuffix(p.Description)
	return p, true
}

// holdUnread — satırlarını kendisi tazeleyen dedektörün okuma-hatası adımı:
// satırlar notla yazılır, süresi dolan gerekçesiyle kapanır.
func (e *Evaluator) holdUnread(ctx context.Context, upsert func(context.Context, chstore.Problem) error, rows []chstore.Problem, lastMeasured, now time.Time) (open int) {
	for _, p := range rows {
		q, expired := chstore.StepProblemHold(p, chstore.HoldUnread, lastMeasured, now)
		if !expired {
			open++
		}
		if err := upsert(ctx, q); err != nil {
			log.Printf("[evaluator] unread hold %s: %v", p.ID, err)
			continue
		}
		if expired {
			e.countResolved()
			log.Printf("[evaluator] PROBLEM AUTO-RESOLVED (unread for %s): %s · %s", chstore.ProblemHoldMax, p.Service, p.RuleID)
		}
	}
	return open
}

// problemRows — snapshot işaretçilerinden kopya (paylaşımlı memo değişmesin).
func problemRows(ps []*chstore.Problem) []chstore.Problem {
	out := make([]chstore.Problem, 0, len(ps))
	for _, p := range ps {
		out = append(out, *p)
	}
	return out
}

// lowerBoundVerdict — SAF: kısmi sayım gerçek sayımın ALT SINIRIDIR. "büyüktür"
// kuralında ihlal kesindir, ihlal yokluğu değildir; "küçüktür"de tersi.
// false → ölçüm okunamadı sayılır.
func lowerBoundVerdict(comparator string, breached bool) bool {
	switch comparator {
	case ">", ">=":
		return breached
	case "<", "<=":
		return !breached
	}
	return false
}
