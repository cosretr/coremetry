package evaluator

// vm_rule_run.go — metrik kuralının ÖLÇÜLEN süresi ve kayıp grupların süresi.
// Ölçüm yokken iki şey ilerlemez: "for" sayacı (kesintisiz ihlal kanıtlanamaz) ve açık Problem'in
// yaşla şiddet kazanması (yükseltme bildirimi yeniden gönderirdi).

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// vmRuleMaxGapTicks — iki ölçüm arası bundan uzunsa ihlal yeniden başlar; tek
// tiklik zaman aşımı sayacı bozmaz.
const vmRuleMaxGapTicks = 3

// vmRuleRun — kuralın kesintisiz ölçüldüğü aralık.
type vmRuleRun struct {
	From, At time.Time
	// Gone — açık Problem'i olan kayıp grup → kaybın başı (VMRuleState.AbsentSince).
	// Her ölçümde baştan kurulur; ölçüm kesilirse sıfırlanır, süre yalnız uzar.
	Gone map[string]time.Time
}

// vmRuleMeasured — kural bu tikte ölçüldü; kesintisiz ölçümün başını döner.
// Kuralın kaydı yoksa (yeni, yeniden açılmış) ölçüm şimdi başlar.
func (e *Evaluator) vmRuleMeasured(ruleID string, now time.Time) time.Time {
	tick := e.interval
	if tick <= 0 {
		tick = time.Minute
	}
	run, ok := e.vmRuleRuns[ruleID]
	if !ok || now.Sub(run.At) > vmRuleMaxGapTicks*tick {
		run.From, run.Gone = now, nil
	}
	run.At = now
	if e.vmRuleRuns == nil {
		e.vmRuleRuns = map[string]vmRuleRun{}
	}
	e.vmRuleRuns[ruleID] = run
	return run.From
}

// vmRuleBreachStart — ihlalin başı. Ölçümün kesildiği bir dönemden kalan damga
// (bellek ya da Redis) geçersizdir.
func (e *Evaluator) vmRuleBreachStart(ctx context.Context, key breachKey, now, measuredFrom time.Time, forSec uint32) time.Time {
	since, _ := e.breachStart(ctx, key, now, forSec)
	if since.Before(measuredFrom) {
		e.clearBreach(ctx, key)
		since, _ = e.breachStart(ctx, key, now, forSec)
	}
	return since
}

// loadVMRuleRuns — başka pod liderken yapılan ölçümler son tikin durumundan
// okunur; yeni lider sayacı sıfırdan başlatmaz.
func (e *Evaluator) loadVMRuleRuns(ctx context.Context) {
	if e.stamps == nil {
		return
	}
	b, ok, err := e.stamps.Get(ctx, VMRuleStatusKey)
	var st VMRuleStatuses
	if err != nil || !ok || json.Unmarshal(b, &st) != nil {
		return
	}
	for id, s := range st.Rules {
		if at := time.Unix(0, s.MeasuredAt); s.MeasuredAt > 0 && at.After(e.vmRuleRuns[id].At) {
			if e.vmRuleRuns == nil {
				e.vmRuleRuns = map[string]vmRuleRun{}
			}
			run := vmRuleRun{From: time.Unix(0, s.MeasuredFrom), At: at, Gone: make(map[string]time.Time, len(s.Gone))}
			for key, ns := range s.Gone {
				run.Gone[key] = time.Unix(0, ns)
			}
			e.vmRuleRuns[id] = run
		}
	}
}

// vmRuleAbsentSince — açık Problem'in grubu ne zamandır kayıp. Son yazılan satır
// "veri gelmiyor" demiyorsa grup o arada ölçülmüştür (başka lider, yayımlanamayan
// durum) ya da cluster'ı kesikti: eldeki damga bayattır, süre yeniden başlar.
func (e *Evaluator) vmRuleAbsentSince(ruleID, groupKey string, p chstore.Problem) time.Time {
	if !strings.HasSuffix(p.Description, vmRuleNoDataSuffix) {
		return time.Time{}
	}
	return e.vmRuleRuns[ruleID].Gone[groupKey]
}

// setVMRuleGone — bu tikte kayıp olan grupların tamamı.
func (e *Evaluator) setVMRuleGone(ruleID string, gone map[string]time.Time) {
	run := e.vmRuleRuns[ruleID]
	run.Gone = gone
	e.vmRuleRuns[ruleID] = run
}

// stamp — ölçüm kaydını yayımlanan duruma yazar (loadVMRuleRuns okur).
func (run vmRuleRun) stamp(s *VMRuleStatus) {
	s.MeasuredFrom, s.MeasuredAt = run.From.UnixNano(), run.At.UnixNano()
	if len(run.Gone) == 0 {
		return
	}
	s.Gone = make(map[string]int64, len(run.Gone))
	for key, at := range run.Gone {
		s.Gone[key] = at.UnixNano()
	}
}

// dropVMRuleRuns — bu tikte değerlendirilmeyen (kapatılmış, silinmiş) kuralların
// ölçüm kaydı ve bekleyen ihlal damgaları silinir.
func (e *Evaluator) dropVMRuleRuns(ctx context.Context, reads []vmRuleRead) {
	live := make(map[string]bool, len(reads))
	for _, rd := range reads {
		live[rd.rule.ID] = true
	}
	for id := range e.vmRuleRuns {
		if !live[id] {
			e.clearUnseenBreaches(ctx, id, nil)
			delete(e.vmRuleRuns, id)
		}
	}
}

// vmRuleUnmeasured — metrik kuralının Problem'i ve ihlali bu tikte ölçülmedi
// (veri yok, okunamadı, kural kapalı): yaşla şiddet kazanmaz.
func (e *Evaluator) vmRuleUnmeasured(problemID string) bool {
	_, ok := chstore.ParseVMRuleProblemID(problemID)
	return ok && !e.vmRuleBreaching[problemID]
}
