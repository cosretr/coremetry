package evaluator

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// selfhealth_engine.go — self-problem-engine: Problem motoru `on` kipindeyken
// karar veremiyorsa söylenir (docs/anomaly/problem-motoru-v2.md §5). Boş Problem
// listesi "sorun yok" demek sanılmasın.
//
// Motorun raporu okunur, motor kendisi bildirmez: lideri olmayan, takılan ya da her
// tikte hata alan motor rapor da yazamaz. Sağlam motor 15 dakikada bir yazar.

const (
	selfEngineRuleID = "self-problem-engine"
	selfEngineAfter  = 30 * time.Minute
)

// engineSight — raporun bu kuralın okuduğu alanları.
type engineSight struct {
	At         int64  `json:"at"`
	Mode       string `json:"mode"`
	BlindSince int64  `json:"blindSince"`
	BlindWhy   string `json:"blindWhy"`
}

// engineBlind — SAF: why boş değilse motor karar veremiyor. watched: bu süreç
// kipi ne zamandır `on` görüyor; yeni açılan ya da yeni devralınan motora süre
// tanınır. known=false: henüz söylenemez (açık satır kapatılmaz).
func engineBlind(r engineSight, watched, now time.Time) (why string, since time.Time, known bool) {
	last := time.Unix(0, r.At)
	if r.At == 0 || r.Mode != chstore.ProblemEngineOn || now.Sub(last) >= selfEngineAfter {
		if now.Sub(watched) < selfEngineAfter {
			return "", time.Time{}, false
		}
		if r.At == 0 || last.Before(watched) {
			last = watched
		}
		return "Motor çalışmıyor ya da her denemede hata alıyor; nedeni worker günlüğünde [problem-engine] satırında.", last, true
	}
	if r.BlindSince == 0 {
		return "", time.Time{}, true
	}
	from := time.Unix(0, r.BlindSince)
	if now.Sub(from) < selfEngineAfter {
		return "", time.Time{}, false
	}
	return "Servis ölçümlerini okuyamıyor: " + r.BlindWhy + ".", from, true
}

func (e *Evaluator) selfEngine(ctx context.Context, snap *chstore.OpenProblems) ([]selfProblem, bool) {
	if !chstore.ProblemEngineKnown() {
		return nil, false
	}
	if chstore.CurrentProblemEngine().Mode != chstore.ProblemEngineOn {
		e.engineWatch = time.Time{}
		return nil, true
	}
	now := time.Now()
	if e.engineWatch.IsZero() {
		e.engineWatch = now
	}
	raw, ok, err := e.store.GetProblemEngineShadow(ctx)
	var r engineSight
	if err == nil && ok {
		err = json.Unmarshal(raw, &r)
	}
	if err != nil {
		log.Printf("[evaluator] self-health Problem motoru raporu okunamadı: %v", err)
		return nil, false
	}
	why, since, known := engineBlind(r, e.engineWatch, now)
	if why == "" {
		// Açık satır, motorun yeniden gördüğü kanıtlanınca kapanır.
		return nil, known
	}
	mins := now.Sub(since).Minutes()
	return []selfProblem{{
		id: selfEngineRuleID, ruleID: selfEngineRuleID, ruleName: "Coremetry · Problem motoru karar veremiyor",
		metric: "self.problem_engine_blind_min", comparator: ">", severity: "critical",
		value: mins, threshold: selfEngineAfter.Minutes(),
		description: fmt.Sprintf("Problem motoru %.0f dakikadır karar veremiyor: bu sürede yeni Problem açılmaz. %s "+
			"Problems sayfasında eski motorun satırları tek tıkla görünür.", mins, why),
	}}, true
}
