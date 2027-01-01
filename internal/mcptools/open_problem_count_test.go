package mcptools

import (
	"errors"
	"testing"
)

// 2027-01-01 — okunamayan açık Problem sayısı modele 0 diye verilmez.
func TestPutOpenProblems(t *testing.T) {
	for _, tc := range []struct {
		name   string
		n      uint64
		err    error
		count  any
		unread any
	}{
		{"okundu, yok", 0, nil, uint64(0), nil},
		{"okundu, var", 3, nil, uint64(3), nil},
		{"okunamadı", 0, errors.New("timeout"), nil, true},
	} {
		out := map[string]any{}
		putOpenProblems(out, tc.n, tc.err)
		if out["open_problems"] != tc.count || out["open_problems_unread"] != tc.unread {
			t.Errorf("%s: %v", tc.name, out)
		}
	}
	if out := stampAnomalyPartial(map[string]any{}, false); len(out) != 0 {
		t.Errorf("tam okuma: %v", out)
	}
	if out := stampAnomalyPartial(map[string]any{}, true); out["ml_events_unread"] != true {
		t.Errorf("yarım okuma: %v", out)
	}
}
