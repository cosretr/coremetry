package problemcore

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"
)

type before struct {
	status, prio, root, rule, title, conf string
	class                                 Class
	members, affected, related            int
}

type stepper struct {
	st     *State
	cfg    Config
	now    int64
	tc     *topoCache
	view   *view
	roots  map[string]rootInfo // bu adımda hesaplanan kökler
	before map[string]before
	other  map[string]string // Problem → işlemin öteki tarafı
	note   map[string]string
	quiet  map[string]bool // birleşmeyle açılan: open işlemi yok
	eOpen  int

	callersOf map[string][]string // çağrılan → etkin çağıranlar (yalnız yeni olayların varlıkları)
	above     map[string][]string // dikeyde alttaki → üstündeki etkin varlıklar
}

type rootInfo struct {
	root Root
	dist map[string]int
}

func newStepper(st *State, now time.Time, topo Topology, cfg Config) *stepper {
	return &stepper{st: st, cfg: cfg, now: now.UnixNano(), tc: newTopoCache(topo), roots: map[string]rootInfo{},
		before: map[string]before{}, other: map[string]string{}, note: map[string]string{}, quiet: map[string]bool{}}
}

func snapshot(p *probRec) before {
	return before{p.Status, p.Priority, p.Root.Entity, p.Root.Rule, p.Title, p.Root.Confidence, p.Class, len(p.Members), len(p.Affected), len(p.Related)}
}

// Step — bir tik: olay, bağ, küme, özet, durum, çıktı (§3.1). Aynı durum ve
// aynı parti, sırası ne olursa olsun aynı sonucu verir.
func Step(st *State, now time.Time, in Batch, topo Topology, cfg Config) []Op {
	s := newStepper(st, now, topo, cfg)
	st.Drops = map[string]int{}
	for id, p := range st.Probs {
		if p.active() {
			s.before[id] = snapshot(p)
		}
	}
	s.ingest(in)
	s.sharedTargets()
	s.linkAll()
	s.summarize()
	s.lifecycle()
	ops := s.emit()
	s.reap()
	return ops
}

// ── 1 OLAY ──

func eventKey(e *Event) string {
	switch {
	case isDep(e):
		t := e.TargetRaw
		if t == "" {
			t = e.Target
		}
		return e.Entity + "|" + e.Measure + "|" + t
	case e.Class == ClsInfo && e.Measure != MLoad:
		return e.Entity + "|" + e.Measure + "|" + e.ID
	}
	return e.Entity + "|" + e.Measure
}

func finite(e *Event) {
	for _, f := range []*float64{&e.Base, &e.Observed, &e.Threshold, &e.Peak, &e.Affected, &e.Failed, &e.Load} {
		if math.IsNaN(*f) || math.IsInf(*f, 0) {
			*f = 0
		}
	}
}

func stateRank(s EvState) int { return [...]int{StOpen: 0, StClean: 1, StClosed: 2, StBlind: 3}[s&3] }

type slot struct {
	key string
	ev  Event
}

func frozen(scopes []Scope, e *Event) bool {
	return e.Class != ClsMonitor && slices.ContainsFunc(scopes, func(s Scope) bool {
		return s.Source == e.Source && (s.Cluster == "" || s.Cluster == e.Cluster)
	})
}

func (s *stepper) ingest(in Batch) {
	open := map[string]*evRec{}  // anahtar → açık olay
	src := map[string]*evRec{}   // kaynak kimliği → açık olay
	last := map[string]*evRec{}  // anahtar → son kapanan
	seen := map[string]bool{}    // bu tikte ölçülen ya da kapanan
	blocked := map[string]bool{} // kör kapsam
	for _, id := range sortedKeys(s.st.Evs) {
		r := s.st.Evs[id]
		if r.Syn {
			continue
		}
		k := eventKey(&r.Event)
		if r.EndNs == 0 {
			s.eOpen++
			open[k] = r
			if r.Src != "" {
				src[r.Src] = r
			}
			if frozen(in.Blind, &r.Event) {
				blocked[id] = true
			}
		} else if l := last[k]; l == nil || r.ClosedNs > l.ClosedNs {
			last[k] = r
		}
	}
	var slots []slot
	for _, e := range in.Events {
		if e.Entity == "" || e.Measure == "" || e.Class < ClsMonitor || e.Class > ClsInfo {
			s.st.Drops["invalid"]++
			continue
		}
		if frozen(in.Blind, &e) {
			continue
		}
		finite(&e)
		if e.LastNs == 0 {
			e.LastNs = max(s.now, e.StartNs)
		}
		if e.StartNs == 0 {
			e.StartNs = e.LastNs
		}
		slots = append(slots, slot{eventKey(&e), e})
	}
	slices.SortFunc(slots, func(a, b slot) int {
		return cmp.Or(strings.Compare(a.key, b.key), cmp.Compare(stateRank(a.ev.State), stateRank(b.ev.State)),
			cmp.Compare(b.ev.LastNs, a.ev.LastNs), cmp.Compare(a.ev.StartNs, b.ev.StartNs),
			strings.Compare(a.ev.ID, b.ev.ID), strings.Compare(a.ev.Source, b.ev.Source), cmp.Compare(a.ev.Observed, b.ev.Observed))
	})
	var fresh []slot
	done := map[string]bool{}
	for _, sl := range slots {
		e := sl.ev
		if done[sl.key] {
			continue
		}
		r := open[sl.key]
		if r == nil && e.ID != "" { // hedefi sonradan çözülen olayın anahtarı değişir
			if o := src[e.ID]; o != nil && o.Entity == e.Entity && o.Measure == e.Measure {
				r = o
			}
		}
		if r != nil && blocked[r.ID] {
			done[sl.key] = true
			continue
		}
		switch e.State {
		case StOpen:
			done[sl.key] = true
			if r != nil {
				s.extend(r, e)
				seen[r.ID] = true
				continue
			}
			if l := last[sl.key]; l != nil {
				if s.reopenable(l) {
					l.EndNs, l.ClosedNs, l.EndReason = 0, 0, ""
					s.eOpen++
					l.Fresh = l.Owner == ""
					s.extend(l, e)
					seen[l.ID] = true
					continue
				}
				if e.StartNs <= l.EndNs {
					if e.CleanRun >= s.cfg.ConfirmMin {
						continue // biten bölümün kuyruğu
					}
					e.StartNs = max(l.EndNs, e.LastNs-minuteNs)
					sl.ev = e
				}
			}
			fresh = append(fresh, sl)
		case StBlind:
			if e.Learning && r != nil {
				r.SeenNs = s.now
			}
		case StClean, StClosed:
			if r == nil {
				// Anlık bilgi olayı (deploy) kaynağa kapanmış olarak düşebilir.
				if e.Class == ClsInfo && last[sl.key] == nil {
					done[sl.key] = true
					fresh = append(fresh, sl)
				}
				continue
			}
			if (e.EndNs > 0 && e.EndNs < r.StartNs) || (e.ID != "" && e.ID != r.Src && e.LastNs < r.LastNs) {
				continue // önceki bölümün kaydı
			}
			done[sl.key] = true
			s.close(r, e)
			seen[r.ID] = true
		}
	}
	for _, id := range sortedKeys(s.st.Evs) {
		r := s.st.Evs[id]
		switch {
		case r.Syn || r.EndNs != 0 || seen[id]:
		case blocked[id] && s.now-max(r.LastNs, r.BornNs) < int64(s.cfg.BlindMaxMin)*minuteNs:
			r.SeenNs = s.now
			r.Gaps++
		case blocked[id] || s.now-r.SeenNs >= int64(s.cfg.BlindMaxMin)*minuteNs:
			s.end(r, max(r.LastNs, r.StartNs), ReasonBlind)
		default:
			r.Gaps++
		}
	}
	s.create(fresh)
}

func (s *stepper) reopenable(r *evRec) bool {
	if r.Done || s.now-r.ClosedNs > int64(s.cfg.FlapMin)*minuteNs {
		return false
	}
	p := s.st.Probs[r.Owner]
	return r.Owner == "" || (p != nil && p.active())
}

func (s *stepper) extend(r *evRec, e Event) {
	if d := int((e.LastNs - r.LastNs) / minuteNs); d > 0 {
		r.Meas += max(1, d-r.Gaps)
		r.Gaps = 0
	}
	old := r.Event
	wasTarget, wasOpens := old.Target, opens(&old)
	r.Src = e.ID
	e.ID, e.State, e.EndNs, e.EndReason = old.ID, StOpen, 0, ""
	e.StartNs = max(min(old.StartNs, e.StartNs), r.Floor)
	e.LastNs = max(old.LastNs, e.LastNs)
	e.Peak = max(old.Peak, e.Peak, e.Observed)
	if e.Target == "" {
		e.Target = old.Target
	}
	r.Event = e
	r.SeenNs = s.now
	if p := s.st.Probs[r.Owner]; p != nil && (e.StartNs != old.StartNs || e.Class != old.Class || e.Target != old.Target) {
		p.Dirty = true
	}
	if e.Target != wasTarget || opens(&r.Event) != wasOpens || (r.Owner == "" && opens(&r.Event)) {
		r.Fresh = true
	}
}

func (s *stepper) close(r *evRec, e Event) {
	r.LastNs = max(r.LastNs, e.LastNs)
	r.CleanRun = max(e.CleanRun, 0)
	if e.Class == r.Class && e.State == StClean {
		r.Observed = e.Observed
	}
	end := e.EndNs
	if end == 0 {
		end = r.LastNs
	}
	reason := e.EndReason
	if reason == "" {
		reason = map[EvState]string{StClean: "temiz", StClosed: "kaynak kapattı"}[e.State]
	}
	s.end(r, end, reason)
}

func (s *stepper) end(r *evRec, at int64, reason string) {
	r.EndNs = max(at, r.StartNs, 1)
	r.EndReason = reason
	r.State = StClosed
	r.ClosedNs = s.now
	r.SeenNs = s.now
	if !r.Syn {
		s.eOpen--
	}
}

// create — yeni olaylar, ağır sınıf önce. Tavanda önce bilgi olayı düşer.
func (s *stepper) create(slots []slot) {
	slices.SortStableFunc(slots, func(a, b slot) int {
		return cmp.Or(cmp.Compare(a.ev.Class, b.ev.Class), cmp.Compare(a.ev.StartNs, b.ev.StartNs), strings.Compare(a.key, b.key))
	})
	var info []*evRec
	if s.eOpen+len(slots) > s.cfg.MaxEvents {
		for _, id := range sortedKeys(s.st.Evs) {
			if r := s.st.Evs[id]; r.Class == ClsInfo && r.EndNs == 0 {
				info = append(info, r)
			}
		}
		slices.SortStableFunc(info, func(a, b *evRec) int {
			return cmp.Or(boolCmp(a.Owner == "", b.Owner == ""), byStart(&a.Event, &b.Event))
		})
	}
	for _, sl := range slots {
		if s.eOpen >= s.cfg.MaxEvents {
			if sl.ev.Class == ClsInfo {
				s.st.Drops["info"]++
				continue
			}
			if len(info) == 0 {
				s.st.Drops["event"]++
				continue
			}
			s.evict(info[0])
			info = info[1:]
			s.st.Drops["info"]++
		}
		r := s.add(sl.ev, sl.key)
		if pid := s.st.Claims[r.Src]; pid != "" && r.Src != "" {
			delete(s.st.Claims, r.Src)
			if p := s.st.Probs[pid]; p != nil && p.active() {
				if p.Seed == "" && p.SeedSrc == r.Src {
					p.Seed, p.SeedKey = r.ID, sl.key
				}
				s.attach(p, r, true)
				r.Fresh = false
			}
		}
	}
}

func (s *stepper) evict(r *evRec) {
	if p := s.st.Probs[r.Owner]; p != nil {
		p.Members = slices.DeleteFunc(p.Members, func(id string) bool { return id == r.ID })
	}
	delete(s.st.Evs, r.ID)
	s.eOpen--
}

func (s *stepper) add(e Event, key string) *evRec {
	src := e.ID
	id := src
	if id == "" {
		id = key
	}
	for base, n := id, 0; s.st.Evs[id] != nil; n++ {
		id = fmt.Sprintf("%s@%d", base, e.StartNs/minuteNs)
		if n > 0 {
			id += fmt.Sprintf(".%d", n)
		}
	}
	e.ID = id
	e.Peak = max(e.Peak, e.Observed)
	r := &evRec{Event: e, Src: src, Fresh: true, Floor: e.StartNs, SeenNs: s.now, BornNs: s.now}
	if e.State != StOpen && e.State != StBlind { // anlık bilgi olayı
		if r.EndNs == 0 {
			r.EndNs = r.LastNs
		}
		r.State, r.ClosedNs = StClosed, s.now
	} else {
		r.State, r.EndNs, r.EndReason = StOpen, 0, ""
		s.eOpen++
	}
	if src == e.ID {
		r.Floor = 0
	}
	s.st.Evs[id] = r
	return r
}

func (s *stepper) activeRec(r *evRec) bool {
	if r.Done {
		return false
	}
	p := s.st.Probs[r.Owner]
	return r.Owner == "" || (p != nil && p.active())
}

func (s *stepper) activeEvents() []*Event {
	var out []*Event
	for _, id := range sortedKeys(s.st.Evs) {
		if r := s.st.Evs[id]; s.activeRec(r) {
			out = append(out, &r.Event)
		}
	}
	return out
}

// ── B-ORTAK güçlü kademe: hedefin kendi olayı ──

func (s *stepper) sharedTargets() {
	by := map[string][]*evRec{}
	syn := map[string]*evRec{}
	own := map[string]bool{} // hedefin kaynaktan gelen açan olayı var
	need := false
	for _, id := range sortedKeys(s.st.Evs) {
		r := s.st.Evs[id]
		if !s.activeRec(r) {
			continue
		}
		switch {
		case r.Syn:
			if o := syn[r.Entity]; o == nil || r.EndNs == 0 || (o.EndNs != 0 && r.ClosedNs > o.ClosedNs) {
				syn[r.Entity] = r
			}
			need = true
		case isDep(&r.Event) && r.Target != "" && (r.EndNs == 0 || r.ClosedNs == s.now):
			by[r.Target] = append(by[r.Target], r)
			need = true
		case r.EndNs == 0 && opens(&r.Event):
			own[r.Entity] = true
		}
	}
	if !need {
		return
	}
	for _, x := range sortedKeys(syn) {
		if by[x] == nil {
			by[x] = []*evRec{}
		}
	}
	for _, x := range sortedKeys(by) {
		s.sharedTarget(x, by[x], syn[x], own[x])
	}
}

func (s *stepper) sharedTarget(x string, deps []*evRec, r *evRec, own bool) {
	var open []*Event
	last, viol := int64(0), int64(0)
	for _, d := range deps {
		last, viol = max(last, d.LastNs), max(viol, lastViolation(&d.Event))
		if d.EndNs == 0 {
			open = append(open, &d.Event)
		}
	}
	if len(open) == 0 {
		if r != nil && r.EndNs == 0 {
			r.LastNs = max(r.LastNs, last)
			if viol > 0 {
				r.CleanRun = int((r.LastNs - viol) / minuteNs)
			}
			s.end(r, r.LastNs, "çağıranlarda bitti")
		}
		return
	}
	isOpen := r != nil && r.EndNs == 0
	if !isOpen {
		if own || s.tc.missing() || !newView(s.tc, s.cfg, open).sharedStrong(x) {
			return
		}
	}
	e := sharedEvent(x, open)
	switch {
	case isOpen:
		gaps := r.Gaps
		if e.LastNs <= r.LastNs {
			r.Gaps = gaps + 1
		}
		s.extendShared(r, e)
	case r != nil && s.reopenable(r):
		r.EndNs, r.ClosedNs, r.EndReason = 0, 0, ""
		s.extendShared(r, e)
	default:
		n := s.st.Evs
		id := fmt.Sprintf("syn:%s:%d", x, e.StartNs/minuteNs)
		for n[id] != nil {
			id += "+"
		}
		e.ID = id
		n[id] = &evRec{Event: e, Syn: true, Fresh: true, SeenNs: s.now, BornNs: s.now}
	}
}

func (s *stepper) extendShared(r *evRec, e Event) {
	start, class, measure := r.StartNs, min(r.Class, e.Class), r.Measure
	e.FailedTotal = max(e.FailedTotal, r.FailedTotal) // düzelen çağıranın sayısı kaybolmaz
	s.extend(r, e)
	r.Src = ""
	r.StartNs, r.Measure = start, measure
	r.Class = class
	r.Fresh = false
}

// sharedEvent — çağıranlardan hedefin olayı. Başlangıç: sondan geriye, arası en
// çok 5 dk olan başlangıç dizisinin ilki (günlerdir bozuk tek çağıran sayılmaz).
func sharedEvent(x string, open []*Event) Event {
	slices.SortFunc(open, byStart)
	start := open[len(open)-1].StartNs
	for i := len(open) - 2; i >= 0 && start-open[i].StartNs <= linkSlackNs; i-- {
		start = open[i].StartNs
	}
	kind := kindOf(x)
	e := Event{Entity: x, Kind: kind, Measure: MDepLat, Source: "derived", Class: ClsSlow, State: StOpen, Opens: true, Maint: true, StartNs: start}
	if kind == "service" {
		e.Service = shortName(x)
	}
	var top *Event
	req, failed := map[string]float64{}, map[string]float64{}
	e.CleanRun, e.Past = math.MaxInt32, true
	for _, d := range open {
		if d.Measure == MDepErr {
			e.Class, e.Measure = ClsError, MDepErr
		}
		e.Maint, e.Past, e.Heavy = e.Maint && d.Maint, e.Past && d.Past, e.Heavy || d.Heavy
		e.LastNs = max(e.LastNs, d.LastNs)
		e.CleanRun = min(e.CleanRun, d.CleanRun)
		req[d.Entity] = max(req[d.Entity], d.Affected)
		failed[d.Entity] = max(failed[d.Entity], d.Failed)
		if top == nil || d.Load > top.Load {
			top = d
		}
	}
	for _, id := range sortedKeys(req) {
		e.Affected += req[id]
		e.Failed += failed[id]
	}
	e.Base, e.Observed, e.Threshold, e.Peak, e.Load = top.Base, top.Observed, top.Threshold, top.Peak, top.Load
	pooled(&e, open)
	return e
}

// pooled — hedefin hata oranı: çağıranların toplam hatası ÷ toplam isteği. En
// yüksek ve olağan değer aynı ağırlıkla ortalanır; en kötü dakikanın sayısı
// çağıranlardan toplanamaz (dakikaları aynı olmayabilir), boş kalır.
func pooled(e *Event, open []*Event) {
	calls, failed, peak, base := 0.0, 0.0, 0.0, 0.0
	for _, d := range open {
		if d.Measure != MDepErr || !(d.Observed > 0) {
			continue
		}
		n := d.Failed / d.Observed
		calls, failed = calls+n, failed+d.Failed
		peak, base = peak+n*d.Peak, base+n*d.Base
		e.FailedTotal += d.FailedTotal
	}
	if calls > 0 {
		e.Observed, e.Base = failed/calls, base/calls
		e.Peak = max(e.Observed, peak/calls)
	}
}

// ── 4 ÖZET ──

func (s *stepper) summarize() {
	for _, id := range sortedKeys(s.st.Probs) {
		p := s.st.Probs[id]
		if !p.active() {
			continue
		}
		evs := s.st.members(p)
		if len(evs) == 0 {
			continue
		}
		var strong []*Event
		prio := p.Priority
		raise := func(evs []*Event) {
			if q, why := Priority(&p.Problem, evs); q != "" && prioRank(q) >= prioRank(prio) {
				prio, p.Why = q, why
			}
		}
		maint, openers := true, 0
		for _, e := range evs {
			if opens(e) {
				p.StartNs = min(p.StartNs, e.StartNs)
				if p.Class == 0 || e.Class < p.Class {
					p.Class = e.Class
				}
				if e.EndNs == 0 {
					openers++
					maint = maint && e.Maint
				}
			}
			if e.EndNs != 0 {
				continue
			}
			if s.st.Evs[e.ID].Strong {
				strong = append(strong, e)
			} else {
				raise([]*Event{e})
			}
		}
		raise(strong)
		p.Priority = prio
		if openers > 0 {
			p.Maint = maint
		}
		if p.Dirty || p.Root.Entity == "" {
			p.Root = RootCause(&p.Problem, evs, s.tc.topo)
			p.Dirty = false
		}
		p.Title = Title(&p.Problem, evs)
	}
}

// ── 5 DURUM ──

func (s *stepper) lifecycle() {
	for _, id := range sortedKeys(s.st.Probs) {
		p := s.st.Probs[id]
		if !p.active() {
			continue
		}
		var recs []*evRec
		for _, m := range p.Members {
			if r := s.st.Evs[m]; r != nil && opens(&r.Event) {
				recs = append(recs, r)
			}
		}
		if p.Status == "analysis" {
			s.confirm(p, recs)
		} else {
			s.settle(p, recs)
		}
	}
}

// persists — ihlaller 5 dakikalık karar penceresine sığmayacak kadar uzun bir
// aralığa yayılmış: kısa sıçrama değildir, aradaki temiz dakikalar teyidi bozmaz.
func persists(e *Event) bool { return lastViolation(e)-e.StartNs >= persistNs }

// again — aynı varlık ve ölçü az önce geçici sayılmıştı: on dakika içinde ikinci
// kez ateşleyen seri kısa sıçrama değildir.
func (s *stepper) again(p *probRec) bool {
	for _, o := range s.st.Probs {
		if (o.Status == "transient" || o.brief()) && o != p && o.SeedKey == p.SeedKey && p.CreatedNs-o.DoneNs <= int64(s.cfg.FlapMin)*minuteNs {
			return true
		}
	}
	return false
}

// brief — ağırdı ama açılmadan bitti.
func (p *probRec) brief() bool { return p.Status == "closed" && p.OpenNs == 0 }

// calleeDue — Problemin bozuk çağrısının hedefi henüz olay vermedi: başka
// çağıranları ya da kendi ölçümü onu birazdan kök yapabilir. Hızlı açılışta
// beklenir, yoksa aynı arıza iki kez bildirilirdi. Beklemenin sınırı olağan
// teyittir.
func (s *stepper) calleeDue(p *probRec) bool {
	for _, m := range p.Members {
		r := s.st.Evs[m]
		if r == nil || r.EndNs != 0 || !isDep(&r.Event) || r.Target == "" {
			continue
		}
		if n, ok := s.tc.topo.Callers(r.Target); ok && n < 2 && kindOf(r.Target) != "service" {
			continue
		}
		if !slices.ContainsFunc(p.Members, func(id string) bool {
			o := s.st.Evs[id]
			return o != nil && o.EndNs == 0 && o.Entity == r.Target && opens(&o.Event) && (o.Syn || !isDep(&o.Event))
		}) {
			return true
		}
	}
	return false
}

// baseDue — aynı anda bozulan iki Problemin kökleri ortak bir node ya da host'un
// üstünde ve onun olayı henüz yok: hızlı açılış onu da olağan teyit kadar bekler.
func (s *stepper) baseDue(p *probRec) bool {
	base := s.tc.ancestors(p.Root.Entity)
	if len(base) == 0 {
		return false
	}
	for _, q := range s.st.Probs {
		if q == p || !q.active() || absDiff(p.StartNs, q.StartNs) > linkSlackNs {
			continue
		}
		for _, a := range s.tc.ancestors(q.Root.Entity) {
			if k := kindOf(a); (k == "node" || k == "host") && slices.Contains(base, a) {
				return true
			}
		}
	}
	return false
}

// confirm — teyit: son 2 ölçülmüş dakika temizse geçici, son dakika ihlalse aç.
// Yalnız son dakika temizse bir dakika daha beklenir. Olay doğalı 5 dk olmuş ve
// hâlâ karar yoksa (veri kesildi ya da kararsız) açılır. Ağır ve kesin olay teyit
// beklemez; açılmadan biten ağır olay geçmişte kayıt olur.
func (s *stepper) confirm(p *probRec, recs []*evRec) {
	if len(recs) == 0 {
		if s.now-p.CreatedNs >= int64(s.cfg.CloseWaitMin)*minuteNs {
			s.finish(p, "transient", "açan olay kalmadı")
		}
		return
	}
	open, clean, heavy, again := false, true, false, s.again(p)
	viol := int64(0)
	for _, r := range recs {
		measured, long := r.Meas >= s.cfg.ConfirmMin, again || persists(&r.Event)
		heavy, viol = heavy || r.Heavy, max(viol, lastViolation(&r.Event))
		if r.Past { // bitmiş dizi: tek dakikalık yeni ihlal açmaz
			clean = clean && (r.EndNs != 0 || r.CleanRun >= s.cfg.ConfirmMin || s.now-r.BornNs >= int64(s.cfg.ConfirmMaxMin)*minuteNs)
			continue
		}
		quiet := r.EndNs != 0 || (measured && r.CleanRun >= s.cfg.ConfirmMin && !long)
		clean = clean && quiet
		open = open || r.Class == ClsUnavail || r.Sure && !quiet && r.CleanRun == 0 && !s.calleeDue(p) && !s.baseDue(p) || (!quiet &&
			((measured && (r.CleanRun == 0 || long)) || s.now-r.BornNs >= int64(s.cfg.ConfirmMaxMin)*minuteNs))
	}
	switch {
	case open:
		p.Status = "open"
		p.OpenNs = s.now
		s.markRepeat(p)
	case clean && heavy: // aralıklı arıza tek kayıtta sürsün diye titreme penceresi beklenir
		if s.now-viol >= int64(s.cfg.FlapMin)*minuteNs {
			s.finish(p, "closed", ReasonBrief)
		}
	case clean:
		s.finish(p, "transient", "teyitte normale döndü")
	}
}

// markRepeat — son 24 saatte kapanmış aynı kök ya da aynı tohum: "tekrar".
func (s *stepper) markRepeat(p *probRec) {
	var prev *probRec
	for _, id := range sortedKeys(s.st.Probs) {
		o := s.st.Probs[id]
		if o.Status != "closed" || o.brief() || (o.SeedKey != p.SeedKey && (o.Root.Entity != p.Root.Entity || o.Class != p.Class)) {
			continue
		}
		if prev == nil || o.DoneNs > prev.DoneNs {
			prev = o
		}
	}
	if prev != nil {
		insert(&p.Related, prev.ID)
		s.note[p.ID], s.other[p.ID] = "tekrar", prev.ID
	}
}

// settle — açık Problem: açan üyelerin hepsi kapalı + 10 dk. Üyelerin
// servisinde açık yük düşüşü varken en çok 3 saat bekler.
func (s *stepper) settle(p *probRec, recs []*evRec) {
	last, note := p.CreatedNs, "normale döndü"
	for _, r := range recs {
		if r.EndNs == 0 {
			return
		}
		last = max(last, r.ClosedNs)
		if r.EndReason == ReasonBlind || r.EndReason == ReasonNewNormal && note != ReasonBlind {
			note = r.EndReason
		}
	}
	idle := s.now - last
	if idle < int64(s.cfg.CloseWaitMin)*minuteNs {
		return
	}
	if idle < int64(s.cfg.BlindMaxMin)*minuteNs {
		for _, m := range p.Members {
			if r := s.st.Evs[m]; r != nil && r.EndNs == 0 && isLoadDrop(&r.Event) {
				return
			}
		}
	}
	if len(recs) == 0 {
		note = "devralındı, olayı görülmedi"
	}
	s.finish(p, "closed", note)
}

func (s *stepper) finish(p *probRec, status, note string) {
	p.Status, p.DoneNs = status, s.now
	s.note[p.ID] = note
	for _, m := range p.Members {
		r := s.st.Evs[m]
		if r == nil || r.Owner != p.ID {
			continue
		}
		if opens(&r.Event) {
			p.EndNs = max(p.EndNs, lastViolation(&r.Event))
			if r.EndNs == 0 {
				s.end(r, r.LastNs, "geçici")
			}
			r.Done = true
		} else if r.EndNs == 0 {
			r.Owner, r.Strong = "", false // süren kanıt sonraki Probleme bağlanabilir
		}
	}
	if p.EndNs == 0 {
		p.EndNs = s.now
	}
	for src, pid := range s.st.Claims {
		if pid == p.ID {
			delete(s.st.Claims, src)
		}
	}
}

// ── 6 ÇIKTI ──

func (s *stepper) emit() []Op {
	var ops []Op
	for _, id := range sortedKeys(s.st.Probs) {
		p := s.st.Probs[id]
		old, had := s.before[id]
		if !had && !p.active() && p.DoneNs != s.now {
			continue
		}
		op := func(kind, other, note string) {
			ops = append(ops, Op{Kind: kind, ProblemID: id, Other: other, Note: note, AtNs: s.now})
		}
		cur := snapshot(p)
		switch {
		case p.Status == "merged":
			op("merged", p.MergedInto, s.note[id])
		case p.Status == "closed" || p.Status == "transient":
			op(p.Status, "", s.note[id])
		case p.Status == "analysis":
			if !had || cur != old {
				op("update", "", "analiz")
			}
		case old.status != "open" && !s.quiet[id]:
			op("open", s.other[id], s.note[id])
		default:
			changed := false
			if old.prio != "" && old.prio != cur.prio {
				op("prio_up", "", old.prio+" → "+cur.prio)
				changed = true
			}
			if old.root != "" && old.root != cur.root {
				op("root_changed", old.root, p.Root.Reason)
				changed = true
			}
			if !changed && cur != old {
				op("update", "", "")
			}
		}
	}
	return ops
}

// reap — biten Problem 24 saat, sahipsiz kapanmış olay titreme ve bağ penceresi
// kadar tutulur.
func (s *stepper) reap() {
	var done []*probRec
	for _, id := range sortedKeys(s.st.Probs) {
		if p := s.st.Probs[id]; !p.active() {
			done = append(done, p)
		}
	}
	slices.SortStableFunc(done, func(a, b *probRec) int { return cmp.Compare(b.DoneNs, a.DoneNs) })
	gone := map[string]bool{}
	for i, p := range done {
		if i >= s.cfg.MaxProblems || s.now-p.DoneNs > historyNs {
			gone[p.ID] = true
			delete(s.st.Probs, p.ID)
		}
	}
	keep := int64(s.cfg.FlapMin)*minuteNs + linkSlackNs
	for _, id := range sortedKeys(s.st.Probs) {
		if p := s.st.Probs[id]; p.active() && len(p.Members) > maxOldInfo {
			s.trim(p, keep)
		}
	}
	for id, r := range s.st.Evs {
		switch {
		case gone[r.Owner]:
			delete(s.st.Evs, id)
		case r.Owner != "" || r.EndNs == 0 || s.now-r.ClosedNs <= keep:
		case r.Class == ClsInfo && s.now-r.StartNs <= infoBeforeNs+keep:
		default:
			delete(s.st.Evs, id)
		}
	}
}

// trim — uzun süren Problemin, artık yeniden açılamayacak ve yeni bağ
// kuramayacak kadar eski kapanmış üyeleri: en yenileri tutulur (100 bilgi, 200
// öteki), kalanı bırakılır. Bırakılan varlık "etkilenen" olarak görünmeye devam
// eder; tohum ve hedefin çekirdekte doğan olayı bırakılmaz.
func (s *stepper) trim(p *probRec, keep int64) {
	var info, rest []*evRec
	for _, m := range p.Members {
		r := s.st.Evs[m]
		switch {
		case r == nil || r.EndNs == 0 || r.Syn || r.ID == p.Seed || s.now-r.ClosedNs <= keep:
		case r.Class == ClsInfo:
			info = append(info, r)
		default:
			rest = append(rest, r)
		}
	}
	gone := map[string]bool{}
	left := 0 // kökün kalan olayları: sonuncusu bırakılmaz, yoksa kök değişirdi
	for _, m := range p.Members {
		if r := s.st.Evs[m]; r != nil && r.Entity == p.Root.Entity && r.Class != ClsInfo {
			left++
		}
	}
	drop := func(recs []*evRec, limit int) {
		if len(recs) <= limit {
			return
		}
		slices.SortFunc(recs, func(a, b *evRec) int {
			return cmp.Or(cmp.Compare(b.ClosedNs, a.ClosedNs), byStart(&b.Event, &a.Event))
		})
		for _, r := range recs[limit:] {
			if r.Class != ClsInfo && r.Entity == p.Root.Entity {
				if left == 1 {
					continue
				}
				left--
			}
			gone[r.ID] = true
			if r.Class != ClsInfo {
				insert(&p.Affected, r.Entity)
			}
			delete(s.st.Evs, r.ID)
			s.st.Drops["old"]++
		}
	}
	drop(info, maxOldInfo)
	drop(rest, maxOldMembers)
	if len(gone) > 0 {
		p.Members = slices.DeleteFunc(p.Members, func(id string) bool { return gone[id] })
		p.Dirty = true
	}
}

func insert(list *[]string, id string) {
	if i, ok := slices.BinarySearch(*list, id); !ok {
		*list = slices.Insert(*list, i, id)
	}
}
