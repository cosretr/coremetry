package e2e

import (
	"slices"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/problemcore/sim"
)

// TestQuietFleet — arızasız 7 gün, 1300 servis: günde en çok 2 Problem (§7.2).
func TestQuietFleet(t *testing.T) {
	if testing.Short() {
		t.Skip("koşmadı: 7 günlük 1300 servis koşusu -short ile atlanır")
	}
	began := time.Now()
	sc := sim.QuietFleet()
	res := run(sc, 0, false)
	total, worst := 0, 0
	for day := range sc.Minutes / 1440 {
		total += res.Opened[day]
		worst = max(worst, res.Opened[day])
	}
	transient := 0
	for _, p := range res.Problems {
		if p.Status == "transient" {
			transient++
		}
		t.Logf("%s %s %s %q", p.Status, p.Priority, p.Root.Entity, p.Title)
	}
	slices.Sort(res.Steps)
	t.Logf("7 gün, 1300 servis: %d Problem (en kötü gün %d), %d geçici, %d bildirim; adım p99 %s, en büyük %s; koşu %s",
		total, worst, transient, res.Notifications, res.Steps[len(res.Steps)*99/100], res.StepMax, time.Since(began).Round(time.Second))
	if worst > 2 {
		t.Errorf("bir günde %d Problem, sınır 2", worst)
	}
	if res.Dropped > 0 {
		t.Errorf("tavan aşıldı: %d", res.Dropped)
	}
}
