package problemengine

import (
	"cmp"
	"encoding/json"
	"fmt"
	"slices"

	pc "github.com/cilcenk/coremetry/internal/problemcore"
	"github.com/cilcenk/coremetry/internal/problemdetect"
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
		if r.ID == "" { // carryRow
			continue
		}
		out = append(out, pc.IndexEntry{ProblemID: r.ID, SeedEvent: r.Seed, StartNs: r.T0, OpenNs: r.Open, Notified: r.Sent, Events: r.Evs})
	}
	return out, nil
}

// carryRow — dizinin son satırı: dedektörün devri. Kimliği boştur; önceki
// sürüm onu Problem saymadan atlar.
type carryRow struct {
	ID    string               `json:"p"`
	Carry *problemdetect.Carry `json:"c,omitempty"`
}

// encodeWithCarry — SAF: dizin ve dedektörün devri. Önce dizin yazılır, devir
// kalan yere sığdığı kadar girer: kaybolan Problem kimliği aynı arızayı yeniden
// açar, kaybolan devir en çok yeniden öğretir. Devir boşsa çıktı yalnız dizindir.
func encodeWithCarry(idx []pc.IndexEntry, c problemdetect.Carry, max int) (raw []byte, dropped int, err error) {
	raw, dropped, err = encodeIndex(idx, max)
	if err != nil {
		return nil, dropped, err
	}
	row, err := encodeCarry(c, max-len(raw)-1)
	if err != nil || row == nil {
		return raw, dropped, err
	}
	raw = raw[:len(raw)-1]
	if len(raw) > 1 {
		raw = append(raw, ',')
	}
	return append(append(raw, row...), ']'), dropped, nil
}

// encodeCarry — devrin max bayta sığan kısmı; nil: yer yok ya da boş. Önce en
// genç olaylar (geçmişi VM'den en kolay okunanlar), sonra en genç yük olayları
// (kaybedecekleri süre en az), en son en eski seviyeler düşer.
func encodeCarry(c problemdetect.Carry, max int) ([]byte, error) {
	for len(c.Levels)+len(c.Loads)+len(c.Opens) > 0 {
		row, err := json.Marshal(carryRow{Carry: &c})
		if err != nil || len(row) <= max {
			return row, err
		}
		if n := len(c.Opens); n > 0 {
			c.Opens = c.Opens[:n*3/4]
		} else if n := len(c.Loads); n > 0 {
			c.Loads = c.Loads[:n*3/4]
		} else {
			c.Levels = c.Levels[:len(c.Levels)*3/4]
		}
	}
	return nil, nil
}

func decodeCarry(raw []byte) problemdetect.Carry {
	var rows []carryRow
	if json.Unmarshal(raw, &rows) == nil {
		for _, r := range rows {
			if r.ID == "" && r.Carry != nil {
				return *r.Carry
			}
		}
	}
	return problemdetect.Carry{}
}
