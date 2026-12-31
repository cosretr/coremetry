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
	m := newMatcher(cur)
	for _, p := range cur {
		if p.Status != "open" && p.Status != "analysis" {
			continue
		}
		if p.Status == "open" {
			r.NewOpen++
		} else {
			r.NewAnalysis++
		}
		r.Rows = append(r.Rows, row(p))
	}
	for _, p := range old {
		i, hit := m.find(p)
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
		if _, fed := FromLegacyProblem(p, false); fed || strings.HasPrefix(p.RuleID, chstore.PromotedAnomalyRulePrefix) {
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

// matcher — eski kayıt → v2'nin etkin Problemi (etkinler arasındaki sırası).
type matcher struct {
	byMember, byEntity map[string]int
	open               []bool
}

func newMatcher(cur []*pc.Problem) *matcher {
	m := &matcher{byMember: map[string]int{}, byEntity: map[string]int{}}
	for _, p := range cur {
		if p.Status != "open" && p.Status != "analysis" {
			continue
		}
		i := len(m.open)
		m.open = append(m.open, p.Status == "open")
		for _, id := range p.Members {
			m.byMember[id] = i
			if at := strings.LastIndexByte(id, '@'); at > 0 { // aynı kaynağın sonraki bölümü
				m.byMember[id[:at]] = i
			}
		}
		for _, e := range append([]string{p.Root.Entity}, p.Affected...) {
			for _, k := range entityKeys(e) {
				if _, ok := m.byEntity[k]; !ok || p.Status == "open" {
					m.byEntity[k] = i
				}
			}
		}
	}
	return m
}

func (m *matcher) find(p chstore.Problem) (int, bool) {
	if i, ok := m.byMember[p.ID]; ok {
		return i, true
	}
	subj, _ := subjectOf(p)
	if ev, fed := FromLegacyProblem(p, false); fed {
		subj = ev.Entity
	}
	i, ok := m.byEntity[subj]
	return i, ok
}

// covered — SAF: açık bir v2 Probleminin karşıladığı eski kayıtlar.
func covered(cur []*pc.Problem, old ...[]chstore.Problem) map[string]bool {
	m := newMatcher(cur)
	out := map[string]bool{}
	for _, ps := range old {
		for _, p := range ps {
			if i, ok := m.find(p); ok && m.open[i] {
				out[p.ID] = true
			}
		}
	}
	return out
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
