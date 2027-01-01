package evaluator

// app_oom.go — uygulamanın bellek hatası Problem'i (OutOfMemoryError /
// OutOfMemoryException; operatör onayı 2027-01-01). Kural ve okuma
// chstore/app_oom.go. Servis başına tek satır, kimlik zaman taşımaz:
//
//	bir istekte görüldü                    → P2
//	ikinci istekte ya da ikinci pod'da     → P1 (açıkken geri inmez)
//	servisin OOMKilled Problem'i açık      → ayrı satır yok, ona olay olarak eklenir
//	30 dakika yeni hata yok                → kapanır

import (
	"context"
	"log"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/notify"
)

func appOOMProblemID(service string) string { return "app-oom:" + service }

// appOOMPlan — bir tikin yazımları.
type appOOMPlan struct {
	Open, Refresh, Resolve, Escalated []chstore.Problem
	Events                            []chstore.MLEvent
}

func appOOMRow(f chstore.AppOOMFacts) chstore.Problem {
	p := chstore.Problem{
		ID: appOOMProblemID(f.Service), RuleID: chstore.RuleAppOOM, RuleName: chstore.AppOOMRuleName, Severity: "warning",
		Service: f.Service, Metric: chstore.AppOOMMetric, Value: float64(f.Requests), Threshold: chstore.AppOOMRepeat,
		Status: "open", Description: chstore.AppOOMSentence(f), StartedAt: f.FirstNs,
	}
	if f.Repeated() {
		p.Severity = "critical"
	}
	if !f.Host && len(f.Pods) > 0 {
		p.Pod = f.Pods[0]
	}
	return p
}

// planAppOOM — SAF. open: servis → bu kuralın açık satırı; killed: servis → açık
// OOMKilled Problem'i; joined: servis → ona daha önce eklenmiş olay.
func planAppOOM(hits map[string][]chstore.AppOOMHit, open, killed map[string]*chstore.Problem, joined map[string]chstore.MLEvent, now time.Time) appOOMPlan {
	var out appOOMPlan
	nowNs := now.UnixNano()
	for svc, hs := range hits {
		own, owner := open[svc], killed[svc]
		// OOMKilled Problem'ine eklenmiş hata, o kapanınca ikinci Problem açmaz.
		after := int64(0)
		if ev, ok := joined[svc]; ok && own == nil && owner == nil {
			after = ev.LastSeen
		}
		f, ok := chstore.SummarizeAppOOM(svc, hs, after)
		if !ok {
			continue
		}
		row := appOOMRow(f)
		if own != nil {
			row = *own
			fresh := appOOMRow(f)
			row.Value, row.Description, row.Pod = fresh.Value, fresh.Description, fresh.Pod
			if fresh.Severity == "critical" {
				row.Severity = "critical"
			}
		}
		if owner != nil {
			start := row.StartedAt
			if ev, ok := joined[svc]; ok && own == nil && ev.StartedAt < start {
				start = ev.StartedAt
			}
			out.Events = append(out.Events, chstore.NewMemberEvent(chstore.MLDetMemberAppOOM, row, *owner, start, nowNs, false))
			if own != nil {
				row.Description += chstore.MergedIntoNote(owner.ID)
				chstore.MarkResolved(&row, nowNs)
				out.Resolve = append(out.Resolve, row)
			}
			continue
		}
		switch {
		case own == nil:
			out.Open = append(out.Open, row)
		case row.Severity != own.Severity:
			out.Escalated = append(out.Escalated, row)
		default:
			out.Refresh = append(out.Refresh, row)
		}
	}
	for svc, own := range open {
		if _, ok := chstore.SummarizeAppOOM(svc, hits[svc], 0); ok {
			continue
		}
		row := *own
		chstore.MarkResolved(&row, nowNs)
		out.Resolve = append(out.Resolve, row)
	}
	return out
}

// evaluateAppOOM — tik geçişi.
func (e *Evaluator) evaluateAppOOM(ctx context.Context, snap *chstore.OpenProblems) {
	if snap == nil {
		return // açık satırlar okunamadı: var olanın üstüne yazılmaz
	}
	now := time.Now()
	open, killed := map[string]*chstore.Problem{}, map[string]*chstore.Problem{}
	var services []string
	for _, p := range snap.All() {
		switch {
		case p.RuleID == chstore.RuleAppOOM:
			open[p.Service] = p
			services = append(services, p.Service)
		case p.Metric == chstore.MLOOMMetric:
			killed[p.Service] = p
		}
	}
	hits, err := e.store.FindAppOOM(ctx, now, services)
	if err != nil {
		log.Printf("[evaluator] bellek hataları okunamadı: %v", err)
		e.markUnreadRule(chstore.RuleAppOOM, chstore.HoldUnread)
		return
	}
	if len(hits) == 0 && len(open) == 0 {
		return
	}
	evs, err := e.store.ListMLEvents(ctx, chstore.MLEventsFilter{Detector: chstore.MLDetMemberAppOOM, Since: now.Add(-chstore.AppOOMWindow - 10*time.Minute), Limit: 2000, Members: true})
	if err != nil {
		log.Printf("[evaluator] bellek hatası olayları okunamadı: %v", err)
		e.markUnreadRule(chstore.RuleAppOOM, chstore.HoldUnread)
		return
	}
	joined := map[string]chstore.MLEvent{}
	for _, ev := range evs {
		if cur, ok := joined[ev.Service]; !ok || ev.LastSeen > cur.LastSeen {
			joined[ev.Service] = ev
		}
	}
	e.applyAppOOM(ctx, planAppOOM(hits, open, killed, joined, now))
}

func (e *Evaluator) applyAppOOM(ctx context.Context, plan appOOMPlan) {
	// Önce olay: yazılamazsa o servisin kendi satırı da kapanmaz.
	failed := map[string]bool{}
	for _, ev := range plan.Events {
		if err := e.store.UpsertMLEvent(ctx, ev); err != nil {
			log.Printf("[evaluator] bellek hatası olayı yazılamadı %s: %v", ev.Service, err)
			failed[ev.Service] = true
		}
	}
	write := func(p chstore.Problem) bool {
		if err := e.store.UpsertProblem(ctx, p); err != nil {
			log.Printf("[evaluator] bellek hatası Problem'i yazılamadı %s: %v", p.ID, err)
			return false
		}
		return true
	}
	for _, p := range plan.Open {
		if write(p) {
			e.countOpened()
			log.Printf("[evaluator] PROBLEM OPENED (%s): %s", chstore.AppOOMMetric, p.Description)
			if e.notifier != nil {
				go e.notifier.SendProblemAlert(context.Background(), p)
			}
		}
	}
	for _, p := range plan.Escalated {
		if write(p) && e.notifier != nil {
			go e.notifier.SendProblemAlert(notify.WithRefire(context.Background()), p)
		}
	}
	for _, p := range plan.Refresh {
		write(p)
	}
	for _, p := range plan.Resolve {
		if !failed[p.Service] && write(p) {
			e.countResolved()
			log.Printf("[evaluator] PROBLEM RESOLVED (%s): %s", chstore.AppOOMMetric, p.ID)
		}
	}
}
