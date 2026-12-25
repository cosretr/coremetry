package chstore

import (
	"encoding/json"
	"strings"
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

// v0.10.2717 — Operations satırları ızgarayı taşır: son dilim (pencere ortada
// kesiyor) SettledToSec'i aşar, önceki dilimler aşmaz.
func TestSparkGridMarksUnfinishedLastSlot(t *testing.T) {
	now := time.Unix(1_800_000_100, 0) // 5 dk dilimin 100. saniyesi
	origin := time.Unix(1_800_000_000-3*300, 0)
	g := sparkGridFor(origin, 300, now, now)
	end := func(i int) int64 { return int64(g.SparkFromSec) + int64(i+1)*int64(g.SparkStepSec) }
	if end(2) > g.SettledToSec || end(3) <= g.SettledToSec {
		t.Fatalf("3. dilim tam, 4. eksik olmalı: %+v", g)
	}
	b, err := json.Marshal(OperationSummary{SparkGrid: g})
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{`"sparkFromSec":1799999100`, `"sparkStepSec":300`, `"settledToSec":`} {
		if !strings.Contains(string(b), k) {
			t.Errorf("yanıtta %s yok: %s", k, b)
		}
	}
}
