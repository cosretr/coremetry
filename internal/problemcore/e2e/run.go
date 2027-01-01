// Package e2e — Problem motoru v2'nin uçtan uca koşucusu: benzetilmiş dünya →
// tespit kuralları → olay partisi → adım işlevi → bildirim kararı
// (docs/anomaly/problem-motoru-v2.md §7, §8 D5). Yalnız test ve eval kullanır.
package e2e

import (
	"cmp"
	"math"
	"slices"
	"time"

	"github.com/cilcenk/coremetry/internal/problemcore"
	"github.com/cilcenk/coremetry/internal/problemcore/sim"
)

const (
	minuteNs = int64(time.Minute)

	// dataLagMin — olağan veri payı: T anındaki tikte en yeni tam dakika [T−3, T−2).
	dataLagMin = 2

	// startSlack — olay, 5 dakikalık penceredeki ilk ihlalden başlar: arızadan
	// hemen önceki rastlantı ihlali başlangıcı en çok bu kadar geri çeker.
	startSlack = 4
)

// Run — senaryoyu bekleyen kararlar onaylanmış sayarak koşar.
func Run(sc sim.Scenario, offsetSec int) sim.Outcome { return run(sc, offsetSec, false).Outcome }

// RunDenied — sc.Needs'teki karar onaylanmamış gibi koşar. Puanlarken Expect
// yerine ExpectDenied konur.
func RunDenied(sc sim.Scenario, offsetSec int) sim.Outcome {
	return run(sc, offsetSec, true).Outcome
}

type result struct {
	sim.Outcome
	Promotions int         // öncelik artışı bildirimi
	Detect     []int       // arıza başına tespit (dk); −1 = yok
	Close      []int       // arıza başına kapanış (dk); −1 = kapanmadı
	Opened     map[int]int // gün → açılan Problem
	Steps      []time.Duration
	Ops        []problemcore.Op
}

// runner — bir koşunun motor dışındaki durumu.
type runner struct {
	lag     int
	early   bool
	w       *sim.World
	st      *problemcore.State
	cfg     problemcore.Config
	det     *detector
	done    map[string]problemcore.Problem // bitenler; durum onları 24 saat sonra bırakır
	doneAt  map[string]int64
	hist    map[string][]problemcore.Episode // imza → kapanmış bölümler
	lastPri map[string]string                // Problem → son bildirilen öncelik
	res     result
}

func run(sc sim.Scenario, offsetSec int, denied bool) result {
	return runLag(sc, offsetSec, denied, 1)
}

// runLag — late: dakikanın ölçümü bitişinden kaç dakika sonra okunabiliyor.
func runLag(sc sim.Scenario, offsetSec int, denied bool, late int) result {
	lag := max(dataLagMin, late)
	cfg := problemcore.DefaultConfig()
	w := sim.Build(sc, offsetSec)
	needs := ""
	if denied {
		needs = sc.Needs
	}
	r := &runner{lag: lag, early: late < dataLagMin, w: w, st: problemcore.NewState(cfg), cfg: cfg, det: newDetector(w, needs),
		done: map[string]problemcore.Problem{}, doneAt: map[string]int64{},
		hist: map[string][]problemcore.Episode{}, lastPri: map[string]string{}}
	r.res.Opened = map[int]int{}
	for t := lag + 1; t <= sc.Minutes; t++ {
		r.tick(t)
	}
	r.finish(sc)
	return r.res
}

func (r *runner) tick(t int) {
	minute := t - r.lag - 1
	now := r.w.Start().Add(time.Duration(t) * time.Minute)
	batch := problemcore.Batch{Events: r.det.tick(minute, r.early), Blind: r.w.Blind(minute)}
	topo := r.w.Topology(minute)

	began := time.Now()
	ops := problemcore.Step(r.st, now, batch, topo, r.cfg)
	took := time.Since(began)
	r.res.StepMax = max(r.res.StepMax, took)
	r.res.Steps = append(r.res.Steps, took)

	for _, n := range r.st.Dropped() {
		r.res.Dropped += n
	}
	r.res.Ops = append(r.res.Ops, ops...)
	for _, op := range ops {
		switch op.Kind {
		case "open":
			r.res.Opened[(t-1)/1440]++
		case "closed", "merged", "transient":
			if op.Kind == "closed" {
				r.res.Closings = append(r.res.Closings, op.Note)
			}
			r.doneAt[op.ProblemID] = op.AtNs
		}
	}
	for _, p := range r.st.Problems() {
		if at, ok := r.doneAt[p.ID]; ok {
			if _, seen := r.done[p.ID]; !seen {
				r.done[p.ID] = clone(p)
				if p.Status == "closed" && p.OpenNs > 0 {
					sig := problemcore.Signature(p)
					r.hist[sig] = append(r.hist[sig], problemcore.Episode{StartNs: p.StartNs, EndNs: min(p.EndNs, at),
						Priority: p.Priority, Magnitude: r.magnitude(p, true)})
				}
			}
			continue
		}
		if p.Status == "open" {
			r.notify(p, now)
		}
	}
}

// notify — çağıran kabuğun işi: sık tekrar işareti, bildirim ve defteri.
func (r *runner) notify(p *problemcore.Problem, now time.Time) {
	hist := append(r.w.History(p.Root.Entity), r.hist[problemcore.Signature(p)]...)
	p.Frequent = problemcore.IsFrequent(hist, p.StartNs)
	hist = append(hist, problemcore.Episode{StartNs: p.StartNs, Priority: r.lastPri[p.ID], Magnitude: r.magnitude(p, false)})
	send, _ := problemcore.ShouldNotify(p, hist, now)
	if !send {
		return
	}
	if p.Notified {
		r.res.Promotions++
	} else {
		r.res.Notifications++
	}
	p.Notified = true
	r.lastPri[p.ID] = p.Priority
}

// magnitude — kök varlıktaki açan olayların gözlenen ÷ taban oranının büyüğü;
// kökün kendi olayı yoksa bütün açan üyelerin.
func (r *runner) magnitude(p *problemcore.Problem, peak bool) float64 {
	root, all := 0.0, 0.0
	for _, e := range r.st.Events(p.ID) {
		if !e.Opens || e.Base <= 0 {
			continue
		}
		v := e.Observed
		if peak {
			v = max(v, e.Peak)
		}
		all = max(all, v/e.Base)
		if e.Entity == p.Root.Entity {
			root = max(root, v/e.Base)
		}
	}
	if root > 0 {
		return root
	}
	return all
}

func clone(p *problemcore.Problem) problemcore.Problem {
	c := *p
	c.Members, c.Affected, c.Related = slices.Clone(p.Members), slices.Clone(p.Affected), slices.Clone(p.Related)
	return c
}

func (r *runner) finish(sc sim.Scenario) {
	for _, p := range r.done {
		r.res.Problems = append(r.res.Problems, p)
	}
	for _, p := range r.st.Problems() {
		if _, ok := r.done[p.ID]; !ok {
			r.res.Problems = append(r.res.Problems, clone(p))
		}
	}
	slices.SortFunc(r.res.Problems, func(a, b problemcore.Problem) int {
		return cmp.Or(cmp.Compare(a.StartNs, b.StartNs), cmp.Compare(a.ID, b.ID))
	})
	r.res.DetectMin, r.res.CloseMin = 0, 0
	worst := func(cur, v int) int {
		if cur < 0 || v < 0 {
			return -1
		}
		return max(cur, v)
	}
	for _, in := range r.w.Incidents() {
		d, c := r.times(in)
		r.res.Detect = append(r.res.Detect, d)
		r.res.DetectMin = worst(r.res.DetectMin, d)
		if in.End < float64(sc.Minutes) { // dünya biterken süren arızanın kapanışı ölçülemez
			r.res.Close = append(r.res.Close, c)
			r.res.CloseMin = worst(r.res.CloseMin, c)
		}
	}
}

// times — arızanın tespit ve kapanış süresi. Arızanın Problemi: kökü arızanın
// kökü olan; hiç yoksa arıza süresinde başlayan herhangi biri (kök hatası ayrıca
// puanlanır, süreye ikinci kez yansımaz).
func (r *runner) times(in sim.Incident) (detect, closed int) {
	var own, other []problemcore.Problem
	for _, p := range r.res.Problems {
		at := r.minuteOf(p.StartNs)
		if (p.Status != "open" && p.Status != "closed") || p.OpenNs == 0 || at < math.Floor(in.Start)-startSlack || at >= in.End+1 {
			continue
		}
		if p.Root.Entity == in.Root || (in.Root == "" && p.Class == problemcore.ClsMonitor) {
			own = append(own, p)
		} else {
			other = append(other, p)
		}
	}
	if len(own) == 0 {
		own = other
	}
	if len(own) == 0 {
		return -1, -1
	}
	opened, ended := math.Inf(1), 0.0
	for _, p := range own {
		opened = min(opened, r.minuteOf(p.OpenNs))
		if p.Status == "open" {
			ended = math.Inf(1)
			continue
		}
		ended = max(ended, r.minuteOf(r.doneAt[p.ID]))
	}
	detect = max(0, int(math.Ceil(opened-in.DetectFrom-1e-9)))
	if math.IsInf(ended, 1) {
		return detect, -1
	}
	return detect, max(0, int(math.Ceil(ended-in.End-1e-9)))
}

func (r *runner) minuteOf(ns int64) float64 {
	return float64(ns-r.w.Start().UnixNano()) / float64(minuteNs)
}
