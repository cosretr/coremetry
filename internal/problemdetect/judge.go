package problemdetect

// judge.go — servis serilerinin kararı ve olay bölümleri. Davranışın örneği
// problemcore/e2e'nin tespit kabuğudur: aynı kurallar, aynı kapanış.

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/entity"
	"github.com/cilcenk/coremetry/internal/ml"
	pc "github.com/cilcenk/coremetry/internal/problemcore"
	"github.com/cilcenk/coremetry/internal/problemcore/detect"
)

const (
	closeClean = 5   // ölçülmüş temiz dakika (§2.2)
	blindMax   = 180 // dakika; çekirdek de ölçülemeyen olayı bu süre taşır
	learnMax   = 720 // dakika; devralınan olayın öğrenmeyi beklediği en uzun süre
	lowLoad    = 10  // istek/dk; detect'in yargı tabanı
	chronicFor = 1440 * minuteNs
)

// epKey — olayın öznesi ve ölçüsü. Servis olaylarında ent ve sub boştur;
// bağımlılıkta sub "aile@hedef", rota, kuyruk ve iş yükünde ent varlık kimliğidir.
type epKey struct{ svc, measure, ent, sub string }

func svcKey(svc, measure string) epKey { return epKey{svc: svc, measure: measure} }

func (k epKey) entity() string {
	if k.ent != "" {
		return k.ent
	}
	return entity.ServiceID(k.svc)
}

// name — olay kimliğinin dakikasız hâli.
func (k epKey) name() string {
	s := k.entity() + "|" + k.measure
	if k.sub != "" {
		s += "@" + k.sub
	}
	return s
}

// red — servis düzeyi giriş ölçüsü.
func (k epKey) red() bool { return k.ent == "" && k.sub == "" && isRED(k.measure) }

func isRED(m string) bool { return m == pc.MErr || m == pc.MMedian || m == pc.MP90 || m == pc.MLoad }

// event — olayın değişmeyen alanları.
func (k epKey) event() pc.Event {
	e := pc.Event{Entity: k.entity(), Kind: "service", Service: k.svc, Measure: k.measure, Source: srcVM,
		Class: classOf(k.measure), Opens: opensAlone(k.measure)}
	_, e.TargetRaw, _ = strings.Cut(k.sub, "@")
	switch {
	case strings.HasPrefix(k.ent, queuePrefix):
		e.Kind = "queue" // devralınan olayda servis kimlikten; ölçülünce reading.svc
		e.Service, _, _ = strings.Cut(strings.TrimPrefix(k.ent, queuePrefix), "/")
	case strings.HasPrefix(k.ent, endpointPrefix):
		e.Kind = "endpoint" // servis, kuyruktaki gibi
		e.Service, _, _ = splitEndpoint(k.ent)
	case k.ent != "":
		ref, _ := entity.ParseID(k.ent)
		e.Kind, e.Source, e.Cluster, e.Namespace = "workload", srcThanos, ref.ClusterID, ref.Namespace
	}
	return e
}

// episode — bir serviste bir ölçünün açık tutulan olayı.
type episode struct {
	open    bool
	id      string
	start   int64 // unix ns
	ended   int64 // önceki bölümün kapanışı
	seen    int64 // son ölçülen dakikanın sonu
	chronic bool
	peak    float64
	fam     int  // olayı süren aile; −1 = devralındı, henüz bilinmiyor
	pending bool // mutlak kural açtı: karar 4 onaylanana dek Problem açmaz
	last    pc.Event
	adopted int64                 // devralındığı dakika; ilk ölçümde 0 olur
	refs    map[refKey][2]float64 // bölüm sürerken görülen son sağlam tabanlar
	spreads map[int]float64       // aile → son sağlam oynaklık
}

// refKey — taban ailesi ve günün saati (0–23); saat −1: son görülen.
type refKey struct{ fam, hour int }

// ref — açık olayın tabanı. Süren arızanın günleri ayıklandıkça geçmiş biter;
// olay o zaman bölüm sırasında aynı saat için görülen son tabanla yargılanır.
// Açık olmayan bölümde v ve ok olduğu gibi döner.
func (ep *episode) ref(fam int, hour int64, v [2]float64, ok bool) ([2]float64, bool) {
	if ep == nil || !ep.open || ep.pending {
		return v, ok
	}
	k := refKey{fam, int(hour / hourSec % 24)}
	if ok {
		if ep.refs == nil {
			ep.refs = map[refKey][2]float64{}
		}
		ep.refs[k], ep.refs[refKey{fam, -1}] = v, v
		return v, true
	}
	for _, k := range []refKey{k, {fam, -1}} {
		if v, ok := ep.refs[k]; ok {
			return v, true
		}
	}
	return v, false
}

// spreadIn — serinin oynaklığı; açık olayda geçmiş yetmiyorsa bölümün son sağlam
// değeri. ok false: göreli karar verilemez.
func (d *Detector) spreadIn(ep *episode, k seriesKey) (get func() float64, ok bool) {
	held := ep != nil && ep.open && !ep.pending
	if d.poolCount(k) >= minPools {
		return func() float64 {
			v := d.spreadOf(k)
			if held {
				if ep.spreads == nil {
					ep.spreads = map[int]float64{}
				}
				ep.spreads[k.fam] = v
			}
			return v
		}, true
	}
	if held {
		if v, has := ep.spreads[k.fam]; has {
			return func() float64 { return v }, true
		}
	}
	return nil, false
}

func (ep *episode) begin(key string, start int64) {
	*ep = episode{open: true, start: start, ended: ep.ended, fam: -1, id: fmt.Sprintf("%s|%d", key, start/minuteNs),
		chronic: ep.ended > 0 && start-ep.ended < chronicFor}
}

// view — bir servisin 12 dakikalık halkası.
type view struct {
	svc  string
	fam  int // yargılanan aile; −1 = halkada ölçüm yok
	pts  []point
	load []detect.Sample
}

type point struct {
	ok bool // servis o dakika ölçüldü (yükü 0 olabilir)
	ml.RTPoint
	fam int
}

// winner — servisin o dakikadaki RED ailesi (ilk n): pin sırasında isteği olan
// ilk aile. Üstteki aile okunamadıysa altına geçilmez: servisin orada verisi olup
// olmadığı bilinmez, HTTP tabanıyla gRPC süresi kıyaslanmaz.
func (fr *frame) winner(svc string, n int) point {
	zero := -1
	for i := range n {
		if !fr.rt[i].full() {
			return point{}
		}
		p, ok := fr.rt[i].m[svc]
		if ok && p.Load > 0 {
			return point{true, p, i}
		}
		if ok && zero < 0 {
			zero = i
		}
	}
	return point{ok: zero >= 0, fam: zero}
}

// views — son 12 dakikada satırı görülen ya da açık olayı olan servisler.
func (d *Detector) views(end int64) []view {
	set := map[string]bool{}
	for k, ep := range d.eps {
		if ep.open && k.red() {
			set[k.svc] = true
		}
	}
	frs := make([]*frame, ringSize)
	for i := range frs {
		frs[i] = d.frames[end-int64(ringSize-1-i)*minuteSec]
		if frs[i] == nil {
			continue
		}
		for f := range d.fams {
			for s := range frs[i].rt[f].m {
				set[s] = true
			}
		}
	}
	names := make([]string, 0, len(set))
	for s := range set {
		names = append(names, s)
	}
	slices.Sort(names)
	out := make([]view, 0, len(names))
	fams := make(map[string]int, len(names))
	for _, s := range names {
		v := view{svc: s, fam: -1, pts: make([]point, ringSize), load: make([]detect.Sample, ringSize)}
		for i, fr := range frs {
			if fr != nil {
				v.pts[i] = fr.winner(s, len(d.fams))
			}
		}
		for i := ringSize - 1; i >= 0 && v.fam < 0; i-- {
			if p := v.pts[i]; p.ok && p.Load > 0 {
				v.fam = p.fam
			}
		}
		// Yükü 0'a inen servis ölçülüyor: son bilinen ailesinde yargılanır.
		if old, known := d.lastFam[s]; v.fam < 0 && known {
			v.fam = old
		}
		for i := ringSize - 1; i >= 0 && v.fam < 0; i-- {
			if v.pts[i].ok {
				v.fam = v.pts[i].fam
			}
		}
		if v.fam >= 0 {
			fams[s] = v.fam
		}
		for i := range v.pts {
			p := &v.pts[i]
			if p.ok && p.Load > 0 && p.fam != v.fam { // aile değişti: iki ölçü kıyaslanmaz
				*p = point{}
			}
			v.load[i] = detect.Sample{Value: p.Load, Load: p.Load, OK: p.ok}
		}
		out = append(out, v)
	}
	d.lastFam = fams
	return out
}

func (v *view) last() point { return v.pts[ringSize-1] }

// arms — hata oranının kolları: servisin ailesi ve, başkaysa, giriş span'leri
// (200 dönen ama span'i hatalı servis). Her kol kendi tabanıyla yargılanır
// (ml/svc_error_source.go'daki kural).
func (d *Detector) arms(v *view) []int {
	if v.fam < 0 {
		return nil
	}
	out := []int{v.fam}
	sm := ml.SpanmetricsFamily()
	if sm < 0 || sm == v.fam {
		return out
	}
	for _, fr := range d.frames {
		if p, ok := fr.rt[sm].m[v.svc]; ok && p.Load > 0 {
			return append(out, sm)
		}
	}
	return out
}

// needFrom — oynaklığı okunacak aileler ve geçmişi yetmeyen seri olup olmadığı.
func (d *Detector) needFrom(views []view, r *run) {
	n := make([]int, len(d.fams))
	d.thin = false
	for i := range views {
		v := &views[i]
		for _, f := range d.arms(v) {
			n[f]++
			if v.last().Load >= lowLoad && !d.thin && d.poolCount(seriesKey{f, v.svc}) < minPools {
				d.thin = true
			}
		}
	}
	d.need = nil
	for f, c := range n {
		if c > 0 {
			d.need = append(d.need, f)
		}
	}
	slices.SortStableFunc(d.need, func(a, b int) int { return cmp.Compare(n[b], n[a]) })
}

// reading — bir ölçünün bu dakikadaki kararı.
type reading struct {
	fam      int
	v        detect.Verdict
	ring     []detect.Sample
	pool     detect.Pool
	base     float64
	absolute bool

	// Örnek halkası olmayan kararlar (iş yükü, havuz, kesilen lag).
	seen    bool   // bu dakika ölçüldü
	start   int64  // olay açılırsa başlangıcı (unix ns); 0 = halkadan
	closeAt int    // kapanış için temiz dakika; 0 = closeClean
	svc     string // rota, kuyruk ve iş yükü olayının servisi
	class   pc.Class
}

func (x *reading) lastOK() bool { return x.seen || (len(x.ring) == ringSize && x.ring[ringSize-1].OK) }

func (d *Detector) judge(views []view, r *run) ([]pc.Event, chstore.ProblemEngineCoverage) {
	c := chstore.ProblemEngineCoverage{Services: len(views)}
	var out []pc.Event
	hours := d.baseHours(r.hour())
	for i := range views {
		v := &views[i]
		base := d.baselineOf(seriesKey{v.fam, v.svc}, hours)
		learning, weak := d.judgeErr(v, r, hours, &out)
		d.judgeTime(v, r, base, &out)
		d.judgeLoad(v, r, base, &out)
		if !v.last().ok {
			continue
		}
		c.Measured++
		switch {
		case v.last().Load < lowLoad:
			c.LowLoad++
		case learning || (!base.respOK && !base.respRead):
			c.Learning++
		case weak || !base.respOK:
			c.NoBaseline++
		}
	}
	return out, c
}

// errRing — kolun dakika örnekleri. Ailenin durum etiketi yoksa ya da hata
// sorgusu o dakika okunamadıysa örnek ölçülmemiştir; okunduysa ve servisin
// satırı yoksa hata 0'dır.
func (d *Detector) errRing(v *view, fam int, end int64) []detect.Sample {
	out := make([]detect.Sample, ringSize)
	for i := range out {
		fr := d.frames[end-int64(ringSize-1-i)*minuteSec]
		if fr == nil || !v.pts[i].ok || !fr.er[fam].full() || fr.er[fam].gone {
			continue
		}
		p := fr.rt[fam].m[v.svc]
		if !fr.rt[fam].full() || !(p.Load > 0) {
			continue
		}
		failed := min(fr.er[fam].m[v.svc], p.Load)
		out[i] = detect.Sample{Value: failed / p.Load, Load: p.Load, Failed: failed, OK: true}
	}
	return out
}

func errPool(ring []detect.Sample) detect.Pool {
	var p detect.Pool
	for _, s := range ring[ringSize-poolMinutes:] {
		if s.OK {
			p.Calls, p.Failed = p.Calls+s.Load, p.Failed+s.Failed
		}
	}
	if p.Calls > 0 {
		p.Value, p.OK = p.Failed/p.Calls, true
	}
	return p
}

// judgeErr — iki koldan ihlal eden ve oranı yüksek olan olayı sürer. learning:
// göreli karar için geçmiş henüz okunuyor; weak: okundu ama yetmiyor.
func (d *Detector) judgeErr(v *view, r *run, hours []int64, out *[]pc.Event) (learning, weak bool) {
	ep := d.eps[svcKey(v.svc, pc.MErr)]
	open := ep != nil && ep.open
	arms := d.arms(v)
	var reads []*reading
	blind := len(arms) == 0
	for i, fam := range arms {
		k := seriesKey{fam, v.svc}
		x := &reading{fam: fam, ring: d.errRing(v, fam, r.end)}
		x.pool = errPool(x.ring)
		b := d.baselineOf(k, hours)
		base, has := ep.ref(fam, r.hour(), [2]float64{b.err}, b.errOK)
		if spread, pooled := d.spreadIn(ep, k); has && pooled {
			x.base = base[0]
			x.pool.Expected = max(x.base, floorRate) * x.pool.Calls
			if x.v = detect.Decide(pc.MErr, x.ring, x.base, detect.Pool{}); open || x.v.Violations >= 2 {
				x.pool.Spread = spread()
				x.v = detect.Decide(pc.MErr, x.ring, x.base, x.pool)
			}
			reads = append(reads, x)
			continue
		}
		if i == 0 {
			learning = !b.errOK && !b.errRead || b.errOK && !d.poolsRead(fam)
			weak = !learning
		}
		if open && !ep.pending { // göreli kuralla açıldı ya da devralındı
			blind = true
			continue
		}
		x.v, x.absolute = detect.Absolute(x.ring, x.pool), true
		reads = append(reads, x)
	}
	d.track(svcKey(v.svc, pc.MErr), pick(reads, ep, blind), r, out)
	return learning, weak
}

// poolsRead — ailenin geçmişten istenen dilimlerinin hepsi okundu.
func (d *Detector) poolsRead(fam int) bool { return len(d.slots[fam]) >= wantSlots }

// pick — olayı süren kol. Açık olayda ateşleyen yoksa olayı açan kol; o
// bilinmiyorsa (devralındı) ancak bütün kollar yargılanabiliyorsa en az temizi.
// nil = bu dakika karar yok.
func pick(reads []*reading, ep *episode, blind bool) *reading {
	var best *reading
	for _, x := range reads {
		if !x.v.Fire {
			continue
		}
		if best == nil || (best.absolute && !x.absolute) || (best.absolute == x.absolute && x.pool.Value > best.pool.Value) {
			best = x
		}
	}
	if best != nil || ep == nil || !ep.open {
		return best
	}
	for _, x := range reads {
		if x.fam == ep.fam {
			return x
		}
	}
	if blind || ep.fam >= 0 {
		return nil
	}
	for _, x := range reads {
		if best == nil || x.v.CleanRun < best.v.CleanRun {
			best = x
		}
	}
	return best
}

func (d *Detector) judgeTime(v *view, r *run, b baseline, out *[]pc.Event) {
	for i, measure := range []string{pc.MMedian, pc.MP90} {
		ep := d.eps[svcKey(v.svc, measure)]
		base, has := ep.ref(v.fam, r.hour(), [2]float64{b.p50, b.p90}, b.respOK)
		if !has {
			d.track(svcKey(v.svc, measure), nil, r, out)
			continue
		}
		x := &reading{fam: v.fam, base: base[0], ring: make([]detect.Sample, ringSize)}
		q := 0.5
		if measure == pc.MP90 {
			x.base, q = base[1], 0.9
		}
		for m, p := range v.pts {
			if p.ok && p.Load > 0 {
				x.ring[m] = detect.Sample{Value: p.Q[i], Load: p.Load, OK: true}
			}
		}
		x.v = detect.Decide(measure, x.ring, x.base, detect.Pool{})
		if (ep != nil && ep.open) || x.v.Violations >= 2 {
			var vs [][]ml.HistBucket
			for _, p := range v.pts[ringSize-poolMinutes:] {
				if p.ok && len(p.B) > 0 {
					vs = append(vs, p.B)
					x.pool.Calls += p.Load
				}
			}
			if len(vs) > 0 {
				x.pool.Value, x.pool.OK = ml.HistQuantile(q, ml.HistSum(vs))
			}
			x.v = detect.Decide(measure, x.ring, x.base, x.pool)
		}
		if !x.v.Fire && (ep == nil || !ep.open) {
			x = nil
		}
		d.track(svcKey(v.svc, measure), x, r, out)
	}
}

// judgeLoad — yalnız kanıt (karar 4). Toplu iş servisinde yük hiç yargılanmaz.
func (d *Detector) judgeLoad(v *view, r *run, b baseline, out *[]pc.Event) {
	if d.o.IsBatch != nil && d.o.IsBatch(v.svc) {
		delete(d.eps, svcKey(v.svc, pc.MLoad))
		return
	}
	ep := d.eps[svcKey(v.svc, pc.MLoad)]
	base, ok := b.load, b.loadOK
	if ep != nil && ep.open {
		// Süren yük değişimi tabandan ayıklanmaz, günler sonra kendi olağanı
		// olurdu: bölümün o saat için ilk gördüğü taban kalır.
		k := refKey{v.fam, int(r.hour() / hourSec % 24)}
		if old, has := ep.refs[k]; has {
			base, ok = old[0], true
		} else if ok {
			ep.ref(v.fam, r.hour(), [2]float64{base}, true)
		}
	}
	if !ok {
		d.track(svcKey(v.svc, pc.MLoad), nil, r, out)
		return
	}
	x := &reading{fam: v.fam, base: base, ring: v.load, v: detect.LoadShift(v.load, base, "")}
	if !x.v.Fire && (ep == nil || !ep.open) {
		x = nil
	}
	d.track(svcKey(v.svc, pc.MLoad), x, r, out)
}

func classOf(measure string) pc.Class {
	switch measure {
	case pc.MErr, pc.MDepErr, pc.MOOM, pc.MCrash:
		return pc.ClsError
	case pc.MWorkloadDown:
		return pc.ClsUnavail
	case pc.MPool:
		return pc.ClsResource
	case pc.MLoad:
		return pc.ClsInfo
	}
	return pc.ClsSlow
}

// opensAlone — ölçü tek başına Problem açar mı. Lag kesilmesi karar 10'u bekler.
func opensAlone(measure string) bool {
	return measure != pc.MLoad && measure != pc.MPool && measure != pc.MLagCut
}

// track — kararı olay bölümüne işler. x nil: karar verilemedi; açık olay
// ölçülemedi olarak taşınır, temiz sayılmaz.
func (d *Detector) track(key epKey, x *reading, r *run, out *[]pc.Event) {
	ep := d.eps[key]
	end := r.end * int64(time.Second)
	if ep == nil || !ep.open {
		if x == nil || !x.v.Fire || !x.lastOK() {
			return
		}
		if ep == nil {
			ep = &episode{}
			d.eps[key] = ep
		}
		start := x.start
		if start == 0 {
			start = detect.RunStart(time.Unix(r.end, 0), ringSize, x.v.Onset, 0)
		}
		ep.begin(key.name(), start)
		ep.pending = x.absolute
		d.noteOpen(key, ep)
	}
	if x == nil || !x.lastOK() {
		e := ep.last
		e.State = pc.StBlind
		if ep.adopted > 0 && end-ep.adopted < learnMax*minuteNs && d.learning(key, r.end) {
			ep.seen, e.Learning = end, true
		}
		if end-ep.seen > blindMax*minuteNs {
			d.finish(key, ep, ep.seen)
			e.State, e.EndNs, e.EndReason = pc.StClosed, max(ep.seen, ep.start), pc.ReasonBlind
		}
		*out = append(*out, e)
		return
	}
	ep.fam, ep.seen, ep.adopted = x.fam, end, 0
	if ep.pending && !x.absolute && x.v.Fire {
		ep.pending = false
		d.noteOpen(key, ep)
	}
	e := key.event()
	if x.svc != "" {
		e.Service = x.svc
	}
	if x.class != 0 {
		e.Class = x.class
	}
	e.ID, e.Opens, e.Chronic, e.StartNs, e.LastNs = ep.id, e.Opens && !ep.pending, ep.chronic, ep.start, end
	e.Base, e.Threshold, e.Observed, e.CleanRun = x.base, x.v.Threshold, x.v.Observed, x.v.CleanRun
	if len(x.ring) == ringSize {
		e.Load = x.ring[ringSize-1].Load
	}
	if x.pool.OK {
		e.Observed, e.Failed, e.Affected = x.pool.Value, x.pool.Failed, x.pool.Calls
		if e.Class == pc.ClsError {
			e.Affected = x.pool.Failed
		}
	}
	ep.peak = max(ep.peak, x.v.Peak, e.Observed)
	e.Peak = ep.peak
	if key.measure == pc.MLoad {
		e.Peak = x.v.Peak // düşüşte en küçük değer
	}
	ep.last = e
	if x.v.CleanRun >= cmp.Or(x.closeAt, closeClean) {
		e.State = pc.StClean
		d.finish(key, ep, end)
	}
	*out = append(*out, e)
}

// finish — bölümü kapatır. Problem açabilen bölüm kendi serisinin tabanına
// girmez.
func (d *Detector) finish(key epKey, ep *episode, at int64) {
	ep.open, ep.ended = false, at
	name := d.series(key, ep)
	if name == "" {
		return
	}
	d.own[name] = append(d.own[name], span{ep.start / int64(time.Second), at / int64(time.Second)})
	d.forgetSpread(name)
}

// series — olayın tabanına girmemesi gereken seri; "" = Problem açamayan ya da
// tabanı olmayan ölçü.
func (d *Detector) series(key epKey, ep *episode) string {
	switch {
	case ep.pending || key.measure == pc.MLoad:
	case key.red():
		return key.svc
	case key.measure == pc.MDepErr || key.measure == pc.MDepLat:
		_, target, _ := strings.Cut(key.sub, "@")
		return pairKey(key.svc, target)
	case strings.HasPrefix(key.ent, endpointPrefix):
		if x, ok := d.ep.routes[key.ent]; ok {
			return x.key()
		}
	case key.measure == pc.MLag:
		return topicKey(ep.last.Service, strings.TrimPrefix(key.ent, queueID(ep.last.Service, "")))
	}
	return ""
}

func (d *Detector) forgetSpread(name string) {
	for i := range d.slots {
		delete(d.spread, seriesKey{i, name})
	}
}

// markOpen — açık olayların serileri, tik başında.
func (d *Detector) markOpen() {
	d.open = map[string]int64{}
	for key, ep := range d.eps {
		if ep.open {
			if name := d.series(key, ep); name != "" {
				start := ep.start / int64(time.Second)
				if old, ok := d.open[name]; ok {
					start = min(start, old)
				}
				d.open[name] = start
			}
		}
	}
}

// noteOpen — bu tikte açılan bölüm: oynaklık arızasız yeniden hesaplanır.
func (d *Detector) noteOpen(key epKey, ep *episode) {
	if name := d.series(key, ep); name != "" {
		if _, ok := d.open[name]; !ok {
			d.open[name] = ep.start / int64(time.Second)
		}
		d.forgetSpread(name)
	}
}

// learning — ölçünün geçmişi hâlâ okunuyor.
func (d *Detector) learning(key epKey, end int64) bool {
	hours := d.baseHours((end - 1) / hourSec * hourSec)
	reading := func(l []int64, full func(fr *frame) bool) bool {
		return slices.ContainsFunc(l, func(h int64) bool { fr := d.hours[h]; return fr == nil || !full(fr) })
	}
	fam := func(id int, status, counts bool) bool {
		return counts && status && !d.poolsRead(id) || reading(hours, func(fr *frame) bool { return fr.rt[id].full() && (!counts || !status || fr.er[id].full()) })
	}
	switch {
	case key.red():
		return slices.ContainsFunc(d.need, func(i int) bool {
			f := d.fams[i]
			return f.state == famPresent && fam(i, f.status != "", key.measure == pc.MErr)
		})
	case key.measure == pc.MDepErr || key.measure == pc.MDepLat:
		id, _, _ := strings.Cut(key.sub, "@")
		return slices.ContainsFunc(d.presentDeps(), func(f *depFam) bool {
			if f.f.ID != id {
				return false
			}
			if key.measure == pc.MDepErr {
				return fam(f.id, true, true)
			}
			return reading(hours[:min(latDays, len(hours))], func(fr *frame) bool { return fr.lat[f.id-len(d.fams)].full() })
		})
	case strings.HasPrefix(key.ent, endpointPrefix):
		x, known := d.ep.routes[key.ent]
		return slices.ContainsFunc(d.epFamilies(), func(f *family) bool {
			return (!known || x.fam == f.idx) && fam(d.epID(f.idx), f.status != "", key.measure == pc.MErr)
		})
	case key.measure == pc.MLag:
		return d.lagSrc.state == famPresent && reading(hours, func(fr *frame) bool { return fr.lag.full() })
	}
	return false
}

// countPending — onay bekleyen kuralların (karar 4 ve 10) açık olayları.
func (d *Detector) countPending(res *Result) {
	ids := map[string]bool{}
	for k, ep := range d.eps {
		if ep.open && (ep.pending || k.measure == pc.MLagCut) {
			ids[ep.id] = true
		}
	}
	for _, e := range res.Events {
		if e.State == pc.StOpen && ids[e.ID] {
			res.Coverage.Pending++
		}
	}
}

// Adopt — lider devri: önceki liderin açık olaylarının kimlikleri (dizinden).
// Öğrenme bitip karar verilene dek ölçülemedi olarak taşınırlar; sonra aynı
// kimlikle sürer ya da kapanırlar. Bize ait olmayan kimlik atlanır.
func (d *Detector) Adopt(ids []string, now time.Time) {
	d.mu.Lock()
	defer d.mu.Unlock()
	end := now.Add(-dataLag).Truncate(time.Minute).UnixNano()
	for _, id := range ids {
		key, start, ok := parseID(id)
		if !ok {
			continue
		}
		if ep := d.eps[key]; ep != nil && ep.open {
			continue
		}
		e := key.event()
		e.ID, e.StartNs, e.LastNs, e.Label = id, start, max(end, start), carriedLabel(key.measure)
		d.eps[key] = &episode{open: true, id: id, start: start, seen: end, fam: -1, last: e, adopted: end}
		if e.Kind == "workload" {
			d.adoptWorkload(key, end)
		}
	}
}

// carriedLabel — ölçümü henüz olmayan devralınmış olayın başlığı; değer
// uydurulmaz.
func carriedLabel(measure string) string {
	what := "yavaşlama"
	switch measure {
	case pc.MErr:
		what = "hata oranı artışı"
	case pc.MDepErr:
		what = "bağımlılık hatası"
	case pc.MDepLat:
		what = "bağımlılık yavaşlaması"
	case pc.MLag:
		what = "kayıt birikmesi"
	case pc.MLagCut:
		what = "tüketici ölçümünün kesilmesi"
	case pc.MPool:
		what = "havuz doluluğu"
	case pc.MWorkloadDown:
		what = "hazır pod olmaması"
	case pc.MOOM:
		what = "bellek yetersizliği"
	case pc.MCrash:
		what = "çökme"
	}
	return what + " sürüyor olabilir, yeniden ölçülüyor"
}

// parseID — epKey.name() + "|" + başlangıç dakikası. Bize ait olmayan biçimde
// ok = false.
func parseID(id string) (key epKey, start int64, ok bool) {
	i := strings.LastIndexByte(id, '|')
	if i < 0 {
		return epKey{}, 0, false
	}
	if strings.HasPrefix(id, endpointPrefix) { // rota "|" ve "@" içerebilir
		min, err := strconv.ParseInt(id[i+1:], 10, 64)
		j := strings.LastIndexByte(id[:i], '|')
		if err != nil || min <= 0 || min > math.MaxInt64/minuteNs || j < 0 {
			return epKey{}, 0, false
		}
		key = epKeyOf(id[j+1:i], id[:j])
		_, _, ok = splitEndpoint(key.ent)
		return key, min * minuteNs, ok && slices.Contains(epMeasures, key.measure)
	}
	min, err := strconv.ParseInt(id[i+1:], 10, 64)
	ent, tail, found := strings.Cut(id[:i], "|")
	if err != nil || min <= 0 || min > math.MaxInt64/minuteNs || !found {
		return epKey{}, 0, false
	}
	key.measure, key.sub, _ = strings.Cut(tail, "@")
	if svc, is := strings.CutPrefix(ent, entity.ServiceID("")); is {
		key.svc = svc
		fam, target, _ := strings.Cut(key.sub, "@")
		dep := key.measure == pc.MDepErr || key.measure == pc.MDepLat
		ok = svc != "" && (dep && target != "" && depFamilyKnown(fam) || key.sub == "" && (isRED(key.measure) || key.measure == pc.MPool))
		return key, min * minuteNs, ok
	}
	key.ent = ent
	if rest, is := strings.CutPrefix(ent, queuePrefix); is {
		svc, topic, _ := strings.Cut(rest, "/")
		return key, min * minuteNs, svc != "" && topic != "" && key.sub == "" && (key.measure == pc.MLag || key.measure == pc.MLagCut)
	}
	ref, is := entity.ParseID(ent)
	ok = is && ref.Type == entity.TypeWorkload && key.sub == "" &&
		(key.measure == pc.MWorkloadDown || key.measure == pc.MOOM || key.measure == pc.MCrash)
	return key, min * minuteNs, ok
}
