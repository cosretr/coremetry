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

// encodeCarry — devrin max bayta sığan kısmı; nil: yer yok ya da boş. Neyin önce
// düştüğü problemdetect.Carry.Shorten'dadır.
func encodeCarry(c problemdetect.Carry, max int) ([]byte, error) {
	for len(c.Levels)+len(c.Loads)+len(c.Opens) > 0 {
		row, err := json.Marshal(carryRow{Carry: &c})
		if err != nil || len(row) <= max {
			return row, err
		}
		if !c.Shorten() {
			break
		}
	}
	return nil, nil
}

// liveRow — `on` kipinin işareti. Kimliği boştur; önceki sürüm atlar.
type liveRow struct {
	ID    string `json:"p"`
	Since int64  `json:"l,omitempty"` // `on` ne zaman başladı (unix ns)
	// Loud — bildirim ne zaman açıldı; 0 ise dizindeki "bildirildi" bir gönderim
	// değil, "gönderilirdi" kaydıdır.
	Loud int64 `json:"m,omitempty"`
}

// encodeLive — SAF: encodeWithCarry ve motor devredeyse işaret satırı.
func encodeLive(idx []pc.IndexEntry, c problemdetect.Carry, mark liveRow, max int) (raw []byte, dropped int, err error) {
	if mark.Since <= 0 {
		return encodeWithCarry(idx, c, max)
	}
	row, err := json.Marshal(mark)
	if err != nil {
		return nil, 0, err
	}
	raw, dropped, err = encodeWithCarry(idx, c, max-len(row)-1)
	if err != nil {
		return nil, dropped, err
	}
	raw = raw[:len(raw)-1]
	if len(raw) > 1 {
		raw = append(raw, ',')
	}
	return append(append(raw, row...), ']'), dropped, nil
}

func decodeLive(raw []byte) liveRow {
	var rows []liveRow
	if json.Unmarshal(raw, &rows) == nil {
		for _, r := range rows {
			if r.ID == "" && r.Since > 0 {
				return r
			}
		}
	}
	return liveRow{}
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
