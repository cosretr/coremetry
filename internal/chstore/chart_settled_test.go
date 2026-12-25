package chstore

import (
	"testing"
	"time"
)

// v0.10.2706 — son kovalar: canlı pencerede yazım payı düşülür, geçmiş ve çok
// kısa pencerede düşülmez.
func TestChartSettledSec(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	for _, c := range []struct {
		name     string
		from, to time.Duration // now'a göre
		want     time.Duration
	}{
		{"canlı 1 sa", -time.Hour, 0, -time.Minute},
		{"sonu 30 sn önce", -time.Hour, -30 * time.Second, -time.Minute},
		{"geçmiş pencere", -3 * time.Hour, -2 * time.Hour, -2 * time.Hour},
		{"iki dakikalık pencere", -2 * time.Minute, 0, 0},
		{"sonu ileride", -time.Hour, time.Minute, -time.Minute},
	} {
		if got := ChartSettledSec(now.Add(c.from), now.Add(c.to), now); got != now.Add(c.want).Unix() {
			t.Errorf("%s: %d, beklenen %d", c.name, got-now.Unix(), int64(c.want.Seconds()))
		}
	}
}
