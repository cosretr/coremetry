package evaluator

// vm_rule_run.go — metrik kuralının ÖLÇÜLEN süresi. Ölçüm yokken iki şey
// ilerlemez: "for" sayacı (kesintisiz ihlal kanıtlanamaz) ve açık Problem'in
// yaşla şiddet kazanması (yükseltme bildirimi yeniden gönderirdi).

import (
	"context"
	"encoding/json"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// vmRuleMaxGapTicks — iki ölçüm arası bundan uzunsa ihlal yeniden başlar; tek
// tiklik zaman aşımı sayacı bozmaz.
const vmRuleMaxGapTicks = 3

// vmRuleRun — kuralın kesintisiz ölçüldüğü aralık.
type vmRuleRun struct{ From, At time.Time }

// vmRuleMeasured — kural bu tikte ölçüldü; kesintisiz ölçümün başını döner.
// Kuralın kaydı yoksa (yeni, yeniden açılmış) ölçüm şimdi başlar.
func (e *Evaluator) vmRuleMeasured(ruleID string, now time.Time) time.Time {
	tick := e.interval
	if tick <= 0 {
		tick = time.Minute
	}
	run, ok := e.vmRuleRuns[ruleID]
	if !ok || now.Sub(run.At) > vmRuleMaxGapTicks*tick {
		run.From = now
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
			e.vmRuleRuns[id] = vmRuleRun{From: time.Unix(0, s.MeasuredFrom), At: at}
		}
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
