package sim

import (
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/cilcenk/coremetry/internal/problemcore"
)

const (
	clusterA = "cluster-a"
	clusterB = "cluster-b"
)

// Varsayılan başlangıç: pazartesi 10:00, tatil değil, mesai düzlüğü.
var defaultStart = time.Date(2026, 11, 2, 10, 0, 0, 0, simZone)

// bld — dünya kurucusu. Arıza dakikaları senaryo saatiyle verilir; kayma
// yalnız burada, bozulma ve olgulara eklenir.
type bld struct {
	w    *World
	off  float64
	next uint64
}

// Build — senaryonun dünyası. Saf: aynı senaryo ve kayma aynı dünyayı verir.
// Katalogda olmayan (ID, Variant) programlama hatasıdır, panikler.
func Build(sc Scenario, offsetSec int) *World {
	fn := builderOf(sc.ID, sc.Variant)
	if fn == nil {
		panic(fmt.Sprintf("sim: bilinmeyen senaryo %d%s", sc.ID, sc.Variant))
	}
	b := &bld{
		off: float64(offsetSec) / 60,
		w: &World{
			sc: sc, seed: uint64(sc.Seed),
			nodes:   map[string]*node{},
			history: map[string][]problemcore.Episode{},
			topo: &topology{
				callees: map[string][]string{}, callers: map[string]int{}, parents: map[string][]string{},
				measured: map[pair]*flow{}, share: map[pair][2]int{},
			},
		},
	}
	b.startAt(defaultStart)
	fn(b)
	b.finish()
	return b.w
}

func (b *bld) startAt(t time.Time) {
	b.w.start = t
	_, zone := t.Zone()
	b.w.local = (t.Unix() + int64(zone)) / 60
}

func (b *bld) finish() {
	w := b.w
	w.holidays = map[int64]bool{}
	first, last := w.local/1440-1, (w.local+int64(w.sc.Minutes))/1440+1
	for d := first; d <= last; d++ {
		if isHoliday(d) {
			w.holidays[d] = true
		}
	}
	for _, c := range w.topo.callees {
		slices.Sort(c)
		for _, t := range c {
			w.topo.callers[t]++
		}
	}
	for _, e := range w.order {
		n := w.nodes[e.ID]
		slices.Sort(n.edgeTo)
		if n.flow != nil {
			n.flow.prepare()
		}
		for _, f := range n.edges {
			f.prepare()
		}
	}
	slices.SortStableFunc(w.facts, func(x, y Fact) int { return x.Minute - y.Minute })
	slices.SortStableFunc(w.incidents, func(x, y Incident) int {
		switch {
		case x.Start < y.Start:
			return -1
		case x.Start > y.Start:
			return 1
		}
		return 0
	})
}

// ---- varlıklar

func (b *bld) add(e Entity, source string) *node {
	if b.w.nodes[e.ID] != nil {
		panic("sim: varlık iki kez kuruldu: " + e.ID)
	}
	n := &node{ent: e, source: source, edges: map[string]*flow{}}
	b.w.nodes[e.ID] = n
	b.w.order = append(b.w.order, e)
	return n
}

func (b *bld) flow(rate, errBase, med, sigma float64) *flow {
	b.next++
	return &flow{idx: b.next, rate: rate, errBase: errBase, med: med, sigma: sigma, hasErr: true, hasLat: true}
}

// svc — servis girişi: yük (istek/dk), taban hata oranı, medyan (ms).
func (b *bld) svc(name string, rate, errBase, med float64) *flow {
	return b.svcIn(clusterA, "svc:"+name, name, "", rate, errBase, med)
}

func (b *bld) svcIn(cluster, id, name, profile string, rate, errBase, med float64) *flow {
	n := b.add(Entity{ID: id, Kind: "service", Cluster: cluster, Service: name, Profile: profile}, SourceVM)
	n.flow = b.flow(rate, errBase, med, 0.5)
	return n.flow
}

func (b *bld) endpoint(svc, route string, rate, errBase, med, sigma float64) *flow {
	n := b.add(Entity{ID: "endpoint:" + svc + route, Kind: "endpoint", Cluster: clusterA, Service: svc}, SourceVM)
	n.flow = b.flow(rate, errBase, med, sigma)
	return n.flow
}

func (b *bld) plain(id, kind, cluster, service, source string) { // serisi olmayan varlık
	b.add(Entity{ID: id, Kind: kind, Cluster: cluster, Service: service}, source)
}

func (b *bld) db(name string) string {
	b.plain("db:"+name, "db", "", "", SourceVM)
	return "db:" + name
}

func (b *bld) queue(consumer, topic string, base float64, rates bool, knots ...knot) *queueSpec {
	id := "queue:" + consumer + "/" + topic
	n := b.add(Entity{ID: id, Kind: "queue", Cluster: clusterA, Service: consumer}, SourceVM)
	b.next++
	for i := range knots {
		knots[i].at += b.off
	}
	n.queue = &queueSpec{flow: b.next, base: base, produce: 2000, rates: rates, knots: knots}
	if svc := "svc:" + consumer; b.w.nodes[svc] != nil {
		b.link(svc, id)
	}
	return n.queue
}

// link — çağrı kenarı, serisiz (bağımlılık durumu "bilinmiyor").
func (b *bld) link(from, to string) {
	b.w.topo.callees[from] = append(b.w.topo.callees[from], to)
}

// dep — ölçülen çağrı kenarı; p95 ms.
func (b *bld) dep(from, to string, rate, errBase, p95 float64) *flow {
	const sigma = 0.5
	b.link(from, to)
	f := b.flow(rate, errBase, p95/math.Exp(1.6449*sigma), sigma)
	n := b.w.nodes[from]
	n.edges[to] = f
	n.edgeTo = append(n.edgeTo, to)
	b.w.topo.measured[pair{from, to}] = f
	return f
}

// workload — servisin iş yükü ve node başına pod sayısı.
func (b *bld) workload(cluster, svc string, podsOn map[string]int) string {
	id := "workload:" + cluster + "/" + svc
	b.plain(id, "workload", cluster, svc, SourceThanos)
	t := b.w.topo
	t.parents["svc:"+svc] = append(t.parents["svc:"+svc], id)
	nodes, total := make([]string, 0, len(podsOn)), 0
	for n, c := range podsOn {
		nodes = append(nodes, n)
		total += c
	}
	slices.Sort(nodes)
	t.parents[id] = nodes
	for _, n := range nodes {
		t.share[pair{"svc:" + svc, n}] = [2]int{podsOn[n], total}
	}
	return id
}

func (b *bld) node(name string) string {
	id := "node:" + clusterA + "/" + name
	b.plain(id, "node", clusterA, "", SourceThanos)
	return id
}

// ---- bozulmalar

func (b *bld) fx(f *flow, k fxKind, from, dur, val, share float64) {
	f.fx = append(f.fx, effect{from + b.off, from + b.off + dur, k, val, share})
}

func (b *bld) fail(f *flow, from, dur, rate float64) { b.fx(f, fxErr, from, dur, rate, 1) }
func (b *bld) slow(f *flow, from, dur, mult float64) { b.fx(f, fxSlow, from, dur, mult, 1) }
func (b *bld) load(f *flow, from, dur, mult float64) { b.fx(f, fxLoad, from, dur, mult, 1) }

func (b *bld) incident(root string, from, dur float64) {
	b.w.incidents = append(b.w.incidents, Incident{
		Root: root, Start: from + b.off, End: from + b.off + dur, DetectFrom: from + b.off,
	})
}

func (b *bld) fact(kind, entity, detail string, from, dur float64) {
	lo, hi := math.Floor(from+b.off), math.Ceil(from+b.off+dur)
	b.w.facts = append(b.w.facts, Fact{Minute: int(lo), DurMin: int(hi - lo), Kind: kind, Entity: entity, Detail: detail})
}

func (b *bld) cut(source, cluster string, from, dur float64, known bool) {
	b.w.cuts = append(b.w.cuts, cut{source, cluster, from + b.off, from + b.off + dur, known})
}
