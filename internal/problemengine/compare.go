package problemengine

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	pc "github.com/cilcenk/coremetry/internal/problemcore"
)

const (
	maxRowAffected = 10
	maxRowRelated  = 5
	maxRowOld      = 10
	maxOldRows     = 200
)

// unmeasured — Faz 1'de olaylar eski motordan geldiği için bu raporun hiçbir
// koşulda ölçemediği şeyler. Bir arızayı iki motor da görmediyse rapor bunu
// bilemez; "aynı" demez.
var unmeasured = []string{"ortak kaçırılan arıza", "tespit gecikmesi", "kapanış süresi", "kapsama"}

// Compare — SAF: açık eski satırlar ile v2'nin etkin Problemleri. Eşleşme üye
// kimliğiyle, yoksa özneyle (kök ya da Affected) kurulur; çağıran Affected'a
// üye varlıklarını eklemiş olmalıdır (withMembers).
func Compare(old []chstore.Problem, cur []*pc.Problem, now time.Time) chstore.ProblemEngineShadow {
	r := chstore.ProblemEngineShadow{At: now.UnixNano(), OldOpen: len(old), Unmeasured: slices.Clone(unmeasured),
		Rows: []chstore.ProblemEngineRow{}, OldRows: []chstore.ProblemEngineOldRow{}, CappedDetectors: []string{}}
	byMember, byEntity := map[string]int{}, map[string]int{}
	for _, p := range cur {
		if p.Status != "open" && p.Status != "analysis" {
			continue
		}
		if p.Status == "open" {
			r.NewOpen++
		} else {
			r.NewAnalysis++
		}
		i := len(r.Rows)
		r.Rows = append(r.Rows, row(p))
		for _, m := range p.Members {
			byMember[m] = i
			if at := strings.LastIndexByte(m, '@'); at > 0 { // aynı kaynağın sonraki bölümü
				byMember[m[:at]] = i
			}
		}
		for _, e := range append([]string{p.Root.Entity}, p.Affected...) {
			for _, k := range entityKeys(e) {
				if _, ok := byEntity[k]; !ok || p.Status == "open" {
					byEntity[k] = i
				}
			}
		}
	}
	for _, p := range old {
		i, hit := byMember[p.ID]
		ev, fed := FromLegacyProblem(p, false)
		if !hit {
			subj := ev.Entity
			if !fed {
				subj, _ = subjectOf(p)
			}
			i, hit = byEntity[subj]
		}
		if hit {
			r.Both++
			w := &r.Rows[i]
			w.Verdict = chstore.EngineVerdictBoth
			if w.OldN++; len(w.Old) < maxRowOld {
				w.Old = append(w.Old, p.ID)
			}
			continue
		}
		o := chstore.ProblemEngineOldRow{ID: p.ID, RuleID: p.RuleID, Service: p.Service, Severity: p.Severity,
			StartedAt: p.StartedAt, Verdict: chstore.EngineVerdictUnmeasured}
		// anomaly-auto: satırı ML olayından doğar; olayı v2 de okuyor.
		if fed || strings.HasPrefix(p.RuleID, chstore.PromotedAnomalyRulePrefix) {
			o.Verdict = chstore.EngineVerdictOldOnly
			r.OldOnly++
		} else {
			r.OldUnmeasured++
		}
		r.OldRows = append(r.OldRows, o)
	}
	for _, w := range r.Rows {
		if w.Verdict == chstore.EngineVerdictNewOnly {
			r.NewOnly++
		}
	}
	slices.SortStableFunc(r.Rows, func(a, b chstore.ProblemEngineRow) int {
		return cmp.Or(cmp.Compare(prioKey(a.Priority), prioKey(b.Priority)), cmp.Compare(a.StartedAt, b.StartedAt), strings.Compare(a.ID, b.ID))
	})
	slices.SortStableFunc(r.OldRows, func(a, b chstore.ProblemEngineOldRow) int {
		return cmp.Or(strings.Compare(a.Verdict, b.Verdict), cmp.Compare(a.StartedAt, b.StartedAt), strings.Compare(a.ID, b.ID))
	})
	if n := len(r.OldRows) - maxOldRows; n > 0 {
		r.OldRows, r.OldRowsDropped = r.OldRows[:maxOldRows], n
	}
	return r
}

func row(p *pc.Problem) chstore.ProblemEngineRow {
	return chstore.ProblemEngineRow{ID: p.ID, Status: p.Status, Priority: p.Priority, Title: p.Title, StartedAt: p.StartNs,
		Root: p.Root.Entity, RootRule: p.Root.Rule, Confidence: p.Root.Confidence, Reason: p.Root.Reason,
		Members: len(p.Members), Affected: head(p.Affected, maxRowAffected), AffectedN: len(p.Affected),
		Related: head(p.Related, maxRowRelated), Frequent: p.Frequent, WouldSend: p.Notified,
		Verdict: chstore.EngineVerdictNewOnly}
}

func head(s []string, n int) []string { return slices.Clone(s[:min(n, len(s))]) }

func prioKey(p string) string {
	if p == "" {
		return "P9"
	}
	return p
}

// entityKeys — varlığın kendisi ve ait olduğu servis: eski motor rotayı ve
// tüketici kuyruğunu servis satırında gösterir.
func entityKeys(id string) []string {
	if id == "" {
		return nil
	}
	keys := []string{id}
	for _, prefix := range []string{"endpoint:", "queue:"} {
		if rest, ok := strings.CutPrefix(id, prefix); ok {
			if i := strings.IndexAny(rest, "/ "); i > 0 {
				rest = rest[:i]
			}
			keys = append(keys, "svc:"+rest)
		}
	}
	return keys
}
