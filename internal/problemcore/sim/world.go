package sim

import (
	"math"
	"slices"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/problemcore"
	"github.com/cilcenk/coremetry/internal/problemcore/detect"
)

// Dünyanın okunuşu (kabul koşucusu için):
//
//   - Dakika m, [m, m+1) aralığıdır; eksi dakikalar dünya öncesidir ve okunur.
//   - Bağımlılık serisi çağıranın üstündedir; hedef ölçü adına yazılır:
//     DepMeasure(problemcore.MDepErr, "db:x"). Measures(varlık) hepsini sayar.
//   - Facts(0) dünya başlamadan önce başlayıp süren olguları da döndürür
//     (Minute eksi). Olgu hamdır: "10 dk hazır pod yok" gibi kanıt süreleri
//     tespit tarafının işidir.
//   - Süre yüzdelikleri ms, hata 0..1, yük istek/dk, lag kayıt.
const (
	ProfileBatch    = "batch"
	ProfilePlatform = "platform" // küme bileşeni: telemetrisi yok, kullanıcıya bağı ölçülmüyor

	SourceVM     = "vm"
	SourceThanos = "thanos"

	// M4xx — yalnız kanıt olan ek ölçü (§2.3); çekirdekte sabiti yok.
	M4xx = "http_4xx_rate"
)

// Olgu türleri. Son ikisi types.go'daki listede yok: kaynak baskısı ve havuz
// çökmesi için ad gerekiyordu.
const (
	FactDeploy       = "deploy"
	FactException    = "exception_new"
	FactOOM          = "oom_kill"
	FactNodeNotReady = "node_notready"
	FactWorkloadDown = "workload_down"
	FactHostService  = "host_service_down"
	FactMaintenance  = "maintenance"
	FactSourceCut    = "source_cut" // Entity = kaynak, Detail = cluster
	FactSeriesCut    = "series_cut"
	FactResource     = "resource_pressure" // Detail: Res… sabitlerinden biri
	FactCrash        = "crash"             // Detail = çöken bileşen
)

// Kaynak baskısı ayrıntıları (FactResource.Detail).
const (
	ResPool     = "pool"
	ResThrottle = "cpu_throttle"
	ResGC       = "gc"
	ResDisk     = "disk"
)

const depSep = "@"

// DepMeasure — çağıranın hedefe ait bağımlılık serisinin ölçü adı.
func DepMeasure(measure, target string) string { return measure + depSep + target }

// SplitMeasure — DepMeasure'ın tersi; bağımlılık değilse target "".
func SplitMeasure(m string) (measure, target string) {
	measure, target, _ = strings.Cut(m, depSep)
	return measure, target
}

// Incident — dünyaya konan arıza. Dakikalar kesirli ve kayma dahildir.
// Tespit süresi DetectFrom'dan (OOM'da 3. kill), kapanış süresi End'den ölçülür.
type Incident struct {
	Root       string // "" = belge varlık adı vermiyor
	Start, End float64
	DetectFrom float64
}

type queueSpec struct {
	flow    uint64
	base    float64
	produce float64 // kayıt/dk
	rates   bool
	// capacity — birikme varken sağlıklı tüketicinin hızı (kayıt/dk). 0: tüketici
	// birikmeyi eritmiyor, hız lag eğrisinden çıkar.
	capacity float64
	knots    []knot // parça parça doğrusal lag; uçlarda sabit
	cutFrom  float64
	cutTo    float64
}

type knot struct{ at, lag float64 }

func (q *queueSpec) level(at float64) float64 {
	if len(q.knots) == 0 {
		return q.base
	}
	if at <= q.knots[0].at {
		return q.knots[0].lag
	}
	for i := 1; i < len(q.knots); i++ {
		a, b := q.knots[i-1], q.knots[i]
		if at < b.at {
			return a.lag + (b.lag-a.lag)*(at-a.at)/(b.at-a.at)
		}
	}
	return q.knots[len(q.knots)-1].lag
}

type node struct {
	ent    Entity
	source string
	flow   *flow
	edges  map[string]*flow
	edgeTo []string // sıralı
	queue  *queueSpec
}

// cut — kaynağın veri vermediği aralık. known = motor kesintiyi görüyor.
type cut struct {
	source, cluster string
	from, to        float64
	known           bool
}

// World — bir senaryonun dünyası. Kurulduktan sonra değişmez; eşzamanlı okunur.
type World struct {
	sc        Scenario
	seed      uint64
	start     time.Time
	local     int64 // başlangıcın yerel dakikası
	order     []Entity
	nodes     map[string]*node
	facts     []Fact
	cuts      []cut
	incidents []Incident
	history   map[string][]problemcore.Episode
	topo      *topology
	holidays  map[int64]bool
}

// Start — 0. dakikanın zamanı.
func (w *World) Start() time.Time { return w.start }

// Incidents — dünyadaki arızalar, başlangıç sırasıyla.
func (w *World) Incidents() []Incident { return slices.Clone(w.incidents) }

// History — dünya başlamadan önceki bölümler (sık tekrar geçmişi). Magnitude =
// gözlenen ÷ taban.
func (w *World) History(entity string) []problemcore.Episode {
	return slices.Clone(w.history[entity])
}

// Entities — varlıklar, kuruluş sırasıyla.
func (w *World) Entities() []Entity { return slices.Clone(w.order) }

// Measures — varlığın serileri; bağımlılıklar hedefiyle.
func (w *World) Measures(entity string) []string {
	n := w.nodes[entity]
	if n == nil {
		return nil
	}
	var out []string
	if f := n.flow; f != nil {
		out = append(out, problemcore.MErr, problemcore.MMedian, problemcore.MP90, problemcore.MLoad)
		if f.http4xx > 0 {
			out = append(out, M4xx)
		}
	}
	for _, t := range n.edgeTo {
		if f := n.edges[t]; f != nil {
			if f.hasErr {
				out = append(out, DepMeasure(problemcore.MDepErr, t))
			}
			if f.hasLat {
				out = append(out, DepMeasure(problemcore.MDepLat, t))
			}
		}
	}
	if n.queue != nil {
		out = append(out, problemcore.MLag)
	}
	return out
}

// Source — varlığın ölçüldüğü kaynak (problemcore.Event.Source, Scope.Source).
func (w *World) Source(entity string) string {
	if n := w.nodes[entity]; n != nil {
		return n.source
	}
	return ""
}

// Blind — o dakikada motorun kesildiğini gördüğü kapsamlar.
func (w *World) Blind(minute int) []problemcore.Scope {
	var out []problemcore.Scope
	for _, c := range w.cuts {
		if c.known && overlaps(c.from, c.to, minute) {
			out = append(out, problemcore.Scope{Source: c.source, Cluster: c.cluster})
		}
	}
	return out
}

func overlaps(from, to float64, minute int) bool {
	return from < float64(minute+1) && to > float64(minute)
}

func (w *World) unmeasured(n *node, minute int) bool {
	for _, c := range w.cuts {
		if c.source == n.source && (c.cluster == "" || c.cluster == n.ent.Cluster) && overlaps(c.from, c.to, minute) {
			return true
		}
	}
	return n.queue != nil && overlaps(n.queue.cutFrom, n.queue.cutTo, minute)
}

func (w *World) curve(n *node, f *flow, minute int) float64 {
	if f.flat {
		return 1
	}
	return curveAt(w.local+int64(minute), n.ent.Profile, func(d int64) bool { return w.holidays[d] })
}

// find — ölçünün akışı; seri yoksa nil.
func (n *node) find(measure string) (*flow, string) {
	m, target := SplitMeasure(measure)
	if target == "" {
		switch m {
		case problemcore.MErr, problemcore.MMedian, problemcore.MP90, problemcore.MLoad:
			return n.flow, m
		case M4xx:
			if n.flow != nil && n.flow.http4xx > 0 {
				return n.flow, m
			}
		}
		return nil, m
	}
	f := n.edges[target]
	if f != nil && (m == problemcore.MDepErr && f.hasErr || m == problemcore.MDepLat && f.hasLat) {
		return f, m
	}
	return nil, m
}

func quantileOf(measure string) float64 {
	switch measure {
	case problemcore.MMedian:
		return 0.50
	case problemcore.MP90:
		return 0.90
	}
	return 0.95 // bağımlılık süresi
}

// Minute — bir dakikalık örnek. İsteği olmayan dakikada oran ve süre
// ölçülmemiştir; yük 0 olarak ölçülür.
func (w *World) Minute(entity, measure string, minute int) detect.Sample {
	n := w.nodes[entity]
	if n == nil || w.unmeasured(n, minute) {
		return detect.Sample{}
	}
	if measure == problemcore.MLag {
		return w.lag(n, minute)
	}
	f, m := n.find(measure)
	if f == nil {
		return detect.Sample{}
	}
	var buf [8]seg
	segs := f.segments(buf[:0], w.seed, minute, w.curve(n, f, minute))
	calls := 0
	for _, s := range segs {
		calls += s.n
	}
	if f.one != nil && f.one.minute == minute {
		calls++
	}
	load := float64(calls)
	if m == problemcore.MLoad {
		return detect.Sample{Value: load, Load: load, OK: true}
	}
	if calls == 0 {
		return detect.Sample{}
	}
	switch m {
	case problemcore.MErr, problemcore.MDepErr:
		k := float64(f.failed(segs, w.seed, minute))
		return detect.Sample{Value: k / load, Load: load, Failed: k, OK: true}
	case M4xx:
		r := keyed(w.seed, f.idx, uint64(int64(minute)), ch4xx)
		k := float64(r.binomial(calls, f.http4xx))
		return detect.Sample{Value: k / load, Load: load, Failed: k, OK: true}
	}
	var h hist
	f.addLatency(&h, segs, w.seed, minute)
	v, ok := h.quantile(quantileOf(m))
	return detect.Sample{Value: v, Load: load, OK: ok}
}

func (w *World) lag(n *node, minute int) detect.Sample {
	q := n.queue
	if q == nil {
		return detect.Sample{}
	}
	r := keyed(w.seed, q.flow, uint64(int64(minute)), chLag)
	v := q.level(float64(minute + 1)) // dakika sonundaki gauge
	return detect.Sample{Value: math.Round(v * (1 + 0.006*(r.float()-0.5))), OK: true}
}

// Pool — minute ile biten 5 dakikanın havuzu; ölçülmemiş dakikalar girmez.
// Yalnız akış ölçülerinde anlamlıdır (lag ve yükte OK = false).
func (w *World) Pool(entity, measure string, minute int) detect.Pool {
	n := w.nodes[entity]
	if n == nil {
		return detect.Pool{}
	}
	f, m := n.find(measure)
	if f == nil || m == problemcore.MLoad {
		return detect.Pool{}
	}
	var p detect.Pool
	if m == problemcore.MErr || m == problemcore.MDepErr || m == M4xx {
		for i := minute - 4; i <= minute; i++ {
			if s := w.Minute(entity, measure, i); s.OK {
				p.Calls += s.Load
				p.Failed += s.Failed
			}
		}
		if p.Calls == 0 {
			return detect.Pool{}
		}
		p.Value, p.OK = p.Failed/p.Calls, true
		if b, ok := w.Baseline(entity, measure, minute); ok {
			p.Expected = max(b, 0.001) * p.Calls
		}
		return p
	}
	var h hist
	for i := minute - 4; i <= minute; i++ {
		if w.unmeasured(n, i) {
			continue
		}
		var buf [8]seg
		f.addLatency(&h, f.segments(buf[:0], w.seed, i, w.curve(n, f, i)), w.seed, i)
	}
	for _, c := range h {
		p.Calls += c
	}
	p.Value, p.OK = h.quantile(quantileOf(m))
	return p
}

// Past — dünya başlamadan önceki 3 günün art arda 5 dakikalık havuzları
// (detect.Spread girdisi). Yalnız hata ölçülerinde.
func (w *World) Past(entity, measure string) []detect.Pool {
	const days = 3
	out := make([]detect.Pool, 0, days*288)
	for m := -5 * days * 288; m < 0; m += 5 {
		out = append(out, w.Pool(entity, measure, m+4))
	}
	return out
}

// Baseline — arızasız beklenen değer: eğri dahil, bozulmalar hariç. Yeni
// serviste ok = false.
func (w *World) Baseline(entity, measure string, minute int) (float64, bool) {
	n := w.nodes[entity]
	if n == nil {
		return 0, false
	}
	if measure == problemcore.MLag {
		if n.queue == nil {
			return 0, false
		}
		return n.queue.base, true
	}
	f, m := n.find(measure)
	if f == nil || f.newborn {
		return 0, false
	}
	switch m {
	case problemcore.MErr, problemcore.MDepErr:
		return f.errBase * (1 + f.baseBias), true
	case M4xx:
		return f.http4xx, true
	case problemcore.MLoad:
		return f.rate * w.curve(n, f, minute), true
	case problemcore.MMedian:
		return f.q50, true
	case problemcore.MP90:
		return f.q90, true
	}
	return f.q95, true
}

// Rates — kuyruğun tüketim ve üretim hızı (kayıt/dk); lag'ın o dakikadaki
// değişimiyle tutarlıdır.
func (w *World) Rates(entity string, minute int) (consume, produce float64, ok bool) {
	n := w.nodes[entity]
	if n == nil || n.queue == nil || !n.queue.rates || w.unmeasured(n, minute) {
		return 0, 0, false
	}
	q := n.queue
	grow := q.level(float64(minute+1)) - q.level(float64(minute))
	if q.capacity > 0 && max(q.level(float64(minute)), q.level(float64(minute+1))) > q.base {
		return q.capacity, q.capacity + grow, true
	}
	produce = max(q.produce, grow)
	return produce - grow, produce, true
}

// Facts — o dakikada başlayan olgular; 0. dakikada daha önce başlayanlar da.
func (w *World) Facts(minute int) []Fact {
	var out []Fact
	for _, f := range w.facts {
		if f.Minute == minute || minute == 0 && f.Minute < 0 {
			out = append(out, f)
		}
	}
	return out
}

// Topology — varlık grafı. Arıza grafı değiştirmez: PodShare arıza öncesi
// yerleşimdir.
func (w *World) Topology(int) problemcore.Topology { return w.topo }

type pair struct{ a, b string }

type topology struct {
	callees  map[string][]string
	callers  map[string]int
	parents  map[string][]string
	measured map[pair]*flow
	share    map[pair][2]int
}

func (t *topology) Callees(e string) []string {
	c := t.callees[e]
	return slices.Clone(c[:min(len(c), 64)])
}

func (t *topology) Callers(e string) (int, bool) {
	n, ok := t.callers[e]
	return n, ok
}

func (t *topology) Parents(e string) []string { return slices.Clone(t.parents[e]) }

// Measured — yavaş hedef süre serisi, bozuk hedef hata serisi ister.
func (t *topology) Measured(caller, callee string, c problemcore.Class) bool {
	f := t.measured[pair{caller, callee}]
	if f == nil {
		return false
	}
	switch c {
	case problemcore.ClsSlow:
		return f.hasLat
	case problemcore.ClsError, problemcore.ClsUnavail:
		return f.hasErr
	}
	return f.hasErr || f.hasLat
}

func (t *topology) PodShare(service, node string) (onNode, total int, ok bool) {
	s, ok := t.share[pair{service, node}]
	return s[0], s[1], ok
}

func (t *topology) Truncated() bool { return false }
