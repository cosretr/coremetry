package problemdetect

// level.go — kalıcı seviye değişimi (§8b "Yeni olağan"). Gecikme ya da yük
// olayı 3 gün kararlı bir seviyede durursa kapanır ve o seviye taban olur. Karar
// VM geçmişinden verilir, bellekten değil: yeni lider saymaya baştan başlamaz.
// Hata oranı bu kurala hiç girmez.

import (
	"cmp"
	"fmt"
	"maps"
	"math"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/entity"
	"github.com/cilcenk/coremetry/internal/ml"
	pc "github.com/cilcenk/coremetry/internal/problemcore"
	"github.com/cilcenk/coremetry/internal/problemcore/detect"
)

const (
	levelFor   = detect.SettledHours * hourSec
	levelBack  = 14 * daySec // boşluk varsa en çok bu kadar geriye bakılır; günde 10 saatlik trafikte 72 saat 8 iş günüdür
	levelWin   = 900         // saatten okunan pencere (sn)
	levelCalls = 150         // penceredeki asgari istek: dakikada 10
	levelGroup = 5           // tek sorgudaki seri
	levelKept  = 30 * daySec // eski yük seviyesinin tanındığı süre
	levelPast  = 2           // tanınan eski yük seviyesi
	levelBand  = 0.25        // eski yük seviyesine yakınlık
	levelNear  = 0.98        // ölçüm tavanına yakınlık
	levelMost  = 300         // devredilen kayıt
	loadCarry  = hourSec     // bundan genç yük olayı devredilmez
)

// Level — kabul edilmiş yeni olağan. Tabana From'dan önceki saatler girmez.
type Level struct {
	Series string `json:"s"`           // servis, pairKey ya da rota anahtarı
	Load   bool   `json:"l,omitempty"` // yük; değilse süre
	From   int64  `json:"f"`           // kararlı dönemin ilk saati (unix sn)
	At     int64  `json:"a"`           // kabul anı
	// Now — süre: p50, p90 (DB çiftinde yalnız p95). O saatin 3 günü yokken taban.
	Now []float64 `json:"n,omitempty"`
	// Day — süre gün içinde dalgalanıyorsa günün saatine göre (UTC) aynı değerler;
	// 0 = bilinmiyor, Now geçerlidir.
	Day [][]float64 `json:"d,omitempty"`
	// Was — yük: eski olağanlar, yeniden eskiye. Bunlara dönüş sapma sayılmaz.
	Was []Past `json:"w,omitempty"`
}

// Past — At'te bırakılan yük seviyesi, günün saatine göre (UTC); 0 = bilinmiyor.
type Past struct {
	At int64     `json:"a"`
	V  []float64 `json:"v"`
}

type levelKey struct {
	name string
	load bool
}

// Carry — lider devrinde olay kimliklerinin yanında taşınanlar.
type Carry struct {
	Levels []Level  `json:"l,omitempty"`
	Loads  []string `json:"o,omitempty"` // açık yük olayları: çoğu hiçbir Problemin üyesi değildir
	Opens  []Open   `json:"e,omitempty"` // öteki açık olaylar; sırası carryOpens
}

// levelMemory — tick boyunca kullanılan seviye belleği.
type levelMemory struct {
	levels  map[levelKey]*Level
	samples map[seriesKey]map[int64]levelSample // saat başı → okuma; kaydı olan saat sorulmuştur
	hung    map[string]bool                     // asılı ya da çağıranı hata alan servis kimlikleri
	asked   map[seriesKey]int64                 // son sorulduğu dakika
	size    map[int]levelSize                   // aile → küçültülmüş sorgu
	closed  int64                               // Carry'nin gördüğü son dakika
}

func newLevelMemory() *levelMemory {
	return &levelMemory{levels: map[levelKey]*Level{}, samples: map[seriesKey]map[int64]levelSample{},
		asked: map[seriesKey]int64{}, size: map[int]levelSize{}}
}

// levelSample — saatin 15 dakikasının özeti.
type levelSample struct {
	calls float64
	q     [2]float64
	top   float64 // yüzdeliğin ölçüm tavanı; 0 = bilinmiyor
}

// covers — saat kabul edilmiş dönemdedir: olay ve eski motor kaydı onu
// tabandan çıkarmaz.
func (l *Level) covers(h int64) bool { return l != nil && h >= l.From && h+hourSec <= l.At }

func (l *Level) before(h int64) bool { return l != nil && h < l.From }

// apply — sürenin tabanı: o saatin yeterli günü yoksa kabul edilen seviye. hours
// aynı günün saatindeki taban saatleridir.
func (l *Level) apply(u usual, hours []int64) usual {
	if l == nil {
		return u
	}
	if u.sure = true; !u.ok {
		copy(u.v[:], l.Now)
		for i, day := range l.Day {
			if i < len(u.v) && len(day) == 24 && len(hours) > 0 {
				u.v[i] = cmp.Or(day[hours[0]/hourSec%24], u.v[i])
			}
		}
		u.ok = true
	}
	return u
}

// known — ring'in sonunda art arda kaç dakika eski bir yük seviyesindedir. Band
// dardır: geniş bandda yeni seviyeden büyük bir düşüş eskiye dönüş sanılırdı.
func (l *Level) known(ring []detect.Sample, hour int64) (most int) {
	if l == nil {
		return 0
	}
	for _, p := range l.Was {
		if len(p.V) != 24 {
			continue
		}
		was, n := p.V[hour/hourSec%24], 0
		for i := len(ring) - 1; i >= 0 && ring[i].OK && was > 0 && math.Abs(ring[i].Value-was) <= was*levelBand; i-- {
			n++
		}
		most = max(most, n)
	}
	return most
}

// settling — 3 günü doldurmuş açık olayları olan seri.
type settling struct {
	seriesKey
	load  bool
	n     int    // yargılanan yüzdelik
	first string // ilkinin kuralı
	start int64  // en erken olay (unix sn)
	eps   []epKey
}

// settlings — kararlılığı sorulacak seriler. Aynı serinin (ya da servisinin)
// hata olayı açıkken seviye olağan sayılmaz.
func (d *Detector) settlings(end int64) []settling {
	by := map[levelKey]*settling{}
	for k, ep := range d.eps {
		if !ep.open {
			continue
		}
		s := settling{load: k.measure == pc.MLoad, n: 2, first: pc.MMedian, start: ep.start / int64(time.Second)}
		failing := false
		switch {
		case k.red() && k.measure != pc.MErr:
			fam, ok := d.lastFam[k.svc]
			if !ok || s.load && d.lv.hung[k.entity()] {
				continue
			}
			s.seriesKey, failing = seriesKey{fam, k.svc}, d.isOpen(svcKey(k.svc, pc.MErr))
		case k.measure == pc.MDepLat:
			id, target, _ := strings.Cut(k.sub, "@")
			i := slices.IndexFunc(d.deps, func(f *depFam) bool { return f.f.ID == id })
			if i < 0 {
				continue
			}
			f := d.deps[i]
			s.seriesKey, s.n = seriesKey{f.id, pairKey(k.svc, target)}, len(f.stats())
			s.first = f.stats()[0].measure
			failing = d.isOpen(depEpKey(pc.MDepErr, f, k.svc, target)) || d.isOpen(svcKey(k.svc, pc.MErr))
		case strings.HasPrefix(k.ent, endpointPrefix) && (k.measure == pc.MMedian || k.measure == pc.MP90):
			x, ok := d.ep.routes[k.ent]
			if !ok {
				continue
			}
			s.seriesKey = seriesKey{d.epID(x.fam), x.key()}
			failing = d.isOpen(epKeyOf(pc.MErr, k.ent)) || d.isOpen(svcKey(x.svc, pc.MErr))
		default:
			continue
		}
		if failing {
			continue
		}
		lk := levelKey{s.svc, s.load}
		if old := by[lk]; old != nil && old.fam == s.fam {
			old.start, old.eps = min(old.start, s.start), append(old.eps, k)
			continue
		}
		s.eps = []epKey{k}
		by[lk] = &s
	}
	var out []settling
	for _, s := range by {
		if s.start = (s.start + hourSec - 1) / hourSec * hourSec; s.start+levelFor <= end/hourSec*hourSec {
			out = append(out, *s)
		}
	}
	slices.SortFunc(out, func(a, b settling) int {
		return cmp.Or(cmp.Compare(a.fam, b.fam), cmp.Compare(a.svc, b.svc))
	})
	return out
}

func (s *settling) measured(x levelSample) bool {
	if s.load {
		return x.calls >= minHourLoad
	}
	return x.calls >= levelCalls && x.q[0] > 0 && (s.n < 2 || x.q[1] > 0)
}

// window — olayın içindeki en yeni 72 ölçülmüş saat, yeniden eskiye. Boş saat
// sayılmaz, daha eskisi aranır. missing: o ana dek okunmamış saatler.
func (d *Detector) window(s *settling, end int64) (hours, missing []int64) {
	last := end/hourSec*hourSec - hourSec
	for h := last; h >= max(s.start, last+hourSec-levelBack) && len(hours)+len(missing) < detect.SettledHours; h -= hourSec {
		if x, asked := d.lv.samples[s.seriesKey][h]; !asked {
			missing = append(missing, h)
		} else if s.measured(x) {
			hours = append(hours, h)
		}
	}
	return hours, missing
}

// levelSize — ağır gelen kararlılık sorgusunun küçültülmüş boyu.
type levelSize struct{ hours, series int }

// levelName — ailenin rapordaki adı; ok false: aile okunamaz.
func (d *Detector) levelName(fam int) (name string, ok bool) {
	switch {
	case fam < len(d.fams):
		f := d.fams[fam]
		return "yeni olağan:" + f.pin.ID, f.state == famPresent
	case fam < d.epBase():
		f := d.deps[fam-len(d.fams)]
		return "yeni olağan:bağımlılık:" + f.f.ID, f.state == famPresent
	}
	f := d.fams[fam-d.epBase()]
	return "yeni olağan:endpoint:" + f.pin.ID, f.state == famPresent && f.route != ""
}

// levelJobs — kararlılık için eksik saatler, en çok limit sorgu. Her saatten 15
// dakika okunur ve pencere saatten saate kayar: saat içinde
// dalgalanan seviye tek bir ortalamanın arkasına saklanmaz. En uzun süredir
// sorulmayan grup öndedir; beklemedeki grup sırayı tutmaz.
func (r *run) levelJobs(limit int) []job {
	d := r.d
	type group struct {
		l     []settling
		want  map[int64]bool
		asked int64
	}
	var groups []*group
	for _, s := range d.settlings(r.end) {
		_, missing := d.window(&s, r.end)
		name, ok := d.levelName(s.fam)
		if len(missing) == 0 || !ok {
			continue
		}
		if !d.splits.on(name, r.now) {
			delete(d.lv.size, s.fam)
		}
		most := levelGroup
		if x, small := d.lv.size[s.fam]; small {
			most = x.series
		}
		var g *group
		if n := len(groups) - 1; n >= 0 && groups[n].l[0].fam == s.fam {
			g = groups[n]
		}
		if last := g != nil && g.l[len(g.l)-1].svc == s.svc; !last {
			if g == nil || len(g.l) >= most {
				g = &group{want: map[int64]bool{}, asked: math.MaxInt64}
				groups = append(groups, g)
			}
			g.l = append(g.l, s)
			g.asked = min(g.asked, d.lv.asked[s.seriesKey])
		}
		for _, h := range missing {
			g.want[h] = true
		}
	}
	slices.SortStableFunc(groups, func(a, b *group) int { return cmp.Compare(a.asked, b.asked) })
	var out []job
	for _, g := range groups {
		if len(out) >= limit {
			break
		}
		hours := slices.Sorted(maps.Keys(g.want))
		slices.Reverse(hours)
		if j := r.levelJob(g.l, hours); !d.wait.active(j.key, r.now) {
			out = append(out, j)
		}
	}
	return out
}

// alternation — adların birebir eşleşen regex'i.
func alternation(names []string) string {
	names = slices.Compact(slices.Sorted(slices.Values(names)))
	for i, s := range names {
		names[i] = regexp.QuoteMeta(s)
	}
	return strings.Join(names, "|")
}

// levelJob — grubun hours (yeniden eskiye) saatleri. topArm yüzdeliğin ölçüm
// tavanını (en büyük sonlu bucket sınırı) sorar; servis ailesinde bucket'lar
// zaten gelir.
func (r *run) levelJob(group []settling, hours []int64) job {
	d, fam := r.d, group[0].fam
	key, _ := d.levelName(fam)
	name := key
	size, small := d.lv.size[fam]
	if small {
		hours = hours[:min(len(hours), size.hours)]
		if size.series == 1 { // ağır olan tek seri ailenin kalanını bekletmez
			key += ":" + strings.ReplaceAll(group[0].svc, keySep, "/")
		}
	}
	svcs, subs := make([]string, len(group)), make([]string, len(group))
	for i, s := range group {
		svcs[i], subs[i], _ = strings.Cut(s.svc, keySep)
	}
	var arms func(off int64, i int) []string
	var topArm func(off int64) string
	var read func(rows map[string][]chstore.SpanMetricSeries, i int) map[string]levelSample
	tag := func(kind string, i int) string { return fmt.Sprintf("%s%d", kind, i) }
	const finite = `le!="+Inf"`
	top := func(svc, sub, sel string, off int64) string {
		return tagged(fmt.Sprintf(`max by (%s, %s) (label_value(increase(%s), "le"))`, svc, sub, window(sel, levelWin, off)), "top")
	}
	tops := func(rows map[string][]chstore.SpanMetricSeries, svc, sub string, scale float64, out map[string]levelSample) {
		for k, v := range pairValues(rows["top"], svc, sub) {
			if x, ok := out[k]; ok {
				x.top = v * scale
				out[k] = x
			}
		}
	}
	switch {
	case fam < len(d.fams):
		f := d.fams[fam]
		m := []string{ml.MatchRe(f.svc, alternation(svcs))}
		arms = func(off int64, i int) []string { return []string{tagged(f.bucketExpr(levelWin, off, m), tag("b", i))} }
		read = func(rows map[string][]chstore.SpanMetricSeries, i int) map[string]levelSample {
			out := map[string]levelSample{}
			for svc, p := range points(rows[tag("b", i)], f) {
				out[svc] = levelSample{p.Load, p.Q, ml.HistTop(p.B)}
			}
			return out
		}
	case fam < d.epBase():
		f := d.deps[fam-len(d.fams)]
		m := []string{ml.MatchRe(f.svc, alternation(svcs)), ml.MatchRe(f.sub, alternation(subs))}
		topArm = func(off int64) string {
			return top(f.svc, f.sub, ml.DepBucketSel(f.f, append(slices.Clone(m), finite)...), off)
		}
		arms = func(off int64, i int) []string {
			out := []string{tagged(fmt.Sprintf("sum by (%s, %s) (increase(%s))", f.svc, f.sub, window(ml.DepCountSel(f.f, m...), levelWin, off)), tag("n", i))}
			for j, s := range f.stats() {
				out = append(out, tagged(f.quantileExpr(s.q, levelWin, off, m), tag("q"+string(rune('a'+j)), i)))
			}
			return out
		}
		read = func(rows map[string][]chstore.SpanMetricSeries, i int) map[string]levelSample {
			out := map[string]levelSample{}
			for k, v := range pairValues(rows[tag("n", i)], f.svc, f.sub) {
				out[k] = levelSample{calls: v}
			}
			for j := range f.stats() {
				for k, v := range pairValues(rows[tag("q"+string(rune('a'+j)), i)], f.svc, f.sub) {
					x := out[k]
					x.q[j] = v * f.f.Scale
					out[k] = x
				}
			}
			tops(rows, f.svc, f.sub, f.f.Scale, out)
			return out
		}
	default:
		f := d.fams[fam-d.epBase()]
		m := []string{ml.MatchRe(f.svc, alternation(svcs)), ml.MatchRe(f.route, alternation(subs))}
		topArm = func(off int64) string {
			return top(f.svc, f.route, ml.REDBucketSel(f.pin, append(slices.Clone(m), finite)...), off)
		}
		arms = func(off int64, i int) []string {
			return []string{tagged(f.routeCount(levelWin, off, false, m...), tag("n", i)), tagged(f.routeQuant(levelWin, off, m...), tag("q", i))}
		}
		read = func(rows map[string][]chstore.SpanMetricSeries, i int) map[string]levelSample {
			out := map[string]levelSample{}
			q := f.routeQuantiles(rows[tag("q", i)])
			for k, v := range pairValues(rows[tag("n", i)], f.svc, f.route) {
				out[k] = levelSample{calls: v, q: q[k]}
			}
			tops(rows, f.svc, f.route, f.scale, out)
			return out
		}
	}
	var q []string
	bytes := 0
	for i, h := range hours {
		end := h + h/hourSec%4*levelWin + levelWin
		l := arms(r.end-end, i)
		if i == 0 && topArm != nil {
			l = append(l, topArm(r.end-end))
		}
		a := strings.Join(l, " or ")
		if bytes += len(a) + len(" or "); bytes > maxQueryLen && i > 0 {
			hours = hours[:i]
			break
		}
		q = append(q, a)
	}
	return r.query(key, strings.Join(q, " or "), func(rows map[string][]chstore.SpanMetricSeries, err error) bool {
		for _, s := range group {
			d.lv.asked[s.seriesKey] = r.end
		}
		if err != nil {
			if !tooHeavy(err) || len(hours) == 1 && len(group) == 1 {
				return false
			}
			// Önce saat, sonra seri sayısı yarıya iner.
			next := levelSize{len(hours) / 2, len(group)}
			if len(hours) == 1 {
				next = levelSize{1, len(group) / 2}
			}
			d.lv.size[fam] = next
			d.splits.set(name, r.now)
			return true
		}
		for i, h := range hours {
			got := read(rows, i)
			for _, s := range group {
				m := d.lv.samples[s.seriesKey]
				if m == nil {
					m = map[int64]levelSample{}
					d.lv.samples[s.seriesKey] = m
				}
				m[h] = got[s.svc]
			}
		}
		return false
	})
}

// acceptLevels — seviyesi 3 gündür kararlı olayları "yeni olağan" nedeniyle kapatır ve
// tabanı o döneme taşır. Karardan önce çağrılır: aynı dakikada yeni tabanla
// yargılanır.
func (d *Detector) acceptLevels(r *run) []pc.Event {
	l := d.settlings(r.end)
	keep := map[seriesKey]bool{}
	var out []pc.Event
	for i := range l {
		s := &l[i]
		keep[s.seriesKey] = true
		lv := d.settled(s, r)
		if lv == nil {
			continue
		}
		name := series{s.svc, false}
		d.lv.levels[levelKey{s.svc, s.load}] = lv
		if !s.load {
			delete(d.own, name)
			delete(d.open, name)
			d.forgetSpread(s.svc)
		}
		end := r.end * int64(time.Second)
		slices.SortFunc(s.eps, func(a, b epKey) int { return cmp.Compare(a.measure, b.measure) })
		for _, k := range s.eps {
			ep := d.eps[k]
			ep.open, ep.ended = false, end
			e := ep.last
			e.State, e.Learning, e.EndNs, e.EndReason = pc.StClosed, false, max(end, ep.start), pc.ReasonNewNormal
			out = append(out, e)
		}
	}
	maps.DeleteFunc(d.lv.samples, func(k seriesKey, _ map[int64]levelSample) bool { return !keep[k] })
	maps.DeleteFunc(d.lv.asked, func(k seriesKey, _ int64) bool { return !keep[k] })
	return out
}

// settled — serinin kabul edilen seviyesi; nil: kararlı değil ya da bilinmiyor.
func (d *Detector) settled(s *settling, r *run) *Level {
	hours, missing := d.window(s, r.end)
	// Son iki saatte ölçüm yoksa seviyenin sürdüğü bilinmiyor.
	if len(missing) > 0 || len(hours) < detect.SettledHours || hours[0] < r.end/hourSec*hourSec-2*hourSec {
		return nil
	}
	slices.Reverse(hours)
	at := func(h int64) levelSample { return d.lv.samples[s.seriesKey][h] }
	lv := &Level{Series: s.svc, Load: s.load, From: hours[0], At: r.end}
	if !s.load {
		// Tavanın üstündeki yüzdelik tavanda görünür: kötüleşme düz çizgi olur.
		var top float64
		for _, h := range hours {
			top = cmp.Or(at(h).top, top) // en yeni bilinen
		}
		for i := range s.n {
			v := make([]float64, len(hours))
			for j, h := range hours {
				if v[j] = at(h).q[i]; v[j] >= cmp.Or(at(h).top, top)*levelNear {
					v[j] = math.Inf(1) // tavan bilinmiyorsa da
				}
			}
			if !detect.SteadyHours(byHour(hours, v)) {
				return nil
			}
			var day []float64
			if !detect.Settled(v) {
				x, usual := hourly(hours, v)
				if !detect.Settled(x) || !detect.DailyWave(usual) {
					return nil
				}
				day = make([]float64, 24)
				for h, u := range usual {
					if !math.IsInf(u, 1) {
						day[h] = tenth(u)
					}
				}
			}
			lv.Now, lv.Day = append(lv.Now, tenth(detect.Median(v))), append(lv.Day, day)
		}
		// Eşiği tavanı aşan seviye, günün tek saatinde bile, kabul edilseydi
		// sonraki yavaşlama ölçülemezdi.
		if !(detect.Threshold(s.first, slices.Max(append([]float64{lv.Now[0]}, lv.Day[0]...))) < top*levelNear) {
			return nil
		}
		if !slices.ContainsFunc(lv.Day, func(l []float64) bool { return l != nil }) {
			lv.Day = nil
		}
		return lv
	}
	calls := make([]float64, len(hours))
	for j, h := range hours {
		calls[j] = at(h).calls
	}
	v, usual := hourly(hours, calls)
	// Yük yargılanmadan ve geçmiş okunurken servisin asılı olup olmadığı bilinmez.
	ep := d.eps[s.eps[0]]
	if !detect.Settled(v) || ep.adopted > 0 || len(r.fillJobs(1)) > 0 {
		return nil
	}
	was := make([]float64, 24)
	var ratio []float64
	for k, old := range ep.loads {
		if now := usual[int64(k.hour)] / (levelWin / minuteSec); k.fam == s.fam && now > 0 {
			was[k.hour] = tenth(old)
			ratio = append(ratio, old/now)
		}
	}
	for k, now := range usual { // devralınan olayda eski olağan yalnız birkaç saat için bilinir
		if was[k] == 0 {
			was[k] = tenth(now / (levelWin / minuteSec) * detect.Median(ratio))
		}
	}
	lv.Was = []Past{{r.end, was}}
	if old := d.lv.levels[levelKey{s.svc, true}]; old != nil {
		for _, p := range old.Was {
			if p.At >= r.end-levelKept && len(lv.Was) < levelPast {
				lv.Was = append(lv.Was, p)
			}
		}
	}
	return lv
}

// hourly — her değerin, aynı günün saatindeki değerlerin medyanına oranı ve o
// medyanlar: günlük dalga dalgalanma sayılmaz. Tek günü olan saat
// kıyaslanamaz; o zaman nil.
func hourly(hours []int64, v []float64) (ratio []float64, usual map[int64]float64) {
	usual = map[int64]float64{}
	for k, l := range byHour(hours, v) {
		if len(l) < 2 {
			return nil, nil
		}
		usual[k] = detect.Median(l)
	}
	for j, h := range hours {
		ratio = append(ratio, v[j]/usual[h/hourSec%24])
	}
	return ratio, usual
}

// byHour — günün saatine (UTC) göre değerler, v'nin sırasında.
func byHour(hours []int64, v []float64) map[int64][]float64 {
	by := map[int64][]float64{}
	for j, h := range hours {
		by[h/hourSec%24] = append(by[h/hourSec%24], v[j])
	}
	return by
}

func tenth(v float64) float64 { return math.Round(v*10) / 10 }

// pruneLevels — taban penceresi bütünüyle kabulden sonraysa kaydın süresi biter;
// yükte eski seviye bir süre daha tanınır.
func (d *Detector) pruneLevels(end int64) {
	d.lv.closed = end
	maps.DeleteFunc(d.lv.levels, func(k levelKey, l *Level) bool {
		if k.load {
			return l.At < end-levelKept
		}
		return l.At < end-keepDays*daySec
	})
	for _, m := range d.lv.samples {
		maps.DeleteFunc(m, func(h int64, _ levelSample) bool { return h < end-levelBack-hourSec })
	}
}

// loadBefore — olaydan önceki günlerin yükü; yeni lider süren değişimi kendi
// tabanı saymasın diye.
func (d *Detector) loadBefore(k seriesKey, hours []int64, start int64) (float64, bool) {
	if k.fam < 0 { // devirden sonra servis henüz okunmadı
		return 0, false
	}
	var v []float64
	lv := d.lv.levels[levelKey{k.svc, true}]
	for _, h := range hours {
		fr := d.hours[h]
		if fr == nil || h+hourSec > start/int64(time.Second) || lv.before(h) {
			continue
		}
		if p, ok := fr.rt[k.fam].m[k.svc]; ok {
			v = append(v, p.Load/60)
		}
	}
	return median(v), len(v) >= 2
}

// HoldLoad — asılı ya da çağıranı hata alan servisler: yükleri yeni olağan
// sayılmaz, düşüşleri eski seviyeye dönüş diye susturulmaz.
func (d *Detector) HoldLoad(entities []string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.lv.hung = map[string]bool{}
	for _, id := range entities {
		d.lv.hung[id] = true
	}
}

// Carry — sonraki lidere kalacak seviyeler ve açık olaylar.
func (d *Detector) Carry() Carry {
	d.mu.Lock()
	defer d.mu.Unlock()
	var c Carry
	for _, l := range d.lv.levels {
		c.Levels = append(c.Levels, *l)
	}
	slices.SortFunc(c.Levels, func(a, b Level) int {
		return cmp.Or(cmp.Compare(b.At, a.At), cmp.Compare(a.Series, b.Series), cmp.Compare(len(a.Was), len(b.Was)))
	})
	c.Levels = c.Levels[:min(len(c.Levels), levelMost)]
	type open struct {
		id    string
		start int64
	}
	var l []open
	for k, ep := range d.eps {
		if ep.open && k.measure == pc.MLoad && ep.start/int64(time.Second) <= d.lv.closed-loadCarry {
			l = append(l, open{ep.id, ep.start})
		}
	}
	slices.SortFunc(l, func(a, b open) int { return cmp.Or(cmp.Compare(a.start, b.start), cmp.Compare(a.id, b.id)) })
	for _, x := range l[:min(len(l), levelMost)] {
		c.Loads = append(c.Loads, x.id)
	}
	c.Opens = d.carryOpens()
	return c
}

// Resume — lider devri: önceki liderin Carry'si.
func (d *Detector) Resume(c Carry, now time.Time) {
	d.mu.Lock()
	for _, l := range c.Levels {
		if l.Series != "" && l.From > 0 && (l.Load || len(l.Now) > 0 && l.Now[0] > 0) {
			d.lv.levels[levelKey{l.Series, l.Load}] = &l
		}
	}
	d.mu.Unlock()
	d.Adopt(slices.DeleteFunc(slices.Clone(c.Loads), func(id string) bool {
		k, _, ok := parseID(id)
		return !ok || k.measure != pc.MLoad || !strings.HasPrefix(id, entity.ServiceID(""))
	}), now)
	d.resumeOpens(c.Opens, now)
}
