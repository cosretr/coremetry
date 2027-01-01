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
	"strconv"
	"strings"
	"time"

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
	id    int
	f     ml.DepFamily
	offs  int
	total int      // son dakikada görülen çift
	over  []string // onlardan tavanda kesilenler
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

// tooHeavy — sorgu VM'e ya da cevap sınırına sığmadı.
func tooHeavy(err error) bool {
	return !errors.Is(err, errTickOver) && (errors.Is(err, promapi.ErrTooLarge) || ml.HeavyVMError(err))
}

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

func (f *depFam) quantileExpr(q float64, win int, off int64, matchers []string) string {
	return fmt.Sprintf("histogram_quantile(%g, sum by (%s, %s, le) (increase(%s)))", q, f.svc, f.sub, window(ml.DepBucketSel(f.f, matchers...), win, off))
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

// depJobs — [end−win, end) penceresinin istek sayısı ve hatası.
func (r *run) depJobs(fr *frame, prefix string, end int64, win int) []job {
	d := r.d
	var out []job
	split := prefix + "bağımlılık"
	todo := slices.DeleteFunc(d.presentDeps(), func(f *depFam) bool { return !fr.rt[f.id].missing(1, 0) })
	for _, g := range depGroups(todo, d.splits.on(split, r.now)) {
		var q []string
		for _, f := range g {
			// Hata kolu hep sorulur: error_type yalnız başarısız çağrıda yazılır,
			// sakin ailenin etiket listesinde görünmez.
			q = append(q, tagged(f.countExpr(win, r.end-end), fmt.Sprintf("n%d", f.id)),
				tagged(f.sumExpr(win, r.end-end, true), fmt.Sprintf("e%d", f.id)))
		}
		on := split
		if len(g) < 2 {
			on = ""
		}
		out = append(out, r.auxQuery(prefix+"bağımlılık:"+depNames(g), q, on, func(rows map[string][]chstore.SpanMetricSeries) {
			for _, f := range g {
				n := pairValues(rows[fmt.Sprintf("n%d", f.id)], f.svc, f.sub)
				pts := make(map[string]ml.RTPoint, len(n))
				for _, k := range topPairs(n, maxPairs) {
					pts[k] = ml.RTPoint{Load: n[k]}
				}
				if win == minuteSec {
					f.total, f.over = len(n), nil
				}
				for k, v := range n {
					if _, in := pts[k]; in {
						continue
					}
					if d.pairOpen(f, k) { // olayı açık çift tavana takılmaz
						pts[k] = ml.RTPoint{Load: v}
					} else if win == minuteSec {
						f.over = append(f.over, k)
					}
				}
				fr.rt[f.id].put(1, 0, pts)
				errs := pairValues(rows[fmt.Sprintf("e%d", f.id)], f.svc, f.sub)
				f.hasErr = f.hasErr || len(errs) > 0
				maps.DeleteFunc(errs, func(k string, _ float64) bool { _, ok := pts[k]; return !ok })
				fr.er[f.id].put(1, 0, errs)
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

// ── süre ──
//
// Ham bucket bütün filo için tek sorguda istenmez (ml/vm_budget.go'daki prod
// olayı): çift sayısı latPairs'i aşan aile servis gruplarına bölünür ve gruplar
// dakikalara yayılır. Her grup son okunuşundan beri geçen dakikaları (en çok 5)
// birlikte okur; 5'te 3 kuralı böylece seyrek okumada da çalışır.

const (
	latPairs = 2_000 // tek süre sorgusundaki çift
	latCuts  = 4     // aile başına en çok 16 grup
	latDays  = 4     // bölünmüş ailede okunan taban günü
	latKey   = "bağımlılık süresi:"
)

// latUnit — tek süre sorgusu: aileler ya da bir ailenin bir servis grubu.
type latUnit struct {
	fams        []*depFam
	cuts        []cut
	part, parts int
}

// id — grubun adı; bölme değişince değişir.
func (u latUnit) id() string { return fmt.Sprintf("%s/%d/%d", depNames(u.fams), u.parts, u.part) }

func latCutKey(prefix string, f *depFam) string { return prefix + latKey + f.f.ID }

// latUnits — ailelerin sorguları; küçük filoda hepsi tek sorgudur.
func (d *Detector) latUnits(prefix string, now time.Time) []latUnit {
	fams := slices.DeleteFunc(d.presentDeps(), func(f *depFam) bool { return f.total == 0 })
	total, whole := 0, !d.splits.on(prefix+latKey, now)
	for _, f := range fams {
		key := latCutKey(prefix, f)
		for f.total>>len(d.cuts[key]) > latPairs && len(d.cuts[key]) < latCuts {
			c, ok := ml.BestSvcCut(d.pairServices(f), d.cuts[key])
			if !ok {
				break
			}
			d.cuts[key] = append(slices.Clone(d.cuts[key]), c)
		}
		total, whole = total+f.total, whole && len(d.cuts[key]) == 0
	}
	if len(fams) > 1 && whole && total <= latPairs {
		return []latUnit{{fams: fams, parts: 1}}
	}
	var out []latUnit
	for _, f := range fams {
		cuts := d.cuts[latCutKey(prefix, f)]
		for i := range 1 << len(cuts) {
			out = append(out, latUnit{[]*depFam{f}, cuts, i, 1 << len(cuts)})
		}
	}
	return out
}

// pairServices — ailenin çiftlerinin servisleri, çift başına bir kez: bölme çift
// sayısını dengeler.
func (d *Detector) pairServices(f *depFam) []string {
	var keys []string
	at := int64(0)
	for m, fr := range d.frames {
		if len(fr.rt[f.id].m) > 0 && m > at {
			at, keys = m, slices.Sorted(maps.Keys(fr.rt[f.id].m))
		}
	}
	for i, k := range keys {
		keys[i], _, _ = strings.Cut(k, keySep)
	}
	return keys
}

// latencyJobs — bu dakika okunabilecek gruplar, en uzun süredir sorulmayan
// önce: 5'ten çok grupta hepsinin 5 dakikası eksiktir, eksiğe göre sıra hep
// aynı grupları seçerdi. İzlenen çift yoksa sorulmaz.
func (r *run) latencyJobs() []job {
	d := r.d
	d.selectPairs(r.end)
	if len(d.pairs) == 0 {
		return nil
	}
	type due struct {
		latUnit
		ends []int64
	}
	var l []due
	units := d.latUnits("", r.now)
	d.latCycle = len(units)
	for _, u := range units {
		x := due{latUnit: u}
		for i := range int64(poolMinutes) {
			end := r.end - i*minuteSec
			if fr := d.frames[end]; fr != nil && len(d.latMissing(fr, u)) > 0 {
				x.ends = append(x.ends, end)
			}
		}
		if len(x.ends) > 0 && !d.wait.active(latKey+depNames(u.fams), r.now) {
			l = append(l, x)
		}
	}
	slices.SortStableFunc(l, func(a, b due) int { return cmp.Compare(d.latAsked[a.id()], d.latAsked[b.id()]) })
	out := make([]job, len(l))
	for i, x := range l {
		out[i] = r.latJob(x.latUnit, "", x.ends, minuteSec)
	}
	return out
}

// latMissing — grubun bu pencerede sayısı okunmuş ama süresi okunmamış aileleri.
func (d *Detector) latMissing(fr *frame, u latUnit) []*depFam {
	return slices.DeleteFunc(slices.Clone(u.fams), func(f *depFam) bool {
		return !fr.rt[f.id].full() || fr.rt[f.id].gone || !fr.lat[f.id-len(d.fams)].missing(u.parts, u.part)
	})
}

// latHourJobs — h saatinin olağan süresi. Bölünmüş ailede her saat birçok
// sorgudur; yalnız en yakın latDays gün okunur.
func (r *run) latHourJobs(fr *frame, h int64) []job {
	d := r.d
	var out []job
	for _, u := range d.latUnits(basePrefix, r.now) {
		if (u.parts == 1 || r.latDays[h]) && len(d.latMissing(fr, u)) > 0 {
			out = append(out, r.latJob(u, basePrefix, []int64{h + hourSec}, hourSec))
		}
	}
	return out
}

// latJob — grubun ends'te biten pencereleri; dakikada ayrıca son 5 dakikanın
// havuzu. Yüzdelikleri VM hesaplar. Yalnız sayısı okunan çiftler tutulur.
func (r *run) latJob(u latUnit, prefix string, ends []int64, win int) job {
	d := r.d
	frameAt := func(end int64) *frame {
		if win == hourSec {
			return d.hours[end-hourSec]
		}
		return d.frames[end]
	}
	tag := func(f *depFam, stat int, w string) string { return fmt.Sprintf("q%ds%dw%s", f.id, stat, w) }
	fams := make([][]*depFam, len(ends))
	for i, end := range ends {
		fams[i] = d.latMissing(frameAt(end), u)
	}
	pool := win == minuteSec && ends[0] == r.end
	build := func() string {
		var q []string
		arm := func(f *depFam, sec int, off int64, w string) {
			for i, s := range f.stats() {
				q = append(q, tagged(f.quantileExpr(s.q, sec, off, partMatchers(f.svc, u.cuts, u.part)), tag(f, i, w)))
			}
		}
		for i, end := range ends {
			for _, f := range fams[i] {
				arm(f, win, r.end-end, strconv.Itoa(i))
			}
		}
		if pool {
			for _, f := range fams[0] {
				arm(f, poolMinutes*minuteSec, 0, "p")
			}
		}
		return strings.Join(q, " or ")
	}
	q := build()
	for len(q) > maxQueryLen && len(ends) > 1 {
		ends = ends[:len(ends)-1]
		q = build()
	}
	return r.query(prefix+latKey+depNames(u.fams), q, func(rows map[string][]chstore.SpanMetricSeries, err error) bool {
		if win == minuteSec {
			d.latAsked[u.id()] = r.end
		}
		if err != nil {
			switch {
			case !tooHeavy(err):
				return false
			case len(u.fams) > 1:
				d.splits.set(prefix+latKey, r.now) // hangisinin ağır olduğu bilinsin
				return true
			}
			key := latCutKey(prefix, u.fams[0])
			if len(d.cuts[key]) != len(u.cuts) {
				return true
			}
			return len(u.cuts) < latCuts && d.cutBy(key, d.pairServices(u.fams[0]), r.now)
		}
		put := func(c *cell[quantiles], fr *frame, f *depFam, w string) {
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
			c.put(u.parts, u.part, m)
		}
		red := len(d.fams)
		for i, end := range ends {
			for _, f := range fams[i] {
				fr := frameAt(end)
				put(&fr.lat[f.id-red], fr, f, strconv.Itoa(i))
				if pool && i == 0 {
					put(&fr.lat5[f.id-red], fr, f, "p")
				}
			}
		}
		return false
	})
}

// latWaiting — çiftin grubu bu dakika okunmadı, turda sırasını bekliyor ve
// olay son okunuşta ölçülmüştü (seen, unix ns).
func (d *Detector) latWaiting(f *depFam, svc string, now time.Time, end, seen int64) bool {
	if d.latCycle < 2 || d.wait.active(latKey+f.f.ID, now) {
		return false
	}
	for i := range int64(min(d.latCycle+2, ringSize-2)) {
		fr := d.frames[end-i*minuteSec]
		if fr == nil {
			continue
		}
		c := &fr.lat[f.id-len(d.fams)]
		cuts := d.cuts[latCutKey("", f)]
		part := 0
		for j, x := range cuts {
			if !x.Has(svc) {
				part |= 1 << j
			}
		}
		if c.full() || !c.missing(1<<len(cuts), part) {
			return i > 0 && seen == (end-i*minuteSec)*int64(time.Second)
		}
	}
	return false
}

// depSpreadJobs — only boş: bütün aileler.
func (r *run) depSpreadJobs(want, limit int, only ...int) []job {
	var l []slotSeries
	for _, f := range r.d.presentDeps() {
		if len(only) > 0 && !slices.Contains(only, f.id) {
			continue
		}
		l = append(l, slotSeries{idx: f.id, name: "bağımlılık:" + f.f.ID, offs: &f.offs, most: depOffsets, keep: depKeepSlots,
			expr: func(off int64, failed bool) string {
				if failed {
					return f.sumExpr(slotSec, off, true)
				}
				return f.countExpr(slotSec, off)
			},
			values: func(rows []chstore.SpanMetricSeries) map[string]float64 { return pairValues(rows, f.svc, f.sub) }})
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
	for _, f := range d.deps {
		for _, k := range f.over {
			if by[k] == nil {
				by[k] = &cand{}
			}
		}
	}
	d.pairsCut = len(by) - len(d.pairs)
	if d.depSeries > maxPairs { // izlenmeyenler yer açar
		d.depSeries = 0
		for k := range d.pools {
			if k.fam < len(d.fams) || k.fam >= d.epBase() {
				continue
			}
			if d.pairs[k.svc] == nil {
				delete(d.pools, k)
				continue
			}
			d.depSeries++
		}
	}
}

func (d *Detector) pairOpen(f *depFam, key string) bool {
	svc, target, _ := strings.Cut(key, keySep)
	return d.isOpen(depEpKey(pc.MDepErr, f, svc, target)) || d.isOpen(depEpKey(pc.MDepLat, f, svc, target))
}

func (d *Detector) judgePairs(r *run, hours []int64, res *Result) {
	c := &res.Coverage
	c.Pairs, c.PairsDropped = len(d.pairs), d.pairsCut
	for _, f := range d.deps {
		switch {
		case f.state == famAbsent && f.partial:
			c.Unmeasured = append(c.Unmeasured, "bağımlılık ("+f.f.ID+"): etiketler eksik okundu")
		case f.state == famAbsent:
			c.Unmeasured = append(c.Unmeasured, "bağımlılık ("+f.f.ID+"): metrik yok")
		case f.state == famPresent && !f.hasErr:
			c.Unmeasured = append(c.Unmeasured, "bağımlılık hata oranı ("+f.f.ID+"): error_type etiketi görülmedi")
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
	k := seriesKey{f.id, name}
	b := d.baselineOf(k, hours)
	if !f.hasErr { // hata 0 mı, etiket mi yok bilinmiyor
		d.track(key, nil, r, &res.Events)
		return false, !b.err.ok || !d.pooled(k)
	}
	base, has := d.ref(series{name, true}, f.id, r.hour(), b.err)
	x := &reading{fam: f.id, base: base[0], ring: d.ring(r.end, func(fr *frame) detect.Sample {
		p, ok := fr.rt[f.id].m[name]
		if !ok || !(p.Load > 0) || !fr.er[f.id].full() || fr.er[f.id].gone {
			return detect.Sample{}
		}
		failed := min(fr.er[f.id].m[name], p.Load)
		return detect.Sample{Value: failed / p.Load, Load: p.Load, Failed: failed, OK: true}
	})}
	if !has {
		d.track(key, nil, r, &res.Events)
		return false, true
	}
	x.v = detect.Decide(pc.MDepErr, x.ring, x.base, detect.Pool{})
	clean = quiet(x.ring, x.v) && !d.isOpen(key)
	spread, pooled := d.spreadIn(k)
	if !pooled {
		d.track(key, nil, r, &res.Events)
		return clean, true
	}
	failing := d.isOpen(svcKey(svc, pc.MErr)) // çağıranın kendi hata olayı; servisler önce yargılanır
	if d.isOpen(key) || detect.NeedPool(x.ring, x.v) || failing && x.v.Violations > 0 {
		x.pool = errPool(x.ring)
		x.pool.Expected = max(x.base, floorRate) * x.pool.Calls
		x.pool.Spread = spread()
		x.v = detect.Quick(pc.MDepErr, x.ring, detect.Early{}, detect.Decide(pc.MDepErr, x.ring, x.base, x.pool), x.pool, d.isOpen(key))
		if failing {
			x.v = detect.Linked(pc.MDepErr, x.ring, x.v, x.pool)
		}
	}
	d.track(key, x, r, &res.Events)
	return clean, false
}

// latBase — çiftin olağan yüzdelikleri.
func (d *Detector) latBase(f *depFam, name string, hours []int64) usual {
	var l days
	lv := d.lv.levels[levelKey{name, false}]
	for _, h := range hours {
		fr := d.hours[h]
		if fr == nil || !fr.lat[f.id-len(d.fams)].full() || fr.rt[f.id].m[name].Load < minHourLoad {
			continue
		}
		if q, ok := fr.lat[f.id-len(d.fams)].m[name]; ok && !lv.before(h) {
			s := sound
			if !lv.covers(h) {
				s = d.sound(series{name, false}, h, h+hourSec)
			}
			l.add(s, q)
		}
	}
	return lv.apply(l.usual(), hours)
}

func (d *Detector) judgePairTime(r *run, f *depFam, svc, target string, hours []int64, res *Result) (clean bool) {
	key, name, li := depEpKey(pc.MDepLat, f, svc, target), pairKey(svc, target), f.id-len(d.fams)
	base, ok := d.ref(series{name, false}, f.id, r.hour(), d.latBase(f, name, hours))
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
	if ep := d.eps[key]; ep != nil && ep.open && d.latWaiting(f, svc, r.now, r.end, ep.seen) {
		res.Events = append(res.Events, ep.last) // son ölçüm geçerli; LastNs onu söyler
		return clean
	}
	d.track(key, pick(reads, d.eps[key], false), r, &res.Events)
	return clean
}
