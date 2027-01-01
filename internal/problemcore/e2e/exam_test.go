package e2e

import (
	"fmt"
	"strings"
	"testing"

	"github.com/cilcenk/coremetry/internal/problemcore/sim"
)

// knownExam — sınavın bilinen düşüşleri; beklenti değiştirilmez, neden yazılır.
var knownExam = map[string]string{
	"201b": "çekirdek dış adresin hangi servis olduğunu bilmez; eşleme kabukta yapılır, problemengine/exam_test.go sınar",
}

// TestExam — 2027-01-01 sınavı (docs/anomaly/problem-motoru-v2.md §7.4).
func TestExam(t *testing.T) {
	stale := map[string]bool{}
	for k := range knownExam {
		stale[k] = true
	}
	var heavy []int
	for _, sc := range sim.ExamCatalog() {
		if testing.Short() && sc.Minutes > 1440 {
			continue
		}
		for _, off := range sc.OffsetsSec {
			r := play(sc, off, false)
			verdict := "GEÇTİ"
			if !r.rep.Pass {
				verdict = "KALDI: " + strings.Join(r.rep.Fails, "; ") + " " + describe(r.res.Problems)
				if why := knownExam[r.name]; why != "" {
					delete(stale, r.name)
					verdict = "BİLİNEN (" + why + ") " + verdict
				} else {
					t.Errorf("%s (%s) kayma %d sn: %s", r.name, sc.Name, off, verdict)
				}
			}
			if sc.Expect.DetectMaxMin == 5 {
				heavy = append(heavy, r.res.Detect...)
			}
			n, brief := 0, 0
			for _, p := range r.res.Problems {
				if p.Status == "closed" && p.OpenNs == 0 {
					brief++
				} else if p.Status == "open" || p.Status == "closed" {
					n++
				}
			}
			t.Logf("%-8s kayma %2d  Problem %d  kısa %d  bildirim %d+%d  tespit %v  kapanış %v  %s", r.name, off,
				n, brief, r.res.Notifications, r.res.Promotions, r.res.Detect, r.res.Close, verdict)
		}
	}
	t.Logf("ağır arıza tespiti: n %d, medyan %d, en kötü %d", len(heavy), median(heavy), worstOf(heavy))
	if !testing.Short() {
		for k := range stale {
			t.Errorf("%s artık geçiyor; bilinenler listesinden çıkarılmalı", k)
		}
	}
}

// Ölçüm 1–3 dakika geç okunabiliyor: ağır arıza yine açılır, açılış ölçüm
// gecikmesinin eklediğinden fazla kaymaz, Problem sayısı değişmez.
func TestExamLateData(t *testing.T) {
	for _, sc := range sim.ExamCatalog() {
		name := fmt.Sprintf("%d%s", sc.ID, sc.Variant)
		if sc.Expect.DetectMaxMin != 5 || knownExam[name] != "" || sc.Minutes > 1440 {
			continue
		}
		for late := 1; late <= 3; late++ {
			r := runLag(sc, sc.OffsetsSec[0], false, late)
			n := 0
			for _, p := range r.Problems {
				if p.OpenNs > 0 && p.Status != "merged" {
					n++
				}
			}
			t.Logf("%-5s ölçüm %d dk geç: Problem %d, tespit %v", name, late, n, r.Detect)
			if limit := 5 + 2*(late-1); len(r.Detect) == 0 || worstOf(r.Detect) < 0 || worstOf(r.Detect) > limit || sc.Expect.Problems >= 0 && n != sc.Expect.Problems {
				t.Errorf("%s, %d dk geç: %d Problem, tespit %v, sınır %d", name, late, n, r.Detect, limit)
			}
		}
	}
}

func worstOf(xs []int) int {
	w := 0
	for _, x := range xs {
		if x < 0 {
			return -1
		}
		w = max(w, x)
	}
	return w
}
