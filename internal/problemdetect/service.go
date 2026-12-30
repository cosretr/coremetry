package problemdetect

// service.go — servis düzeyi okuma: RED ailelerinin etiket keşfi, dakikanın
// (ve saatin) bucket ve hata sorguları, servis başına aile seçimi.

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/anomaly"
	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/ml"
)

// basePrefix — saatlik taban işlerinin ad öneki.
const basePrefix = "taban "

// tagLabel — birleşik sorguda satırın hangi parçadan geldiği.
const tagLabel = "cm_q"

const (
	maxQueryLen = 6000 // GET URL'i; ara katman sınırlarının altında (red_vm_query.go emsali)
	maxCuts     = 2    // dakikada en çok 4 servis grubu
	maxHourCuts = 3    // saatlik pencerede en çok 8
	namesLimit  = 1000
)

type famState uint8

const (
	famUnknown famState = iota // keşif yapılmadı ya da düştü
	famAbsent                  // VM'de yok
	famPresent
)

// family — bir RED ailesi (anomaly.REDFamilyPins sırasında).
type family struct {
	idx         int
	pin         anomaly.REDFamilyPin
	scale       float64
	state       famState
	svc, status string // status "" = hata ölçülemez
	route       string // "" = rota ölçülemez
	next        time.Time
	rows        int // son dakikanın bucket satırı: doluluk
	offs        int // oynaklık sorgusundaki dilim sayısı
}

// cell — bir ailenin bir penceredeki satırları; sorgu servis gruplarına
// bölünmüşse parça parça dolar.
type cell[T any] struct {
	parts int
	got   uint32
	gone  bool // aile yok: okundu, satırı yok
	m     map[string]T
}

func (c *cell[T]) full() bool { return c.gone || (c.parts > 0 && int(c.got) == 1<<c.parts-1) }

func (c *cell[T]) missing(parts, i int) bool {
	return !c.full() && (c.parts != parts || c.got&(1<<i) == 0)
}

func (c *cell[T]) put(parts, i int, m map[string]T) {
	if c.parts != parts {
		*c = cell[T]{parts: parts, m: map[string]T{}}
	}
	c.got |= 1 << i
	for k, v := range m {
		c.m[k] = v
	}
}

// frame — bir pencerenin (dakika ya da saat) okuması, aile başına.
// rt ve er'de önce RED aileleri, sonra bağımlılık aileleri (depFam.id) durur;
// ikincilerin anahtarı pairKey, RTPoint'inde yalnız Load doludur. En sonda rota
// aileleri (epID) gelir; onların hücresi yalnız sorulan rotaları taşır.
type frame struct {
	rt []cell[ml.RTPoint]
	er []cell[float64] // başarısız istek; satırı yoksa 0

	lat  []cell[quantiles] // bağımlılık ailesi → süre yüzdelikleri
	lat5 []cell[quantiles] // aynısı, son 5 dakikanın havuzu
	lag  cell[float64]     // topicKey → bekleyen kayıt
	pool cell[poolPoint]   // servis → en dolu havuz

	ep5 []cell[routePoint] // aile → rotanın son 5 dakikası
}

func (d *Detector) newFrame() *frame {
	n := d.epBase() + len(d.fams)
	return &frame{rt: make([]cell[ml.RTPoint], n), er: make([]cell[float64], n),
		lat: make([]cell[quantiles], len(d.deps)), lat5: make([]cell[quantiles], len(d.deps)),
		ep5: make([]cell[routePoint], len(d.fams))}
}

// settle — keşfin "yok" dediği aile okunmuş sayılır.
func (d *Detector) settle(fr *frame) {
	for i, f := range d.fams {
		if f.state == famAbsent && !fr.rt[i].full() {
			fr.rt[i].gone, fr.er[i].gone = true, true
		}
	}
	for i, f := range d.deps {
		if f.state == famAbsent && !fr.rt[f.id].full() {
			fr.rt[f.id].gone, fr.er[f.id].gone, fr.lat[i].gone, fr.lat5[i].gone = true, true, true, true
		}
	}
	fr.lag.gone = fr.lag.gone || d.lagSrc.state == famAbsent && !fr.lag.full()
	fr.pool.gone = fr.pool.gone || d.poolSrc.state == famAbsent && !fr.pool.full()
}

// labelVM — ml'in etiket keşfi REDVM ister; sayı sorguları bu yoldan gidemez
// (QueryPromQLInstant 1.000 seride sessizce keser).
type labelVM struct {
	VM
	partial *bool // etiket kümesi eksik olabilir
}

func (v labelVM) MetricLabelNamesIn(ctx context.Context, metric string, from, to time.Time) ([]string, bool, error) {
	names, partial, err := v.VM.MetricLabelNamesIn(ctx, metric, from, to)
	*v.partial = *v.partial || partial
	return names, partial, err
}

var errNoQuery = errors.New("problemdetect: bu yoldan sorgu atılmaz")

func (labelVM) QueryPromQLRange(context.Context, string, time.Time, time.Time, int, int) ([]chstore.SpanMetricSeries, error) {
	return nil, errNoQuery
}

func (labelVM) QueryPromQLInstant(context.Context, string, time.Time) ([]chstore.SpanMetricSeries, error) {
	return nil, errNoQuery
}

// discover — etiket keşfi. first: hiç bilinmeyen aileler (dakika okumasından
// önce); değilse süresi dolanların, kalan yere sığdığı kadar tazelenmesi.
func (r *run) discover(first bool) []job {
	var out []job
	left := r.d.bud.left(r.now) - r.keep
	for _, f := range r.d.fams {
		if (f.state == famUnknown) != first || r.now.Before(f.next) {
			continue
		}
		if left -= discoverCost; left < 0 && !first {
			break // eski etiketle okuma sürer, sonraki dakika tazelenir
		}
		var svc, route, status string
		var partial bool
		out = append(out, job{key: "etiket:" + f.pin.ID, cost: discoverCost,
			read: func(ctx context.Context) (err error) {
				to := time.Unix(r.end, 0)
				svc, route, status, err = ml.DiscoverREDLabels(ctx, labelVM{r.d.o.VM, &partial}, f.pin, to.Add(-15*time.Minute), to)
				return err
			},
			done: func(err error) bool {
				if err == nil && partial && f.state == famPresent { // eksik kümede görülmeyen etiket yok sayılmaz
					svc, route, status = f.svc, cmp.Or(f.route, route), cmp.Or(f.status, status)
				}
				switch {
				case err != nil: // eski etiket kalır
					f.next = r.now.Add(labelsErr)
				case svc == "":
					f.state, f.svc, f.route, f.status, f.next = famAbsent, "", "", "", r.now.Add(labelsGone)
				default:
					if f.state == famAbsent || f.svc != svc || f.route != route || f.status != status {
						r.d.forget(f.idx)
					}
					f.state, f.svc, f.route, f.status, f.next = famPresent, svc, route, status, r.now.Add(labelsOK)
				}
				return false
			}})
	}
	return out
}

// forget — ailenin etiketi değişti: saatleri yeniden okunur.
func (d *Detector) forget(fam int) {
	for _, h := range d.hours {
		for _, i := range []int{fam, d.epID(fam)} {
			h.rt[i], h.er[i] = cell[ml.RTPoint]{}, cell[float64]{}
		}
	}
}

// unit — tek sorguya giren aileler.
type unit []*family

func (u unit) name() string {
	ids := make([]string, len(u))
	for i, f := range u {
		ids[i] = f.pin.ID
	}
	sort.Strings(ids)
	return strings.Join(ids, "+")
}

// units — en dolu iki aile ayrı, kalanı birleşik: ağır ailenin hatası hafif
// ailelerin çoğunu bekletmez, sorgu sayısı 3'ü geçmez.
func units(fams []*family) []unit {
	fams = slices.Clone(fams)
	slices.SortStableFunc(fams, func(a, b *family) int { return b.rows - a.rows })
	var out []unit
	for i, f := range fams {
		if i < 3 {
			out = append(out, unit{f})
		} else {
			out[2] = append(out[2], f)
		}
	}
	return out
}

func (d *Detector) present(status bool) []*family {
	var out []*family
	for _, f := range d.fams {
		if f.state == famPresent && (!status || f.status != "") {
			out = append(out, f)
		}
	}
	return out
}

// minutes — tamamlanan dakikanın okunmamış işleri; sonra en çok iki dakika geri.
func (r *run) minutes() []job {
	var out []job
	for i := range int64(backfill + 1) {
		end := r.end - i*minuteSec
		if end < r.d.first {
			break
		}
		fr := r.d.frames[end]
		if fr == nil {
			fr = r.d.newFrame()
			r.d.frames[end] = fr
		}
		r.d.settle(fr)
		jobs := r.frameJobs(fr, "", end, minuteSec)
		if i == 0 {
			jobs = r.turns(jobs)
		}
		out = append(out, jobs...)
	}
	return out
}

// frameJobs — [end−win, end) penceresinin eksik sorguları: önce hata, sonra
// bucket. İstek sayısı +Inf bucket'ındandır, ayrı sayım sorgusu yok.
func (r *run) frameJobs(fr *frame, prefix string, end int64, win int) []job {
	d := r.d
	var out []job
	errs := d.present(true)
	groups, joint := []unit{errs}, !d.splits.on(prefix+"hata", r.now)
	if !joint {
		groups = units(errs)
	}
	for _, u := range groups {
		u = slices.DeleteFunc(slices.Clone(u), func(f *family) bool { return !fr.er[f.idx].missing(1, 0) })
		if len(u) == 0 {
			continue
		}
		var q []string
		for _, f := range u {
			q = append(q, tagged(f.countExpr(win, r.end-end, true), f.tag()))
		}
		out = append(out, r.query(prefix+"hata:"+u.name(), strings.Join(q, " or "), func(rows map[string][]chstore.SpanMetricSeries, err error) bool {
			if err != nil {
				if joint && len(u) > 1 && tooHeavy(err) {
					d.splits.set(prefix+"hata", r.now) // hangi ailenin ağır olduğu bilinsin
					return true
				}
				return false
			}
			for _, f := range u {
				fr.er[f.idx].put(1, 0, values(rows[f.tag()], f.svc))
			}
			return false
		}))
	}
	for _, u := range units(d.present(false)) {
		key := u.name()
		cuts := d.cuts[prefix+key]
		parts := 1 << len(cuts)
		for i := range parts {
			u := slices.DeleteFunc(slices.Clone(u), func(f *family) bool { return !fr.rt[f.idx].missing(parts, i) })
			if len(u) == 0 {
				continue
			}
			var q []string
			for _, f := range u {
				q = append(q, tagged(f.bucketExpr(win, r.end-end, partMatchers(f.svc, cuts, i)), f.tag()))
			}
			out = append(out, r.query(prefix+"süre:"+key, strings.Join(q, " or "), func(rows map[string][]chstore.SpanMetricSeries, err error) bool {
				if err != nil {
					return tooHeavy(err) && d.split(u, prefix+key, len(cuts), r.now)
				}
				for _, f := range u {
					pts := points(rows[f.tag()], f)
					if win != minuteSec {
						for s, p := range pts { // saatte yalnız yüzdelik gerekir
							p.B = nil
							pts[s] = p
						}
					} else if i == 0 {
						f.rows = len(rows[f.tag()]) * parts
					}
					fr.rt[f.idx].put(parts, i, pts)
				}
				return false
			}))
		}
	}
	return out
}

// query — tek anlık sorgu; satırlar etiketine göre ayrılır.
func (r *run) query(key, q string, done func(rows map[string][]chstore.SpanMetricSeries, err error) bool) job {
	var rows map[string][]chstore.SpanMetricSeries
	return job{key: key, cost: 1,
		read: func(ctx context.Context) error {
			got, err := r.d.o.VM.QueryPromQLInstantCapped(ctx, q, time.Unix(r.end, 0), seriesCap)
			if err != nil {
				return err
			}
			rows = map[string][]chstore.SpanMetricSeries{}
			for _, x := range got {
				t := ml.GroupLabels(x.GroupKey)[tagLabel]
				rows[t] = append(rows[t], x)
			}
			return nil
		},
		done: func(err error) bool { return done(rows, err) }}
}

func (f *family) tag() string { return "f" + strconv.Itoa(f.idx) }

func tagged(expr, tag string) string {
	return fmt.Sprintf("label_set(%s, %q, %q)", expr, tagLabel, tag)
}

func window(sel string, win int, off int64) string {
	s := fmt.Sprintf("%s[%ds]", sel, win)
	if off > 0 {
		s += fmt.Sprintf(" offset %ds", off)
	}
	return s
}

func (f *family) countExpr(win int, off int64, failed bool) string {
	m := ""
	if failed {
		m = ml.MatchRe(f.status, f.pin.ServerErr)
	}
	return fmt.Sprintf("sum by (%s) (increase(%s))", f.svc, window(ml.REDCountSel(f.pin, m), win, off))
}

func (f *family) bucketExpr(win int, off int64, matchers []string) string {
	return fmt.Sprintf("sum by (%s, le) (increase(%s))", f.svc, window(ml.REDBucketSel(f.pin, matchers...), win, off))
}

func values(rows []chstore.SpanMetricSeries, svcLabel string) map[string]float64 {
	out := make(map[string]float64, len(rows))
	for _, r := range rows {
		if v, ok := ml.InstantValue(r); ok && v >= 0 {
			if s := ml.GroupLabels(r.GroupKey)[svcLabel]; s != "" {
				out[s] += v
			}
		}
	}
	return out
}

// points — servis özetleri. VM'in 0 dediği servis de satırdır (Load 0); satırı
// hiç gelmeyen ölçülmemiştir.
func points(rows []chstore.SpanMetricSeries, f *family) map[string]ml.RTPoint {
	out := ml.RTFromBuckets(rows, f.svc, f.scale)
	for _, r := range rows {
		if v, ok := ml.InstantValue(r); !ok || v != 0 {
			continue
		}
		lb := ml.GroupLabels(r.GroupKey)
		s := lb[f.svc]
		if le, err := strconv.ParseFloat(lb["le"], 64); err != nil || !math.IsInf(le, 1) || s == "" {
			continue
		}
		if _, ok := out[s]; !ok {
			out[s] = ml.RTPoint{}
		}
	}
	return out
}

// ── servis bölmesi ──

// cut — adları ikiye ayıran yüklem: pos'uncu karakter kümede mi. İki yarı her
// adı tam bir kez kapsar; listede olmayan ad da birine düşer.
type cut struct {
	pos int
	set string
}

func (c cut) has(s string) bool {
	return len(s) > c.pos && strings.IndexByte(c.set, s[c.pos]) >= 0
}

func (c cut) regex(in bool) string {
	if in {
		return fmt.Sprintf(".{%d}[%s].*", c.pos, c.set)
	}
	return fmt.Sprintf(".{0,%d}|.{%d}[^%s].*", c.pos, c.pos, c.set)
}

func partMatchers(label string, cuts []cut, part int) []string {
	var out []string
	for i, c := range cuts {
		out = append(out, ml.MatchRe(label, c.regex(part&(1<<i) == 0)))
	}
	return out
}

// split — sığmayan sorguyu servislere göre ikiye böler; bölünemezse false.
func (d *Detector) split(u unit, key string, have int, now time.Time) bool {
	most := maxCuts
	if strings.HasPrefix(key, basePrefix) {
		most = maxHourCuts
	}
	if len(d.cuts[key]) != have { // aynı turda başka parça zaten böldü
		return true
	}
	if have >= most {
		return false
	}
	names := d.serviceNames(u)
	if len(names) == 0 && !d.asked[key] {
		d.ask[key] = u[0]
		return true
	}
	return d.cutBy(key, names, now)
}

// cutBy — birimin bölmesine bir yüklem ekler; adlar ayrılamıyorsa false.
func (d *Detector) cutBy(key string, names []string, now time.Time) bool {
	c, ok := bestCut(names, d.cuts[key])
	if ok {
		d.cuts[key] = append(slices.Clone(d.cuts[key]), c)
		d.heavy[key] = true
		d.splits.set(key, now)
	}
	return ok
}

// rejoin — süresi dolan bölmeler kalkar.
func (d *Detector) rejoin(now time.Time) {
	for key := range d.heavy {
		if !d.splits.on(key, now) {
			delete(d.cuts, key)
			delete(d.heavy, key)
		}
	}
}

// listNames — servis listesi hiç bilinmeden bölünecek sorgular için adlar.
func (r *run) listNames() []job {
	d := r.d
	var out []job
	for _, key := range slices.Sorted(maps.Keys(d.ask)) {
		f := d.ask[key]
		var names []string
		out = append(out, job{key: "servisler:" + key, cost: 1,
			read: func(ctx context.Context) (err error) {
				to := time.Unix(r.end, 0)
				names, _, err = d.o.VM.MetricLabelValuesIn(ctx, ml.REDDiscoveryMetric(f.pin), f.svc, to.Add(-15*time.Minute), to, namesLimit)
				return err
			},
			done: func(err error) bool {
				if err == nil {
					delete(d.ask, key)
					d.asked[key] = !d.cutBy(key, names, r.now)
				}
				return false
			}})
	}
	return out
}

func (d *Detector) serviceNames(u unit) []string {
	set := map[string]bool{}
	for _, f := range u {
		for _, fr := range d.frames {
			for s := range fr.rt[f.idx].m {
				set[s] = true
			}
			for s := range fr.er[f.idx].m {
				set[s] = true
			}
		}
	}
	out := make([]string, 0, len(set))
	for s := range set {
		out = append(out, s)
	}
	sort.Strings(out)
	return out
}

// bestCut — adları en dengeli bölen karakter konumu. Var olan bölmelerin en
// büyük parçasına bakılır.
func bestCut(names []string, cuts []cut) (cut, bool) {
	groups := map[int][]string{}
	for _, s := range names {
		k := 0
		for i, c := range cuts {
			if !c.has(s) {
				k |= 1 << i
			}
		}
		groups[k] = append(groups[k], s)
	}
	big := groups[0]
	for k := range 1 << len(cuts) {
		if len(groups[k]) > len(big) {
			big = groups[k]
		}
	}
	best, score := cut{}, len(big)
	for pos := range 32 {
		n := map[byte]int{}
		for _, s := range big {
			if len(s) > pos && alnum(s[pos]) {
				n[s[pos]]++
			}
		}
		chars := make([]byte, 0, len(n))
		for c := range n {
			chars = append(chars, c)
		}
		slices.SortFunc(chars, func(a, b byte) int {
			if n[a] != n[b] {
				return n[b] - n[a]
			}
			return int(a) - int(b)
		})
		set, in := []byte{}, 0
		for _, c := range chars {
			if 2*(in+n[c]) <= len(big) || in == 0 {
				set, in = append(set, c), in+n[c]
			}
		}
		if worst := max(in, len(big)-in); len(set) > 0 && worst < score {
			slices.Sort(set)
			best, score = cut{pos, string(set)}, worst
		}
	}
	return best, score < len(big)
}

func alnum(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9'
}
