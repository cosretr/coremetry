package api

import "testing"

func TestBacktraceTruncated(t *testing.T) {
	for _, c := range []struct {
		name        string
		rows, limit int
		total       uint64
		want        bool
	}{
		{"boş", 0, 200, 0, false},
		{"tavana değmedi", 35, 200, 35, false},
		{"iki okuma arasında yeni kova yazıldı", 35, 200, 36, false},
		{"tam tavan kadar satır var", 200, 200, 200, false},
		{"liste kesildi", 200, 200, 1240, true},
	} {
		if got := backtraceTruncated(c.rows, c.limit, c.total); got != c.want {
			t.Errorf("%s: %v, beklenen %v", c.name, got, c.want)
		}
	}
}
