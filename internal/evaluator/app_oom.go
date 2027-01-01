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

// dbMissingRow — veritabanında olmayan nesne (chstore/db_missing.go): aynı
// açma / tazeleme / kapatma yolu, OOMKilled birleşmesi yok.
func dbMissingRow(f chstore.AppOOMFacts) chstore.Problem {
	p := appOOMRow(f)
	p.ID, p.RuleID, p.RuleName, p.Metric = "db-missing:"+f.Service, chstore.RuleDBMissing, chstore.DBMissingRuleName, chstore.DBMissingMetric
	p.Description, p.Severity, p.Pod = chstore.DBMissingSentence(f), "warning", ""
	if chstore.DBMissingSevere(f) {
		p.Severity = "critical"
	}
	return p
}

// appOOMOwners — SAF: servis → bellek hatasının ekleneceği açık Problem. Üyelik
// ölçüden önce gelir: OOMKilled satırının ölçüsü sonradan hata oranına
// dönebilir, aynı satırdır. evs: app_oom ve pod_oom olayları.
func appOOMOwners(snap *chstore.OpenProblems, evs []chstore.MLEvent, nowNs int64) map[string]*chstore.Problem {
	owners := map[string]*chstore.Problem{}
	for _, p := range snap.All() {
		if p.Metric == chstore.MLOOMMetric {
			owners[p.Service] = p
		}
	}
	for _, ev := range evs {
		if owners[ev.Service] != nil || ev.Detector != chstore.MLDetMemberAppOOM && !chstore.MLEventOpen(ev, nowNs) {
			continue
		}
		if p := snap.ByID(chstore.MLEventProblemID(ev)); p != nil && p.Service == ev.Service && chstore.IsMLSvcProblem(p.RuleID) {
			owners[ev.Service] = p
		}
	}
	return owners
}

// planAppOOM — SAF. open: servis → bu kuralın açık satırı; killed: servis → açık
// OOMKilled Problem'i; joined: servis → ona daha önce eklenmiş olay.
func planAppOOM(mk func(chstore.AppOOMFacts) chstore.Problem, hits map[string][]chstore.ExcGroup, open, killed map[string]*chstore.Problem, joined map[string]chstore.MLEvent, now time.Time) appOOMPlan {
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
		row := mk(f)
		if own != nil {
			row = *own
			fresh := mk(f)
			row.Value, row.Description, row.Pod = fresh.Value, fresh.Description, fresh.Pod
			if fresh.Severity == "critical" {
				row.Severity = "critical"
			}
		}
		if owner != nil {
			start := row.StartedAt
			if ev, ok := joined[svc]; ok && own == nil && ev.Stage != chstore.MLStageClosed && ev.StartedAt < start {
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
	// Eklenen hata bitti: olayı kapat ki sahibi fazladan açık tutmasın.
	for svc, ev := range joined {
		if killed[svc] == nil || ev.Stage == chstore.MLStageClosed {
			continue
		}
		if _, ok := chstore.SummarizeAppOOM(svc, hits[svc], 0); !ok {
			ev.Stage = chstore.MLStageClosed
			out.Events = append(out.Events, ev)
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
	open := map[string]*chstore.Problem{}
	var services []string
	for _, p := range snap.All() {
		if p.RuleID == chstore.RuleAppOOM {
			open[p.Service] = p
			services = append(services, p.Service)
		}
	}
	hits, err := e.store.FindAppOOM(ctx, now, services)
	if err != nil {
		log.Printf("[evaluator] bellek hataları okunamadı: %v", err)
		e.markUnreadRule(chstore.RuleAppOOM, chstore.HoldUnread)
		return
	}
	var evs []chstore.MLEvent
	for _, det := range []string{chstore.MLDetMemberAppOOM, chstore.MLDetPodOOM} {
		if det == chstore.MLDetPodOOM && len(hits) == 0 {
			break // yeni hata yok: sahip aranmaz
		}
		l, err := e.store.ListMLEvents(ctx, chstore.MLEventsFilter{Detector: det, Since: now.Add(-chstore.AppOOMWindow - 10*time.Minute), Limit: 2000, Members: true})
		if err != nil {
			log.Printf("[evaluator] bellek hatası olayları okunamadı (%s): %v", det, err)
			e.markUnreadRule(chstore.RuleAppOOM, chstore.HoldUnread)
			return
		}
		evs = append(evs, l...)
	}
	joined := map[string]chstore.MLEvent{}
	for _, ev := range evs {
		if ev.Detector != chstore.MLDetMemberAppOOM {
			continue
		}
		if cur, ok := joined[ev.Service]; !ok || ev.LastSeen > cur.LastSeen {
			joined[ev.Service] = ev
		}
	}
	e.applyAppOOM(ctx, planAppOOM(appOOMRow, hits, open, appOOMOwners(snap, evs, now.UnixNano()), joined, now))
}

// evaluateDBMissing — tik geçişi: veritabanında olmayan tablo / kolon.
func (e *Evaluator) evaluateDBMissing(ctx context.Context, snap *chstore.OpenProblems) {
	if snap == nil {
		return
	}
	now := time.Now()
	open := map[string]*chstore.Problem{}
	var services []string
	for _, p := range snap.All() {
		if p.RuleID == chstore.RuleDBMissing {
			open[p.Service] = p
			services = append(services, p.Service)
		}
	}
	hits, err := e.store.FindDBMissing(ctx, now, services)
	if err != nil {
		log.Printf("[evaluator] olmayan tablo hataları okunamadı: %v", err)
		e.markUnreadRule(chstore.RuleDBMissing, chstore.HoldUnread)
		return
	}
	e.applyAppOOM(ctx, planAppOOM(dbMissingRow, hits, open, nil, nil, now))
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
			log.Printf("[evaluator] PROBLEM OPENED (%s): %s", p.Metric, p.Description)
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
			log.Printf("[evaluator] PROBLEM RESOLVED (%s): %s", p.Metric, p.ID)
		}
	}
}
