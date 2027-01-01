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

	blindMax = 180

	floorRate = 0.001 // olağan hata oranının tabanı (§2.2)

	earlyShare = .6 // bir dakika paylı okumada gelmiş olan isteklerin payı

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
	heavy   bool
	past    bool // ağır dizi açılmadan bitti (detect.Quick)
	tally   detect.Tally
	worst   float64
	slow    bool // 30 dakikalık toplam açtı (detect.Steady)
}

// count — arızanın başarısız istek sayıları.
func (ep *episode) count(e *problemcore.Event, ring []detect.Sample, clean int) {
	total, worst := ep.tally.Add(ring, ep.start/minuteNs, e.LastNs/minuteNs, clean)
	ep.worst = max(ep.worst, worst)
	e.FailedTotal, e.FailedPeak = total, ep.worst
}

// flags — hızlı yolun olaya işlenmesi.
func (ep *episode) flags(e *problemcore.Event, v detect.Verdict) {
	ep.heavy = ep.heavy || v.Heavy
	ep.past = ep.past && (v.Past || !v.Fire)
	e.Heavy, e.Past, e.Sure = ep.heavy, ep.past, v.Sure
}

func (ep *episode) begin(key string, start int64) {
	ep.chronic = ep.ended > 0 && start-ep.ended < 1440*minuteNs
	ep.open, ep.start, ep.peak, ep.heavy, ep.past = true, start, 0, false, false
	ep.tally, ep.worst, ep.slow = detect.Tally{}, 0, false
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
	long    []detect.Sample // yalnız servis hata oranı: son detect.LongRing dakika
	ep      episode
	cut     episode // yalnız lag: ölçüm kesildi
	blind   int     // art arda ölçülemeyen dakika
	spread  float64 // geçmiş oynaklık; −1 = henüz okunmadı
}

type factKey struct{ kind, entity, detail string }

type factState struct {
	factKey
	spans [][2]int     // [from, to) dakikaları
	hits  []detect.Hit // sayılan olgular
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
	failing map[string]bool // hata olayı açık servisler
	hung    detect.Hung     // yük düşüşü + çağıranda hata → erişilemez
}

func newDetector(w *sim.World, denied string) *detector {
	d := &detector{w: w, denied: denied, startNs: w.Start().UnixNano(), ents: map[string]sim.Entity{},
		loads: map[string]*series{}, byFact: map[factKey]*factState{}}
	for _, e := range w.Entities() {
		d.ents[e.ID] = e
		for _, m := range w.Measures(e.ID) {
			s := &series{ent: e, source: w.Source(e.ID), key: m, spread: -1}
			s.measure, s.target = sim.SplitMeasure(m)
			for i := -ringSize; i < 0; i++ {
				s.ring = append(s.ring, w.Minute(e.ID, m, i))
			}
			if m == problemcore.MErr && e.Kind == "service" {
				for i := -detect.LongRing; i < 0; i++ {
					s.long = append(s.long, w.Minute(e.ID, m, i))
				}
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
//
// early: bir sonraki dakika (eksik de olsa) okunabilir.
func (d *detector) tick(minute int, early bool) []problemcore.Event {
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
		if n := len(s.long); n > 0 {
			copy(s.long, s.long[1:])
			s.long[n-1] = s.ring[ringSize-1]
		}
	})
	// Bağımlılık çağıranından sonra: aynı tikte onunla birlikte ateşleyebilir.
	var evs []problemcore.Event
	d.failing = map[string]bool{}
	for _, deps := range []bool{false, true} {
		clear(parts)
		each(func(s *series, out *[]problemcore.Event) {
			switch {
			case (s.target != "") != deps:
			case !frozen(blind, s.source, s.ent.Cluster):
				s.blind = 0
				d.judge(s, minute, early, out)
			default:
				if s.blind++; s.blind >= blindMax && s.ep.open {
					s.ep.finish(d.at(minute + 1))
				}
			}
		})
		for _, p := range parts {
			for i := range p {
				if p[i].Measure == problemcore.MErr && p[i].Kind == "service" && p[i].State == problemcore.StOpen {
					d.failing[p[i].Entity] = true
				}
			}
			evs = append(evs, p...)
		}
	}
	evs = append(evs, d.factEvents(minute, blind, detect.BrokenOn(evs, d.w.Topology(0), func(id string) string { return d.ents[id].Kind }))...)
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
func (d *detector) judge(s *series, minute int, early bool, out *[]problemcore.Event) {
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
		v = detect.Absolute(s.ring, pool)
	default:
		if s.ent.Kind == "endpoint" && !s.ep.open && !detect.EndpointEligible(last.Load, d.serviceLoad(s.ent.Service)) {
			return
		}
		rule := s.measure
		if rule == sim.M4xx {
			rule = detect.M4xx
		}
		v = detect.Decide(rule, s.ring, base, detect.Pool{})
		if s.ep.open || detect.NeedPool(s.ring, v) { // havuz yalnız sonucu değiştirebilecekken okunur
			pool = d.w.Pool(s.ent.ID, s.key, minute)
			if r, _ := detect.RuleOf(rule); r.Tail {
				pool.Spread = d.spreadOf(s)
			}
			v = d.quick(s, minute, early, detect.Decide(rule, s.ring, base, pool), pool)
		}
		if s.long != nil {
			rate := max(base, floorRate)
			if s.ep.open {
				v = detect.Patient(s.since(d.at(minute+1), s.ep.start), v, base, rate, s.ep.slow)
			} else if v = detect.Steady(rule, s.since(d.at(minute+1), s.ep.ended), v, rate, func() float64 { return d.spreadOf(s) }); v.Slow {
				pool = d.w.Pool(s.ent.ID, s.key, minute)
			}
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
		if v.Slow {
			n = len(s.since(end, s.ep.ended))
		}
		s.ep.begin(s.ent.ID+"|"+s.key, detect.RunStart(time.Unix(0, end), n, v.Onset, 0))
		s.ep.past, s.ep.slow = v.Past, v.Slow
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
	s.ep.flags(&e, v)
	s.ep.peak = max(s.ep.peak, v.Peak, e.Observed)
	e.Peak = s.ep.peak
	if s.measure == problemcore.MLoad {
		e.Peak = v.Peak // düşüşte en küçük değer
	}
	e.LastNs, e.CleanRun = end, v.CleanRun
	if class == problemcore.ClsError {
		ring := s.ring
		if s.long != nil {
			ring = s.long
		}
		if s.ep.count(&e, ring, v.CleanRun); s.ep.slow && !v.Fire {
			e.Observed = detect.Recent(s.long)
		}
	}
	switch {
	case !last.OK:
		e.State = problemcore.StBlind
	case v.CleanRun >= closeClean:
		e.State = problemcore.StClean
		s.ep.finish(end)
	}
	*out = append(*out, e)
}

// since — uzun halkanın from'dan (unix ns; 0 = hepsi) sonrası.
func (s *series) since(end, from int64) []detect.Sample {
	if from == 0 {
		return s.long
	}
	return detect.Since(s.long, (end-from)/minuteNs)
}

func (d *detector) spreadOf(s *series) float64 {
	if s.spread < 0 {
		s.spread = detect.Spread(d.w.Past(s.ent.ID, s.key))
	}
	return s.spread
}

// quick — ağır arızanın hızlı yolu; sıra problemdetect.judgeErr ile aynı.
func (d *detector) quick(s *series, minute int, early bool, v detect.Verdict, pool detect.Pool) detect.Verdict {
	v = detect.Quick(s.measure, s.ring, detect.Early{}, v, pool, s.ep.open)
	switch {
	case s.target != "" && d.failing[s.ent.ID]:
		return detect.Linked(s.measure, s.ring, v, pool)
	case early && s.ent.Kind == "service" && s.measure == problemcore.MErr && !(s.ep.open && !s.ep.past) && detect.Suspect(s.measure, s.ring, v, pool):
		next := d.w.Minute(s.ent.ID, s.key, minute+1)
		next.Load, next.Failed = next.Load*earlyShare, next.Failed*earlyShare
		return detect.Quick(s.measure, s.ring, next, v, pool, s.ep.open)
	}
	return v
}

func (d *detector) serviceLoad(service string) float64 {
	if s := d.loads["svc:"+service]; s != nil {
		return s.ring[ringSize-1].Load
	}
	return 0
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

// hungServices — erişilemeyen servisler (karar 4b); burada Problem açarlar.
func (d *detector) hungServices(minute int, evs []problemcore.Event) []problemcore.Event {
	if d.denied == "4" {
		return nil
	}
	out := d.hung.Step(evs, d.at(minute+1))
	for i := range out {
		out[i].Opens = true
	}
	return out
}

// ---- olgular

// factRule — olgunun ölçüsü ve kanıt süresi.
type factRule struct {
	measure string
	class   problemcore.Class
	opens   bool
	detect.FactRule
}

func ruleOfFact(k factKey) (factRule, bool) {
	rule := func(window, need, clean int) detect.FactRule {
		return detect.FactRule{Window: window, Need: need, Clean: clean}
	}
	switch k.kind {
	case sim.FactNodeNotReady:
		return factRule{problemcore.MNodeNotReady, problemcore.ClsUnavail, true, rule(20, 10, 10)}, true
	case sim.FactWorkloadDown:
		return factRule{problemcore.MWorkloadDown, problemcore.ClsUnavail, true, detect.WorkloadDownRule}, true
	case sim.FactHostService:
		return factRule{problemcore.MHostService, problemcore.ClsUnavail, true, rule(10, 10, 10)}, true
	case sim.FactSourceCut:
		return factRule{problemcore.MSourceCut, problemcore.ClsMonitor, true, rule(1, 1, closeClean)}, true
	case sim.FactResource:
		r := factRule{k.detail, problemcore.ClsResource, false, rule(5, 5, closeClean)}
		switch k.detail {
		case sim.ResPool:
			r.Window, r.Need = 1, 1
		case sim.ResThrottle:
			r.Window, r.Need = 30, 25
		case sim.ResDisk: // dolmak üzere: tek başına açar
			r.opens, r.Window, r.Need = true, 1, 1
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
		st.hits = append(st.hits, detect.Hit{Minute: f.Minute, Pod: f.Detail})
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
					r.Window, r.Need = detect.DownEvidence(r.Window, r.Need, broken[f.entity])
				}
				d.lasting(f, r, minute, &out)
			}
		}
	}
	slices.SortStableFunc(out, func(a, b problemcore.Event) int { return cmp.Compare(a.ID, b.ID) })
	return out
}

func (d *detector) factEvent(f *factState, ep *episode, measure string, class problemcore.Class, opens bool, minute int) problemcore.Event {
	ent := d.ents[f.entity]
	e := problemcore.Event{ID: ep.id, Entity: f.entity, Kind: ent.Kind, Cluster: ent.Cluster, Service: ent.Service,
		Source: d.w.Source(f.entity), Measure: measure, Class: class, Opens: opens, Chronic: ep.chronic, StartNs: ep.start}
	if ent.Kind == "workload" {
		e.Opens = opens && ent.Profile != sim.ProfilePlatform
		if svc := "svc:" + ent.Service; d.loads[svc] != nil && measure == problemcore.MWorkloadDown {
			if usual, ok := d.w.Baseline(svc, problemcore.MLoad, minute); ok {
				e.Affected = detect.LostLoad(usual, d.serviceLoad(ent.Service))
			}
		}
	}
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
	v := detect.Lasting(func(back int) detect.FactState {
		if f.activeAt(minute - back) {
			return detect.FactOn
		}
		return detect.FactOff
	}, r.FactRule)
	if !f.ep.open {
		if !v.Fire {
			return
		}
		f.ep.begin(f.entity+"|"+r.measure+"|"+f.detail, d.at(minute-v.Since))
	}
	e := d.factEvent(f, &f.ep, r.measure, r.class, r.opens, minute)
	e.LastNs = d.at(minute + 1)
	e.Chronic = e.Chronic || e.LastNs-e.StartNs >= 1440*minuteNs
	e.CleanRun = v.CleanRun
	if v.Clear {
		e.State = problemcore.StClean
		f.ep.finish(e.LastNs)
	}
	*out = append(*out, e)
}

// counted — sayaç tabanlı kurallar: OOM (tek kill kaynak olayı, döngü hata; son
// kill'den 30 dk sonra kapanır) ve çökme (15 dk'da ≥ 3; 10 dk çökmesiz
// kapanır). Kapanışa dek CleanRun 0'dır: teyit bu olayları elemez.
func (d *detector) counted(f *factState, minute int, out *[]problemcore.Event) {
	rule, measure, class := detect.CrashRule, problemcore.MCrash, problemcore.ClsError
	if f.kind == sim.FactOOM {
		rule, measure = detect.OOMRule, problemcore.MOOM
	}
	c := rule.Count(f.hits, minute)
	if f.kind == sim.FactOOM {
		f.loop = detect.OOMLoop(c.N, c.Pods, d.podsOf(f.entity)) || (f.loop && f.ep.open)
		if !f.loop {
			class = problemcore.ClsResource
		}
	}
	if !f.ep.open {
		if !rule.Fire(c.N) {
			return
		}
		f.ep.begin(f.entity+"|"+measure+"|"+f.detail, d.at(c.First))
	}
	e := d.factEvent(f, &f.ep, measure, class, true, minute)
	e.LastNs = d.at(minute + 1)
	if rule.Clear(c.Quiet) {
		e.State, e.CleanRun = problemcore.StClean, c.Quiet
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
