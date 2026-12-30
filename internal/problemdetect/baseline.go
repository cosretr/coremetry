package problemdetect

// baseline.go — taban ve oynaklık (§8b), yalnız bellekte. Taban = aynı yerel
// saatin son 7 gününün medyanı (aynı takvim sınıfında 3 gün varsa yalnız
// onlar); arıza görülen saatler atılır, 3 günün altında taban yoktur. Oynaklık
// 5 dakikalık havuzlardandır; 250 havuz yokken göreli hata kararı verilmez.

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/ml"
	"github.com/cilcenk/coremetry/internal/problemcore/detect"
	"github.com/cilcenk/coremetry/internal/promapi"
)

const (
	baseDays = 7
	minDays  = 3
	// maxIncident — bundan uzun kayıt tabandan çıkarılmaz: günlerce açık duran tek
	// kayıt servisi tabansız bırakırdı. Medyan iki kötü günü zaten eler.
	maxIncident = 24 * time.Hour
	minHourLoad = 10 // saatte bundan az istekten taban örneği çıkmaz

	slotSec     = 300
	maxOffsets  = 8   // tek sorgudaki dilim
	wantSlots   = 256 // soğuk açılışta okunan (~21 saat)
	keepSlots   = 864 // 3 gün
	minPools    = 250 // detect.Spread'in istediği
	floorRate   = 0.001
	poolMinutes = 5
)

type seriesKey struct {
	fam int
	svc string
}

// slotPool — bir serinin 5 dakikalık havuzu; slot = unix sn / 300.
type slotPool struct {
	slot          int64
	calls, failed float32
}

type span struct{ from, to int64 } // unix sn

func overlaps(l []span, from, to int64) bool {
	return slices.ContainsFunc(l, func(s span) bool { return s.from < to && from < s.to })
}

// series — arızası tabandan çıkarılan seri: servis, pairKey ya da topicKey ve
// ölçü sınıfı. Hata olayı hata tabanını, yavaşlama olayı süre tabanını siler.
type series struct {
	name string
	err  bool
}

// soundness — bir aralığın tabana uygunluğu.
type soundness int

const (
	broken soundness = iota // bilinen arıza ya da serinin aynı sınıftan olayı
	usable                  // yalnız öteki sınıfın ya da çiftin/rotanın servisinin olayı var
	sound
)

// sound — süren arıza da arızadır: kendi dakikaları tabana ve oynaklığa girseydi
// olay sürerken kapanırdı. usable aralık ancak sağlamı yetmeyince kullanılır:
// günlerce süren tek olay servisin öteki ölçülerini kör etmesin.
func (d *Detector) sound(s series, from, to int64) soundness {
	svc, _, sub := strings.Cut(s.name, keySep)
	switch {
	case overlaps(d.known[svc], from, to) || d.ownBroken(s, from, to):
		return broken
	case d.ownBroken(series{s.name, !s.err}, from, to) || sub && (d.ownBroken(series{svc, true}, from, to) || d.ownBroken(series{svc, false}, from, to)):
		return usable
	}
	return sound
}

func (d *Detector) ownBroken(s series, from, to int64) bool {
	start, open := d.open[s]
	return open && start < to || overlaps(d.own[s], from, to)
}

// healthy — adın iki sınıfta da olayı yok.
func (d *Detector) healthy(name string) bool {
	for _, err := range []bool{true, false} {
		if _, open := d.open[series{name, err}]; open || len(d.own[series{name, err}]) > 0 {
			return false
		}
	}
	return true
}

// usual — bir ölçünün tabanı; sure: yalnız sağlam günlerden.
type usual struct {
	v        [2]float64
	ok, sure bool
}

// days — ölçünün taban günleri.
type days struct{ sound, all [2][]float64 }

func (l *days) add(s soundness, v [2]float64) {
	for i := range v {
		if s == sound {
			l.sound[i] = append(l.sound[i], v[i])
		}
		if s != broken {
			l.all[i] = append(l.all[i], v[i])
		}
	}
}

func (l *days) usual() usual {
	v, sure := l.sound, true
	if len(v[0]) < minDays {
		v, sure = l.all, false
	}
	return usual{[2]float64{median(v[0]), median(v[1])}, len(v[0]) >= minDays, sure}
}

// held — olayı olan (ya da son günlerde olmuş) serinin son tabanları ve
// oynaklığı. Süren arızanın günleri ayıklandıkça geçmiş biter; seri o zaman
// bunlarla yargılanır.
type held struct {
	refs    map[refKey][2]float64
	spreads map[int]float64 // aile → oynaklık
}

// refKey — sınıf, taban ailesi ve günün saati (0–23); saat −1: son görülen.
type refKey struct {
	err       bool
	fam, hour int
}

func (d *Detector) hold(name string) {
	if d.held[name] == nil {
		d.held[name] = &held{map[refKey][2]float64{}, map[int]float64{}}
	}
}

// ref — serinin o saatteki tabanı. Sıra: sağlam günler, aynı saat için tutulan,
// kuşkulu günler, son tutulan.
func (d *Detector) ref(s series, fam int, hour int64, u usual) ([2]float64, bool) {
	h := d.held[s.name]
	if h == nil {
		return u.v, u.ok
	}
	k, last := refKey{s.err, fam, int(hour / hourSec % 24)}, refKey{s.err, fam, -1}
	old, has := h.refs[k]
	if u.ok && (u.sure || !has) {
		h.refs[k] = u.v
		if _, seen := h.refs[last]; u.sure || !seen {
			h.refs[last] = u.v
		}
		return u.v, true
	}
	if !has {
		old, has = h.refs[last]
	}
	return old, has
}

// refreshIncidents — saat değişince; okunamadıysa 10 dakikada bir. Okunana dek
// ya da liste eksikken taban yalnız medyana dayanır.
func (r *run) refreshIncidents(ctx context.Context) {
	d := r.d
	if d.o.Incidents == nil || (!d.incAt.IsZero() && r.now.Unix()/hourSec == d.incAt.Unix()/hourSec && (!d.incFail || r.now.Sub(d.incAt) < incRetry)) {
		return
	}
	d.incAt = r.now
	d.known = map[string][]span{}
	d.spread = map[seriesKey]float64{}
	l, err := d.o.Incidents(ctx, r.now.Add(-keepDays*24*time.Hour), r.now)
	if d.incFail = err != nil; d.incFail {
		r.fail("geçmiş arızalar: " + err.Error())
		return
	}
	for _, x := range l {
		if x.To.Sub(x.From) > maxIncident {
			continue
		}
		d.known[x.Service] = append(d.known[x.Service], span{x.From.Unix(), x.To.Unix()})
	}
}

func (d *Detector) calendar() (chstore.AnomalyCalendarConfig, *time.Location) {
	if d.o.Calendar != nil {
		if cal, loc := d.o.Calendar(); loc != nil {
			return cal, loc
		}
	}
	return chstore.AnomalyCalendarConfig{}, time.UTC
}

// baseHours — hour saatinin taban saatleri (unix sn), yeniden eskiye.
func (d *Detector) baseHours(hour int64) []int64 {
	cal, loc := d.calendar()
	at := time.Unix(hour, 0).In(loc)
	var out []int64
	for _, s := range ml.BaselineDates(at, baseDays, cal, loc) {
		day, err := time.ParseInLocation("2006-01-02", s, loc)
		if err != nil {
			continue
		}
		out = append(out, time.Date(day.Year(), day.Month(), day.Day(), at.Hour(), at.Minute(), 0, 0, loc).Unix())
	}
	return out
}

// baseline — bir servis × ailenin o saatteki olağanı.
type baseline struct {
	resp, err         usual // p50, p90; hata oranı
	load              float64
	loadOK            bool
	respRead, errRead bool // taban saatlerinin tümü okundu; ok değilse geçmiş yetersizdir
}

func (d *Detector) baseline(k seriesKey, hour int64) baseline {
	return d.baselineOf(k, d.baseHours(hour))
}

func (d *Detector) baselineOf(k seriesKey, hours []int64) baseline {
	b := baseline{respRead: true, errRead: true}
	if k.fam < 0 {
		return b
	}
	var resp, load, errs days
	all := 0
	svc, _, _ := strings.Cut(k.svc, keySep)
	timeLv, loadLv := d.lv.levels[levelKey{k.svc, false}], d.lv.levels[levelKey{k.svc, true}]
	for _, h := range hours {
		fr := d.hours[h]
		if fr == nil || !fr.rt[k.fam].full() {
			b.respRead, b.errRead = false, false
			continue
		}
		erFull := fr.er[k.fam].full()
		b.errRead = b.errRead && erFull
		p, ok := fr.rt[k.fam].m[k.svc]
		if !ok {
			continue
		}
		all++
		slow, failed := d.sound(series{k.svc, false}, h, h+hourSec), d.sound(series{k.svc, true}, h, h+hourSec)
		known := overlaps(d.known[svc], h, h+hourSec)
		if !loadLv.before(h) && (!known || loadLv.covers(h)) {
			load.add(max(usable, min(slow, failed)), [2]float64{p.Load / 60})
		}
		if p.Load < minHourLoad {
			continue
		}
		if timeLv.covers(h) {
			resp.add(sound, p.Q)
		} else if !known && !timeLv.before(h) {
			resp.add(slow, p.Q)
		}
		if erFull && !known {
			errs.add(failed, [2]float64{min(fr.er[k.fam].m[k.svc]/p.Load, 1)})
		}
	}
	b.resp, b.err = timeLv.apply(resp.usual(), hours), errs.usual()
	usualLoad := load.usual()
	b.load = usualLoad.v[0]
	// Yük kararı haftalık geçmiş ister: servis bütün taban günlerinde vardı.
	b.loadOK = b.respRead && (all == len(hours) || loadLv != nil) && usualLoad.ok
	return b
}

func median(v []float64) float64 {
	if len(v) == 0 {
		return 0
	}
	slices.Sort(v)
	n := len(v) / 2
	if len(v)%2 == 1 {
		return v[n]
	}
	return (v[n-1] + v[n]) / 2
}

// poolCount — isteği olan havuz sayısı; sure: sağlam olanlar tek başına yetiyor.
func (d *Detector) poolCount(k seriesKey) (n int, sure bool) {
	best := 0
	svc, _, _ := strings.Cut(k.svc, keySep)
	clean := len(d.known[svc]) == 0 && d.healthy(svc) && d.healthy(k.svc)
	for _, p := range d.pools[k] {
		if p.calls <= 0 {
			continue
		}
		s := sound
		if !clean {
			s = d.sound(series{k.svc, true}, p.slot*slotSec, (p.slot+1)*slotSec)
		}
		if s == sound {
			best++
		}
		if s != broken {
			n++
		}
	}
	return n, best >= minPools
}

// pooled — oynaklığı hesaplanabilen ya da tutulan seri.
func (d *Detector) pooled(k seriesKey) bool {
	if n, _ := d.poolCount(k); n >= minPools {
		return true
	}
	h := d.held[k.svc]
	if h == nil {
		return false
	}
	_, ok := h.spreads[k.fam]
	return ok
}

// spreadIn — serinin oynaklığı; geçmiş yetmiyorsa ya da kuşkuluysa tutulan.
// ok false: göreli karar verilemez.
func (d *Detector) spreadIn(k seriesKey) (get func() float64, ok bool) {
	n, sure := d.poolCount(k)
	h := d.held[k.svc]
	if h != nil {
		if v, has := h.spreads[k.fam]; has && !(sure && n >= minPools) {
			return func() float64 { return v }, true
		}
	}
	return func() float64 {
		v := d.spreadOf(k)
		if h != nil {
			h.spreads[k.fam] = v
		}
		return v
	}, n >= minPools
}

// spreadOf — serinin oynaklığı; saatte bir hesaplanır. Çağıran önce poolCount'a
// bakar: az havuzda detect.Spread 0 döner ve kural düz Poisson olurdu.
func (d *Detector) spreadOf(k seriesKey) float64 {
	if v, ok := d.spread[k]; ok {
		return v
	}
	least := usable
	if _, sure := d.poolCount(k); sure {
		least = sound
	}
	var use []slotPool
	var rates []float64
	for _, p := range d.pools[k] {
		if p.calls > 0 && d.sound(series{k.svc, true}, p.slot*slotSec, (p.slot+1)*slotSec) >= least {
			use = append(use, p)
			rates = append(rates, float64(p.failed/p.calls))
		}
	}
	own := median(rates)
	byHour := map[int64]float64{}
	past := make([]detect.Pool, 0, len(use))
	for _, p := range use {
		h := p.slot * slotSec / hourSec * hourSec
		rate, ok := byHour[h]
		if !ok {
			rate = own
			if b := d.baseline(k, h); b.err.ok {
				rate = b.err.v[0]
			}
			byHour[h] = rate
		}
		c, f := float64(p.calls), float64(p.failed)
		past = append(past, detect.Pool{Value: f / c, Calls: c, Failed: f, Expected: max(rate, floorRate) * c, OK: true})
	}
	v := detect.Spread(past)
	d.spread[k] = v
	return v
}

// poolFromFrames — tamamlanan 5 dakikalık dilimleri halkadan havuza ekler; ek
// sorgu yok. Dakikası eksik dilim eklenmez. Rota havuzu taramadan gelir: dar
// okumanın dakikası bütün rotaları taşımaz.
func (d *Detector) poolFromFrames(end int64) {
	if h := end / hourSec; h != d.hour {
		d.hour, d.spread = h, map[seriesKey]float64{}
	}
	for slot := end/slotSec - 1; slot >= end/slotSec-2 && slot > d.anchor; slot-- {
		for i := range d.epBase() { // RED ve bağımlılık aileleri
			if d.slots[i][slot] {
				continue
			}
			var frs []*frame
			for m := range int64(poolMinutes) {
				if fr := d.frames[slot*slotSec+(m+1)*minuteSec]; fr != nil && fr.rt[i].full() && fr.er[i].full() {
					frs = append(frs, fr)
				}
			}
			if len(frs) < poolMinutes {
				continue
			}
			calls, failed := map[string]float64{}, map[string]float64{}
			for _, fr := range frs {
				for s, p := range fr.rt[i].m {
					calls[s] += p.Load
					failed[s] += fr.er[i].m[s]
				}
			}
			d.addSlot(i, slot, calls, failed)
		}
	}
}

func (d *Detector) addSlot(fam int, slot int64, calls, failed map[string]float64) {
	d.slots[fam][slot] = true
	dep, ep := fam >= len(d.fams) && fam < d.epBase(), fam >= d.epBase()
	for s, c := range calls {
		if c > 0 {
			k := seriesKey{fam, s}
			if dep && d.pools[k] == nil {
				if d.depSeries >= maxPairs && d.pairs[s] == nil {
					continue
				}
				d.depSeries++
			}
			if ep && d.pools[k] == nil {
				if d.ep.series >= maxRoutes && !d.tracked(s) {
					continue
				}
				d.ep.series++
			}
			d.pools[k] = append(d.pools[k], slotPool{slot, float32(c), float32(min(failed[s], c))})
		}
	}
}

// ── geçmişin doldurulması ──

// fillJobs — bütçede kalan yerle (left istek), §8b sırasında: şimdiki saatin
// 3 günü, oynaklık, kalan günler ve sonraki saat, en son havuzu yetmeyen
// seriler için daha eski dilimler. Bağımlılık ve lag tabanının ilk 3 günü
// servis oynaklığından önce, kalanı sonra gelir; rotalar hepsinden sonradır.
// Rapora "atlandı" yazılmaz: bitene dek her dakika sürer.
func (r *run) fillJobs(left int) []job {
	d := r.d
	hour := r.hour()
	now, next := d.baseHours(hour), d.baseHours(hour+hourSec)
	first := now[:min(minDays, len(now))]
	r.latDays = map[int64]bool{}
	for _, l := range [][]int64{now, next} {
		for _, h := range l[:min(latDays, len(l))] {
			r.latDays[h] = true
		}
	}
	var jobs []job
	add := func(js []job) {
		for _, j := range js {
			if j.cost <= left && !d.wait.active(j.key, r.now) {
				jobs, left = append(jobs, j), left-j.cost
			}
		}
	}
	asked := map[int64]bool{} // now, first'ü kapsar
	askedAux := map[int64]bool{}
	hours := func(l []int64, asked map[int64]bool, jobs func(int64) []job) {
		for _, h := range l {
			if left > 0 && !asked[h] {
				asked[h] = true
				add(jobs(h))
			}
		}
	}
	hours(first, asked, r.hourJobs)
	hours(first, askedAux, r.auxHourJobs)
	add(r.spreadJobs(wantSlots, left))
	hours(now, asked, r.hourJobs)
	hours(next, asked, r.hourJobs)
	add(r.depSpreadJobs(wantSlots, left))
	hours(now, askedAux, r.auxHourJobs)
	hours(next, askedAux, r.auxHourJobs)
	askedEp := map[int64]bool{}
	hours(first, askedEp, r.epHourJobs)
	add(r.epSpreadJobs(wantSlots, left))
	hours(now, askedEp, r.epHourJobs)
	hours(next, askedEp, r.epHourJobs)
	if left > 0 && len(jobs) == 0 {
		if d.thin {
			add(r.spreadJobs(keepSlots, left))
		}
		if thin := d.thinFams(r.end); left > 0 && len(thin) > 0 {
			add(r.depSpreadJobs(depKeepSlots, left, thin...))
			add(r.epSpreadJobs(depKeepSlots, left, thin...))
		}
	}
	return jobs
}

// unread — ailenin en yeni want diliminden okunmamışı var. Saklama süresinden
// eskisi okunmaz.
func (d *Detector) unread(fam, want int, end int64) bool {
	for s := d.anchor; s > max(d.anchor-int64(want), end/slotSec-int64(d.keepOf(fam))); s-- {
		if !d.slots[fam][s] {
			return true
		}
	}
	return false
}

func (d *Detector) keepOf(fam int) int {
	if fam >= len(d.fams) {
		return depKeepSlots
	}
	return keepSlots
}

// poolsDone — serinin oynaklığı için okunacak dilim kalmadı: havuzu yetmeyen
// seride saklama süresinin tamamı okunur.
func (d *Detector) poolsDone(k seriesKey, end int64) bool {
	return d.poolsRead(k.fam) && (k.svc == "" || d.pooled(k) || !d.unread(k.fam, d.keepOf(k.fam), end))
}

// thinFams — izlenen bir çiftin ya da rotanın havuzu yetmeyen ve daha eski
// dilimi okunabilecek aileler.
func (d *Detector) thinFams(end int64) []int {
	var out []int
	var deep []bool
	for i := range d.slots {
		deep = append(deep, i >= len(d.fams) && d.unread(i, depKeepSlots, end))
	}
	add := func(fam int, key string, load float64, open bool) {
		if deep[fam] && (open || load >= lowLoad) && !d.pooled(seriesKey{fam, key}) {
			deep[fam], out = false, append(out, fam)
		}
	}
	for key, f := range d.pairs {
		if fr := d.frames[end]; deep[f.id] && fr != nil {
			add(f.id, key, fr.rt[f.id].m[key].Load, d.pairOpen(f, key))
		}
	}
	for ent, x := range d.ep.routes {
		if fam := d.epID(x.fam); deep[fam] {
			p, _ := d.lastRoute(x, end)
			add(fam, x.key(), p.calls, d.routeOpen(ent))
		}
	}
	return out
}

func (r *run) hourJobs(h int64) []job {
	return r.frameJobs(r.d.hourFrame(h), basePrefix, h+hourSec, hourSec)
}

func (d *Detector) hourFrame(h int64) *frame {
	fr := d.hours[h]
	if fr == nil {
		fr = d.newFrame()
		d.hours[h] = fr
	}
	d.settle(fr)
	return fr
}

// slotSeries — 5 dakikalık dilimleri geçmişten okunan bir aile.
type slotSeries struct {
	idx    int
	name   string
	offs   *int // tek sorgudaki dilim
	most   int  // offs'un tavanı
	keep   int
	expr   func(off int64, failed bool) string
	values func([]chstore.SpanMetricSeries) map[string]float64
}

func (r *run) spreadJobs(want, limit int) []job {
	var l []slotSeries
	for _, i := range r.d.need {
		if f := r.d.fams[i]; f.state == famPresent && f.status != "" {
			l = append(l, slotSeries{idx: f.idx, name: f.pin.ID, offs: &f.offs, most: maxOffsets, keep: keepSlots,
				expr:   func(off int64, failed bool) string { return f.countExpr(slotSec, off, failed) },
				values: func(rows []chstore.SpanMetricSeries) map[string]float64 { return values(rows, f.svc) }})
		}
	}
	return r.slotJobs(l, want, limit)
}

// slotJobs — aile başına okunmamış dilimler, yeniden eskiye; tek sorguda en çok
// offs dilimin isteği ve hatası.
func (r *run) slotJobs(l []slotSeries, want, limit int) []job {
	d := r.d
	var out []job
	for _, f := range l {
		if !d.splits.on("oynaklık:"+f.name, r.now) {
			*f.offs = f.most
		}
		var todo []int64
		for s := d.anchor; s > d.anchor-int64(want) && s > r.end/slotSec-int64(f.keep); s-- {
			if !d.slots[f.idx][s] {
				todo = append(todo, s)
			}
		}
		for len(todo) > 0 && len(out) < limit {
			n := min(*f.offs, len(todo))
			q := r.slotQuery(f, todo[:n])
			for len(q) > maxQueryLen && n > 1 {
				n--
				q = r.slotQuery(f, todo[:n])
			}
			slots := todo[:n]
			todo = todo[n:]
			out = append(out, r.query("oynaklık:"+f.name, q, func(rows map[string][]chstore.SpanMetricSeries, err error) bool {
				if err != nil {
					if tooHeavy(err) && *f.offs > 1 {
						d.splits.set("oynaklık:"+f.name, r.now)
						*f.offs = min(*f.offs, max(1, n/2)) // aynı turda düşen kardeşi yeniden bölmez
						return errors.Is(err, promapi.ErrTooLarge)
					}
					return false
				}
				for j, s := range slots {
					d.addSlot(f.idx, s, f.values(rows[slotTag("c", j)]), f.values(rows[slotTag("e", j)]))
				}
				return false
			}))
		}
	}
	return out
}

func slotTag(kind string, j int) string { return kind + strconv.Itoa(j) }

func (r *run) slotQuery(f slotSeries, slots []int64) string {
	var q []string
	for j, s := range slots {
		off := r.end - (s+1)*slotSec
		q = append(q, tagged(f.expr(off, false), slotTag("c", j)), tagged(f.expr(off, true), slotTag("e", j)))
	}
	return strings.Join(q, " or ")
}
