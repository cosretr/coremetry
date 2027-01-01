package problemreplay

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/entity"
	"github.com/cilcenk/coremetry/internal/problemexport"
)

// Motorun canlıda baktığı ml_events pencereleri (chstore problem_engine_read.go).
const (
	eventOpenFor = 3 * time.Hour
	eventClosed  = 15 * time.Minute
)

// memory — dosyanın motora gösterdiği yüz: okumalar now anındaki görüntüdür,
// yazımlar bellekte kalır.
type memory struct {
	f      *problemexport.File
	now    time.Time
	rels   []entity.Relation
	index  []byte
	rows   map[string]chstore.Problem // motorun bu koşuda yazdığı satırlar
	first  map[string]time.Time       // satırın ilk yazıldığı tik
	prio   map[string]string          // satırın gördüğü en yüksek öncelik
	past   []chstore.EngineHistoryRow
	report chstore.ProblemEngineShadow
	sent   int
}

func newMemory(f *problemexport.File) *memory {
	m := &memory{f: f, rows: map[string]chstore.Problem{}, first: map[string]time.Time{}, prio: map[string]string{}}
	for _, r := range f.Relations {
		m.rels = append(m.rels, entity.Relation{Type: r.Type, ClusterID: r.Cluster, ParentID: r.Parent, ChildID: r.Child})
	}
	return m
}

func (m *memory) ProblemEngineMLEvents(_ context.Context, now time.Time, _ int) (out []chstore.MLEvent, _ bool, _ error) {
	at := now.UnixNano()
	for _, e := range m.f.Events {
		switch {
		case e.StartedAt > at:
			continue
		case e.LastSeen > at: // o an hâlâ sürüyordu
			e.LastSeen, e.Stage = at, "open"
		case e.LastSeen < now.Add(-eventOpenFor).UnixNano():
			continue
		case e.Stage == chstore.MLStageClosed && e.LastSeen < now.Add(-eventClosed).UnixNano():
			continue
		}
		out = append(out, e)
	}
	return out, false, nil
}

func (m *memory) ProblemEngineDetectorCounts(context.Context, time.Time) (map[string]int, error) {
	return nil, nil
}

func (m *memory) OpenProblemsSnapshot(context.Context) (*chstore.OpenProblems, error) {
	at := m.now.UnixNano()
	var out []chstore.Problem
	for _, p := range m.f.Old {
		if p.StartedAt <= at && (p.ResolvedAt == nil || *p.ResolvedAt > at) {
			q := p.Problem
			q.Status, q.ResolvedAt = "open", nil
			out = append(out, q)
		}
	}
	for _, p := range m.rows {
		if p.Status != "resolved" {
			out = append(out, p)
		}
	}
	return chstore.NewOpenProblems(out), nil
}

func (m *memory) ResolvedProblemsBetween(_ context.Context, from, to time.Time) (out []chstore.Problem, _ error) {
	in := func(p chstore.Problem) bool {
		return p.ResolvedAt != nil && *p.ResolvedAt >= from.UnixNano() && *p.ResolvedAt <= to.UnixNano()
	}
	for _, p := range m.f.Old {
		if in(p.Problem) {
			out = append(out, p.Problem)
		}
	}
	for _, p := range m.rows {
		if in(p) {
			out = append(out, p)
		}
	}
	return out, nil
}

func (m *memory) EntityRelationsFor(_ context.Context, rel string, ids []string, byChild bool, _ time.Time, limit int) (out []entity.Relation, _ error) {
	for _, r := range m.rels {
		end := r.ParentID
		if byChild {
			end = r.ChildID
		}
		if r.Type == rel && slices.Contains(ids, end) && len(out) < limit {
			out = append(out, r)
		}
	}
	return out, nil
}

func (m *memory) GetProblemEngineIndex(context.Context) ([]byte, bool, error) {
	return m.index, m.index != nil, nil
}

func (m *memory) GetProblemEngineShadow(context.Context) (json.RawMessage, bool, error) {
	return nil, false, nil
}
func (m *memory) GetMLConfig(context.Context) chstore.MLConfig { return chstore.MLConfig{} }
func (m *memory) SaveProblemEngineShadow(_ context.Context, r chstore.ProblemEngineShadow) error {
	m.report = r
	return nil
}
func (m *memory) GetProblemEngineHistory(context.Context) ([]chstore.EngineHistoryRow, error) {
	return m.past, nil
}
func (m *memory) SaveProblemEngineHistory(_ context.Context, rows []chstore.EngineHistoryRow) error {
	m.past = rows
	return nil
}
func (m *memory) SaveProblemEngineIndex(_ context.Context, raw []byte) error {
	m.index = slices.Clone(raw)
	return nil
}

func (m *memory) UpsertProblem(_ context.Context, p chstore.Problem) error {
	if _, ok := m.first[p.ID]; !ok {
		m.first[p.ID] = m.now
	}
	if q := chstore.EngineRowPriority(p); m.prio[p.ID] == "" || q != "" && q < m.prio[p.ID] {
		m.prio[p.ID] = q
	}
	m.rows[p.ID] = p
	return nil
}

func (m *memory) EngineProblemRows(_ context.Context, ids []string) (out []chstore.Problem, _ error) {
	for _, id := range ids {
		if p, ok := m.rows[id]; ok {
			out = append(out, p)
		}
	}
	return out, nil
}

func (m *memory) ListProblems(_ context.Context, f chstore.ProblemFilter) (out []chstore.Problem, _ error) {
	for _, id := range slices.Sorted(maps.Keys(m.rows)) {
		if p := m.rows[id]; p.Status == f.Status && p.ResolvedAt != nil && *p.ResolvedAt >= f.ResolvedSinceNs {
			out = append(out, p)
		}
	}
	return out, nil
}

func (m *memory) ProblemSendFacts(context.Context, []string, time.Time) (map[string]chstore.ResolvedSendFacts, error) {
	return map[string]chstore.ResolvedSendFacts{}, nil
}
func (m *memory) ListEngineDropped(context.Context) ([]chstore.EngineDropped, error) { return nil, nil }
func (m *memory) ClearEngineDropped(context.Context, []chstore.EngineDropped) error  { return nil }

type leader struct{}

func (leader) IsLeader() bool { return true }
