package e2e

import (
	"cmp"
	"fmt"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/cilcenk/coremetry/internal/problemcore"
	"github.com/cilcenk/coremetry/internal/problemcore/detect"
	"github.com/cilcenk/coremetry/internal/problemcore/sim"
)

// Tespit kabuğu: dünyanın serilerini detect kurallarına, olgularını §2.3'ün
// kanıt sürelerine sokar ve açık kalan her şeyi her tikte bildirir.

const (
	ringSize   = 12 // LagCut son ölçülmüş dakikayla birlikte 11+ örnek ister
	closeClean = 5  // ölçülmüş temiz dakika (§2.2)

	parallelFrom = 2000 // bundan çok seri varsa dakika çekirdeklere bölünür
)

// episode — kaynağın bir ölçüde açık tuttuğu olay.
type episode struct {
	open    bool
	id      string
	start   int64
	ended   int64 // önceki bölümün kapanışı
	chronic bool
	peak    float64
}

func (ep *episode) begin(key string, start int64) {
	ep.chronic = ep.ended > 0 && start-ep.ended < 1440*minuteNs
	ep.open, ep.start, ep.peak = true, start, 0
	ep.id = fmt.Sprintf("%s|%d", key, start/minuteNs)
}

func (ep *episode) finish(at int64) { ep.open, ep.ended = false, at }

type series struct {
	ent     sim.Entity
	source  string
	key     string // World.Minute'ün ölçü adı
	measure string
	target  string
	ring    []detect.Sample // en eski → en yeni
	ep      episode
	cut     episode // yalnız lag: ölçüm kesildi
	spread  float64 // geçmiş oynaklık; −1 = henüz okunmadı
}

type factKey struct{ kind, entity, detail string }

type factState struct {
	factKey
	spans [][2]int // [from, to) dakikaları
	pods  []string // OOM: her aralığın pod'u
	ep    episode
	loop  bool // OOM döngüsü; olay kapanana dek geri alınmaz
}

type detector struct {
	w       *sim.World
	denied  string // onaylanmamış karar: "" | "4" | "10"
	startNs int64
	ents    map[string]sim.Entity
	series  []*series
	loads   map[string]*series
	facts   []*factState
	byFact  map[factKey]*factState
	hung    map[string]*episode // yük düşüşü + çağıranda hata → erişilemez
}

func newDetector(w *sim.World, denied string) *detector {
	d := &detector{w: w, denied: denied, startNs: w.Start().UnixNano(), ents: map[string]sim.Entity{},
		loads: map[string]*series{}, byFact: map[factKey]*factState{}, hung: map[string]*episode{}}
	for _, e := range w.Entities() {
		d.ents[e.ID] = e
		for _, m := range w.Measures(e.ID) {
			s := &series{ent: e, source: w.Source(e.ID), key: m, spread: -1}
			s.measure, s.target = sim.SplitMeasure(m)
			for i := -ringSize; i < 0; i++ {
				s.ring = append(s.ring, w.Minute(e.ID, m, i))
			}
			d.series = append(d.series, s)
			if s.measure == problemcore.MLoad {
				d.loads[e.ID] = s
			}
		}
	}
	return d
}

func (d *detector) at(minute int) int64 { return d.startNs + int64(minute)*minuteNs }

func frozen(blind []problemcore.Scope, source, cluster string) bool {
	return slices.ContainsFunc(blind, func(s problemcore.Scope) bool {
		return s.Source == source && (s.Cluster == "" || s.Cluster == cluster)
	})
}

// tick — [minute, minute+1) dakikası gelince partinin olayları.
func (d *detector) tick(minute int) []problemcore.Event {
	blind := d.w.Blind(minute)
	workers := 1
	if len(d.series) >= parallelFrom {
		workers = runtime.GOMAXPROCS(0)
	}
	size := (len(d.series) + workers - 1) / workers
	parts := make([][]problemcore.Event, workers)
	each := func(fn func(s *series, out *[]problemcore.Event)) {
		var wg sync.WaitGroup
		for i := range workers {
			lo, hi := min(i*size, len(d.series)), min((i+1)*size, len(d.series))
			wg.Go(func() {
				for _, s := range d.series[lo:hi] {
					fn(s, &parts[i])
				}
			})
		}
		wg.Wait()
	}
	each(func(s *series, _ *[]problemcore.Event) {
		copy(s.ring, s.ring[1:])
		s.ring[ringSize-1] = d.w.Minute(s.ent.ID, s.key, minute)
	})
	each(func(s *series, out *[]problemcore.Event) {
		if !frozen(blind, s.source, s.ent.Cluster) {
			d.judge(s, minute, out)
		}
	})
	var evs []problemcore.Event
	for _, p := range parts {
		evs = append(evs, p...)
	}
	evs = append(evs, d.factEvents(minute, blind, d.brokenOn(evs))...)
	evs = append(evs, d.hungServices(minute, evs)...)
	for i := range evs {
		evs[i].Maint = d.active(sim.FactMaintenance, evs[i].Entity, minute)
	}
	return evs
}

func (s *series) event(ep *episode, class problemcore.Class, opens bool) problemcore.Event {
	return problemcore.Event{ID: ep.id, Entity: s.ent.ID, Kind: s.ent.Kind, Cluster: s.ent.Cluster, Service: s.ent.Service,
		Measure: s.measure, Source: s.source, Target: s.target, TargetRaw: s.target,
		Class: class, Opens: opens, Chronic: ep.chronic, StartNs: ep.start}
}

func classOf(measure string) (class problemcore.Class, opens bool) {
	switch measure {
	case problemcore.MErr, problemcore.MDepErr:
		return problemcore.ClsError, true
	case problemcore.MMedian, problemcore.MP90, problemcore.MDepLat, problemcore.MLag, problemcore.MLagCut:
		return problemcore.ClsSlow, true
	}
	return problemcore.ClsInfo, false // yük, 4xx: yalnız kanıt
}

// judge — serinin bu dakikadaki kararı.
func (d *detector) judge(s *series, minute int, out *[]problemcore.Event) {
	last := s.ring[ringSize-1]
	base, known := d.w.Baseline(s.ent.ID, s.key, minute)
	var v detect.Verdict
	var pool detect.Pool
	switch {
	case s.measure == problemcore.MLoad:
		if !known {
			return
		}
		v = detect.LoadShift(s.ring, base, s.ent.Profile)
	case s.measure == problemcore.MLag:
		consume, produce, ok := d.w.Rates(s.ent.ID, minute)
		v = detect.Lag(s.ring[ringSize-10:], base, consume, produce, ok)
		d.judgeCut(s, minute, out)
	case !known:
		if s.measure != problemcore.MErr || d.denied == "4" {
			return
		}
		pool = d.w.Pool(s.ent.ID, s.key, minute)
		v = absolute(s.ring, pool)
	default:
		if s.ent.Kind == "endpoint" && !s.ep.open && !detect.EndpointEligible(last.Load, d.serviceLoad(s.ent.Service)) {
			return
		}
		rule := s.measure
		if rule == sim.M4xx {
			rule = detect.M4xx
		}
		v = detect.Decide(rule, s.ring, base, detect.Pool{})
		if s.ep.open || v.Violations >= 2 { // havuz yalnız sonucu değiştirebilecekken okunur
			pool = d.w.Pool(s.ent.ID, s.key, minute)
			if r, _ := detect.RuleOf(rule); r.Tail {
				if s.spread < 0 {
					s.spread = detect.Spread(d.w.Past(s.ent.ID, s.key))
				}
				pool.Spread = s.spread
			}
			v = detect.Decide(rule, s.ring, base, pool)
		}
	}
	end := d.at(minute + 1)
	if !s.ep.open {
		if !v.Fire {
			return
		}
		n := ringSize
		if s.measure == problemcore.MLag {
			n = 10
		}
		s.ep.begin(s.ent.ID+"|"+s.key, detect.RunStart(time.Unix(0, end), n, v.Onset, 0))
	}
	class, opens := classOf(s.measure)
	e := s.event(&s.ep, class, opens)
	e.Base, e.Threshold, e.Observed, e.Load = base, v.Threshold, v.Observed, last.Load
	if pool.OK {
		e.Observed = pool.Value
		e.Failed = pool.Failed
		if e.Affected = pool.Calls; class == problemcore.ClsError {
			e.Affected = pool.Failed
		}
	}
	s.ep.peak = max(s.ep.peak, v.Peak, e.Observed)
	e.Peak = s.ep.peak
	if s.measure == problemcore.MLoad {
		e.Peak = v.Peak // düşüşte en küçük değer
	}
	e.LastNs, e.CleanRun = end, v.CleanRun
	switch {
	case !last.OK:
		e.State = problemcore.StBlind
	case v.CleanRun >= closeClean:
		e.State = problemcore.StClean
		s.ep.finish(end)
	}
	*out = append(*out, e)
}

func (d *detector) serviceLoad(service string) float64 {
	if s := d.loads["svc:"+service]; s != nil {
		return s.ring[ringSize-1].Load
	}
	return 0
}

// absolute — tabansız servis. Kural yalnız havuzu görür; başlangıç ve temiz
// dakika sayısı aynı eşikle dakika örneklerinden çıkar.
func absolute(ring []detect.Sample, pool detect.Pool) detect.Verdict {
	v := detect.DecideAbsolute(pool)
	v.CleanRun, v.Onset = 0, -1
	for i := len(ring) - 1; i >= 0 && ring[i].OK && ring[i].Value < v.Threshold; i-- {
		v.CleanRun++
	}
	for i := len(ring) - closeClean; i < len(ring); i++ {
		if ring[i].OK && ring[i].Value >= v.Threshold {
			v.Onset = i
			break
		}
	}
	return v
}

// judgeCut — tüketicinin lag serisi kesildi mi (karar 10).
func (d *detector) judgeCut(s *series, minute int, out *[]problemcore.Event) {
	v := detect.LagCut(s.ring, s.ent.Profile == sim.ProfileBatch)
	end := d.at(minute + 1)
	if !s.cut.open {
		if !v.Fire {
			return
		}
		s.cut.begin(s.ent.ID+"|"+problemcore.MLagCut, detect.RunStart(time.Unix(0, end), ringSize, v.Onset, 0))
	}
	s.cut.peak = max(s.cut.peak, v.Peak)
	e := s.event(&s.cut, problemcore.ClsSlow, d.denied != "10")
	e.Measure = problemcore.MLagCut
	e.Observed, e.Peak = v.Observed, s.cut.peak
	e.LastNs, e.CleanRun = end, v.CleanRun
	if v.CleanRun >= closeClean {
		e.State = problemcore.StClean
		s.cut.finish(end)
	}
	*out = append(*out, e)
}

// hungServices — açık yük düşüşü + çağıranlarda o hedefe hata: erişilemezlik
// (karar 4b).
func (d *detector) hungServices(minute int, evs []problemcore.Event) []problemcore.Event {
	if d.denied == "4" {
		return nil
	}
	failing := map[string]bool{}
	for _, e := range evs {
		if e.Measure == problemcore.MDepErr && e.State == problemcore.StOpen {
			failing[e.Target] = true
		}
	}
	var out []problemcore.Event
	for _, e := range evs {
		if e.Measure != problemcore.MLoad || e.Observed >= e.Base && d.hung[e.Entity] == nil {
			continue
		}
		ep := d.hung[e.Entity]
		if ep == nil {
			ep = &episode{}
			d.hung[e.Entity] = ep
		}
		if !ep.open {
			if e.State != problemcore.StOpen || e.Observed >= e.Base || !failing[e.Entity] {
				continue
			}
			ep.begin(e.Entity+"|"+problemcore.MHung, e.StartNs)
		}
		h := e
		h.ID, h.Measure, h.Class, h.Opens = ep.id, problemcore.MHung, problemcore.ClsUnavail, true
		h.StartNs, h.Chronic, h.Peak = ep.start, ep.chronic, 0
		if e.State == problemcore.StClean {
			ep.finish(d.at(minute + 1))
		}
		out = append(out, h)
	}
	return out
}

// ---- olgular

// factRule — olgunun kanıt süresi: son window dakikanın need dakikasında var.
type factRule struct {
	measure      string
	class        problemcore.Class
	opens        bool
	window, need int
	clean        int // kapanış için olgusuz dakika
}

func ruleOfFact(k factKey) (factRule, bool) {
	switch k.kind {
	case sim.FactNodeNotReady:
		return factRule{problemcore.MNodeNotReady, problemcore.ClsUnavail, true, 20, 10, 10}, true
	case sim.FactWorkloadDown:
		return factRule{problemcore.MWorkloadDown, problemcore.ClsUnavail, true, 15, 10, 10}, true
	case sim.FactHostService:
		return factRule{problemcore.MHostService, problemcore.ClsUnavail, true, 10, 10, 10}, true
	case sim.FactSourceCut:
		return factRule{problemcore.MSourceCut, problemcore.ClsMonitor, true, 1, 1, closeClean}, true
	case sim.FactResource:
		r := factRule{k.detail, problemcore.ClsResource, false, 5, 5, closeClean}
		switch k.detail {
		case sim.ResPool:
			r.window, r.need = 1, 1
		case sim.ResThrottle:
			r.window, r.need = 30, 25
		case sim.ResDisk: // dolmak üzere: tek başına açar
			r.opens, r.window, r.need = true, 1, 1
		}
		return r, true
	}
	return factRule{}, false
}

func (f *factState) activeAt(minute int) bool {
	return slices.ContainsFunc(f.spans, func(s [2]int) bool { return s[0] <= minute && minute < s[1] })
}

func (d *detector) active(kind, entity string, minute int) bool {
	f := d.byFact[factKey{kind, entity, ""}]
	return f != nil && f.activeAt(minute)
}

// brokenOn — node ve host başına, üstünde şu an bozuk olan ayrı varlık sayısı:
// belirti veren servisler ve çağıranlarında hata görünen bağımlılık hedefleri.
func (d *detector) brokenOn(evs []problemcore.Event) map[string]int {
	topo := d.w.Topology(0)
	seen, out := map[string]bool{}, map[string]int{}
	for _, e := range evs {
		id := e.Entity
		if e.Target != "" {
			id = e.Target
		}
		if e.State != problemcore.StOpen || e.CleanRun > 0 || !e.Opens || seen[id] {
			continue
		}
		seen[id] = true
		up := map[string]bool{}
		for level := []string{id}; len(level) > 0; {
			var next []string
			for _, x := range level {
				for _, p := range topo.Parents(x) {
					if !up[p] {
						up[p] = true
						next = append(next, p)
					}
				}
			}
			level = next
		}
		for p := range up {
			if k := d.ents[p].Kind; k == "node" || k == "host" {
				out[p]++
			}
		}
	}
	return out
}

func (d *detector) factEvents(minute int, blind []problemcore.Scope, broken map[string]int) []problemcore.Event {
	var out []problemcore.Event
	for _, f := range d.w.Facts(minute) {
		k := factKey{f.Kind, f.Entity, f.Detail}
		if f.Kind == sim.FactOOM {
			k.detail = "" // pod'lar iş yükünde toplanır
		}
		st := d.byFact[k]
		if st == nil {
			st = &factState{factKey: k}
			d.byFact[k] = st
			d.facts = append(d.facts, st)
		}
		st.spans = append(st.spans, [2]int{f.Minute, f.Minute + f.DurMin})
		st.pods = append(st.pods, f.Detail)
		if f.Kind == sim.FactDeploy || f.Kind == sim.FactException {
			out = append(out, d.info(f))
		}
	}
	for _, f := range d.facts {
		ent := d.ents[f.entity]
		if f.kind != sim.FactSourceCut && frozen(blind, d.w.Source(f.entity), ent.Cluster) {
			continue
		}
		switch f.kind {
		case sim.FactOOM, sim.FactCrash:
			d.counted(f, minute, &out)
		default:
			if r, ok := ruleOfFact(f.factKey); ok {
				if ent.Kind == "node" || ent.Kind == "host" {
					r.window, r.need = detect.DownEvidence(r.window, r.need, broken[f.entity])
				}
				d.lasting(f, r, minute, &out)
			}
		}
	}
	slices.SortStableFunc(out, func(a, b problemcore.Event) int { return cmp.Compare(a.ID, b.ID) })
	return out
}

func (d *detector) factEvent(f *factState, ep *episode, measure string, class problemcore.Class, opens bool) problemcore.Event {
	ent := d.ents[f.entity]
	e := problemcore.Event{ID: ep.id, Entity: f.entity, Kind: ent.Kind, Cluster: ent.Cluster, Service: ent.Service,
		Source: d.w.Source(f.entity), Measure: measure, Class: class, Opens: opens, Chronic: ep.chronic, StartNs: ep.start}
	if f.kind == sim.FactSourceCut { // varlık değil kaynak: her kaynak × cluster ayrı kayıt
		e.Entity, e.Kind, e.Cluster, e.Source = "source:"+strings.Trim(f.entity+"/"+f.detail, "/"), "source", f.detail, f.entity
	}
	return e
}

// info — anlık bilgi olayı; kaynağa kapanmış olarak düşer.
func (d *detector) info(f sim.Fact) problemcore.Event {
	ent := d.ents[f.Entity]
	m := problemcore.MDeploy
	if f.Kind == sim.FactException {
		m = problemcore.MException
	}
	at := d.at(f.Minute)
	return problemcore.Event{ID: fmt.Sprintf("%s|%s|%s|%d", f.Entity, m, f.Detail, at/minuteNs), Entity: f.Entity, Kind: ent.Kind,
		Cluster: ent.Cluster, Service: ent.Service, Source: "ch", Measure: m, Class: problemcore.ClsInfo,
		State: problemcore.StClosed, StartNs: at, LastNs: at, EndNs: at}
}

// lasting — süren olgu (hazır pod yok, node hazır değil, kaynak baskısı).
func (d *detector) lasting(f *factState, r factRule, minute int, out *[]problemcore.Event) {
	hits, first := 0, minute
	for m := minute; m > minute-r.window; m-- {
		if f.activeAt(m) {
			hits++
			first = m
		}
	}
	now := f.activeAt(minute)
	if !f.ep.open {
		if hits < r.need || !now {
			return
		}
		for f.activeAt(first - 1) {
			first--
		}
		f.ep.begin(f.entity+"|"+r.measure+"|"+f.detail, d.at(first))
	}
	e := d.factEvent(f, &f.ep, r.measure, r.class, r.opens)
	e.LastNs = d.at(minute + 1)
	e.Chronic = e.Chronic || e.LastNs-e.StartNs >= 1440*minuteNs
	for m := minute; m > minute-r.clean && !f.activeAt(m); m-- {
		e.CleanRun++
	}
	if e.CleanRun >= r.clean {
		e.State = problemcore.StClean
		f.ep.finish(e.LastNs)
	}
	*out = append(*out, e)
}

// counted — sayaç tabanlı kurallar: OOM (tek kill kaynak olayı, döngü hata; son
// kill'den 30 dk sonra kapanır) ve çökme (15 dk'da ≥ 3; 10 dk çökmesiz
// kapanır). Kapanışa dek CleanRun 0'dır: teyit bu olayları elemez.
func (d *detector) counted(f *factState, minute int, out *[]problemcore.Event) {
	window, quiet := 15, 10
	if f.kind == sim.FactOOM {
		window, quiet = 30, 30
	}
	n, first, last := 0, 0, -1<<30
	pods := map[string]bool{}
	for i, s := range f.spans {
		last = max(last, s[0])
		if s[0] > minute-window {
			if n == 0 {
				first = s[0]
			}
			n++
			pods[f.pods[i]] = true
		}
	}
	measure, class, fire := problemcore.MCrash, problemcore.ClsError, n >= 3
	if f.kind == sim.FactOOM {
		measure, fire = problemcore.MOOM, n >= 1
		total := d.podsOf(f.entity)
		f.loop = n >= 3 || (total > 0 && 2*len(pods) >= total) || (f.loop && f.ep.open)
		if !f.loop {
			class = problemcore.ClsResource
		}
	}
	if !f.ep.open {
		if !fire {
			return
		}
		f.ep.begin(f.entity+"|"+measure+"|"+f.detail, d.at(first))
	}
	e := d.factEvent(f, &f.ep, measure, class, true)
	e.LastNs = d.at(minute + 1)
	if minute-last >= quiet {
		e.State, e.CleanRun = problemcore.StClean, minute-last
		f.ep.finish(e.LastNs)
	}
	*out = append(*out, e)
}

func (d *detector) podsOf(workload string) int {
	topo := d.w.Topology(0)
	for _, node := range topo.Parents(workload) {
		if _, total, ok := topo.PodShare("svc:"+d.ents[workload].Service, node); ok {
			return total
		}
	}
	return 0
}
