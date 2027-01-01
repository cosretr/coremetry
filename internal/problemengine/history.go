package problemengine

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	pc "github.com/cilcenk/coremetry/internal/problemcore"
)

const (
	pastFor     = 30 * day
	pastRefresh = 30 * time.Minute // açık satırın sayıları en geç bu kadar eskir
)

// past — motorun açtığı Problemlerin geçmişi; gölgede de, `on`da da tutulur.
type past struct {
	rows  map[string]chstore.EngineHistoryRow
	dirty bool
	wrote time.Time
}

// remember — açılan, önceliği değişen ve biten Problemler geçmişe geçer.
// Okunamayan geçmişin üzerine yazılmaz; sonraki tikte yeniden denenir.
func (e *Engine) remember(ctx context.Context, t *term, in input, ops []pc.Op, now time.Time) error {
	if t.past == nil {
		rows, err := e.r.GetProblemEngineHistory(ctx)
		if err != nil {
			return fmt.Errorf("motor geçmişi okunamadı: %w", err)
		}
		h := &past{rows: map[string]chstore.EngineHistoryRow{}}
		for _, r := range rows {
			h.rows[r.ID] = r
		}
		t.past = h
	}
	h, state, nowNs := t.past, t.byID(), now.UnixNano()
	old, notes := map[string]chstore.Problem{}, map[string]string{}
	for _, p := range in.old {
		old[p.ID] = p
	}
	for _, op := range ops {
		notes[op.ProblemID] = op.Note
	}
	open := false
	for _, p := range t.st.Problems() {
		have, known := h.rows[p.ID]
		brief := p.Status == "closed" && !known && notes[p.ID] == pc.ReasonBrief
		if p.Status != "open" && !brief {
			continue
		}
		row, ok := t.row(p, have.Problem, old)
		if !ok {
			continue
		}
		if brief {
			h.rows[p.ID], h.dirty = chstore.EngineHistoryRow{Problem: briefRow(row, p.EndNs)}, true
			continue
		}
		open = true
		was := chstore.EngineRowPriority(have.Problem)
		if !known {
			have.OpenedAt = nowNs
		}
		if p.Priority == "P1" && have.P1At == 0 {
			have.P1At = nowNs
		}
		h.dirty = h.dirty || !known || was != p.Priority || have.RuleName != row.RuleName
		row.Status, row.ResolvedAt = "open", nil
		have.Problem = row
		h.rows[p.ID] = have
	}
	for id, r := range h.rows {
		p := state[id]
		switch {
		case r.ResolvedAt != nil:
			if *r.ResolvedAt < nowNs-int64(pastFor) {
				delete(h.rows, id)
				h.dirty = true
			}
			continue
		case p != nil && p.Status == "open":
			continue
		case p != nil && p.Status == "closed": // arızanın sonu ve son sayılar
			if row, ok := t.row(p, r.Problem, old); ok {
				r.Problem = row
			}
		}
		r.Problem = closed(r.Problem, closeReason(p, notes[id]), nowNs)
		h.rows[id], h.dirty = r, true
	}
	if !h.dirty && (!open || now.Sub(h.wrote) < pastRefresh) {
		return nil
	}
	if err := e.w.SaveProblemEngineHistory(ctx, slices.Collect(maps.Values(h.rows))); err != nil {
		t.writeFailed++
		return fmt.Errorf("motor geçmişi yazılamadı: %w", err)
	}
	h.dirty, h.wrote = false, now
	return nil
}
