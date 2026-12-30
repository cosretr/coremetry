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
	lowLoad    = 10  // istek/dk; detect'in yargı tabanı
	chronicFor = 1440 * minuteNs
)

type epKey struct{ svc, measure string }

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
}

func (ep *episode) begin(key string, start int64) {
	*ep = episode{open: true, start: start, ended: ep.ended, fam: -1, id: fmt.Sprintf("%s|%d", key, start/minuteNs),
		chronic: ep.ended > 0 && start-ep.ended < chronicFor}
}

// view — bir servisin 12 dakikalık halkası.
type view struct {
	svc  string
	fam  int // yargılanan aile; −1 = halkada hiç ölçüm yok
	pts  []point
	load []detect.Sample
}

type point struct {
	ok bool // servis o dakika ölçüldü (yükü 0 olabilir)
	ml.RTPoint
	fam int
}

// winner — servisin o dakikadaki ailesi: pin sırasında isteği olan ilk aile.
// Üstteki aile okunamadıysa altına geçilmez: servisin orada verisi olup
// olmadığı bilinmez, HTTP tabanıyla gRPC süresi kıyaslanmaz.
func (fr *frame) winner(svc string) point {
	zero := -1
	for i := range fr.rt {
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
		if ep.open {
			set[k.svc] = true
		}
	}
	frs := make([]*frame, ringSize)
	for i := range frs {
		frs[i] = d.frames[end-int64(ringSize-1-i)*minuteSec]
		if frs[i] == nil {
			continue
		}
		for f := range frs[i].rt {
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
	for _, s := range names {
		v := view{svc: s, fam: -1, pts: make([]point, ringSize), load: make([]detect.Sample, ringSize)}
		for i, fr := range frs {
			if fr != nil {
				v.pts[i] = fr.winner(s)
			}
		}
		for i := ringSize - 1; i >= 0 && v.fam < 0; i-- {
			if p := v.pts[i]; p.ok && p.Load > 0 {
				v.fam = p.fam
			}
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
}

func (x *reading) lastOK() bool { return x.ring[ringSize-1].OK }

func (d *Detector) judge(views []view, r *run) ([]pc.Event, chstore.ProblemEngineCoverage) {
	c := chstore.ProblemEngineCoverage{Services: len(views)}
	var out []pc.Event
	hours := d.baseHours((r.end - 1) / hourSec * hourSec)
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
	for i := range out {
		if out[i].State == pc.StOpen && d.eps[epKey{out[i].Service, out[i].Measure}].pending {
			c.Pending++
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
	ep := d.eps[epKey{v.svc, pc.MErr}]
	open := ep != nil && ep.open
	arms := d.arms(v)
	var reads []*reading
	blind := len(arms) == 0
	for i, fam := range arms {
		k := seriesKey{fam, v.svc}
		x := &reading{fam: fam, ring: d.errRing(v, fam, r.end)}
		x.pool = errPool(x.ring)
		b := d.baselineOf(k, hours)
		if b.errOK && d.poolCount(k) >= minPools {
			x.base = b.err
			x.pool.Expected = max(b.err, floorRate) * x.pool.Calls
			if x.v = detect.Decide(pc.MErr, x.ring, x.base, detect.Pool{}); open || x.v.Violations >= 2 {
				x.pool.Spread = d.spreadOf(k)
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
	d.track(v.svc, pc.MErr, pick(reads, ep, blind), r, out)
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
		if !b.respOK {
			d.track(v.svc, measure, nil, r, out)
			continue
		}
		x := &reading{fam: v.fam, base: b.p50, ring: make([]detect.Sample, ringSize)}
		q := 0.5
		if measure == pc.MP90 {
			x.base, q = b.p90, 0.9
		}
		for m, p := range v.pts {
			if p.ok && p.Load > 0 {
				x.ring[m] = detect.Sample{Value: p.Q[i], Load: p.Load, OK: true}
			}
		}
		ep := d.eps[epKey{v.svc, measure}]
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
		d.track(v.svc, measure, x, r, out)
	}
}

// judgeLoad — yalnız kanıt (karar 4). Toplu iş servisinde yük hiç yargılanmaz.
func (d *Detector) judgeLoad(v *view, r *run, b baseline, out *[]pc.Event) {
	if d.o.IsBatch != nil && d.o.IsBatch(v.svc) {
		delete(d.eps, epKey{v.svc, pc.MLoad})
		return
	}
	ep := d.eps[epKey{v.svc, pc.MLoad}]
	if !b.loadOK {
		d.track(v.svc, pc.MLoad, nil, r, out)
		return
	}
	x := &reading{fam: v.fam, base: b.load, ring: v.load, v: detect.LoadShift(v.load, b.load, "")}
	if !x.v.Fire && (ep == nil || !ep.open) {
		x = nil
	}
	d.track(v.svc, pc.MLoad, x, r, out)
}

func classOf(measure string) pc.Class {
	switch measure {
	case pc.MErr:
		return pc.ClsError
	case pc.MLoad:
		return pc.ClsInfo
	}
	return pc.ClsSlow
}

// track — kararı olay bölümüne işler. x nil: karar verilemedi; açık olay
// ölçülemedi olarak taşınır, temiz sayılmaz.
func (d *Detector) track(svc, measure string, x *reading, r *run, out *[]pc.Event) {
	key := epKey{svc, measure}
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
		ep.begin(entity.ServiceID(svc)+"|"+measure, detect.RunStart(time.Unix(r.end, 0), ringSize, x.v.Onset, 0))
		ep.pending = x.absolute
	}
	if x == nil || !x.lastOK() {
		if end-ep.seen > blindMax*minuteNs {
			d.finish(key, ep, ep.seen)
			return
		}
		e := ep.last
		e.State = pc.StBlind
		*out = append(*out, e)
		return
	}
	ep.fam, ep.seen = x.fam, end
	if ep.pending && !x.absolute && x.v.Fire {
		ep.pending = false
	}
	class := classOf(measure)
	last := x.ring[ringSize-1]
	e := pc.Event{ID: ep.id, Entity: entity.ServiceID(svc), Kind: "service", Service: svc, Measure: measure, Source: srcVM,
		Class: class, Opens: class != pc.ClsInfo && !ep.pending, Chronic: ep.chronic, StartNs: ep.start, LastNs: end,
		Base: x.base, Threshold: x.v.Threshold, Observed: x.v.Observed, Load: last.Load, CleanRun: x.v.CleanRun}
	if x.pool.OK {
		e.Observed, e.Failed, e.Affected = x.pool.Value, x.pool.Failed, x.pool.Calls
		if class == pc.ClsError {
			e.Affected = x.pool.Failed
		}
	}
	ep.peak = max(ep.peak, x.v.Peak, e.Observed)
	e.Peak = ep.peak
	if measure == pc.MLoad {
		e.Peak = x.v.Peak // düşüşte en küçük değer
	}
	ep.last = e
	if x.v.CleanRun >= closeClean {
		e.State = pc.StClean
		d.finish(key, ep, end)
	}
	*out = append(*out, e)
}

// finish — bölümü kapatır. Problem açabilen bölüm tabana girmez.
func (d *Detector) finish(key epKey, ep *episode, at int64) {
	ep.open, ep.ended = false, at
	if key.measure != pc.MLoad && !ep.pending {
		d.own[key.svc] = append(d.own[key.svc], span{ep.start / int64(time.Second), at / int64(time.Second)})
		for _, f := range d.fams {
			delete(d.spread, seriesKey{f.idx, key.svc})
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
		svc, measure, start, ok := parseID(id)
		if !ok {
			continue
		}
		key := epKey{svc, measure}
		if ep := d.eps[key]; ep != nil && ep.open {
			continue
		}
		class := classOf(measure)
		d.eps[key] = &episode{open: true, id: id, start: start, seen: end, fam: -1,
			last: pc.Event{ID: id, Entity: entity.ServiceID(svc), Kind: "service", Service: svc, Measure: measure, Source: srcVM,
				Class: class, Opens: class != pc.ClsInfo, StartNs: start, LastNs: max(end, start), Label: carriedLabel(measure)}}
	}
}

// carriedLabel — ölçümü henüz olmayan devralınmış olayın başlığı; değer
// uydurulmaz.
func carriedLabel(measure string) string {
	if measure == pc.MErr {
		return "hata oranı artışı sürüyor olabilir, yeniden ölçülüyor"
	}
	return "yavaşlama sürüyor olabilir, yeniden ölçülüyor"
}

// parseID — svc:<ad>|<ölçü>|<başlangıç dakikası>.
func parseID(id string) (svc, measure string, start int64, ok bool) {
	i := strings.LastIndexByte(id, '|')
	if i < 0 {
		return "", "", 0, false
	}
	min, err := strconv.ParseInt(id[i+1:], 10, 64)
	j := strings.LastIndexByte(id[:i], '|')
	if err != nil || min <= 0 || min > math.MaxInt64/minuteNs || j < 0 {
		return "", "", 0, false
	}
	measure = id[j+1 : i]
	svc, ok = strings.CutPrefix(id[:j], entity.ServiceID(""))
	ok = ok && svc != "" && slices.Contains([]string{pc.MErr, pc.MMedian, pc.MP90, pc.MLoad}, measure)
	return svc, measure, min * minuteNs, ok
}
