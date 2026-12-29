package problemengine

import (
	"cmp"
	"encoding/json"
	"fmt"
	"slices"

	pc "github.com/cilcenk/coremetry/internal/problemcore"
)

// indexRow — dizin satırının kısa anahtarlı hâli: 500 Problem × 5 olay kimliği
// 256 KB'a sığmak zorunda.
type indexRow struct {
	ID   string   `json:"p"`
	Seed string   `json:"s,omitempty"`
	T0   int64    `json:"t"`
	Open int64    `json:"o,omitempty"`
	Sent bool     `json:"n,omitempty"`
	Evs  []string `json:"e,omitempty"`
}

// encodeIndex — SAF: dizin → blob. Sığmayan Problem düşer ve sayılır; açılmamış
// (teyitteki) ve en yeni Problemler önce düşer.
func encodeIndex(idx []pc.IndexEntry, max int) (raw []byte, dropped int, err error) {
	rows := make([]indexRow, 0, len(idx))
	for _, e := range idx {
		r := indexRow{ID: e.ProblemID, Seed: e.SeedEvent, T0: e.StartNs, Open: e.OpenNs, Sent: e.Notified}
		for _, id := range e.Events {
			if id != e.SeedEvent {
				r.Evs = append(r.Evs, id)
			}
		}
		rows = append(rows, r)
	}
	slices.SortStableFunc(rows, func(a, b indexRow) int {
		if (a.Open > 0) != (b.Open > 0) {
			if a.Open > 0 {
				return -1
			}
			return 1
		}
		return cmp.Compare(a.T0, b.T0)
	})
	for {
		raw, err = json.Marshal(rows)
		if err != nil || len(raw) <= max || len(rows) == 0 {
			return raw, dropped, err
		}
		n := max * len(rows) / len(raw) // orantılı ilk tahmin
		if n >= len(rows) {
			n = len(rows) - 1
		}
		dropped += len(rows) - n
		rows = rows[:n]
	}
}

func decodeIndex(raw []byte) ([]pc.IndexEntry, error) {
	var rows []indexRow
	if err := json.Unmarshal(raw, &rows); err != nil {
		return nil, fmt.Errorf("problem_engine_index çözülemedi: %w", err)
	}
	out := make([]pc.IndexEntry, 0, len(rows))
	for _, r := range rows {
		out = append(out, pc.IndexEntry{ProblemID: r.ID, SeedEvent: r.Seed, StartNs: r.T0, OpenNs: r.Open, Notified: r.Sent, Events: r.Evs})
	}
	return out, nil
}
