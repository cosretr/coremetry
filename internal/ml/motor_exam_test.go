package ml

import (
	"fmt"
	"math"
	"testing"

	"github.com/cilcenk/coremetry/internal/chstore"
	pc "github.com/cilcenk/coremetry/internal/problemcore"
	"github.com/cilcenk/coremetry/internal/problemcore/detect"
	"github.com/cilcenk/coremetry/internal/problemcore/sim"
)

// oldProblem — eski motorun bir servis ya da kuyruk satırı; zamanlar dakika.
type oldProblem struct {
	entity            string
	opened, last, end int
	p1                bool
}

// playOld — eski motorun servis düzeyi kuralları aynı dünyada: svc_error_rate,
// svc_response_time ve consumer lag; karar, öncelik ve kapanış ürün
// işlevleriyle. Dakikalık yoklama ateşleyince tam tik hemen koşar, o yüzden karar
// dakikada birdir. Koşmayan: sinyal grupları, endpoint, pod, exception ve log
// dedektörleri; onların girdisi benzetimde yok.
func playOld(sc sim.Scenario, off int) []oldProblem {
	const lag, tick = 3, 5
	w := sim.Build(sc, off)
	ring := func(ent, m string, end int) []impactSample {
		out := make([]impactSample, impactWindow)
		for i := range out {
			s := w.Minute(ent, m, end-impactWindow+1+i)
			out[i] = impactSample{Value: s.Value, Load: s.Load, OK: s.OK}
		}
		return out
	}
	var out []oldProblem
	cfg := chstore.DefaultProblemPriority()
	for _, e := range w.Entities() {
		if e.Kind != "service" && e.Kind != "queue" {
			continue
		}
		cur, from := -1, 0
		for t := lag; t <= sc.Minutes; t++ {
			m, emit, v, th, metric, calls := t-lag, false, 0.0, 1.0, "error_rate", 0.0
			open := cur >= 0
			if e.Kind == "queue" {
				b, ok := w.Baseline(e.ID, pc.MLag, m)
				d := lagImpactDecide(ring(e.ID, pc.MLag, m), lagBase{N: 100, Median: b}, 20, open)
				emit, v, th, metric = ok && d.Emit, d.Observed, max(b, 1), groupLagMetric
			} else {
				if b, ok := w.Baseline(e.ID, pc.MErr, m); ok {
					if d := svcImpactDecideBase(ring(e.ID, pc.MErr, m), svcBase{N: 100, Median: b}, 20, open); d.Emit {
						emit, v, th = true, d.Observed, max(b, svcErrThresholdFloor)
					}
				}
				var rb rtBase
				var s [2][]impactSample
				var p [2]impactPool
				for i, ms := range []string{pc.MMedian, pc.MP90} {
					b, ok := w.Baseline(e.ID, ms, m)
					if !ok {
						continue
					}
					rb.N[i], rb.Median[i], s[i] = 100, b, ring(e.ID, ms, m)
					x := w.Pool(e.ID, ms, m)
					p[i] = impactPool{Value: x.Value, Calls: x.Calls, OK: x.OK}
				}
				if d := rtDecide(s, p, rb, 20, open); d.Emit {
					if r, b := d.M[d.Lead].Observed, max(rb.Median[d.Lead], 1); !emit || r/b > v/th {
						v, th, metric, calls = r, b, rtMeasures[d.Lead].agg+"_ms", p[d.Lead].Calls
					}
					emit = true
				}
			}
			if emit && !open {
				out = append(out, oldProblem{entity: e.ID, opened: t, end: -1})
				cur, from = len(out)-1, t
			}
			if emit {
				o := &out[cur]
				o.last = t
				p := chstore.Problem{RuleID: MLSvcRulePrefix + "x", Severity: "critical", Status: "open", Value: v, Threshold: th, Metric: metric,
					Comparator: ">=", StartedAt: w.Start().UnixNano() + int64(from)*6e10, Description: " " + chstore.MLRTLoadSentence(calls)}
				prio, _ := chstore.PreviewProblemPriority(p, w.Start().UnixNano()+int64(t)*6e10, cfg)
				o.p1 = o.p1 || prio == "P1"
			} else if open && t-out[cur].last >= episodeCloseMisses*tick {
				out[cur].end, cur = t, -1
			}
		}
	}
	return out
}

// TestOldEngineExam — sınav senaryoları eski motorda; yalnız tablo üretir
// (-v). Yeni motorun satırları problemcore/e2e TestExam'dadır.
func TestOldEngineExam(t *testing.T) {
	if !testing.Verbose() {
		t.Skip("koşmadı: yalnız -v ile tablo üretir")
	}
	for _, sc := range sim.ExamCatalog() {
		ps := playOld(sc, 0)
		start, end := math.Inf(1), 0.0
		for _, in := range sim.Build(sc, 0).Incidents() {
			start, end = min(start, in.Start), max(end, in.End)
		}
		first, last, p1 := -1, -1, 0
		for _, p := range ps {
			if first < 0 || p.opened < first {
				first = p.opened
			}
			last = max(last, p.end)
			if p.p1 {
				p1++
			}
		}
		when := "—"
		if len(ps) > 0 && !math.IsInf(start, 1) {
			when = fmt.Sprintf("+%.0f dk / +%.0f dk", float64(first)-start, float64(last)-end)
		}
		t.Logf("| %d%s | %s | %d (P1 %d) | %s |", sc.ID, sc.Variant, sc.Name, len(ps), p1, when)
	}
}

// TestMissedPatterns — eski motorun prod'da P1 deyip yeni motorun açmadığı
// kalıplar (2026-12-31 raporu): eski karar benzetimde de aynı çıkıyor.
func TestMissedPatterns(t *testing.T) {
	want := map[string]bool{"219": true, "219b": true, "219c": true, "219d": true, "220": true, "220b": true}
	for _, sc := range sim.ExamCatalog() {
		name := fmt.Sprintf("%d%s", sc.ID, sc.Variant)
		if !want[name] {
			continue
		}
		p1 := 0
		for _, p := range playOld(sc, 0) {
			if p.p1 {
				p1++
			}
		}
		if delete(want, name); p1 == 0 {
			t.Errorf("%s: eski motor P1 açmadı", name)
		}
	}
	if len(want) > 0 {
		t.Errorf("senaryo yok: %v", want)
	}
	// Eski oran lag'ı olağan değere böler: olağan 1 kayıtken 33.710 kat.
	if r := mlProblemRatio(33710, 1); r != 33710 || detect.Threshold(pc.MLag, 1) != 1000 {
		t.Errorf("oran %v", r)
	}
}
