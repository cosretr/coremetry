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
	levelBack  = baseDays * daySec // boşluk varsa en çok bu kadar geriye bakılır
	levelWin   = 900               // saatten okunan pencere (sn)
	levelCalls = 150               // penceredeki asgari istek: dakikada 10
	levelGroup = 5                 // tek sorgudaki seri
	levelKept  = 30 * daySec       // eski yük seviyesinin tanındığı süre
	levelMost  = 300               // devredilen kayıt
	loadCarry  = hourSec           // bundan genç yük olayı devredilmez
)

// Level — kabul edilmiş yeni olağan. Tabana From'dan önceki saatler girmez.
type Level struct {
	Series string `json:"s"`           // servis, pairKey ya da rota anahtarı
	Load   bool   `json:"l,omitempty"` // yük; değilse süre
	From   int64  `json:"f"`           // kararlı dönemin ilk saati (unix sn)
	At     int64  `json:"a"`           // kabul anı
	// Now — süre: p50, p90 (DB çiftinde yalnız p95). O saatin 3 günü yokken taban.
	Now []float64 `json:"n,omitempty"`
	// Was — yük: günün saatine göre eski olağan (UTC); 0 = bilinmiyor. Bu seviyeye
	// dönüş sapma sayılmaz.
	Was []float64 `json:"w,omitempty"`
}

type levelKey struct {
	name string
	load bool
}

// Carry — lider devrinde olay kimliklerinin yanında taşınanlar.
type Carry struct {
	Levels []Level  `json:"l,omitempty"`
	Loads  []string `json:"o,omitempty"` // açık yük olayları: çoğu hiçbir Problemin üyesi değildir
}

// levelMemory — tick boyunca kullanılan seviye belleği.
type levelMemory struct {
	levels  map[levelKey]*Level
	samples map[seriesKey]map[int64]levelSample // saat başı → okuma; kaydı olan saat sorulmuştur
	hung    map[string]bool                     // asılı servis kimlikleri: yük düşüşü olağan sayılmaz
	closed  int64                               // Carry'nin gördüğü son dakika
}

func newLevelMemory() *levelMemory {
	return &levelMemory{levels: map[levelKey]*Level{}, samples: map[seriesKey]map[int64]levelSample{}}
}

// levelSample — saatin 15 dakikasının özeti.
type levelSample struct {
	calls float64
	q     [2]float64
}

// covers — saat kabul edilmiş dönemdedir: olay ve eski motor kaydı onu
// tabandan çıkarmaz.
func (l *Level) covers(h int64) bool { return l != nil && h >= l.From && h+hourSec <= l.At }

func (l *Level) before(h int64) bool { return l != nil && h < l.From }

// apply — sürenin tabanı: o saatin yeterli günü yoksa kabul edilen seviye.
func (l *Level) apply(u usual) usual {
	if l == nil {
		return u
	}
	if u.sure = true; !u.ok {
		copy(u.v[:], l.Now)
		u.ok = true
	}
	return u
}

// known — ring'in sonunda art arda kaç dakika eski yük seviyesindedir.
func (l *Level) known(ring []detect.Sample, hour int64) (n int) {
	if l == nil || len(l.Was) != 24 {
		return 0
	}
	was := l.Was[hour/hourSec%24]
	for i := len(ring) - 1; i >= 0 && ring[i].OK && ring[i].Value > was/2 && ring[i].Value < was*2; i-- {
		n++
	}
	return n
}

// settling — 3 günü doldurmuş açık olayları olan seri.
type settling struct {
	seriesKey
	load  bool
	n     int   // yargılanan yüzdelik
	start int64 // en erken olay (unix sn)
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
		s := settling{load: k.measure == pc.MLoad, n: 2, start: ep.start / int64(time.Second)}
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

// levelJobs — kararlılık için eksik saatler, en çok limit sorgu. Her saatten 15
// dakika okunur ve pencere saatten saate kayar: saat içinde dalgalanan seviye
// tek bir ortalamanın arkasına saklanmaz.
func (r *run) levelJobs(limit int) []job {
	d := r.d
	var out []job
	var group []settling
	var want map[int64]bool
	flush := func() {
		if len(group) > 0 && len(want) > 0 && len(out) < limit {
			hours := slices.Sorted(maps.Keys(want))
			slices.Reverse(hours)
			if j, ok := r.levelJob(group, hours); ok {
				out = append(out, j)
			}
		}
		group, want = nil, map[int64]bool{}
	}
	flush()
	for _, s := range d.settlings(r.end) {
		_, missing := d.window(&s, r.end)
		if len(missing) == 0 || len(out) >= limit {
			continue
		}
		if len(group) > 0 && (group[0].fam != s.fam || len(group) == levelGroup) {
			flush()
		}
		if i := len(group) - 1; i < 0 || group[i].svc != s.svc {
			group = append(group, s)
		}
		for _, h := range missing {
			want[h] = true
		}
	}
	flush()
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

func (r *run) levelJob(group []settling, hours []int64) (job, bool) {
	d, fam := r.d, group[0].fam
	svcs, subs := make([]string, len(group)), make([]string, len(group))
	for i, s := range group {
		svcs[i], subs[i], _ = strings.Cut(s.svc, keySep)
	}
	var name string
	var arms func(off int64, i int) []string
	var read func(rows map[string][]chstore.SpanMetricSeries, i int) map[string]levelSample
	tag := func(kind string, i int) string { return fmt.Sprintf("%s%d", kind, i) }
	switch {
	case fam < len(d.fams):
		f := d.fams[fam]
		if f.state != famPresent {
			return job{}, false
		}
		name = f.pin.ID
		m := []string{ml.MatchRe(f.svc, alternation(svcs))}
		arms = func(off int64, i int) []string { return []string{tagged(f.bucketExpr(levelWin, off, m), tag("b", i))} }
		read = func(rows map[string][]chstore.SpanMetricSeries, i int) map[string]levelSample {
			out := map[string]levelSample{}
			for svc, p := range points(rows[tag("b", i)], f) {
				out[svc] = levelSample{p.Load, p.Q}
			}
			return out
		}
	case fam < d.epBase():
		f := d.deps[fam-len(d.fams)]
		if f.state != famPresent {
			return job{}, false
		}
		name = "bağımlılık:" + f.f.ID
		m := []string{ml.MatchRe(f.svc, alternation(svcs)), ml.MatchRe(f.sub, alternation(subs))}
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
			return out
		}
	default:
		f := d.fams[fam-d.epBase()]
		if f.state != famPresent || f.route == "" {
			return job{}, false
		}
		name = "endpoint:" + f.pin.ID
		m := []string{ml.MatchRe(f.svc, alternation(svcs)), ml.MatchRe(f.route, alternation(subs))}
		arms = func(off int64, i int) []string {
			return []string{tagged(f.routeCount(levelWin, off, false, m...), tag("n", i)), tagged(f.routeQuant(levelWin, off, m...), tag("q", i))}
		}
		read = func(rows map[string][]chstore.SpanMetricSeries, i int) map[string]levelSample {
			out := map[string]levelSample{}
			q := f.routeQuantiles(rows[tag("q", i)])
			for k, v := range pairValues(rows[tag("n", i)], f.svc, f.route) {
				out[k] = levelSample{v, q[k]}
			}
			return out
		}
	}
	var q []string
	size := 0
	for i, h := range hours {
		end := h + h/hourSec%4*levelWin + levelWin
		a := strings.Join(arms(r.end-end, i), " or ")
		if size += len(a) + len(" or "); size > maxQueryLen && i > 0 {
			hours = hours[:i]
			break
		}
		q = append(q, a)
	}
	return r.query("yeni olağan:"+name, strings.Join(q, " or "), func(rows map[string][]chstore.SpanMetricSeries, err error) bool {
		if err != nil {
			return false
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
	}), true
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
		for i := range s.n {
			v := make([]float64, len(hours))
			for j, h := range hours {
				v[j] = at(h).q[i]
			}
			if !detect.Settled(v) {
				return nil
			}
			lv.Now = append(lv.Now, tenth(detect.Median(v)))
		}
		return lv
	}
	// Yük günün saatine göre değişir: her saat aynı saatin öteki günleriyle
	// kıyaslanır. Tek günü olan saat kıyaslanamaz.
	by := map[int64][]float64{}
	for _, h := range hours {
		by[h/hourSec%24] = append(by[h/hourSec%24], at(h).calls)
	}
	usual := map[int64]float64{}
	for k, v := range by {
		if len(v) < 2 {
			return nil
		}
		usual[k] = detect.Median(v)
	}
	v := make([]float64, len(hours))
	for j, h := range hours {
		v[j] = at(h).calls / usual[h/hourSec%24]
	}
	// Geçmiş okunurken servisin asılı olup olmadığı henüz bilinmez.
	if !detect.Settled(v) || len(r.fillJobs(1)) > 0 {
		return nil
	}
	lv.Was = make([]float64, 24)
	ep := d.eps[s.eps[0]]
	var ratio []float64
	for k, was := range ep.loads {
		if now := usual[int64(k.hour)] / (levelWin / minuteSec); k.fam == s.fam && now > 0 {
			lv.Was[k.hour] = tenth(was)
			ratio = append(ratio, was/now)
		}
	}
	for k, now := range usual { // devralınan olayda eski olağan yalnız birkaç saat için bilinir
		if lv.Was[k] == 0 {
			lv.Was[k] = tenth(now / (levelWin / minuteSec) * detect.Median(ratio))
		}
	}
	return lv
}

func tenth(v float64) float64 { return math.Round(v*10) / 10 }

// pruneLevels — taban penceresi bütünüyle yeni seviyedeyse kaydın süresi biter;
// yükte eski seviye bir süre daha tanınır.
func (d *Detector) pruneLevels(end int64) {
	d.lv.closed = end
	maps.DeleteFunc(d.lv.levels, func(k levelKey, l *Level) bool {
		return l.From < end-keepDays*daySec && (!k.load || l.At < end-levelKept)
	})
	for _, m := range d.lv.samples {
		maps.DeleteFunc(m, func(h int64, _ levelSample) bool { return h < end-keepDays*daySec })
	}
}

// loadBefore — olaydan önceki günlerin yükü; yeni lider süren değişimi kendi
// tabanı saymasın diye.
func (d *Detector) loadBefore(k seriesKey, hours []int64, start int64) (float64, bool) {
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

// HoldLoad — asılı servislerin yük düşüşü yeni olağan sayılmaz.
func (d *Detector) HoldLoad(entities []string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.lv.hung = map[string]bool{}
	for _, id := range entities {
		d.lv.hung[id] = true
	}
}

// Carry — sonraki lidere kalacak seviyeler ve açık yük olayları.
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
}
