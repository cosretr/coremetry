package problemdetect

// saturation.go — Kafka lag'ı, kesilen tüketici ölçümü ve bağlantı havuzu
// (§2.3), dakikada tek sorgu. Üretim ve tüketim hızı okunmaz: lag yalnız süren
// birikme yoluyla açar. Üst sınırı yazılmayan havuzun doluluğu ölçülemez.

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/ml"
	pc "github.com/cilcenk/coremetry/internal/problemcore"
	"github.com/cilcenk/coremetry/internal/problemcore/detect"
	"github.com/cilcenk/coremetry/internal/runtimesig"
)

const (
	queuePrefix = "queue:"
	poolLabel   = "pool"
	poolFull    = runtimesig.HikariPoolFull / 100.0
)

// queueID — tüketici × topic; problemengine metricRule ile aynı biçim.
func queueID(svc, topic string) string { return queuePrefix + svc + "/" + topic }

// lagKey — servis adı anahtara girmez: kimlikten geri okunurken "/" içeren ad
// ayrıştırılamaz.
func lagKey(measure, svc, topic string) epKey {
	return epKey{measure: measure, ent: queueID(svc, topic)}
}

// poolPoint — servisin en dolu havuzu.
type poolPoint struct{ ratio, waiting float64 }

func (p poolPoint) full() bool { return p.ratio >= poolFull && p.waiting > 0 }

// topicState — kesilme kararı için bir topic'in son ölçümü.
type topicState struct {
	svc, topic   string
	last         float64
	hits, misses int // art arda ölçülen / tam cevapta bulunmayan dakika
}

func (d *Detector) lagExpr(sel string) string {
	s := d.lagSrc
	return fmt.Sprintf("topk by (%s) (%d, max by (%s, %s) (%s))", s.svc, maxTargets, s.svc, s.sub, sel)
}

func offset(sel string, off int64) string {
	if off > 0 {
		return fmt.Sprintf("%s offset %ds", sel, off)
	}
	return sel
}

// satJobs — end anındaki lag ve havuzlar; ağır gelirse ikiye ayrılır.
func (r *run) satJobs(fr *frame, end int64) []job {
	d, off := r.d, r.end-end
	var lag, pool []string
	if d.lagSrc.state == famPresent && fr.lag.missing(1, 0) {
		lag = append(lag, tagged(d.lagExpr(offset(ml.KafkaLagSel(), off)), "lag"))
	}
	if s := d.poolSrc; s.state == famPresent && fr.pool.missing(1, 0) {
		active, limit, waiting := runtimesig.HikariPoolMetrics()
		by := fmt.Sprintf("max by (%s, %s)", s.svc, s.sub)
		pool = append(pool,
			tagged(fmt.Sprintf("%s (%s / %s)", by, offset(active, off), offset(limit, off)), "pool"),
			tagged(fmt.Sprintf("%s (%s)", by, offset(waiting, off)), "wait"))
	}
	putLag := func(rows map[string][]chstore.SpanMetricSeries) {
		fr.lag.put(1, 0, pairValues(rows["lag"], d.lagSrc.svc, d.lagSrc.sub))
	}
	putPool := func(rows map[string][]chstore.SpanMetricSeries) {
		s := d.poolSrc
		fr.pool.put(1, 0, worstPools(pairValues(rows["pool"], s.svc, s.sub), pairValues(rows["wait"], s.svc, s.sub)))
	}
	if len(lag) > 0 && len(pool) > 0 && !d.splits.on("doygunluk", r.now) {
		return []job{r.auxQuery("lag+havuz", append(lag, pool...), "doygunluk", func(rows map[string][]chstore.SpanMetricSeries) {
			putLag(rows)
			putPool(rows)
		})}
	}
	var out []job
	if len(lag) > 0 {
		out = append(out, r.auxQuery("lag", lag, "", putLag))
	}
	if len(pool) > 0 {
		out = append(out, r.auxQuery("havuz", pool, "", putPool))
	}
	return out
}

// worstPools — bekleyen sayısı okunamayan havuz ölçülmemiştir.
func worstPools(ratio, waiting map[string]float64) map[string]poolPoint {
	out := map[string]poolPoint{}
	for k, v := range ratio {
		w, ok := waiting[k]
		if !ok {
			continue
		}
		svc, _, _ := strings.Cut(k, keySep)
		p := poolPoint{v, w}
		if old, ok := out[svc]; !ok || p.full() && !old.full() || p.full() == old.full() && p.ratio > old.ratio {
			out[svc] = p
		}
	}
	return out
}

// lagHourJobs — saatin olağan lag'ı: medyan, kısa dalga tabanı yükseltmez.
func (r *run) lagHourJobs(fr *frame, end int64) []job {
	d := r.d
	if d.lagSrc.state != famPresent || !fr.lag.missing(1, 0) {
		return nil
	}
	q := tagged(d.lagExpr("median_over_time("+window(ml.KafkaLagSel(), hourSec, r.end-end)+")"), "lag")
	return []job{r.auxQuery("taban lag", []string{q}, "", func(rows map[string][]chstore.SpanMetricSeries) {
		fr.lag.put(1, 0, pairValues(rows["lag"], d.lagSrc.svc, d.lagSrc.sub))
	})}
}

func (d *Detector) lagBase(name string, hours []int64) (float64, bool) {
	var l []float64
	for _, h := range hours {
		if fr := d.hours[h]; fr != nil && !d.broken(name, h, h+hourSec) {
			if v, ok := fr.lag.m[name]; ok {
				l = append(l, v)
			}
		}
	}
	return median(l), len(l) >= minDays
}

// stepTopics — dakikada bir. Yokluk ancak sorgu tam geldiyse ve servisin
// listesi tavana değmediyse sayılır; bütün cevap boşsa kaynak susmuştur.
func (d *Detector) stepTopics(end int64) {
	fr := d.frames[end]
	if d.lagAt == end || fr == nil || !fr.lag.full() || len(fr.lag.m) == 0 {
		return
	}
	d.lagAt = end
	per := map[string]int{}
	for k, v := range fr.lag.m {
		svc, topic, _ := strings.Cut(k, keySep)
		per[svc]++
		t := d.topics[k]
		if t == nil {
			t = &topicState{svc: svc, topic: topic}
			d.topics[k] = t
		}
		t.last, t.hits, t.misses = v, t.hits+1, 0
	}
	for k, t := range d.topics {
		if _, ok := fr.lag.m[k]; !ok && per[t.svc] < maxTargets {
			t.hits, t.misses = 0, t.misses+1
		}
	}
}

func (d *Detector) judgeTopics(r *run, hours []int64, res *Result) {
	if d.lagSrc.state == famAbsent {
		res.Coverage.Unmeasured = append(res.Coverage.Unmeasured, "kafka lag: "+ml.KafkaLagMetric+" yok")
	}
	d.stepTopics(r.end)
	names := map[string]bool{}
	for k := range d.topics {
		names[k] = true
	}
	for k, ep := range d.eps {
		if ep.open && strings.HasPrefix(k.ent, queuePrefix) {
			svc := ep.last.Service
			names[topicKey(svc, strings.TrimPrefix(k.ent, queueID(svc, "")))] = true
		}
	}
	fr := d.frames[r.end]
	ok := fr != nil && fr.lag.full() && !fr.lag.gone && len(fr.lag.m) > 0
	for _, name := range slices.Sorted(maps.Keys(names)) {
		svc, topic, _ := strings.Cut(name, keySep)
		var x *reading
		usual, enough := d.lagBase(name, hours)
		if b, has := d.eps[lagKey(pc.MLag, svc, topic)].ref(0, r.hour(), [2]float64{usual}, enough); has {
			base := b[0]
			x = &reading{fam: d.deps[0].id, base: base, svc: svc, ring: d.ring(r.end, func(fr *frame) detect.Sample {
				v, ok := fr.lag.m[name]
				return detect.Sample{Value: v, OK: ok}
			})}
			x.v = detect.Lag(x.ring, base, 0, 0, false)
		}
		if ok {
			if _, has := fr.lag.m[name]; has {
				res.Coverage.Topics++
				if x == nil {
					res.Coverage.TopicsLearning++
				}
			}
		}
		d.track(lagKey(pc.MLag, svc, topic), x, r, &res.Events)
		d.judgeCut(r, lagKey(pc.MLagCut, svc, topic), d.topics[name], ok, res)
	}
}

func (d *Detector) judgeCut(r *run, key epKey, t *topicState, ok bool, res *Result) {
	if t != nil && d.o.IsBatch != nil && d.o.IsBatch(t.svc) {
		delete(d.eps, key)
		return
	}
	if t == nil || !ok {
		d.track(key, nil, r, &res.Events)
		return
	}
	samples := make([]detect.Sample, max(t.hits, 1)+t.misses)
	for i := range len(samples) - t.misses {
		samples[i] = detect.Sample{Value: t.last, OK: true}
	}
	x := &reading{seen: true, svc: t.svc, v: detect.LagCut(samples, false),
		start: (r.end - int64(t.misses)*minuteSec) * int64(time.Second)}
	if t.misses > blindMax { // tüketici geri gelmeyecek: olay sonsuza dek açık kalmaz
		x.v.Fire, x.v.CleanRun = false, closeClean
	}
	d.track(key, x, r, &res.Events)
	if t.hits > ringSize {
		t.hits = ringSize
	}
}

func (d *Detector) judgePools(r *run, res *Result) {
	if d.poolSrc.state == famAbsent {
		active, _, _ := runtimesig.HikariPoolMetrics()
		res.Coverage.Unmeasured = append(res.Coverage.Unmeasured, "havuz doluluğu: "+active+" yok; OTel havuz metriğinin üst sınırı yok")
	}
	names := map[string]bool{}
	fr := d.frames[r.end]
	if fr != nil {
		res.Coverage.Pools = len(fr.pool.m)
		for svc := range fr.pool.m {
			names[svc] = true
		}
	}
	for k, ep := range d.eps {
		if ep.open && k.measure == pc.MPool {
			names[k.svc] = true
		}
	}
	for _, svc := range slices.Sorted(maps.Keys(names)) {
		var x *reading
		if fr != nil {
			if p, ok := fr.pool.m[svc]; ok {
				x = &reading{seen: true, start: (r.end - minuteSec) * int64(time.Second),
					v: detect.Verdict{Fire: p.full(), Threshold: poolFull, Observed: p.ratio, Peak: p.ratio, Onset: -1}}
				for end := r.end; ; end -= minuteSec {
					f := d.frames[end]
					if f == nil {
						break
					}
					if p, ok := f.pool.m[svc]; !ok || p.full() {
						break
					}
					x.v.CleanRun++
				}
			}
		}
		d.track(svcKey(svc, pc.MPool), x, r, &res.Events)
	}
}
