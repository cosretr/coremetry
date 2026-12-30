package problemdetect

// dependency.go — çağıran × hedef hata oranı ve süresi (§2.3, §8b), çağıranın
// istemci metriklerinden. Dakikada tek sayı sorgusu; süre ayrı ve düşük
// önceliklidir. error_type etiketi olmayan ailede hata ölçülemez.

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/ml"
	pc "github.com/cilcenk/coremetry/internal/problemcore"
	"github.com/cilcenk/coremetry/internal/problemcore/detect"
	"github.com/cilcenk/coremetry/internal/promapi"
)

const (
	maxTargets   = 20    // servis başına hedef (ve topic)
	maxPairs     = 5_000 // izlenen çift
	depOffsets   = 16    // tek oynaklık sorgusundaki dilim
	depKeepSlots = 576   // 2 gün: çift sayısı servis sayısının katıdır

	cleanMinutes = 3 // "temiz bağımlılık" için son 5 dakikada ölçülmüş dakika
)

// MeasuredKey — çağıran servis (ad), istemci ölçüsündeki ham hedef, sınıf.
type MeasuredKey struct {
	Caller, TargetRaw string
	Class             pc.Class
}

// depFam — bir istemci ailesi. id: çerçeve ve havuzdaki yeri.
type depFam struct {
	source
	id   int
	f    ml.DepFamily
	offs int
}

// quantiles — süre yüzdelikleri (ms), depFam.stats sırasında.
type quantiles [2]float64

// latStat — bir yüzdelik ve onu yargılayan kural.
type latStat struct {
	q       float64
	measure string
}

var (
	httpStats = []latStat{{0.5, pc.MMedian}, {0.9, pc.MP90}} // dış çağrı servis kuralıyla
	callStats = []latStat{{0.95, pc.MDepLat}}
)

func (f *depFam) stats() []latStat {
	if f.f.ID == "http" {
		return httpStats
	}
	return callStats
}

func depFamilyKnown(id string) bool {
	return slices.ContainsFunc(ml.DepFamilies(), func(f ml.DepFamily) bool { return f.ID == id })
}

func depEpKey(measure string, f *depFam, svc, target string) epKey {
	return epKey{svc: svc, measure: measure, sub: f.f.ID + "@" + target}
}

func tooHeavy(err error) bool { return errors.Is(err, promapi.ErrTooLarge) || ml.HeavyVMError(err) }

// ── sorgular ──

func (f *depFam) sumExpr(win int, off int64, failed bool) string {
	m := ""
	if failed {
		m = ml.DepErrorMatcher()
	}
	return fmt.Sprintf("sum by (%s, %s) (increase(%s))", f.svc, f.sub, window(ml.DepCountSel(f.f, m), win, off))
}

// countExpr — servis başına en yoğun hedefler. Hata sorgusu kesilmez: hatalı
// hedef seyrekse ilk 20'ye girmeyebilir, fazlası sayıya göre süzülür.
func (f *depFam) countExpr(win int, off int64) string {
	return fmt.Sprintf("topk by (%s) (%d, %s)", f.svc, maxTargets, f.sumExpr(win, off, false))
}

func (f *depFam) quantileExpr(q float64, win int, off int64) string {
	return fmt.Sprintf("histogram_quantile(%g, sum by (%s, %s, le) (increase(%s)))", q, f.svc, f.sub, window(ml.DepBucketSel(f.f), win, off))
}

// pairValues — servis × etiket satırları.
func pairValues(rows []chstore.SpanMetricSeries, svcLabel, subLabel string) map[string]float64 {
	out := make(map[string]float64, len(rows))
	for _, r := range rows {
		lb := ml.GroupLabels(r.GroupKey)
		if v, ok := ml.InstantValue(r); ok && v >= 0 && lb[svcLabel] != "" && lb[subLabel] != "" {
			out[pairKey(lb[svcLabel], lb[subLabel])] = v
		}
	}
	return out
}

func (d *Detector) presentDeps() []*depFam {
	return slices.DeleteFunc(slices.Clone(d.deps), func(f *depFam) bool { return f.state != famPresent })
}

// depGroups — tek sorguya giren aileler.
func depGroups(l []*depFam, split bool) [][]*depFam {
	switch {
	case len(l) == 0:
		return nil
	case !split:
		return [][]*depFam{l}
	}
	var out [][]*depFam
	for _, f := range l {
		out = append(out, []*depFam{f})
	}
	return out
}

func depNames(l []*depFam) string {
	ids := make([]string, len(l))
	for i, f := range l {
		ids[i] = f.f.ID
	}
	return strings.Join(ids, "+")
}

func splitFlag(l []*depFam, flag *bool) *bool {
	if len(l) < 2 {
		return nil
	}
	return flag
}

// depJobs — [end−win, end) penceresinin istek sayısı ve hatası.
func (r *run) depJobs(fr *frame, prefix string, end int64, win int) []job {
	d := r.d
	var out []job
	todo := slices.DeleteFunc(d.presentDeps(), func(f *depFam) bool { return !fr.rt[f.id].missing(1, 0) })
	for _, g := range depGroups(todo, d.depSplit) {
		var q []string
		for _, f := range g {
			q = append(q, tagged(f.countExpr(win, r.end-end), fmt.Sprintf("n%d", f.id)))
			if f.hasErr {
				q = append(q, tagged(f.sumExpr(win, r.end-end, true), fmt.Sprintf("e%d", f.id)))
			}
		}
		out = append(out, r.auxQuery(prefix+"bağımlılık:"+depNames(g), q, splitFlag(g, &d.depSplit), func(rows map[string][]chstore.SpanMetricSeries) {
			for _, f := range g {
				n := pairValues(rows[fmt.Sprintf("n%d", f.id)], f.svc, f.sub)
				pts := make(map[string]ml.RTPoint, len(n))
				for _, k := range topPairs(n, maxPairs) {
					pts[k] = ml.RTPoint{Load: n[k]}
				}
				fr.rt[f.id].put(1, 0, pts)
				if f.hasErr {
					errs := pairValues(rows[fmt.Sprintf("e%d", f.id)], f.svc, f.sub)
					maps.DeleteFunc(errs, func(k string, _ float64) bool { _, ok := pts[k]; return !ok })
					fr.er[f.id].put(1, 0, errs)
				}
			}
		}))
	}
	return out
}

// topPairs — en yoğun n anahtar.
func topPairs(m map[string]float64, n int) []string {
	keys := slices.Collect(maps.Keys(m))
	if len(keys) <= n {
		return keys
	}
	slices.SortFunc(keys, func(a, b string) int { return cmp.Or(cmp.Compare(m[b], m[a]), cmp.Compare(a, b)) })
	return keys[:n]
}

// latencyJobs — son dakikanın süresi. İzlenen çift yoksa sorulmaz.
func (r *run) latencyJobs() []job {
	r.d.selectPairs(r.end)
	fr := r.d.frames[r.end]
	if fr == nil || len(r.d.pairs) == 0 {
		return nil
	}
	return r.latJobs(fr, "", r.end, minuteSec)
}

// latJobs — yüzdelikleri VM hesaplar; dakikada ayrıca 5 dakikalık havuz. Yalnız
// sayısı okunan çiftler tutulur.
func (r *run) latJobs(fr *frame, prefix string, end int64, win int) []job {
	d := r.d
	red := len(d.fams)
	wins := []int{win}
	if win == minuteSec {
		wins = append(wins, poolMinutes*minuteSec)
	}
	var out []job
	todo := slices.DeleteFunc(d.presentDeps(), func(f *depFam) bool { return !fr.lat[f.id-red].missing(1, 0) })
	for _, g := range depGroups(todo, d.latSplit) {
		tag := func(f *depFam, stat, w int) string { return fmt.Sprintf("q%ds%dw%d", f.id, stat, w) }
		var q []string
		for _, f := range g {
			for w, sec := range wins {
				for i, s := range f.stats() {
					q = append(q, tagged(f.quantileExpr(s.q, sec, r.end-end), tag(f, i, w)))
				}
			}
		}
		out = append(out, r.auxQuery(prefix+"bağımlılık süresi:"+depNames(g), q, splitFlag(g, &d.latSplit), func(rows map[string][]chstore.SpanMetricSeries) {
			for _, f := range g {
				if !fr.rt[f.id].full() {
					continue // sayısı okunmadı: süre sonra yeniden sorulur
				}
				for w, c := range []*cell[quantiles]{&fr.lat[f.id-red], &fr.lat5[f.id-red]}[:len(wins)] {
					m := map[string]quantiles{}
					for i := range f.stats() {
						for k, v := range pairValues(rows[tag(f, i, w)], f.svc, f.sub) {
							if _, ok := fr.rt[f.id].m[k]; !ok {
								continue
							}
							x, ok := m[k]
							if i > 0 && !ok {
								continue // eksik yüzdelikle yargılanmaz
							}
							x[i] = v * f.f.Scale
							m[k] = x
						}
					}
					c.put(1, 0, m)
				}
			}
		}))
	}
	return out
}

func (r *run) depSpreadJobs(want, limit int) []job {
	var l []slotSeries
	for _, f := range r.d.presentDeps() {
		if f.hasErr {
			l = append(l, slotSeries{idx: f.id, name: "bağımlılık:" + f.f.ID, offs: &f.offs, keep: depKeepSlots,
				expr: func(off int64, failed bool) string {
					if failed {
						return f.sumExpr(slotSec, off, true)
					}
					return f.countExpr(slotSec, off)
				},
				values: func(rows []chstore.SpanMetricSeries) map[string]float64 { return pairValues(rows, f.svc, f.sub) }})
		}
	}
	return r.slotJobs(l, want, limit)
}

// ── seçim ve karar ──

// selectPairs — halkada en yoğun hedefler: servis başına 20, toplam 5.000. Açık
// olayı olan çift hep izlenir. Aynı hedef iki ailede görünüyorsa tek aile:
// çekirdek olayı (çağıran, ölçü, hedef) ile tekilleştirir.
func (d *Detector) selectPairs(end int64) {
	type cand struct {
		svc, key string
		f        *depFam
		load     float64
		open     bool
	}
	by := map[string]*cand{}
	offer := func(key string, f *depFam, load float64, open bool) {
		c := by[key]
		if c == nil {
			svc, _, _ := strings.Cut(key, keySep)
			c = &cand{svc: svc, key: key, f: f}
			by[key] = c
		}
		if open && !c.open || open == c.open && load > c.load {
			c.f, c.load, c.open = f, load, open
		}
	}
	for _, f := range d.deps {
		sum := map[string]float64{}
		for i := range int64(ringSize) {
			if fr := d.frames[end-i*minuteSec]; fr != nil {
				for k, p := range fr.rt[f.id].m {
					sum[k] += p.Load
				}
			}
		}
		for k, v := range sum {
			offer(k, f, v, false)
		}
	}
	for k, ep := range d.eps {
		if ep.open && (k.measure == pc.MDepErr || k.measure == pc.MDepLat) {
			fam, target, _ := strings.Cut(k.sub, "@")
			for _, f := range d.deps {
				if f.f.ID == fam {
					offer(pairKey(k.svc, target), f, 0, true)
				}
			}
		}
	}
	all := slices.SortedFunc(maps.Values(by), func(a, b *cand) int {
		if a.open != b.open {
			if a.open {
				return -1
			}
			return 1
		}
		return cmp.Or(cmp.Compare(b.load, a.load), cmp.Compare(a.key, b.key))
	})
	d.pairs = map[string]*depFam{}
	per := map[string]int{}
	for _, c := range all {
		if !c.open && (per[c.svc] >= maxTargets || len(d.pairs) >= maxPairs) {
			continue
		}
		per[c.svc]++
		d.pairs[c.key] = c.f
	}
	d.pairsCut = len(all) - len(d.pairs)
}

func (d *Detector) judgePairs(r *run, hours []int64, res *Result) {
	c := &res.Coverage
	c.Pairs, c.PairsDropped = len(d.pairs), d.pairsCut
	for _, f := range d.deps {
		switch {
		case f.state == famAbsent:
			c.Unmeasured = append(c.Unmeasured, "bağımlılık ("+f.f.ID+"): metrik yok")
		case f.state == famPresent && !f.hasErr:
			c.Unmeasured = append(c.Unmeasured, "bağımlılık hata oranı ("+f.f.ID+"): error_type etiketi yok")
		}
	}
	res.Measured = make(map[MeasuredKey]bool, 2*len(d.pairs))
	for _, key := range slices.Sorted(maps.Keys(d.pairs)) {
		f := d.pairs[key]
		svc, target, _ := strings.Cut(key, keySep)
		errClean, learning := d.judgePairErr(r, f, svc, target, hours, res)
		slowClean := d.judgePairTime(r, f, svc, target, hours, res)
		res.Measured[MeasuredKey{svc, target, pc.ClsError}] = errClean
		res.Measured[MeasuredKey{svc, target, pc.ClsSlow}] = slowClean
		if fr := d.frames[r.end]; fr != nil {
			if _, ok := fr.rt[f.id].m[key]; ok {
				c.PairsMeasured++
				if learning {
					c.PairsLearning++
				}
			}
		}
	}
}

// ring — son 12 dakikanın örnekleri; at nil çerçevede çağrılmaz.
func (d *Detector) ring(end int64, at func(fr *frame) detect.Sample) []detect.Sample {
	out := make([]detect.Sample, ringSize)
	for i := range out {
		if fr := d.frames[end-int64(ringSize-1-i)*minuteSec]; fr != nil {
			out[i] = at(fr)
		}
	}
	return out
}

// quiet — "temiz" denebilir mi: son 5 dakikanın en az 3'ü yeterli yükle
// ölçüldü ve hiçbiri eşiği aşmadı.
func quiet(ring []detect.Sample, v detect.Verdict) bool {
	n := 0
	for _, s := range ring[ringSize-poolMinutes:] {
		if s.OK && s.Load >= lowLoad {
			n++
		}
	}
	return n >= cleanMinutes && v.Violations == 0
}

func (d *Detector) isOpen(k epKey) bool {
	ep := d.eps[k]
	return ep != nil && ep.open
}

func (d *Detector) judgePairErr(r *run, f *depFam, svc, target string, hours []int64, res *Result) (clean, learning bool) {
	key, name := depEpKey(pc.MDepErr, f, svc, target), pairKey(svc, target)
	if !f.hasErr {
		d.track(key, nil, r, &res.Events)
		return false, false
	}
	k := seriesKey{f.id, name}
	b := d.baselineOf(k, hours)
	x := &reading{fam: f.id, base: b.err, ring: d.ring(r.end, func(fr *frame) detect.Sample {
		p, ok := fr.rt[f.id].m[name]
		if !ok || !(p.Load > 0) || !fr.er[f.id].full() || fr.er[f.id].gone {
			return detect.Sample{}
		}
		failed := min(fr.er[f.id].m[name], p.Load)
		return detect.Sample{Value: failed / p.Load, Load: p.Load, Failed: failed, OK: true}
	})}
	if !b.errOK {
		d.track(key, nil, r, &res.Events)
		return false, true
	}
	x.v = detect.Decide(pc.MDepErr, x.ring, x.base, detect.Pool{})
	clean = quiet(x.ring, x.v) && !d.isOpen(key)
	if d.poolCount(k) < minPools {
		d.track(key, nil, r, &res.Events)
		return clean, true
	}
	if d.isOpen(key) || x.v.Violations >= 2 {
		x.pool = errPool(x.ring)
		x.pool.Expected = max(b.err, floorRate) * x.pool.Calls
		x.pool.Spread = d.spreadOf(k)
		x.v = detect.Decide(pc.MDepErr, x.ring, x.base, x.pool)
	}
	d.track(key, x, r, &res.Events)
	return clean, false
}

// latBase — çiftin olağan yüzdelikleri; 3 sağlam gün yoksa ok = false.
func (d *Detector) latBase(f *depFam, name string, hours []int64) (b quantiles, ok bool) {
	var v [2][]float64
	for _, h := range hours {
		fr := d.hours[h]
		if fr == nil || !fr.lat[f.id-len(d.fams)].full() || fr.rt[f.id].m[name].Load < minHourLoad || d.broken(name, h, h+hourSec) {
			continue
		}
		if q, ok := fr.lat[f.id-len(d.fams)].m[name]; ok {
			v[0], v[1] = append(v[0], q[0]), append(v[1], q[1])
		}
	}
	if len(v[0]) < minDays {
		return b, false
	}
	return quantiles{median(v[0]), median(v[1])}, true
}

func (d *Detector) judgePairTime(r *run, f *depFam, svc, target string, hours []int64, res *Result) (clean bool) {
	key, name, li := depEpKey(pc.MDepLat, f, svc, target), pairKey(svc, target), f.id-len(d.fams)
	base, ok := d.latBase(f, name, hours)
	if !ok {
		d.track(key, nil, r, &res.Events)
		return false
	}
	clean = !d.isOpen(key)
	var reads []*reading
	for i, s := range f.stats() {
		x := &reading{fam: i, base: base[i], ring: d.ring(r.end, func(fr *frame) detect.Sample {
			q, ok := fr.lat[li].m[name]
			p := fr.rt[f.id].m[name]
			return detect.Sample{Value: q[i], Load: p.Load, OK: ok && p.Load > 0}
		})}
		if fr := d.frames[r.end]; fr != nil {
			var q quantiles
			if q, x.pool.OK = fr.lat5[li].m[name]; x.pool.OK {
				x.pool.Value = q[i]
				for _, m := range x.ring[ringSize-poolMinutes:] {
					x.pool.Calls += m.Load
				}
			}
		}
		x.v = detect.Decide(s.measure, x.ring, x.base, x.pool)
		clean = clean && quiet(x.ring, x.v)
		reads = append(reads, x)
	}
	d.track(key, pick(reads, d.eps[key], false), r, &res.Events)
	return clean
}
