package problemcore

import (
	"math"
	"slices"
	"strings"
)

// Kök neden kuralları (§3.3): sıralı, puan yok; ilk tek aday çıkaran kazanır.
const (
	KBottom   = "K-ALT"
	KDeep     = "K-DERİN"
	KShared   = "K-ORTAK"
	KResource = "K-KAYNAK"
	KDeploy   = "K-DEPLOY"
	KFirst    = "K-İLK"

	ConfStrong  = "strong"
	ConfWeak    = "weak"
	ConfUnclear = "unclear"
)

type rnode struct {
	id    string
	evs   []*Event
	start int64
	weak  bool // kendi olayı olmayan hedef: zayıf ortak hedef ya da tek çağıranın bağımlılığı
	out   map[string]bool
	in    map[string]bool // değer: kenar güçlü mü
	vert  map[string]bool // out içindeki dikey kenarlar
}

func (n *rnode) unavail() bool {
	return slices.ContainsFunc(n.evs, func(e *Event) bool { return e.Class == ClsUnavail })
}

func (n *rnode) dep() bool {
	return slices.ContainsFunc(n.evs, func(e *Event) bool { return isDep(e) && e.EndNs == 0 })
}

type graph struct {
	nodes map[string]*rnode
	ids   []string // sıralı
}

func (g *graph) add(id string, start int64) *rnode {
	n := g.nodes[id]
	if n == nil {
		n = &rnode{id: id, start: start, out: map[string]bool{}, in: map[string]bool{}, vert: map[string]bool{}}
		g.nodes[id] = n
	}
	n.start = min(n.start, start)
	return n
}

func (g *graph) edge(from, to *rnode, strong, vertical bool) {
	if from == to {
		return
	}
	from.out[to.id] = from.out[to.id] || strong
	to.in[from.id] = to.in[from.id] || strong
	if vertical {
		from.vert[to.id] = true
	}
}

// nodeKey — olayın kök adayı olarak temsil edildiği varlık: endpoint servisine,
// aynı servisin birden çok bozuk pod'u servisine yazılır.
func (v *view) nodeKey(e *Event, pods map[string]int) string {
	if e.Kind == "endpoint" || (e.Kind == "pod" && pods[v.caller(e)] > 1) {
		return v.caller(e)
	}
	return e.Entity
}

func (v *view) graph(evs []*Event) *graph {
	g := &graph{nodes: map[string]*rnode{}}
	pods := map[string]int{}
	seenPod := map[string]bool{}
	for _, e := range evs {
		if e.Kind == "pod" && isSymptom(e) && !seenPod[e.Entity] {
			seenPod[e.Entity] = true
			pods[v.caller(e)]++
		}
	}
	for _, e := range evs {
		if isSymptom(e) {
			n := g.add(v.nodeKey(e, pods), e.StartNs)
			n.evs = append(n.evs, e)
		}
	}
	// Belirtisi henüz görülmeyen ama kendi açan olayı olan hedef de düğümdür:
	// yoksa kök, onu çağıran varlık görünür.
	targets := map[string]bool{}
	for _, n := range g.nodes {
		for _, e := range n.evs {
			if isDep(e) && e.Target != "" && g.nodes[e.Target] == nil {
				targets[e.Target] = true
			}
		}
	}
	for _, e := range evs {
		if targets[e.Entity] && e.Class == ClsResource && opens(e) {
			n := g.add(e.Entity, e.StartNs)
			n.evs = append(n.evs, e)
		}
	}
	for id := range g.nodes {
		g.ids = append(g.ids, id)
	}
	slices.Sort(g.ids)
	real := g.ids
	// Olayı olmayan hedefler: zayıf ortak kök adayı ya da dış bağımlılık.
	for _, id := range real {
		for _, e := range g.nodes[id].evs {
			t := e.Target
			if !isDep(e) || t == "" || g.nodes[t] != nil && !g.nodes[t].weak || v.carried(g, t) {
				continue
			}
			if v.apart(g.nodes[id].evs, t, math.MaxInt64) {
				continue
			}
			if g.nodes[t] != nil || kindOf(t) == "ext" || v.sharedWeak(t) || v.soleDep(g.nodes[id].evs, t) {
				n := g.add(t, e.StartNs)
				n.weak = true
				g.edge(g.nodes[id], n, true, false)
			}
		}
	}
	for _, id := range real {
		n := g.nodes[id]
		v.edges(g, n)
	}
	g.ids = g.ids[:0:0]
	for id := range g.nodes {
		g.ids = append(g.ids, id)
	}
	slices.Sort(g.ids)
	return g
}

// carried — hedefin kendi olayı yok ama onu taşıyan iş yükü ya da host düğüm.
func (v *view) carried(g *graph, target string) bool {
	return slices.ContainsFunc(v.ancestors(target), func(a string) bool {
		n := g.nodes[a]
		return n != nil && kindIs(n, "workload", "host")
	})
}

func kindIs(n *rnode, kinds ...string) bool {
	return len(n.evs) > 0 && slices.Contains(kinds, n.evs[0].Kind)
}

func (v *view) edges(g *graph, n *rnode) {
	// Çağrı kenarları: bağımlılık hedefleri + topoloji.
	var to []string
	from := n.id
	if len(n.evs) > 0 {
		from = v.caller(n.evs[0])
	}
	for _, e := range n.evs {
		if isDep(e) && e.Target != "" {
			to = append(to, e.Target)
			for _, a := range v.ancestors(e.Target) {
				if m := g.nodes[a]; m != nil && kindIs(m, "workload", "host") {
					to = append(to, a)
				}
			}
		}
	}
	if !kindIs(n, "pod", "workload", "node", "host") {
		to = append(to, v.calleesOf(from)...)
	}
	for _, id := range to {
		m := g.nodes[id]
		if m == nil || m == n || m.weak || n.out[id] || v.apart(n.evs, id, m.start) {
			continue
		}
		if ok, strong := v.anyLink(n, m, v.callDir); ok {
			g.edge(n, m, strong, false)
		}
	}
	// Dikey kenarlar: servis → iş yükü, pod, node, host; tüketici → servis.
	up := func(id string) {
		m := g.nodes[id]
		if m == nil || m == n || m.weak || len(m.evs) == 0 || n.out[id] {
			return
		}
		if ok, _ := v.anyLink(n, m, v.vertical); ok {
			g.edge(n, m, true, true)
		}
	}
	for _, a := range v.ancestors(n.id) {
		up(a)
	}
	for _, e := range v.nodes {
		if inService(n.evs[0].Kind) {
			up(e.Entity)
		}
	}
	svc := n.evs[0]
	switch {
	case kindIs(n, "service", "endpoint"):
		for _, e := range v.svcs[svc.Service] {
			if (e.Kind == "pod" || e.Kind == "workload") && sameService(e, svc) {
				if m := g.nodes[e.Entity]; m != nil && m != n && isSymptom(e) {
					g.edge(n, m, true, true)
				}
			}
		}
	case kindIs(n, "queue"):
		if m := g.nodes[v.caller(svc)]; m != nil {
			g.edge(n, m, true, true)
		}
	case kindIs(n, "pod"):
		if m := g.nodes[v.caller(svc)]; m != nil && kindIs(m, "service", "endpoint") {
			g.edge(m, n, true, true)
		}
	}
}

func (v *view) anyLink(a, b *rnode, f func(a, b *Event) linkRes) (ok, strong bool) {
	for _, x := range a.evs {
		for _, y := range b.evs {
			if r := f(x, y); r.ok() {
				ok = true
				if r.strong {
					return true, true
				}
			}
		}
	}
	return ok, false
}

// sinks — çağrı yönünde kendinden öteye gitmeyen düğümler ve en uzun gelen yol
// uzunlukları. Döngü tek düğüm sayılır.
func (g *graph) sinks() (out []string, depth map[string]int) {
	comp := map[string]int{}
	var comps [][]string
	index, low := map[string]int{}, map[string]int{}
	var stack []string
	on := map[string]bool{}
	var visit func(id string)
	visit = func(id string) {
		index[id] = len(index) + 1
		low[id] = index[id]
		stack = append(stack, id)
		on[id] = true
		for _, to := range sortedKeys(g.nodes[id].out) {
			if index[to] == 0 {
				visit(to)
				low[id] = min(low[id], low[to])
			} else if on[to] {
				low[id] = min(low[id], index[to])
			}
		}
		if low[id] != index[id] {
			return
		}
		var c []string
		for {
			x := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			on[x] = false
			comp[x] = len(comps)
			c = append(c, x)
			if x == id {
				break
			}
		}
		comps = append(comps, c)
	}
	for _, id := range g.ids {
		if index[id] == 0 {
			visit(id)
		}
	}
	// Tarjan bileşenleri ters topolojik sırada verir: çağrılan önce gelir.
	d := make([]int, len(comps))
	depth = map[string]int{}
	for i := len(comps) - 1; i >= 0; i-- {
		sink := true
		for _, id := range comps[i] {
			depth[id] = d[i]
			for to := range g.nodes[id].out {
				if j := comp[to]; j != i {
					sink = false
					d[j] = max(d[j], d[i]+1)
				}
			}
		}
		if sink {
			out = append(out, comps[i]...)
		}
	}
	slices.Sort(out)
	return out, depth
}

func sortedKeys[T any](m map[string]T) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// RootCause — Problemin kök nedeni. Yalnız verilen olaylara bakar.
func RootCause(_ *Problem, evs []*Event, topo Topology) Root {
	r, _ := newView(newTopoCache(topo), DefaultConfig(), evs).root(evs)
	return r
}

// root — kök ve her düğümün köke çağrı uzaklığı.
func (v *view) root(evs []*Event) (Root, map[string]int) {
	g := v.graph(evs)
	if len(g.ids) == 0 {
		return plainRoot(evs), nil
	}
	pick, rule, votes := v.pick(g)
	if pick == "" {
		first := g.ids[0]
		for _, id := range g.ids {
			if g.nodes[id].start < g.nodes[first].start {
				first = id
			}
		}
		return Root{Entity: first, Rule: KFirst, Confidence: ConfUnclear,
			Reason: "Kesin değil; ilk bozulan " + shortName(first)}, nil
	}
	n := g.nodes[pick]
	reason := map[string]string{
		KBottom: shortName(pick) + " yanıt vermiyor, ötekiler ona bağlı",
		KDeep:   "Çağrı zincirinde en altta bozulan " + shortName(pick),
		KShared: "Bozulan servislerin ortak çağırdığı yer " + shortName(pick),
		KFirst:  shortName(pick) + " ötekilerden en az 5 dakika önce bozuldu",
	}[rule]
	if len(g.ids) == 1 && !n.weak {
		reason = "Yalnız " + shortName(pick) + " bozuk"
	}
	if n.weak && len(n.in) == 1 {
		switch kindOf(pick) {
		case "ext":
			reason = "Bozulan servisin çağırdığı dış adres " + shortName(pick)
		case "db":
			reason = "Bozulan servisin kullandığı veritabanı " + shortName(pick)
		case "queue":
			reason = "Bozulan servisin kullandığı kuyruk " + shortName(pick)
		}
	}

	if by := v.loadBringer(n, evs); by != "" {
		return Root{Entity: by, Rule: KDeep, Confidence: ConfWeak,
			Reason: shortName(by) + " çok daha fazla istek gönderdi, " + shortName(pick) + " kaldıramadı",
			Cause:  shortName(by) + " servisinden gelen istek arttı"}, g.hops(by)
	}
	cause := ""
	if !n.weak && len(n.evs) > 0 {
		if note, bad := v.resource(n, evs); note != "" {
			if bad {
				cause = note
				reason += "; nedeni " + note
				rule = KResource
				votes++
			} else {
				reason += "; " + note
			}
		}
		if note := v.deploy(n, evs); note != "" {
			reason += "; " + note
			cause = note
			rule = KDeploy
			votes++
		}
	}
	conf := ConfWeak
	if votes >= 2 && !n.weak && g.strongPath(n) && !unresolved(n) {
		conf = ConfStrong
	}
	return Root{Entity: pick, Rule: rule, Confidence: conf, Reason: reason, Cause: cause}, g.hops(pick)
}

// unresolved — düğümde varlığa çözülemeyen ya da kendi olayı olmayan hedef var.
func unresolved(n *rnode) bool {
	return slices.ContainsFunc(n.evs, func(e *Event) bool { return isDep(e) && (e.Target == "" || !n.out[e.Target]) })
}

func (g *graph) strongPath(n *rnode) bool {
	strong := 0
	for _, s := range n.in {
		if s {
			strong++
		}
	}
	return 2*strong >= len(n.in)
}

// hops — her düğümün verilen köke uzaklığı (ters yönde genişlik öncelikli).
func (g *graph) hops(root string) map[string]int {
	d := map[string]int{root: 0}
	queue := []string{root}
	for len(queue) > 0 {
		id := queue[0]
		queue = queue[1:]
		n := g.nodes[id]
		if n == nil {
			continue
		}
		for _, from := range sortedKeys(n.in) {
			if _, ok := d[from]; ok {
				continue
			}
			step := 1
			if g.nodes[from].vert[id] {
				step = 0
			}
			d[from] = d[id] + step
			queue = append(queue, from)
		}
	}
	return d
}

// pick — K-ALT, K-DERİN, K-ORTAK, K-İLK. votes: aynı adayı gösteren kural sayısı.
func (v *view) pick(g *graph) (id, rule string, votes int) {
	bottom := v.bottom(g)
	sinks, depth := g.sinks()
	deepest := 0
	for _, s := range sinks {
		deepest = max(deepest, depth[s])
	}
	var deep []string
	for _, s := range sinks {
		if depth[s] == deepest {
			deep = append(deep, s)
		}
	}
	lead, best, tie := "", 0, false
	for _, s := range deep {
		switch in := g.callers(s); {
		case in > best:
			lead, best, tie = s, in, false
		case in == best:
			tie = true
		}
	}
	if tie || best < 1 {
		lead = ""
	}
	first := g.first()

	switch {
	case bottom != "":
		id, rule = bottom, KBottom
	case len(deep) == 1:
		id, rule = deep[0], KDeep
	case lead != "":
		id, rule = lead, KShared
	case first != "" && slices.Contains(sinks, first):
		id, rule = first, KFirst
	default:
		return "", "", 0
	}
	if bottom == id {
		votes++
	}
	if len(sinks) == 1 && sinks[0] == id {
		votes++
	}
	// Tek adayda da ortaklık ikinci dayanaktır: en az iki çağıran gösteriyorsa.
	if lead == id && best >= 2 {
		votes++
	}
	if first == id {
		votes++
	}
	return id, rule, votes
}

func (g *graph) callers(id string) int {
	n := 0
	for from := range g.nodes[id].in {
		if !g.nodes[from].vert[id] {
			n++
		}
	}
	return n
}

// first — başlangıcı bütün ötekilerden en az 5 dk önce olan düğüm; tek düğümde
// kendisi.
func (g *graph) first() string {
	a := g.ids[0]
	for _, id := range g.ids {
		if g.nodes[id].start < g.nodes[a].start {
			a = id
		}
	}
	for _, id := range g.ids {
		if id != a && g.nodes[id].start-g.nodes[a].start < linkSlackNs {
			return ""
		}
	}
	return a
}

// bottom — K-ALT: erişilemezlik taşıyan, altında başka erişilemez varlık
// olmayan tek düğüm. Üstündeki servis güçlü bağla daha derin bir bozuk
// varlığı çağırıyorsa erişilemezlik sonuçtur, aday sayılmaz.
func (v *view) bottom(g *graph) string {
	var cand []string
	for _, id := range g.ids {
		n := g.nodes[id]
		if !n.unavail() {
			continue
		}
		below, deeper, late := false, false, false
		for to := range n.vert {
			below = below || g.nodes[to].unavail()
		}
		holders := []*rnode{n}
		for from := range n.in {
			if g.nodes[from].vert[id] {
				holders = append(holders, g.nodes[from])
			}
		}
		for _, h := range holders {
			for to, strong := range h.out {
				deeper = deeper || (strong && to != id && !h.vert[to])
			}
		}
		for _, o := range g.ids {
			late = late || (o != id && n.start > g.nodes[o].start+linkSlackNs)
		}
		if !below && !deeper && !late {
			cand = append(cand, id)
		}
	}
	if len(cand) == 1 {
		return cand[0]
	}
	return ""
}

func (v *view) related(n *rnode, e *Event) bool {
	return slices.ContainsFunc(n.evs, func(x *Event) bool {
		if e.Class == ClsInfo {
			return v.linkInfo(e, x).ok()
		}
		return x.Entity == e.Entity || sameService(x, e) || (!v.missing() && v.vertical(x, e).ok())
	})
}

// resource — K-KAYNAK. bad = kaynak olayı neden; değilse not "sonuç" der.
func (v *view) resource(n *rnode, evs []*Event) (note string, bad bool) {
	var best *Event
	for _, e := range evs {
		if e.Class != ClsResource || e.Chronic || !v.related(n, e) {
			continue
		}
		if e.StartNs < n.start-infoBeforeNs || e.StartNs >= n.start+minuteNs {
			continue
		}
		if best == nil || e.StartNs < best.StartNs || (e.StartNs == best.StartNs && e.ID < best.ID) {
			best = e
		}
	}
	switch {
	case best == nil:
		return "", false
	case n.dep():
		return measureName(best.Measure) + " bunun sonucu", false
	}
	return measureName(best.Measure), true
}

// deploy — K-DEPLOY: başlangıçtan önceki 30 dk'da deploy ve ölçülen gerileme.
func (v *view) deploy(n *rnode, evs []*Event) string {
	if n.dep() {
		return ""
	}
	var best *Event
	for _, e := range evs {
		if e.Class != ClsInfo || !isDeploy(e) || !v.related(n, e) {
			continue
		}
		if e.StartNs < n.start-infoBeforeNs || (e.StartNs > n.start && e.Measure != MRolloutStuck) {
			continue
		}
		if best == nil || e.StartNs > best.StartNs || (e.StartNs == best.StartNs && e.ID < best.ID) {
			best = e
		}
	}
	if best == nil {
		return ""
	}
	return "yeni sürüm kurulduktan sonra başladı"
}

// loadBringer — kaynak darlığı + yük artışında neden, yükü getiren çağırandır.
func (v *view) loadBringer(n *rnode, evs []*Event) string {
	var rise, short bool
	by := map[string]bool{}
	for _, e := range evs {
		if isLoadRise(e) && e.EndNs == 0 {
			if v.related(n, e) {
				rise = true
			} else if c := v.caller(e); slices.Contains(v.calleesOf(c), n.id) {
				by[c] = true
			}
		}
		short = short || (e.Class == ClsResource && !e.Chronic && v.related(n, e))
	}
	if !rise || !short || len(by) != 1 {
		return ""
	}
	return sortedKeys(by)[0]
}

// plainRoot — belirti olayı olmayan Problem: kaynak ya da izleme olayının
// varlığı. Özel olay kök neden analizi almaz.
func plainRoot(evs []*Event) Root {
	var best *Event
	for _, e := range evs {
		if !opens(e) || e.Class == ClsCustom {
			continue
		}
		if best == nil || e.Class < best.Class || (e.Class == best.Class && e.StartNs < best.StartNs) ||
			(e.Class == best.Class && e.StartNs == best.StartNs && e.ID < best.ID) {
			best = e
		}
	}
	if best == nil {
		return Root{}
	}
	name := best.Entity
	if i := strings.IndexByte(name, ':'); i >= 0 {
		name = shortName(name)
	}
	return Root{Entity: best.Entity, Rule: KBottom, Confidence: ConfWeak, Reason: measureName(best.Measure) + ": " + name}
}
