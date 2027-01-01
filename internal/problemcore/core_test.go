package problemcore

import (
	"encoding/json"
	"fmt"
	"math/rand"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

var t0 = time.Date(2026, 3, 4, 10, 0, 0, 0, time.UTC)

// topo — testin elle kurduğu varlık grafı.
type topo struct {
	calls     map[string][]string
	callers   map[string]int
	parents   map[string][]string
	clean     map[string]bool // "çağıran>hedef": ölçülüyor
	share     map[string][2]int
	truncated bool
}

func (t *topo) Callees(e string) []string { return t.calls[e] }
func (t *topo) Callers(e string) (int, bool) {
	n, ok := t.callers[e]
	return n, ok
}
func (t *topo) Parents(e string) []string          { return t.parents[e] }
func (t *topo) Measured(a, b string, _ Class) bool { return t.clean[a+">"+b] }
func (t *topo) PodShare(s, n string) (int, int, bool) {
	v, ok := t.share[s+">"+n]
	return v[0], v[1], ok
}
func (t *topo) Truncated() bool { return t.truncated }

// calls — "a>b" kenarları.
func calls(edges ...string) *topo {
	t := &topo{calls: map[string][]string{}, callers: map[string]int{}, parents: map[string][]string{}, clean: map[string]bool{}, share: map[string][2]int{}}
	for _, e := range edges {
		a, b, _ := strings.Cut(e, ">")
		t.calls[a] = append(t.calls[a], b)
		slices.Sort(t.calls[a])
		t.callers[b]++
	}
	return t
}

// src — testin olay kaynağı: from–to dakikaları arasında ihlal, sonra 5 temiz
// dakikada kapanır. Kural 3. ihlal dakikasında ateşler; veri payı 0.
type src struct {
	ev       Event
	from, to int
	delay    int // olayın görünmesi için ek gecikme (dk)
	counter  bool
}

func at(min int) time.Time { return t0.Add(time.Duration(min) * time.Minute) }
func ns(min int) int64     { return at(min).UnixNano() }

func (x src) at(min int) (Event, bool) {
	e := x.ev
	e.StartNs = ns(x.from)
	e.LastNs = ns(min)
	if min < x.from+3+x.delay || min > x.to+5+15 {
		return e, false
	}
	if min > x.to && !x.counter {
		e.CleanRun = min - x.to
	}
	if min >= x.to+5 {
		e.State, e.LastNs, e.CleanRun = StClean, ns(x.to+5), 5
	}
	return e, true
}

func svc(name string) string { return "svc:" + name }

func ev(entity, measure string, class Class) Event {
	name := strings.TrimPrefix(entity, "svc:")
	e := Event{ID: entity + "/" + measure, Entity: entity, Kind: kindOf(entity), Measure: measure, Class: class, Source: "vm", Opens: class < ClsResource, Load: 60, Affected: 300}
	if e.Kind == "service" {
		e.Service = name
	}
	return e
}

func errEv(name string, base, cur, load float64) Event {
	e := ev(svc(name), MErr, ClsError)
	e.Base, e.Observed, e.Load, e.Failed, e.Affected = base, cur, load, 5*load*cur, 5*load*cur
	return e
}

func slowEv(name string, base, cur, load float64) Event {
	e := ev(svc(name), MMedian, ClsSlow)
	e.Base, e.Observed, e.Load, e.Affected = base, cur, load, 5*load
	return e
}

func depEv(name, target, measure string) Event {
	class := ClsSlow
	if measure == MDepErr {
		class = ClsError
	}
	e := ev(svc(name), measure, class)
	e.ID += ">" + target
	e.Target = target
	e.Base, e.Observed = 20, 800
	return e
}

func info(entity, measure string) Event {
	return ev(entity, measure, ClsInfo)
}

type run struct {
	t        *testing.T
	st       *State
	topo     Topology
	srcs     []src
	blind    func(min int) []Scope
	ops      []Op
	sent     int
	hist     map[string][]Episode
	shuffle  *rand.Rand
	onTick   func(min int)
	notified []int
}

func start(t *testing.T, tp Topology, srcs ...src) *run {
	t.Helper()
	return &run{t: t, st: NewState(DefaultConfig()), topo: tp, srcs: srcs, hist: map[string][]Episode{}}
}

func (r *run) tick(min int) []Op {
	var b Batch
	for _, s := range r.srcs {
		if e, ok := s.at(min); ok {
			b.Events = append(b.Events, e)
		}
	}
	if r.blind != nil {
		b.Blind = r.blind(min)
	}
	if r.shuffle != nil {
		r.shuffle.Shuffle(len(b.Events), func(i, j int) { b.Events[i], b.Events[j] = b.Events[j], b.Events[i] })
	}
	ops := Step(r.st, at(min), b, r.topo, DefaultConfig())
	r.ops = append(r.ops, ops...)
	for _, p := range r.st.Problems() {
		if ok, _ := ShouldNotify(p, r.hist[Signature(p)], at(min)); ok {
			r.sent++
			r.notified = append(r.notified, min)
			p.Notified = true
		}
	}
	for _, op := range ops {
		if op.Kind == "closed" {
			p := r.st.Probs[op.ProblemID]
			r.hist[Signature(&p.Problem)] = append(r.hist[Signature(&p.Problem)], Episode{StartNs: p.StartNs, EndNs: p.EndNs, Priority: p.Priority, Magnitude: 1})
		}
	}
	if r.onTick != nil {
		r.onTick(min)
	}
	return ops
}

func (r *run) to(from, until int) *run {
	for m := from; m <= until; m++ {
		r.tick(m)
	}
	return r
}

// live — geçici ve birleşen dışındaki Problemler, başlangıç sırasıyla.
func (r *run) live() []*Problem {
	var out []*Problem
	for _, p := range r.st.Problems() {
		if p.Status != "transient" && p.Status != "merged" {
			out = append(out, p)
		}
	}
	slices.SortFunc(out, func(a, b *Problem) int { return int((a.StartNs - b.StartNs) / minuteNs) })
	return out
}

func (r *run) want(n int, roots ...string) []*Problem {
	r.t.Helper()
	ps := r.live()
	if len(ps) != n {
		for _, p := range ps {
			r.t.Logf("%s %s kök=%+v üyeler=%v", p.ID, p.Status, p.Root, p.Members)
		}
		r.t.Fatalf("Problem sayısı %d, beklenen %d", len(ps), n)
	}
	for i, want := range roots {
		if ps[i].Root.Entity != want {
			r.t.Errorf("Problem %d kökü %+v, beklenen %s", i, ps[i].Root, want)
		}
	}
	return ps
}

func (r *run) count(kind string) int {
	n := 0
	for _, o := range r.ops {
		if o.Kind == kind {
			n++
		}
	}
	return n
}

func eq[T comparable](t *testing.T, what string, got, want T) {
	t.Helper()
	if got != want {
		t.Errorf("%s = %v, beklenen %v", what, got, want)
	}
}

const db = "db:pg@orders"

func dbSlow(n int) (*topo, []src) {
	var edges []string
	var srcs []src
	for i := range n {
		name := fmt.Sprintf("s%02d", i)
		edges = append(edges, svc(name)+">"+db)
		srcs = append(srcs, src{ev: slowEv(name, 100, 900, 60), from: 0, to: 40}, src{ev: depEv(name, db, MDepLat), from: 0, to: 40})
	}
	return calls(edges...), srcs
}

func TestScenario3(t *testing.T) {
	tp, srcs := dbSlow(8)
	p := start(t, tp, srcs...).to(0, 20).want(1, db)[0]
	eq(t, "öncelik", p.Priority, "P1")
	eq(t, "güven", p.Root.Confidence, ConfStrong)
	eq(t, "başlık", p.Title, "pg@orders yavaşladı, 8 servis etkileniyor")

	t.Run("3b havuz", func(t *testing.T) {
		pool := ev(svc("s00"), MPool, ClsResource)
		start(t, tp, append(srcs, src{ev: pool, from: 2, to: 40})...).to(0, 20).want(1, db)
	})
	t.Run("3c kronik CPU kısma", func(t *testing.T) {
		cpu := ev(svc("s00"), MThrottle, ClsResource)
		cpu.Chronic = true
		p := start(t, tp, append(srcs, src{ev: cpu, from: -4320, to: 400})...).to(-5, 20).want(1, db)[0]
		eq(t, "başlangıç", p.StartNs, ns(0))
	})
}

func TestScenario4(t *testing.T) {
	var edges []string
	var srcs []src
	for i := range 50 {
		name := fmt.Sprintf("s%02d", i)
		edges = append(edges, svc(name)+">"+db)
		if i >= 23 {
			continue
		}
		delay := 0
		if i >= 3 {
			delay = 1
		}
		srcs = append(srcs, src{ev: errEv(name, 0.002, 0.3, 60), to: 40, delay: delay}, src{ev: depEv(name, db, MDepErr), to: 40, delay: delay})
	}
	r := start(t, calls(edges...), srcs...).to(0, 60)
	r.want(1, db)
	eq(t, "bildirim", r.sent, 1)
	eq(t, "open", r.count("open"), 1)
	eq(t, "closed", r.count("closed"), 1)

	t.Run("4b", func(t *testing.T) {
		tp, srcs := dbSlow(4)
		tp.callers[db] = 20
		p := start(t, tp, srcs...).to(0, 20).want(1, db)[0]
		eq(t, "güven", p.Root.Confidence, ConfWeak)
	})
}

func TestScenario5(t *testing.T) {
	tp, srcs := dbSlow(8)
	r := start(t, tp, append(srcs, src{ev: info(svc("s03"), MDeploy), from: -20, to: -19})...).to(-20, 20)
	p := r.want(1, db)[0]
	if !slices.Contains(p.Members, svc("s03")+"/"+MDeploy) {
		t.Error("deploy kanıt olarak bağlanmadı")
	}
	if p.Root.Cause != "" {
		t.Errorf("neden uyduruldu: %s", p.Root.Cause)
	}
}

func TestScenario17(t *testing.T) {
	a, b, c := svc("a"), svc("b"), svc("c")
	tp := calls(a+">"+b, b+">"+c)
	chain := []src{
		{ev: errEv("a", 0.002, 0.1, 200), to: 40}, {ev: depEv("a", b, MDepErr), to: 40},
		{ev: errEv("b", 0.002, 0.1, 200), to: 40}, {ev: depEv("b", c, MDepErr), to: 40},
		{ev: errEv("c", 0.002, 0.1, 200), to: 40},
	}
	start(t, tp, chain...).to(0, 20).want(1, c)

	t.Run("orta halka en son", func(t *testing.T) {
		late := slices.Clone(chain)
		late[1].delay, late[2].delay, late[3].delay = 1, 1, 1
		start(t, tp, late...).to(0, 20).want(1, c)
	})
	t.Run("17b", func(t *testing.T) {
		a2, a3 := svc("a2"), svc("a3")
		tp := calls(a+">"+b, a2+">"+b, a3+">"+b, b+">"+c)
		more := append(slices.Clone(chain),
			src{ev: errEv("a2", 0.002, 0.1, 200), to: 40}, src{ev: depEv("a2", b, MDepErr), to: 40},
			src{ev: errEv("a3", 0.002, 0.1, 200), to: 40}, src{ev: depEv("a3", b, MDepErr), to: 40})
		start(t, tp, more...).to(0, 20).want(1, c)
	})
	t.Run("17c", func(t *testing.T) {
		for _, delays := range [][3]int{{0, 0, 0}, {0, 1, 0}, {1, 0, 1}, {0, 1, 1}, {1, 1, 0}} {
			p := start(t, tp, src{ev: errEv("a", 0.002, 0.1, 200), to: 40, delay: delays[0]},
				src{ev: errEv("b", 0.002, 0.1, 200), to: 40, delay: delays[1]},
				src{ev: errEv("c", 0.002, 0.1, 200), to: 40, delay: delays[2]}).to(0, 20).want(1, c)[0]
			eq(t, "güven", p.Root.Confidence, ConfWeak)
		}
	})
}

func TestScenario18(t *testing.T) {
	g, x, y := svc("gw"), svc("x"), svc("y")
	start(t, calls(), src{ev: errEv("x", 0, 0.1, 200), to: 30}, src{ev: errEv("y", 0, 0.1, 200), to: 30}).to(0, 20).want(2)

	t.Run("18b", func(t *testing.T) {
		tp := calls(g+">"+x, g+">"+y)
		for d := range 4 { // iki arızanın olayları farklı sırada görünebilir
			r := start(t, tp,
				src{ev: info(x, MDeploy), from: -3, to: -2},
				src{ev: errEv("x", 0.002, 0.1, 200), to: 40, delay: d % 2}, src{ev: depEv("gw", x, MDepErr), to: 40},
				src{ev: errEv("gw", 0.002, 0.1, 400), to: 40},
				src{ev: errEv("y", 0.002, 0.1, 200), from: 6, to: 40, delay: d / 2}, src{ev: depEv("gw", y, MDepErr), from: 6, to: 40})
			ps := r.to(-3, 25).want(2, x, y)
			eq(t, "kural", ps[0].Root.Rule, KDeploy)
			has := func(p *Problem) (member, affected bool) {
				for _, e := range r.st.Events(p.ID) {
					member = member || e.Entity == g
				}
				return member, slices.Contains(p.Affected, g)
			}
			m0, a0 := has(ps[0])
			m1, a1 := has(ps[1])
			if (!m0 && !a0) || (!m1 && !a1) || (!a0 && !a1) {
				t.Errorf("sıra %d: ağ geçidi üye/etkilenen %v/%v ve %v/%v", d, m0, a0, m1, a1)
			}
			if !slices.Contains(ps[0].Related, ps[1].ID) || !slices.Contains(ps[1].Related, ps[0].ID) {
				t.Errorf("sıra %d: ilgili bağı yok", d)
			}
		}
	})
}

func TestScenario19(t *testing.T) {
	a, b := svc("a"), svc("b")
	tp := calls(a + ">" + b)
	tp.clean[a+">"+b] = true
	r := start(t, tp, src{ev: errEv("a", 0, 0.1, 200), to: 30}, src{ev: errEv("b", 0, 0.1, 200), to: 30}).to(0, 20)
	r.want(2)
	ea, eb := r.st.Evs[a+"/"+MErr], r.st.Evs[b+"/"+MErr]
	rule, _, reason := Link(r.st, &ea.Event, &eb.Event, tp, DefaultConfig())
	eq(t, "kural", rule, "")
	eq(t, "ret", reason, NoClean)
}

func TestScenario20(t *testing.T) {
	e := errEv("a", 0.002, 0.1, 200)
	r := start(t, calls(), src{ev: e, to: 20}, src{ev: e, from: 140, to: 160}).to(0, 200)
	ps := r.want(2, svc("a"), svc("a"))
	eq(t, "bildirim", r.sent, 2)
	if !slices.Contains(ps[1].Related, ps[0].ID) {
		t.Error("ikincisi birinciye bağlı değil")
	}
	i := slices.IndexFunc(r.ops, func(o Op) bool { return o.Kind == "open" && o.ProblemID == ps[1].ID })
	eq(t, "not", r.ops[i].Note, "tekrar")
	eq(t, "öteki", r.ops[i].Other, ps[0].ID)
	eq(t, "arıza sonu", ps[0].EndNs, ns(20))

	// Olay 25. dakikada kapanır (5 temiz dakika).
	back := func(min int) *run { return start(t, calls(), src{ev: e, to: 20}, src{ev: e, from: min - 3, to: 60}) }
	t.Run("20b 12 dk sonra", func(t *testing.T) {
		r := back(37).to(0, 100)
		ps := r.want(2)
		eq(t, "bildirim", r.sent, 2)
		if ps[0].ID == ps[1].ID {
			t.Error("kimlik aynı")
		}
	})
	t.Run("20c 8 dk sonra", func(t *testing.T) {
		r := back(33).to(0, 100)
		r.want(1)
		eq(t, "bildirim", r.sent, 1)
	})
}

func TestScenario21(t *testing.T) {
	// İki çağıran 12 dk arayla bozuldu (zayıf pencerenin dışında); hedefin kendi
	// olayı sonradan gelince ikisi aynı köke iner.
	a, b, x := svc("a"), svc("b"), svc("x")
	r := start(t, calls(a+">"+x, b+">"+x),
		src{ev: slowEv("a", 100, 900, 60), to: 50}, src{ev: depEv("a", x, MDepLat), to: 50},
		src{ev: slowEv("b", 100, 900, 60), from: 12, to: 50}, src{ev: depEv("b", x, MDepLat), from: 12, to: 50, delay: 0},
		src{ev: slowEv("x", 50, 700, 60), from: 1, to: 50, delay: 20})
	r.topo.(*topo).callers[x] = 40
	r.to(0, 22).want(2)
	p := r.to(23, 30).want(1, x)[0]
	eq(t, "birleşti", r.count("merged"), 1)
	eq(t, "kalan en erken", p.StartNs, ns(0))
	for _, q := range r.st.Problems() {
		if q.Status == "merged" && q.MergedInto != p.ID {
			t.Errorf("birleşen %s kalanı göstermiyor", q.ID)
		}
	}
	eq(t, "bildirim", r.sent, 2)
}

func TestScenario39(t *testing.T) {
	a, b := svc("a"), svc("b")
	start(t, calls(a+">"+b), src{ev: slowEv("b", 200, 6000, 100), to: 30, delay: 1},
		src{ev: errEv("a", 0.002, 0.4, 100), to: 30}, src{ev: depEv("a", b, MDepErr), to: 30}).to(0, 20).want(1, b)
}

func TestScenario40(t *testing.T) {
	lag := ev("queue:kafka/payments", MLag, ClsSlow)
	lag.Service = "a"
	day := 1440
	r := start(t, calls(), src{ev: lag, from: 0, to: 5 * day}, src{ev: errEv("a", 0.002, 0.045, 2000), from: 3 * day, to: 3*day + 60})
	for m := 0; m < 3*day-1; m += 60 {
		r.tick(m)
	}
	ps := r.to(3*day-1, 3*day+20).want(2, "queue:kafka/payments", svc("a"))
	eq(t, "bildirim", r.sent, 2)
	if !slices.Contains(ps[1].Related, ps[0].ID) {
		t.Error("ikincisi ilgili değil")
	}
}

func TestScenario41(t *testing.T) {
	a, b := svc("a"), svc("b")
	start(t, calls(a+">"+b), src{ev: slowEv("b", 100, 900, 100), to: 60},
		src{ev: slowEv("a", 100, 900, 12), from: 20, to: 60}, src{ev: depEv("a", b, MDepLat), from: 20, to: 60}).to(0, 40).want(1, b)
}

func TestScenario43(t *testing.T) {
	e := slowEv("a", 100, 900, 60)
	r := start(t, calls(), src{ev: e, from: 0, to: 6}, src{ev: e, from: 180, to: 186}, src{ev: e, from: 360, to: 366}, src{ev: e, from: 600, to: 780})
	r.to(0, 820).want(4)
	eq(t, "bildirim", r.sent, 4)
	eq(t, "sonuncunun dakikası", r.notified[3], 630)
}

func TestScenario46(t *testing.T) {
	cut := ev("thanos/c1", MSourceCut, ClsMonitor)
	cut.Kind, cut.Source, cut.Cluster = "ext", "thanos", "c1"
	frozen := ev("wl:c1/shop/deployment/cart", MOOM, ClsError)
	frozen.Source, frozen.Cluster = "thanos", "c1"
	other := ev("wl:c2/shop/deployment/pay", MOOM, ClsError)
	other.Source, other.Cluster = "thanos", "c2"
	r := start(t, calls(), src{ev: cut, to: 40}, src{ev: other, from: 5, to: 40}, src{ev: frozen, from: 5, to: 40})
	r.blind = func(int) []Scope { return []Scope{{"thanos", "c1"}} }
	r.to(0, 30).want(2, "thanos/c1", other.Entity)
}

// Yeni liderin tabanı okunurken ölçülemedi süresi işlemez; öğrenme bitince
// baştan sayılır.
func TestLearningBlindIsCarried(t *testing.T) {
	st, e := NewState(DefaultConfig()), errEv("a", 0.002, 0.1, 200)
	step := func(min int, s EvState, learning bool) *evRec {
		e.State, e.Learning, e.StartNs = s, learning, ns(0)
		if s == StOpen {
			e.LastNs = ns(min)
		}
		Step(st, at(min), Batch{Events: []Event{e}}, calls(), DefaultConfig())
		return st.Evs[e.ID]
	}
	step(3, StOpen, false)
	step(4, StOpen, false)
	for m := 5; m <= 400; m++ {
		if r := step(m, StBlind, true); r.EndNs != 0 {
			t.Fatalf("dk %d: öğrenirken kapandı", m)
		}
	}
	if r := step(579, StBlind, false); r.EndNs != 0 {
		t.Error("öğrenme biter bitmez kapandı")
	}
	if r := step(580, StBlind, false); r.EndReason != ReasonBlind {
		t.Errorf("%+v", r.Event)
	}
}

func TestEventStates(t *testing.T) {
	e := errEv("a", 0.002, 0.1, 200)
	st := NewState(DefaultConfig())
	step := func(min int, s EvState, present bool) {
		e.State, e.StartNs, e.LastNs = s, ns(0), ns(min)
		var b Batch
		if present {
			b.Events = []Event{e}
		}
		Step(st, at(min), b, calls(), DefaultConfig())
	}
	rec := func() *evRec { return st.Evs[e.ID] }
	step(3, StOpen, true)
	step(4, StOpen, true)
	eq(t, "son ölçüm", rec().LastNs, ns(4))
	step(5, StBlind, true)
	step(6, StOpen, false)
	if rec().EndNs != 0 || rec().LastNs != ns(4) {
		t.Errorf("ölçülemeyen olay değişti: %+v", rec().Event)
	}
	step(183, StOpen, false)
	eq(t, "3 saat dolmadan kapandı mı", rec().EndNs, 0)
	step(184, StOpen, false)
	eq(t, "kapanış nedeni", rec().EndReason, "ölçülemedi")

	for _, s := range []EvState{StClean, StClosed} {
		st = NewState(DefaultConfig())
		step(3, StOpen, true)
		step(4, StOpen, true)
		step(5, StOpen, true)
		step(6, s, true)
		if rec().EndNs != ns(6) || rec().EndReason == "" {
			t.Errorf("durum %d kapatmadı: %+v", s, rec().Event)
		}
	}
}

func TestBlindScope(t *testing.T) {
	mk := func(cluster, source string) Event {
		e := ev("wl:"+cluster+"/shop/deployment/"+source, MOOM, ClsError)
		e.Cluster, e.Source, e.StartNs = cluster, source, ns(0)
		return e
	}
	evs := []Event{mk("c1", "thanos"), mk("c2", "thanos"), mk("c1", "vm")}
	st := NewState(DefaultConfig())
	send := func(min int, s EvState, blind ...Scope) {
		b := Batch{Blind: blind}
		for _, e := range evs {
			e.State, e.LastNs = s, ns(min)
			b.Events = append(b.Events, e)
		}
		Step(st, at(min), b, calls(), DefaultConfig())
	}
	for m := 3; m < 8; m++ {
		send(m, StOpen)
	}
	send(8, StClean, Scope{"thanos", "c1"})
	eq(t, "kör kapsamdaki olay kapandı mı", st.Evs[evs[0].ID].EndNs, 0)
	if st.Evs[evs[1].ID].EndNs == 0 || st.Evs[evs[2].ID].EndNs == 0 {
		t.Error("başka kapsam da dondu")
	}
	for m := 9; m < 180; m += 10 {
		send(m, StOpen, Scope{"thanos", ""})
	}
	eq(t, "donan olay erken kapandı mı", st.Evs[evs[0].ID].EndNs, 0)
	send(190, StOpen, Scope{"thanos", ""})
	eq(t, "3 saat donan olay", st.Evs[evs[0].ID].EndReason, ReasonBlind)
}

func TestConfirm(t *testing.T) {
	one := func(e Event, from, to, until int, counter bool) *run {
		return start(t, calls(), src{ev: e, from: from, to: to, counter: counter}).to(0, until)
	}
	t.Run("iki temiz dakika", func(t *testing.T) {
		r := one(errEv("a", 0, 0.5, 200), 0, 3, 30, false)
		r.want(0)
		eq(t, "transient", r.count("transient"), 1)
		eq(t, "open", r.count("open"), 0)
		eq(t, "bildirim", r.sent, 0)
		if r.st.Evs[svc("a")+"/"+MErr] == nil {
			t.Error("geçici olay kayıttan silindi")
		}
	})
	t.Run("geçiciden sonra yeni ihlal", func(t *testing.T) {
		e := errEv("a", 0, 0.5, 200)
		r := start(t, calls(), src{ev: e, to: 3})
		r.to(0, 5)
		r.srcs = []src{{ev: e, to: 40}} // kaynak aynı olayı sürdürüyor
		p := r.to(6, 12).want(1)[0]
		if p.StartNs < ns(5) {
			t.Errorf("yeni Problem biten bölümün başlangıcını aldı: %v", p.StartNs)
		}
	})
	t.Run("veri gelmiyor", func(t *testing.T) {
		st := NewState(DefaultConfig())
		e := errEv("a", 0, 0.5, 200)
		e.StartNs, e.LastNs = ns(0), ns(3)
		Step(st, at(3), Batch{Events: []Event{e}}, calls(), DefaultConfig())
		for m := 4; m <= 8; m++ {
			eq(t, fmt.Sprintf("durum %d", m), st.Problems()[0].Status, "analysis")
			Step(st, at(m), Batch{}, calls(), DefaultConfig())
		}
		eq(t, "5. dakika", st.Problems()[0].Status, "open")
	})
	t.Run("erişilemezlik beklemez", func(t *testing.T) {
		r := one(ev("wl:c/n/deployment/a", MWorkloadDown, ClsUnavail), 0, 30, 3, false)
		p := r.want(1)[0]
		eq(t, "durum", p.Status, "open")
		eq(t, "öncelik", p.Priority, "P1")
	})
	t.Run("sayaç tabanlı", func(t *testing.T) {
		r := one(ev("wl:c/n/deployment/a", MOOM, ClsError), 0, 3, 6, true)
		eq(t, "durum", r.want(1)[0].Status, "open")
	})
}

func TestPriority(t *testing.T) {
	many := func(n int, load float64) []*Event {
		var out []*Event
		for i := range n {
			e := slowEv(fmt.Sprintf("s%d", i), 100, 210, load)
			out = append(out, &e)
		}
		return out
	}
	one := func(e Event) []*Event { return []*Event{&e} }
	drop := info(svc("a"), MLoad)
	drop.Base, drop.Observed = 100, 10
	oom := ev("wl:c/n/deployment/a", MOOM, ClsResource)
	oom.Opens = true
	mild := errEv("a", 0.002, 0.03, 100)
	disk := ev("host:h1", MDisk, ClsResource)
	disk.Opens = true
	for _, c := range []struct {
		name string
		evs  []*Event
		want string
	}{
		{"5 servis × 10 istek/dk", many(5, 10), "P2"},
		{"5 servis × 12 istek/dk", many(5, 12), "P1"},
		{"4 servis", many(4, 500), "P2"},
		{"%8 hata, 1000 istek/dk", one(errEv("a", 0.002, 0.08, 1000)), "P1"},
		{"az trafikte tam kesinti", one(errEv("a", 0.002, 1, 50)), "P1"},
		{"%3 hata", one(mild), "P2"},
		{"medyan 30 kat", one(slowEv("a", 200, 6000, 100)), "P1"},
		{"medyan 2 kat", one(slowEv("a", 2000, 4000, 100)), "P2"},
		{"yük düşüşü artırır", []*Event{&mild, &drop}, "P1"},
		{"tek OOM", one(oom), "P3"},
		{"tek OOM + yük düşüşü", []*Event{&oom, &drop}, "P2"},
		{"disk", one(disk), "P3"},
		{"yalnız bilgi", one(info(svc("a"), MDeploy)), ""},
	} {
		got, _ := Priority(&Problem{}, c.evs)
		eq(t, c.name, got, c.want)
	}
	t.Run("zayıf bağlı üye sayılmaz", func(t *testing.T) {
		hub := svc("hub")
		var edges []string
		srcs := []src{{ev: slowEv("hub", 100, 210, 100), to: 30}}
		for i := range 6 {
			n := fmt.Sprintf("s%d", i)
			edges = append(edges, svc(n)+">"+hub)
			srcs = append(srcs, src{ev: slowEv(n, 100, 210, 100), to: 30, delay: 1})
		}
		r := start(t, calls(edges...), srcs...).to(0, 15)
		eq(t, "öncelik", r.want(1, hub)[0].Priority, "P2")
		weak, total := r.st.WeakMembers()
		if weak != 6 || total != 7 {
			t.Errorf("zayıf %d / %d", weak, total)
		}
	})
}

func TestNotify(t *testing.T) {
	p := Problem{Status: "open", Priority: "P2", StartNs: ns(0)}
	var hist []Episode
	for i := 1; i <= 3; i++ {
		hist = append(hist, Episode{StartNs: ns(-300 * i), EndNs: ns(-300*i + 20), Priority: "P2", Magnitude: 3})
	}
	check := func(name string, p Problem, hist []Episode, min int, want bool) {
		t.Helper()
		got, why := ShouldNotify(&p, hist, at(min))
		if got != want {
			t.Errorf("%s: %v (%s)", name, got, why)
		}
	}
	with := func(f func(*Problem)) Problem { q := p; f(&q); return q }
	cur := func(prio string, mag float64) []Episode {
		return append(slices.Clone(hist), Episode{StartNs: ns(0), Priority: prio, Magnitude: mag})
	}
	check("ilk", p, nil, 5, true)
	check("iki bölüm yetmez", p, hist[:2], 5, true)
	check("sık", p, hist, 5, false)
	check("tam 2 kat süre", p, hist, 40, false)
	check("süre", p, hist, 41, true)
	check("büyüklük", p, cur("", 6), 5, true)
	check("büyüklük az", p, cur("", 5.9), 5, false)
	check("öncelik", with(func(q *Problem) { q.Priority = "P1" }), hist, 5, true)
	check("bakım", with(func(q *Problem) { q.Maint = true }), nil, 5, false)
	check("analiz", with(func(q *Problem) { q.Status = "analysis" }), nil, 5, false)
	check("bildirildi", with(func(q *Problem) { q.Notified = true }), nil, 5, false)
	check("önceden bildirilmiş, P1'e çıktı", with(func(q *Problem) { q.PreNotified, q.Priority = true, "P1" }), cur("P2", 3), 5, true)
	check("P1 yeniden gitmez", with(func(q *Problem) { q.Notified, q.Priority = true, "P1" }), cur("P1", 3), 5, false)
	var days []Episode
	for d := 1; d <= 4; d++ {
		days = append(days, Episode{StartNs: ns(-1440*d - 60), EndNs: ns(-1440*d - 50), Priority: "P2"})
	}
	check("dört ayrı gün", p, days, 5, false)
	check("üç ayrı gün", p, days[:3], 5, true)
}

func TestMaintenance(t *testing.T) {
	e := errEv("a", 0, 0.5, 200)
	e.Maint = true
	r := start(t, calls(), src{ev: e, to: 40}).to(0, 20)
	eq(t, "bakımda", r.want(1)[0].Maint, true)
	eq(t, "bildirim", r.sent, 0)
	r.srcs[0].ev.Maint = false
	r.to(21, 21)
	eq(t, "pencere bitince", r.sent, 1)
}

func TestVerticalRoots(t *testing.T) {
	t.Run("node hazır değil", func(t *testing.T) {
		tp := calls()
		node := ev("node:c/n1", MNodeNotReady, ClsUnavail)
		srcs := []src{{ev: node, to: 40, delay: 7}}
		for i := range 6 {
			n := fmt.Sprintf("s%d", i)
			tp.parents[svc(n)] = []string{"wl:c/n/deployment/" + n}
			tp.share[svc(n)+">node:c/n1"] = [2]int{1, 4}
			srcs = append(srcs, src{ev: errEv(n, 0, 0.25, 100), to: 40})
		}
		r := start(t, tp, srcs...).to(0, 20)
		p := r.want(1, "node:c/n1")[0]
		eq(t, "kural", p.Root.Rule, KBottom)
	})
	t.Run("node CPU tek başına bağ değil", func(t *testing.T) {
		tp := calls()
		tp.share[svc("a")+">node:c/n1"] = [2]int{1, 4}
		st := NewState(DefaultConfig())
		cpu, a := ev("node:c/n1", MNodeCPU, ClsResource), errEv("a", 0, 0.1, 100)
		_, _, why := Link(st, &a, &cpu, tp, DefaultConfig())
		eq(t, "ret", why, NoNode)
		tp.share[svc("a")+">node:c/n1"] = [2]int{2, 4}
		rule, strong, _ := Link(st, &a, &cpu, tp, DefaultConfig())
		if rule != RuleVertical || !strong {
			t.Errorf("yarı pay bağlamadı: %s", rule)
		}
	})
	t.Run("tek pod", func(t *testing.T) {
		pod := ev("pod:c/n/a-1", MErr, ClsError)
		pod.Service = "a"
		start(t, calls(), src{ev: errEv("a", 0, 0.12, 100), to: 30}, src{ev: pod, to: 30}).to(0, 15).want(1, pod.Entity)
	})
	t.Run("OOM döngüsü", func(t *testing.T) {
		tp := calls()
		wl := "wl:c/n/deployment/a"
		tp.parents[svc("a")] = []string{wl}
		start(t, tp, src{ev: errEv("a", 0, 0.12, 100), to: 30, delay: 1}, src{ev: ev(wl, MOOM, ClsError), to: 30, counter: true}).to(0, 15).want(1, wl)
	})
	t.Run("host servisi", func(t *testing.T) {
		tp := calls()
		tp.parents[svc("iis")] = []string{"host:h1"}
		crash := ev(svc("iis"), MCrash, ClsError)
		start(t, tp, src{ev: ev("host:h1", MHostService, ClsUnavail), to: 30}, src{ev: crash, to: 30}).to(0, 15).want(1, "host:h1")
	})
	t.Run("GC", func(t *testing.T) {
		p := start(t, calls(), src{ev: slowEv("a", 100, 900, 60), to: 30}, src{ev: ev(svc("a"), MGC, ClsResource), from: -5, to: 30}).to(-5, 15).want(1, svc("a"))[0]
		eq(t, "kural", p.Root.Rule, KResource)
		eq(t, "başlangıç", p.StartNs, ns(0))
	})
	t.Run("dış bağımlılık", func(t *testing.T) {
		p := start(t, calls(svc("a")+">ext:api.example.com"), src{ev: depEv("a", "ext:api.example.com", MDepErr), to: 30}).to(0, 15).want(1, "ext:api.example.com")[0]
		eq(t, "başlık", p.Title, "api.example.com hata veriyor, 1 servis etkileniyor")
	})
	t.Run("çağrılana deploy", func(t *testing.T) {
		srcs := []src{{ev: errEv("x", 0.002, 0.08, 200), to: 30}, {ev: info(svc("x"), MDeploy), from: -5, to: -4}}
		var edges []string
		for _, n := range []string{"a", "b", "c"} {
			edges = append(edges, svc(n)+">"+svc("x"))
			srcs = append(srcs, src{ev: errEv(n, 0, 0.05, 100), to: 30}, src{ev: depEv(n, svc("x"), MDepErr), to: 30})
		}
		p := start(t, calls(edges...), srcs...).to(-5, 15).want(1, svc("x"))[0]
		eq(t, "kural", p.Root.Rule, KDeploy)
		eq(t, "başlık", p.Title, "x isteklerinin %8'i hata veriyor, 3 servis daha etkileniyor")
	})
}

func TestClosing(t *testing.T) {
	e := errEv("a", 0, 0.1, 200)
	drop := info(svc("a"), MLoad)
	drop.Base, drop.Observed = 100, 10
	r := start(t, calls(), src{ev: e, to: 20}, src{ev: drop, from: 5, to: 100})
	r.to(0, 104)
	eq(t, "yük düşüşü varken", r.want(1)[0].Status, "open")
	r.to(105, 106)
	eq(t, "sonra", r.want(1)[0].Status, "closed")

	r = start(t, calls(), src{ev: e, to: 20}, src{ev: drop, from: 5, to: 1000})
	r.to(0, 204)
	eq(t, "3 saatten önce", r.want(1)[0].Status, "open")
	r.to(205, 205)
	eq(t, "en çok 3 saat", r.want(1)[0].Status, "closed")

	// Kronik kanıt Problemi açık tutmaz.
	cpu := ev(svc("a"), MThrottle, ClsResource)
	r = start(t, calls(), src{ev: e, to: 20}, src{ev: cpu, from: -500, to: 5000}).to(-1, 35)
	eq(t, "kronik kanıtla", r.want(1)[0].Status, "closed")
}

func TestCaps(t *testing.T) {
	cfg := DefaultConfig()
	cfg.MaxEvents, cfg.MaxProblems = 4, 2
	st := NewState(cfg)
	send := func(min int, evs ...Event) {
		for i := range evs {
			evs[i].StartNs, evs[i].LastNs = ns(0), ns(min)
		}
		Step(st, at(min), Batch{Events: evs}, calls(), cfg)
	}
	i1, i2 := info(svc("i1"), MException), info(svc("i2"), MException)
	send(1, i1, i2)
	e := []Event{errEv("a", 0, 1, 9), errEv("b", 0, 1, 9), errEv("c", 0, 1, 9)}
	send(2, append([]Event{i1, i2}, e...)...)
	eq(t, "düşen bilgi", st.Dropped()["info"], 1)
	eq(t, "düşen olay", st.Dropped()["event"], 0)
	eq(t, "düşen Problem", st.Dropped()["problem"], 1)
	eq(t, "Problem", len(st.Problems()), 2)
	bad := errEv("d", 0, 1, 9)
	bad.Entity = ""
	send(3, append(e, bad)...)
	eq(t, "geçersiz", st.Dropped()["invalid"], 1)
}

func TestExceptionEvidenceCap(t *testing.T) {
	srcs := []src{{ev: errEv("a", 0, 0.1, 200), to: 30}}
	for i := range 8 {
		x := info(svc("a"), MException)
		x.ID = fmt.Sprintf("exc-%d", i)
		x.Base, x.Observed = 1, float64(i+1)
		srcs = append(srcs, src{ev: x, to: 30})
	}
	r := start(t, calls(), srcs...).to(0, 15)
	p := r.want(1)[0]
	eq(t, "üye", len(p.Members), 6)
	if !slices.Contains(p.Members, "exc-7") || slices.Contains(p.Members, "exc-0") {
		t.Errorf("artışa göre seçilmedi: %v", p.Members)
	}
	r = start(t, calls(), srcs[1:]...).to(0, 15)
	r.want(0)
}

func TestTruncatedTopology(t *testing.T) {
	a, b := svc("a"), svc("b")
	tp := calls(a + ">" + b)
	tp.truncated = true
	r := start(t, tp, src{ev: errEv("b", 0, 0.1, 100), to: 40}, src{ev: errEv("a", 0, 0.1, 100), to: 40}, src{ev: depEv("a", b, MDepErr), to: 40})
	r.to(0, 4).want(2)
	tp.truncated = false
	r.to(5, 8).want(1, b)
}

// storm — Problem başına per olay: bir servis, hatası, bağımlılıkları ve
// çağıranları.
func storm(problems, per int) (*topo, []Event) {
	var edges []string
	var evs []Event
	for i := range problems {
		root := fmt.Sprintf("r%03d", i)
		evs = append(evs, errEv(root, 0.002, 0.1, 200))
		for j := 0; len(evs) < (i+1)*per; j++ {
			n := fmt.Sprintf("c%03d-%d", i, j)
			edges = append(edges, svc(n)+">"+svc(root))
			evs = append(evs, depEv(n, svc(root), MDepErr))
			if len(evs) < (i+1)*per {
				evs = append(evs, errEv(n, 0.002, 0.1, 100))
			}
		}
	}
	for i := range evs {
		evs[i].StartNs = ns(0)
	}
	return calls(edges...), evs
}

func stamp(evs []Event, min int) Batch {
	out := slices.Clone(evs)
	for i := range out {
		out[i].LastNs = ns(min)
	}
	return Batch{Events: out}
}

func TestRestore(t *testing.T) {
	cfg := DefaultConfig()
	tp, evs := storm(320, 7)
	st := NewState(cfg)
	for m := 3; m < 8; m++ {
		Step(st, at(m), stamp(evs, m), tp, cfg)
	}
	// Her dördüncü Problemin tohumu kapanır.
	var open []Event
	closed := map[string]bool{}
	idx := st.Index()
	eq(t, "dizin", len(idx), 320)
	for i, e := range idx {
		if i%4 == 0 {
			closed[e.SeedEvent] = true
		}
	}
	b := stamp(evs, 8)
	for i := range b.Events {
		if closed[b.Events[i].ID] {
			b.Events[i].State = StClean
		} else {
			open = append(open, b.Events[i])
		}
	}
	eq(t, "kapanan tohum", len(evs)-len(open), 80)
	Step(st, at(8), b, tp, cfg)
	idx = st.Index()
	for _, e := range idx {
		if len(e.Events) == 0 || len(e.Events) > 4 {
			t.Fatalf("dizin satırı %+v", e)
		}
	}
	raw, err := json.Marshal(idx)
	if err != nil {
		t.Fatal(err)
	}
	var back []IndexEntry
	if err := json.Unmarshal(raw, &back); err != nil {
		t.Fatal(err)
	}
	next := Restore(back, open, tp, cfg, at(9))
	ids := func(s *State) (out []string) {
		for _, p := range s.Problems() {
			if p.Status == "open" {
				out = append(out, p.ID)
			}
		}
		return out
	}
	if !slices.Equal(ids(st), ids(next)) {
		t.Fatal("devirden sonra kimlikler farklı")
	}
	for m := 9; m < 15; m++ {
		for i := range open {
			open[i].LastNs = ns(m)
		}
		for _, op := range Step(next, at(m), Batch{Events: open}, tp, cfg) {
			if op.Kind != "update" {
				t.Fatalf("%d. dakikada işlem %+v", m, op)
			}
		}
	}
	if !slices.Equal(ids(st), ids(next)) || len(next.Problems()) != 320 {
		t.Errorf("devirden sonra %d Problem", len(next.Problems()))
	}
	for _, p := range next.Problems() {
		if q := st.Probs[p.ID]; p.Root.Entity != q.Root.Entity || p.Priority != q.Priority || p.StartNs != q.StartNs {
			t.Fatalf("devir farkı: %+v / %+v", p, q.Problem)
		}
	}
}

func TestRestoreWithoutEvents(t *testing.T) {
	cfg := DefaultConfig()
	e := errEv("a", 0, 0.1, 200)
	e.StartNs = ns(0)
	idx := []IndexEntry{{ProblemID: "pm:x:1", SeedEvent: e.ID, StartNs: ns(0), OpenNs: ns(5), Notified: true}}
	st := Restore(idx, nil, calls(), cfg, at(10))
	eq(t, "dizin kaybolmadı", len(st.Index()), 1)
	e.LastNs = ns(12)
	ops := Step(st, at(12), Batch{Events: []Event{e}}, calls(), cfg)
	eq(t, "Problem", len(st.Problems()), 1)
	eq(t, "kimlik", st.Problems()[0].ID, "pm:x:1")
	for _, o := range ops {
		if o.Kind == "open" {
			t.Error("devralınan Problem yeniden açıldı")
		}
	}
	st = Restore(idx, nil, calls(), cfg, at(10))
	Step(st, at(20), Batch{}, calls(), cfg)
	eq(t, "olayı gelmeyen kapanır", st.Problems()[0].Status, "closed")
}

func TestOrderAndJSON(t *testing.T) {
	g := svc("gw")
	tp, srcs := dbSlow(8)
	extra := calls(g+">"+svc("s00"), g+">"+svc("x"), g+">"+svc("y"))
	for k, v := range extra.calls {
		tp.calls[k] = v
	}
	srcs = append(srcs, src{ev: errEv("x", 0, 0.1, 100), from: 1, to: 30}, src{ev: errEv("y", 0, 0.1, 100), from: 4, to: 12},
		src{ev: depEv("gw", svc("x"), MDepErr), from: 1, to: 30}, src{ev: depEv("gw", svc("y"), MDepErr), from: 4, to: 12},
		src{ev: errEv("gw", 0, 0.1, 100), from: 2, to: 30}, src{ev: info(svc("x"), MDeploy), from: -3, to: -2})
	base := start(t, tp, srcs...)
	base.onTick = func(min int) {
		raw, err := json.Marshal(base.st)
		if err != nil {
			t.Fatal(err)
		}
		var back State
		if err := json.Unmarshal(raw, &back); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(base.st, &back) {
			t.Fatalf("%d. dakikada JSON gidiş dönüşü farklı", min)
		}
		base.st = &back // sonraki tik geri okunan durumla sürer
	}
	base.to(-3, 60)
	for seed := range int64(20) {
		r := start(t, tp, srcs...)
		r.shuffle = rand.New(rand.NewSource(seed))
		r.to(-3, 60)
		if !reflect.DeepEqual(r.ops, base.ops) || !reflect.DeepEqual(r.st, base.st) {
			t.Fatalf("tohum %d: karışık sırada çıktı farklı", seed)
		}
	}
}

func TestProblemID(t *testing.T) {
	e := errEv("a", 0, 0.1, 200)
	e.StartNs = ns(0)
	id := ProblemID(&e)
	if !strings.HasPrefix(id, "pm:") || !strings.HasSuffix(id, fmt.Sprintf(":%d", ns(0)/minuteNs)) {
		t.Errorf("kimlik %s", id)
	}
	// Başlangıç geriye çekilse de kimlik değişmez.
	r := start(t, calls(), src{ev: e, from: 0, to: 40})
	before := r.to(0, 10).want(1)[0].ID
	r.srcs[0].from = -6
	p := r.to(11, 14).want(1)[0]
	eq(t, "kimlik", p.ID, before)
	eq(t, "başlangıç", p.StartNs, ns(-6))
}

func TestNumberSuffix(t *testing.T) {
	for in, want := range map[string]string{"0,3": "ü", "8": "i", "6": "sı", "10": "u", "40": "ı", "100": "ü", "23": "ü", "15": "i", "9": "u", "20": "si", "70": "i", "0": "ı"} {
		eq(t, in, numThe(in), want)
	}
	for in, want := range map[float64]string{41000: "41.000", 1234567: "1.234.567", 15.43: "15,4", 0.3: "0,3", 999: "999"} {
		eq(t, want, trNum(in), want)
	}
}

// 2027-01-01 — başlık düz cümledir: teknik söz ve ham ölçü adı geçmez.
func TestTitlePlain(t *testing.T) {
	type c struct {
		e    Event
		want string
	}
	for _, x := range []c{
		{Event{Entity: "svc:orders", Kind: "service", Service: "orders", Measure: MErr, Class: ClsError, Observed: 0.19, Peak: 0.2349}, "orders isteklerinin %23'ü hata veriyor"},
		{Event{Entity: "svc:orders", Kind: "service", Service: "orders", Measure: MErr, Class: ClsError, Peak: 0.034}, "orders isteklerinin %3,4'ü hata veriyor"},
		{Event{Entity: "svc:orders", Kind: "service", Service: "orders", Measure: MP90, Class: ClsSlow, Base: 20, Peak: 800}, "orders yavaşladı"},
		{Event{Entity: "endpoint:orders|GET /pay", Kind: "endpoint", Service: "orders", Measure: MErr, Class: ClsError, Peak: 0.4}, "orders servisinde GET /pay isteklerinin %40'ı hata veriyor"},
		{Event{Entity: "queue:billing/invoice-events", Kind: "queue", Service: "billing", Measure: MLag, Class: ClsSlow, Observed: 41000}, "billing kuyruğa yetişemiyor"},
		{Event{Entity: "host:report-02", Kind: "host", Measure: MDisk, Class: ClsResource}, "report-02 sunucusunda disk dolmak üzere"},
		{Event{Entity: "ext:x", Kind: "ext", Measure: "ext:error_count", Class: ClsError, Observed: 90}, "x hata veriyor"},
		{Event{Entity: "svc:orders", Kind: "service", Service: "orders", Measure: "bilinmeyen_ad", Class: ClsResource}, "orders normalin dışında"},
	} {
		eq(t, x.want, sentence(&x.e), x.want)
	}
	eq(t, "geçmiş", PastTitle("orders isteklerinin %23'ü hata veriyor, 6 servis daha etkileniyor"), "orders isteklerinin %23'ü hata verdi, 6 servis daha etkilendi")
}

func TestStandardLibraryOnly(t *testing.T) {
	// Paket yalnız standart kütüphaneye bağlıdır (§4); ithal yolunda nokta olan
	// her paket dışarıdandır.
	for _, path := range imports(t) {
		if strings.Contains(path, ".") {
			t.Errorf("standart kütüphane dışı ithal: %s", path)
		}
	}
}
