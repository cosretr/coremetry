package e2e

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/cilcenk/coremetry/internal/problemcore"
	"github.com/cilcenk/coremetry/internal/problemcore/sim"
)

// known — bilinen, belgeye ya da karara takılan düşüşler; anahtar
// "senaryo" ya da "senaryo onaysız". Yalnız adı ve nedeni yazılır, beklenti
// değiştirilmez. Artık geçen kayıt testi düşürür: liste bayatlamaz.
var known = map[string]string{
	"44 onaysız": "belge çelişkisi: §2.3'e göre çağıranın bağımlılık hatası tek başına Problem açar; karar 4 bunu kapatmaz",
}

type row struct {
	name  string
	sc    sim.Scenario
	res   result
	rep   sim.Report
	known string
}

func play(sc sim.Scenario, off int, denied bool) row {
	name := fmt.Sprintf("%d%s", sc.ID, sc.Variant)
	if denied {
		name += " onaysız"
		sc.Expect = sc.ExpectDenied
	}
	r := row{name: name, sc: sc, res: run(sc, off, denied), known: known[name]}
	r.rep = sim.Score(sc, off, r.res.Outcome)
	if sc.Expect.Problems > 0 && r.res.Promotions > sc.Expect.Problems {
		r.rep.Fails = append(r.rep.Fails, fmt.Sprintf("öncelik artışı bildirimi %d, arıza başına en çok 1", r.res.Promotions))
		r.rep.Pass = false
	}
	return r
}

func describe(ps []problemcore.Problem) string {
	var out []string
	for _, p := range ps {
		out = append(out, fmt.Sprintf("[%s %s %s/%s/%s %q]", p.Status, p.Priority, p.Root.Entity, p.Root.Rule, p.Root.Confidence, p.Title))
	}
	return strings.Join(out, " ")
}

func median(xs []int) int {
	if len(xs) == 0 {
		return -1
	}
	xs = slices.Sorted(slices.Values(xs))
	return xs[len(xs)/2]
}

// TestCatalog — §7.1'in her satırı, varyantı ve dakika kayması §7.2 eşikleriyle.
func TestCatalog(t *testing.T) {
	var rows []row
	for _, sc := range sim.Catalog() {
		if testing.Short() && (sc.Minutes > 1440 || sc.ID == 25) {
			t.Logf("%d%s koşmadı (-short)", sc.ID, sc.Variant)
			continue
		}
		for _, off := range sc.OffsetsSec {
			rows = append(rows, play(sc, off, false))
			if sc.Needs != "" {
				rows = append(rows, play(sc, off, true))
			}
		}
	}

	passed := 0
	stale := map[string]bool{}
	for k := range known {
		stale[k] = true
	}
	detects, closes := map[int][]int{}, map[int][]int{}
	roots, wrong, unclear := 0, 0, 0
	for _, r := range rows {
		e := r.sc.Expect
		verdict := "GEÇTİ"
		if r.rep.Pass {
			passed++
		} else {
			delete(stale, r.name)
			verdict = "KALDI: " + strings.Join(r.rep.Fails, "; ") + " " + describe(r.res.Problems)
			if r.known != "" {
				verdict = "BİLİNEN (" + r.known + ") " + verdict
			} else {
				t.Errorf("%s (%s) kayma %d sn: %s", r.name, r.sc.Name, r.rep.OffsetSec, verdict)
			}
		}
		n := 0
		for _, p := range r.res.Problems {
			if p.Status == "open" || p.Status == "closed" {
				n++
			}
		}
		t.Logf("%-14s kayma %2d  Problem %d/%d  bildirim %d/%d  tespit %v (≤%d)  kapanış %v (≤%d)  %s", r.name, r.rep.OffsetSec,
			n, e.Problems, r.res.Notifications, e.Notifications, r.res.Detect, e.DetectMaxMin, r.res.Close, e.CloseMaxMin, verdict)
		if note := sim.Tuned(r.sc); note != "" {
			t.Logf("%-14s ayarlanmış kurgu: %s", r.name, note)
		}
		if e.Problems == 0 {
			continue
		}
		detects[e.DetectMaxMin] = append(detects[e.DetectMaxMin], r.res.Detect...)
		closes[e.CloseMaxMin] = append(closes[e.CloseMaxMin], r.res.Close...)
		roots += max(n, 1)
		for _, f := range r.rep.Fails {
			if strings.HasPrefix(f, sim.FailRootWrong) {
				wrong++
			} else if strings.HasPrefix(f, sim.FailRootUnclear) {
				unclear++
			}
		}
	}
	t.Logf("TOPLAM %d koşu: %d geçti, %d kaldı", len(rows), passed, len(rows)-passed)
	for _, lim := range []int{6, 10, 16} {
		t.Logf("tespit sınıfı ≤ %d dk: n %d, medyan %d, en kötü %d", lim, len(detects[lim]), median(detects[lim]), slices.Max(append(detects[lim], -1)))
	}
	for _, lim := range []int{20, 25, 45} {
		t.Logf("kapanış sınıfı ≤ %d dk: n %d, medyan %d, en kötü %d", lim, len(closes[lim]), median(closes[lim]), slices.Max(append(closes[lim], -1)))
	}
	hit := float64(roots-wrong-unclear) / float64(roots)
	t.Logf("kök: %d Problem, isabet %%%.1f, yanlış %d, belirsiz %d", roots, 100*hit, wrong, unclear)
	if hit < 0.90 || float64(wrong) > 0.05*float64(roots) {
		t.Errorf("kök isabeti %%%.1f (en az 90), yanlış %d / %d (en çok %%5)", 100*hit, wrong, roots)
	}
	if m := median(detects[10]); m > 8 {
		t.Errorf("tespit medyanı %d dk, sınır 8", m)
	}
	if !testing.Short() {
		for k := range stale {
			t.Errorf("%s artık geçiyor; bilinenler listesinden çıkarılmalı", k)
		}
	}
}
