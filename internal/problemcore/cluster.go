package problemcore

import (
	"cmp"
	"math"
	"slices"
	"strings"
)

// ── 2 BAĞ + 3 KÜME ──

// hit — bir olayın bir Probleme bağları.
type hit struct {
	pid    string
	strong bool
	callee bool // olayın çağırdığı tarafta
	start  int64
	recs   []*evRec
	links  []linkRes
}

// linkAll — bağı aranacak olaylar: önce hedeflerin ortak olayı, sonra
// bağımlılık olayları (hedef belli olduğu için küme doğrudan kurulur).
func (s *stepper) linkAll() {
	var fresh []*evRec
	for _, id := range sortedKeys(s.st.Evs) {
		if r := s.st.Evs[id]; r.Fresh && s.activeRec(r) {
			fresh = append(fresh, r)
		}
	}
	if len(fresh) == 0 {
		return
	}
	s.view = newView(s.tc, s.cfg, s.activeEvents())
	order := func(r *evRec) int {
		switch {
		case r.Syn:
			return 0
		case isDep(&r.Event):
			return 1
		case opens(&r.Event):
			return 2
		case r.Class != ClsInfo:
			return 3
		}
		return 4
	}
	slices.SortStableFunc(fresh, func(a, b *evRec) int {
		return cmp.Or(cmp.Compare(order(a), order(b)), byStart(&a.Event, &b.Event))
	})
	s.reverse(fresh)
	for _, r := range fresh {
		s.place(r)
		// Kesilmiş topolojide bağ kurulmadı: sonraki tikte yeniden aranır.
		r.Fresh = s.tc.missing()
	}
}

// reverse — yeni olayların varlıkları için ters kenarlar: kim çağırıyor, dikeyde
// üstünde kim var. Yalnız etkin varlıklar taranır.
func (s *stepper) reverse(fresh []*evRec) {
	want := map[string]bool{}
	for _, r := range fresh {
		want[r.Entity] = true
		want[s.view.caller(&r.Event)] = true
	}
	s.callersOf, s.above = map[string][]string{}, map[string][]string{}
	if s.tc.missing() {
		return
	}
	note := func(id string) {
		for _, a := range s.tc.ancestors(id) {
			if want[a] {
				s.above[a] = append(s.above[a], id)
			}
		}
	}
	callers := map[string]bool{}
	for _, id := range sortedKeys(s.view.ents) {
		note(id)
		for _, e := range s.view.ents[id] {
			callers[s.view.caller(e)] = true
		}
	}
	for _, id := range sortedKeys(s.view.target) {
		if len(s.view.ents[id]) == 0 {
			note(id)
		}
	}
	for _, id := range sortedKeys(callers) {
		for _, c := range s.tc.calleesOf(id) {
			if want[c] {
				s.callersOf[c] = append(s.callersOf[c], id)
			}
		}
	}
}

// candidates — bağ aranacak olaylar: aynı varlık, dikey komşu, çağrı komşusu.
// Komşu varlık tavanı MaxNeighbors; bağımlılık hedefinin çağıranları tavana
// girmez (ortak bağımlılıkta çağıran sayısı üst sınır değildir).
func (s *stepper) candidates(r *evRec) []*evRec {
	v, e := s.view, &r.Event
	seen := map[string]bool{r.ID: true}
	var out []*evRec
	take := func(evs []*Event) {
		for _, x := range evs {
			if !seen[x.ID] {
				seen[x.ID] = true
				if o := s.st.Evs[x.ID]; o != nil && s.activeRec(o) {
					out = append(out, o)
				}
			}
		}
	}
	take(v.ents[e.Entity])
	if e.Service != "" && inService(e.Kind) {
		take(v.svcs[e.Service])
	}
	if s.tc.missing() || e.Class == ClsMonitor || e.Class == ClsCustom {
		return out
	}
	me := v.caller(e)
	take(v.target[e.Entity])
	take(v.target[me])

	var ids []string
	if isDep(e) && e.Target != "" {
		ids = append(ids, e.Target)
		ids = append(ids, s.tc.ancestors(e.Target)...)
	}
	ids = append(ids, s.tc.ancestors(e.Entity)...)
	ids = append(ids, s.tc.ancestors(me)...)
	for _, a := range s.above[e.Entity] {
		take(v.target[a])
		ids = append(ids, a)
	}
	if e.Kind == "pod" || e.Kind == "service" {
		for _, p := range s.tc.topo.Parents(e.Entity) {
			if kindOf(p) != "node" && kindOf(p) != "host" {
				ids = append(ids, s.above[p]...)
			}
		}
	}
	ids = append(ids, s.tc.calleesOf(me)...)
	ids = append(ids, s.callersOf[me]...)
	near := map[string]bool{e.Entity: true}
	for _, id := range ids {
		if near[id] || len(v.ents[id]) == 0 {
			continue
		}
		if len(near) > s.cfg.MaxNeighbors {
			s.st.Drops["neighbor"]++
			continue
		}
		near[id] = true
		take(v.ents[id])
	}
	if inService(e.Kind) {
		take(v.nodes)
	}
	if e.Kind == "node" { // yerleşimi yalnız PodShare bilen servisler
		for _, id := range sortedKeys(v.ents) {
			if x := v.ents[id][0]; inService(x.Kind) {
				if _, on, _ := v.share(v.caller(x), e.Entity); on {
					take(v.ents[id])
				}
			}
		}
	}
	if isDep(e) {
		same := v.target[e.Target]
		if e.Target == "" {
			same = v.raw[e.TargetRaw]
		}
		if len(same) > s.cfg.MaxNeighbors {
			same = same[:s.cfg.MaxNeighbors]
		}
		take(same)
	}
	return out
}

// hits — olayın bağlandığı Problemler (tercih sırasıyla) ve sahipsiz olaylar.
func (s *stepper) hits(r *evRec) (hits []*hit, loose []*evRec) {
	by := map[string]*hit{}
	for _, o := range s.candidates(r) {
		l := s.view.link(&r.Event, &o.Event)
		if !l.ok() {
			continue
		}
		if o.Owner == "" {
			loose = append(loose, o)
			continue
		}
		h := by[o.Owner]
		if h == nil {
			h = &hit{pid: o.Owner, start: s.st.Probs[o.Owner].StartNs}
			by[o.Owner] = h
			hits = append(hits, h)
		}
		if l.strong && !h.strong {
			h.strong, h.callee = true, false
		}
		h.callee = h.callee || (l.strong == h.strong && l.dir > 0)
		h.recs, h.links = append(h.recs, o), append(h.links, l)
	}
	slices.SortFunc(hits, func(a, b *hit) int {
		return cmp.Or(boolCmp(a.strong, b.strong), boolCmp(a.callee, b.callee), cmp.Compare(a.start, b.start), strings.Compare(a.pid, b.pid))
	})
	return hits, loose
}

func (s *stepper) rootOf(p *probRec) rootInfo {
	i, ok := s.roots[p.ID]
	if !ok {
		evs := s.st.members(p)
		// Ortak hedef yalnız bu Problemin olaylarından görünmeyebilir (çağıranlar
		// henüz ayrı Problemlerde): zayıf kademe bütün olaylardan sorulur.
		v := newView(s.tc, s.cfg, evs)
		i.root, i.dist = v.root(evs)
		if n := s.commonTarget(evs, i.root.Entity); n != "" {
			i.root = Root{Entity: n, Rule: KDeep, Confidence: ConfWeak}
			i.dist = map[string]int{n: 0}
			for _, e := range evs {
				i.dist[v.caller(e)] = 1
			}
		}
		s.roots[p.ID] = i
	}
	return i
}

// commonTarget — kök görünen varlığın, başka çağıranlarla paylaştığı tek hedef.
func (s *stepper) commonTarget(evs []*Event, root string) string {
	found := ""
	for _, e := range evs {
		if e.Entity == root && isDep(e) && e.EndNs == 0 && e.Target != "" && len(s.view.ents[e.Target]) == 0 && s.view.sharedWeak(e.Target) {
			if found != "" && found != e.Target {
				return ""
			}
			found = e.Target
		}
	}
	return found
}

// place — olayı bir Probleme yerleştirir ya da yenisini açar.
func (s *stepper) place(r *evRec) {
	e := &r.Event
	hits, loose := s.hits(r)
	if e.Class == ClsInfo {
		s.placeInfo(r, hits)
		return
	}
	if p := s.st.Probs[r.Owner]; r.Owner != "" && p != nil { // yeniden bağlanan üye
		s.adopt(p, r, loose)
		s.mergeAll(r, hits, p)
		return
	}
	if !opens(e) {
		if len(hits) > 0 {
			s.join(r, hits[0], loose)
		}
		return
	}
	var ok []*hit
	var related []string
	var bridge []*hit
	for _, h := range hits {
		p := s.st.Probs[h.pid]
		switch {
		case s.aged(p, e):
			related = append(related, h.pid)
		case s.isBridge(p, h, e) || s.rival(p, r):
			related = append(related, h.pid)
			bridge = append(bridge, h)
		case s.tooFar(p, h):
			related = append(related, h.pid)
			s.st.Drops["hop"]++
		default:
			ok = append(ok, h)
		}
	}
	var p *probRec
	if len(ok) == 0 {
		if p = s.newProblem(r); p == nil {
			return
		}
		s.adopt(p, r, loose)
	} else {
		p = s.join(r, ok[0], loose)
		s.mergeAll(r, ok, p)
		p = s.st.Probs[r.Owner]
	}
	for _, id := range related {
		if q := s.st.Probs[id]; q != nil && q.active() && q != p {
			insert(&q.Related, p.ID)
			insert(&p.Related, q.ID)
		}
	}
	for _, h := range bridge {
		s.takeDeps(p, h, e)
	}
}

// aged — yaş istisnası: 90 dk'dan yaşlı Problem yeni açan olayı ancak aynı
// varlıkta ve o varlığın üye sınıflarından biriyse emer.
func (s *stepper) aged(p *probRec, e *Event) bool {
	if e.StartNs-p.StartNs <= int64(s.cfg.AbsorbMin)*minuteNs {
		return false
	}
	for _, m := range p.Members {
		if r := s.st.Evs[m]; r != nil && r.Entity == e.Entity && r.Class == e.Class && opens(&r.Event) {
			return false
		}
	}
	return true
}

// isBridge — olay bu Probleme yalnız "üyenin çağırdığı" olarak bağlı ve o üye
// kökün üstündeki bir çağıran: kök olayı çağırmıyorsa iki ayrı arızadır,
// ortak çağıran köprü olmaz (§3.1 adım 3). Kökün kendisi çağırıyor ama ondan
// çok önce ayrıca bozulmuşsa da öyle.
func (s *stepper) isBridge(p *probRec, h *hit, e *Event) bool {
	for _, l := range h.links {
		if l.rule != RuleCall || l.dir > 0 {
			return false
		}
	}
	i := s.rootOf(p)
	if i.root.Entity == "" || i.root.Confidence == ConfUnclear || s.sameNode(i.root.Entity, e) {
		return false
	}
	if !slices.ContainsFunc(h.recs, func(o *evRec) bool { return s.sameNode(i.root.Entity, &o.Event) }) {
		return true
	}
	// Kök olayı çağırıyor; kökün kendi belirtisi çok daha eskiyse yine iki arızadır.
	var own []*Event
	for _, m := range s.st.members(p) {
		if s.sameNode(i.root.Entity, m) {
			own = append(own, m)
		}
	}
	return s.view.apart(own, e.Entity, e.StartNs) || s.view.apart(own, s.view.caller(e), e.StartNs)
}

func (s *stepper) sameNode(root string, e *Event) bool {
	return e.Entity == root || s.view.caller(e) == root || slices.Contains(s.tc.ancestors(s.view.caller(e)), root)
}

// tooFar — olay yalnız çağıran olarak, zayıf bağla bağlı ve kökten 3 adımdan
// uzakta. Güçlü bağda her halka ölçülmüştür; zincir uzunluğu arızayı bölmez.
func (s *stepper) tooFar(p *probRec, h *hit) bool {
	if h.strong {
		return false
	}
	for _, l := range h.links {
		if l.rule != RuleCall || l.dir < 0 {
			return false
		}
	}
	i := s.rootOf(p)
	for _, o := range h.recs {
		if d, ok := s.distance(i, &o.Event); !ok || d < maxHops {
			return false
		}
	}
	return true
}

func (s *stepper) distance(i rootInfo, e *Event) (int, bool) {
	if d, ok := i.dist[e.Entity]; ok {
		return d, true
	}
	d, ok := i.dist[s.view.caller(e)]
	return d, ok
}

func (s *stepper) newProblem(r *evRec) *probRec {
	active := 0
	for _, p := range s.st.Probs {
		if p.active() {
			active++
		}
	}
	if active >= s.cfg.MaxProblems {
		s.st.Drops["problem"]++
		return nil // açık kalırsa sonraki tikte yeniden denenir
	}
	id := ProblemID(&r.Event)
	for s.st.Probs[id] != nil {
		id += "+"
	}
	src := r.Src
	if src == "" {
		src = r.ID
	}
	p := &probRec{Problem: Problem{ID: id, Status: "analysis", StartNs: r.StartNs}, Seed: r.ID, SeedSrc: src,
		SeedKey: eventKey(&r.Event), CreatedNs: s.now}
	s.st.Probs[id] = p
	s.attach(p, r, true)
	return p
}

func (s *stepper) attach(p *probRec, r *evRec, strong bool) {
	if r.Owner != p.ID {
		r.Owner = p.ID
		p.Members = append(p.Members, r.ID)
	}
	r.Strong = r.Strong || strong
	p.Dirty = true
	delete(s.roots, p.ID)
	if opens(&r.Event) {
		p.StartNs = min(p.StartNs, r.StartNs)
	}
}

func (s *stepper) join(r *evRec, h *hit, loose []*evRec) *probRec {
	p := s.st.Probs[h.pid]
	i, known := s.roots[p.ID]
	s.attach(p, r, h.strong)
	// Yalnız çağıran olarak katılan olay kökü değiştirmez; büyük ortak arızada
	// kök her üyede yeniden hesaplanmaz.
	if known && i.dist != nil {
		near := math.MaxInt
		for k, l := range h.links {
			if l.rule != RuleCall || l.dir < 0 {
				near = -1
				break
			}
			if d, ok := s.distance(i, &h.recs[k].Event); ok {
				near = min(near, d+1)
			}
		}
		if near > 0 && near != math.MaxInt {
			me := s.view.caller(&r.Event)
			if d, ok := i.dist[me]; !ok || d > near {
				i.dist[me] = near
			}
			s.roots[p.ID] = i
		}
	}
	for k, o := range h.recs {
		if h.links[k].strong {
			o.Strong = true
		}
	}
	s.adopt(p, r, loose)
	return p
}

// adopt — r'ye bağlı sahipsiz kanıtlar da Probleme girer. Açan olay sırası
// gelince kendi bağlarıyla yerleşir (köprü ve yaş kuralları ona da uygulanır).
func (s *stepper) adopt(p *probRec, r *evRec, loose []*evRec) {
	for _, o := range loose {
		if o.Owner == "" && !opens(&o.Event) {
			s.evidence(p, o, s.view.link(&r.Event, &o.Event).strong)
		}
	}
}

// takeDeps — ayrı Problemi olan hedefin bağımlılık olayları o Probleme geçer.
// Yalnız bu hedefi yüzünden bozuk olan çağıran bütün olaylarıyla gider; ortak
// çağıran eskisinde üye kalır, yenisinde de üye görünür.
func (s *stepper) takeDeps(p *probRec, h *hit, e *Event) {
	q := s.st.Probs[h.pid]
	if q == nil || !q.active() {
		return
	}
	move := map[string]bool{}
	for _, o := range h.recs {
		if !isDep(&o.Event) || o.Owner != q.ID || !s.view.matches(o.Target, e) {
			continue
		}
		move[o.ID] = true
		mine := s.sameCaller(q, &o.Event)
		if slices.ContainsFunc(mine, func(x *evRec) bool { return isDep(&x.Event) && !s.view.matches(x.Target, e) }) {
			insert(&q.Affected, o.Entity)
			continue
		}
		if s.hasOther(q, mine, move) {
			for _, x := range mine {
				move[x.ID] = true
			}
		} else {
			insert(&q.Affected, o.Entity)
		}
	}
	if !s.hasOther(q, nil, move) { // Problem üyesiz kalmaz
		delete(move, q.Seed)
	}
	for _, id := range sortedKeys(move) {
		o := s.st.Evs[id]
		q.Members = slices.DeleteFunc(q.Members, func(m string) bool { return m == id })
		o.Owner = ""
		s.attach(p, o, true)
	}
	if move[q.Seed] { // kimlik değişmez; dizin kalan ilk açan olayı gösterir
		for _, m := range s.st.members(q) {
			if r := s.st.Evs[m.ID]; opens(m) && r.Src != "" {
				q.Seed, q.SeedSrc = r.ID, r.Src
				break
			}
		}
	}
	q.Dirty = true
	delete(s.roots, q.ID)
}

// sameCaller — q'nun, e ile aynı çağırana ait üyeleri.
func (s *stepper) sameCaller(q *probRec, e *Event) []*evRec {
	var out []*evRec
	for _, m := range q.Members {
		if r := s.st.Evs[m]; r != nil && !r.Syn && (r.Entity == e.Entity || sameService(&r.Event, e)) {
			out = append(out, r)
		}
	}
	return out
}

// hasOther — moving ve gone çıkınca q'da açık bir açan olay kalıyor mu.
func (s *stepper) hasOther(q *probRec, moving []*evRec, gone map[string]bool) bool {
	return slices.ContainsFunc(q.Members, func(m string) bool {
		r := s.st.Evs[m]
		return r != nil && r.EndNs == 0 && opens(&r.Event) && !gone[m] && !slices.Contains(moving, r)
	})
}

// anchor — olay, çağıranlarının bağımlılık olaylarıyla gösterdiği ve kendisi
// kimseyi suçlamayan bir hedefin olayı: kendi başına bir arızanın dibi.
func (s *stepper) anchor(r *evRec) bool {
	if r.Syn {
		return true
	}
	if !opens(&r.Event) || !isSymptom(&r.Event) || isDep(&r.Event) || slices.ContainsFunc(s.view.ents[r.Entity], isDep) {
		return false
	}
	callers := map[string]bool{}
	for _, d := range s.view.target[r.Entity] {
		callers[s.view.caller(d)] = true
	}
	return len(callers) >= 2
}

// rival — p'de, x'ten ayrı bir arızanın dibi var: ikisi arasında çağrı yolu ve
// ikisinin de altında bozuk ortak bir host ya da node yok. Ortak çağıran iki dibi
// tek arıza yapmaz.
func (s *stepper) rival(p *probRec, x *evRec) bool {
	if x.EndNs != 0 || !s.anchor(x) {
		return false
	}
	return slices.ContainsFunc(p.Members, func(m string) bool {
		o := s.st.Evs[m]
		return o != nil && o.EndNs == 0 && o.Entity != x.Entity && !sameService(&o.Event, &x.Event) && s.anchor(o) &&
			!s.path(o.Entity, x.Entity) && !s.path(x.Entity, o.Entity) && !s.sharedBase(o.Entity, x.Entity)
	})
}

// path — topolojide from'dan to'ya en çok 3 çağrı adımı; olay aranmaz.
func (s *stepper) path(from, to string) bool {
	seen, level := map[string]bool{from: true}, []string{from}
	for hop := 0; hop < maxHops && len(level) > 0; hop++ {
		var next []string
		for _, u := range level {
			for _, w := range append(slices.Clone(s.tc.calleesOf(u)), s.tc.ancestors(u)...) {
				if w == to {
					return true
				}
				if !seen[w] {
					seen[w] = true
					next = append(next, w)
				}
			}
		}
		level = next
	}
	return false
}

func (s *stepper) sharedBase(a, b string) bool {
	return slices.ContainsFunc(s.tc.ancestors(a), func(x string) bool {
		return len(s.view.ents[x]) > 0 && slices.Contains(s.tc.ancestors(b), x)
	})
}

// ── Birleşme ──

// mergeAll — r'nin bağlandığı Problemler çift çift denenir; birleşmeyenler
// "ilgili" olur ve r'nin varlığı ötekinde yalnız "etkilenen" görünür.
func (s *stepper) mergeAll(r *evRec, hits []*hit, home *probRec) {
	ids := []string{home.ID}
	strong := map[string]bool{home.ID: true}
	for _, h := range hits {
		if h.pid == home.ID {
			strong[h.pid] = h.strong
			continue
		}
		ids = append(ids, h.pid)
		strong[h.pid] = h.strong
	}
	for i := 0; i < len(ids); i++ {
		for j := i + 1; j < len(ids); j++ {
			p, q := s.st.Probs[ids[i]], s.st.Probs[ids[j]]
			if p == nil || q == nil || !p.active() || !q.active() || p == q {
				continue
			}
			if s.mergeable(p, q, strong[p.ID] && strong[q.ID]) {
				keep := s.merge(p, q)
				strong[keep.ID] = strong[p.ID] && strong[q.ID]
				i = -1 // baştan: kalanın kökü değişti
				break
			}
		}
	}
	p := s.st.Probs[r.Owner]
	for _, id := range ids {
		q := s.st.Probs[id]
		if q == nil || q == p || !q.active() {
			continue
		}
		insert(&q.Related, p.ID)
		insert(&p.Related, q.ID)
		// Bağımlılık olayı hedefinin Problemine gittiyse çağıran burada da
		// etkilenendir (takeDeps ile aynı sonuç, geliş sırasından bağımsız).
		if isDep(&r.Event) || !slices.ContainsFunc(q.Members, func(m string) bool { x := s.st.Evs[m]; return x != nil && x.Entity == r.Entity }) {
			insert(&q.Affected, r.Entity)
		}
	}
}

// mergeable — (a) kökler aynı ya da biri ötekini geçerli bağlarla çağırıyor;
// (b) bağ güçlü ya da iki Problem de analizde.
func (s *stepper) mergeable(p, q *probRec, strong bool) bool {
	if absDiff(p.StartNs, q.StartNs) > int64(s.cfg.AbsorbMin)*minuteNs {
		return false
	}
	both := p.Status == "analysis" && q.Status == "analysis"
	if !strong && !both {
		return false
	}
	if slices.ContainsFunc(q.Members, func(m string) bool { r := s.st.Evs[m]; return r != nil && s.rival(p, r) }) {
		return false
	}
	a, b := s.rootOf(p).root.Entity, s.rootOf(q).root.Entity
	if a == "" || b == "" {
		return false
	}
	if a == b {
		return true
	}
	in := func(e *Event) bool {
		o := s.st.Evs[e.ID].Owner
		return o == p.ID || o == q.ID
	}
	return s.reach(a, b, in, true) || s.reach(b, a, in, true) || (both && (s.reach(a, b, in, false) || s.reach(b, a, in, false)))
}

// reach — from kökü, iki Problemin olayları üzerinden to'ya iniyor mu. Yalnız
// güçlü bağla uzunluk sınırsız, zayıf bağ da varsa en çok 3 adım.
func (s *stepper) reach(from, to string, in func(*Event) bool, onlyStrong bool) bool {
	v := s.view
	seen := map[string]bool{from: true}
	level := []string{from}
	for hop := 0; (onlyStrong || hop < maxHops) && len(level) > 0; hop++ {
		var next []string
		for _, u := range level {
			var ids []string
			var evs []*Event
			for _, e := range v.ents[u] {
				if in(e) {
					evs = append(evs, e)
					if isDep(e) && e.Target != "" {
						ids = append(ids, e.Target)
					}
				}
			}
			ids = append(append(ids, v.calleesOf(u)...), v.ancestors(u)...)
			if len(evs) > 0 && inService(evs[0].Kind) {
				for _, n := range v.nodes {
					ids = append(ids, n.Entity)
				}
			}
			for _, w := range ids {
				if seen[w] || !s.step(evs, w, in, onlyStrong) {
					continue
				}
				if w == to {
					return true
				}
				seen[w] = true
				next = append(next, w)
			}
		}
		level = next
	}
	return false
}

func (s *stepper) step(evs []*Event, w string, in func(*Event) bool, onlyStrong bool) bool {
	v := s.view
	start := int64(math.MaxInt64)
	for _, b := range v.ents[w] {
		if in(b) && isSymptom(b) {
			start = min(start, b.StartNs)
		}
	}
	apart := v.apart(evs, w, start)
	for _, a := range evs {
		if isDep(a) && a.Target == w && len(v.ents[w]) == 0 && !apart {
			return true // olayı olmayan ortak hedef: bağımlılık olayının kendisi kanıt
		}
		for _, b := range v.ents[w] {
			if !in(b) {
				continue
			}
			var r linkRes
			if !apart {
				r = v.callDir(a, b)
			}
			if !r.ok() {
				r = v.vertical(a, b)
			}
			if r.ok() && (r.strong || !onlyStrong) {
				return true
			}
		}
	}
	return false
}

// merge — en erken başlayan kalır, eşitlikte küçük kimlik.
func (s *stepper) merge(p, q *probRec) *probRec {
	if q.StartNs < p.StartNs || (q.StartNs == p.StartNs && q.ID < p.ID) {
		p, q = q, p
	}
	for _, m := range q.Members {
		if r := s.st.Evs[m]; r != nil && r.Owner == q.ID {
			r.Owner = p.ID
			p.Members = append(p.Members, m)
		}
	}
	for _, id := range q.Affected {
		insert(&p.Affected, id)
	}
	for _, id := range q.Related {
		if id == p.ID {
			continue
		}
		insert(&p.Related, id)
		if o := s.st.Probs[id]; o != nil {
			o.Related = slices.DeleteFunc(o.Related, func(x string) bool { return x == q.ID })
			insert(&o.Related, p.ID)
		}
	}
	p.Related = slices.DeleteFunc(p.Related, func(id string) bool { return id == q.ID })
	if q.Status == "open" && p.Status == "analysis" {
		p.Status = "open"
		s.quiet[p.ID] = true
	}
	if q.OpenNs > 0 && (p.OpenNs == 0 || q.OpenNs < p.OpenNs) {
		p.OpenNs = q.OpenNs
	}
	p.Notified = p.Notified || q.Notified
	p.PreNotified = p.PreNotified || q.PreNotified
	if prioRank(q.Priority) > prioRank(p.Priority) {
		p.Priority = q.Priority
	}
	if q.Class != 0 && (p.Class == 0 || q.Class < p.Class) {
		p.Class = q.Class
	}
	p.Dirty = true
	q.Status, q.MergedInto, q.DoneNs, q.EndNs = "merged", p.ID, s.now, s.now
	s.note[q.ID] = "birleşti → " + p.ID
	for src, pid := range s.st.Claims {
		if pid == q.ID {
			s.st.Claims[src] = p.ID
		}
	}
	delete(s.roots, p.ID)
	delete(s.roots, q.ID)
	if _, known := s.before[q.ID]; !known {
		delete(s.st.Probs, q.ID) // bu adımda doğdu, hiç duyurulmadı: iz bırakmaz
	}
	return p
}

// placeInfo — bilgi olayı en iyi eşleşen tek Probleme kanıt olur; birleştirmez.
func (s *stepper) placeInfo(r *evRec, hits []*hit) {
	if r.Owner == "" && len(hits) > 0 {
		s.evidence(s.st.Probs[hits[0].pid], r, true)
	}
}

// evidence — Problem başına en çok 5 exception grubu, artışa göre.
func (s *stepper) evidence(p *probRec, r *evRec, strong bool) {
	if r.Measure == MException {
		growth := func(x *evRec) float64 { return x.Observed / max(x.Base, 1) }
		var low *evRec
		n := 0
		for _, m := range p.Members {
			if x := s.st.Evs[m]; x != nil && x.Measure == MException {
				n++
				if low == nil || growth(x) < growth(low) {
					low = x
				}
			}
		}
		if n >= maxExcGroups {
			if growth(r) <= growth(low) {
				return
			}
			low.Owner, low.Strong = "", false
			p.Members = slices.DeleteFunc(p.Members, func(id string) bool { return id == low.ID })
		}
	}
	s.attach(p, r, strong)
}
