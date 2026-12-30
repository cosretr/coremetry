package problemdetect

// endpoint.go — rota düzeyi hata oranı ve yanıt süresi (§2.3, §8b), iki
// kademede. Tam tarama 5 dakikada bir en yoğun rotaları okur; arada dakikalık
// dar okuma yalnız eşiğe yaklaşan, servisi ihlalde ya da olayı açık rotaları
// sorar. Okunmayan dakika örnek değildir: rota ne temiz ne bozuk sayılır.
// Rota, servisinin yargılandığı ailede okunur; taban ve oynaklık servislerle
// aynı makinedendir.

import (
	"cmp"
	"fmt"
	"maps"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/ml"
	pc "github.com/cilcenk/coremetry/internal/problemcore"
	"github.com/cilcenk/coremetry/internal/problemcore/detect"
)

const (
	maxRoutesPerSvc = 10
	maxRoutes       = 2_000 // izlenen rota; açık olayı olan tavana takılmaz
	epOffsets       = 8     // tek oynaklık sorgusundaki dilim
	scanEvery       = poolMinutes * minuteSec

	endpointPrefix = "endpoint:"
	narrowKey      = "endpoint dar"
	phiLabel       = "ep_phi"
	epSplit        = "endpoint" // tarama aileye bölündü
)

var epMeasures = []string{pc.MErr, pc.MMedian, pc.MP90}

// EndpointID — rota "/" ile başlamıyorsa araya boşluk girer; yoksa servis adı
// ile rota ayrılamazdı.
func EndpointID(svc, route string) string {
	if !strings.HasPrefix(route, "/") {
		route = " " + route
	}
	return endpointPrefix + svc + route
}

// splitEndpoint — kimlikten servis ve rota. Servis adında "/" varsa yanılır:
// yalnız devralınan, henüz ölçülmemiş olayda kullanılır.
func splitEndpoint(ent string) (svc, route string, ok bool) {
	rest, is := strings.CutPrefix(ent, endpointPrefix)
	i := strings.IndexAny(rest, "/ ")
	if !is || i <= 0 || i == len(rest)-1 && rest[i] == ' ' {
		return "", "", false
	}
	return rest[:i], strings.TrimPrefix(rest[i:], " "), true
}

func epKeyOf(measure, ent string) epKey { return epKey{measure: measure, ent: ent} }

// route — izlenen bir rota.
type route struct {
	svc, name string
	fam       int // servisinin ailesi
}

func (x route) key() string { return pairKey(x.svc, x.name) }

// routePoint — rotanın bir penceredeki okuması.
type routePoint struct {
	calls, failed float64
	q             [2]float64 // p50, p90 (ms)
	hasQ          bool
}

// svcNow — servisin bu dakikadaki ailesi ve yükü (0 = bilinmiyor).
type svcNow struct {
	fam  int
	load float64
}

// epScan — ailenin son tam taraması.
type epScan struct {
	at    int64 // okunan dakikanın sonu
	loads map[string]float64
	total map[string]float64 // servis → isteği olan rota sayısı
}

// epMemory — rota belleği. offs: aile → oynaklık sorgusundaki dilim.
type epMemory struct {
	svcs       map[string]svcNow
	scans      map[int]epScan
	routes     map[string]route // varlık kimliği → rota
	offs       []int
	scanned    int64 // tarama yapılan son dakika
	narrowed   int64 // dar okuma yapılan son dakika
	narrow     int   // son dar okumadaki rota
	narrowLeft int   // sorguya sığmayan
	series     int   // havuzu tutulan rota serisi
}

func newEpMemory(fams int) *epMemory {
	m := &epMemory{svcs: map[string]svcNow{}, scans: map[int]epScan{}, routes: map[string]route{}, offs: make([]int, fams)}
	for i := range m.offs {
		m.offs[i] = epOffsets
	}
	return m
}

// epBase, epID — rota ailelerinin çerçeve ve havuzdaki yeri: RED ve bağımlılık
// ailelerinden sonra.
func (d *Detector) epBase() int      { return len(d.fams) + len(d.deps) }
func (d *Detector) epID(fam int) int { return d.epBase() + fam }
func (d *Detector) setServices(l []view) {
	d.ep.svcs = make(map[string]svcNow, len(l))
	for i := range l {
		if v := &l[i]; v.fam >= 0 {
			d.ep.svcs[v.svc] = svcNow{v.fam, v.last().Load}
		}
	}
}

// ── sorgular ──

func (f *family) routeBy() string { return f.svc + ", " + f.route }

func (f *family) routeCount(win int, off int64, failed bool, m ...string) string {
	m = append([]string{ml.MatchSet(f.route)}, m...)
	if failed {
		m = append(m, ml.MatchRe(f.status, f.pin.ServerErr))
	}
	return fmt.Sprintf("sum by (%s) (increase(%s))", f.routeBy(), window(ml.REDCountSel(f.pin, m...), win, off))
}

// routeTop — servis başına en yoğun 10 rota, toplam 2.000.
func (f *family) routeTop(win int, off int64) string {
	return fmt.Sprintf("topk(%d, topk by (%s) (%d, %s))", maxRoutes, f.svc, maxRoutesPerSvc, f.routeCount(win, off, false))
}

// routeQuant — yüzdelikleri VM hesaplar; bucket satırı dönmez.
func (f *family) routeQuant(win int, off int64, m ...string) string {
	m = append([]string{ml.MatchSet(f.route)}, m...)
	return fmt.Sprintf("histogram_quantiles(%q, 0.5, 0.9, sum by (%s, le) (increase(%s)))", phiLabel, f.routeBy(),
		window(ml.REDBucketSel(f.pin, m...), win, off))
}

func (f *family) epTag(kind string) string { return kind + "x" + strconv.Itoa(f.idx) }

// topArms — pencerenin sayı, hata ve yüzdelik kolları, en yoğun rotalar için.
// Hatası olmayan rota satır döndürmez; sayısı okunmuşsa hatası 0'dır.
func (f *family) topArms(pre string, win int, off int64) []string {
	top := f.routeTop(win, off)
	out := []string{tagged(top, f.epTag(pre+"n")),
		tagged(f.routeQuant(win, off)+fmt.Sprintf(" and on (%s) ", f.routeBy())+top, f.epTag(pre+"q"))}
	if f.status != "" {
		out = append(out, tagged(f.routeCount(win, off, true)+" > 0", f.epTag(pre+"e")))
	}
	return out
}

// scanArms — tam tarama: dakika, 5 dakikalık havuz, servis başına rota sayısı.
func (f *family) scanArms() []string {
	out := append(f.topArms("m", minuteSec, 0), f.topArms("p", scanEvery, 0)...)
	return append(out, tagged(fmt.Sprintf("count by (%s) (%s > 0)", f.svc, f.routeCount(minuteSec, 0, false)), f.epTag("t")))
}

// narrowArms — adı verilen rotalar. Hata havuzu halkadan toplanır, yalnız süre
// havuzu sorulur. İki regex'in çaprazı istenmeyen rotayı da döndürebilir.
func (f *family) narrowArms(l []route) []string {
	alt := func(name func(route) string) string {
		set := map[string]bool{}
		for _, x := range l {
			set[regexp.QuoteMeta(name(x))] = true
		}
		return strings.Join(slices.Sorted(maps.Keys(set)), "|")
	}
	m := []string{ml.MatchRe(f.svc, alt(func(x route) string { return x.svc })), ml.MatchRe(f.route, alt(func(x route) string { return x.name }))}
	out := []string{tagged(f.routeCount(minuteSec, 0, false, m...), f.epTag("on")), tagged(f.routeQuant(minuteSec, 0, m...), f.epTag("oq")),
		tagged(f.routeQuant(scanEvery, 0, m...), f.epTag("rq"))}
	if f.status != "" {
		out = append(out, tagged(f.routeCount(minuteSec, 0, true, m...)+" > 0", f.epTag("oe")))
	}
	return out
}

// routePoints — pre kollarının satırları; sayısı gelmeyen rota ölçülmemiştir.
func (f *family) routePoints(rows map[string][]chstore.SpanMetricSeries, pre string) map[string]routePoint {
	n := pairValues(rows[f.epTag(pre+"n")], f.svc, f.route)
	e := pairValues(rows[f.epTag(pre+"e")], f.svc, f.route)
	q := f.routeQuantiles(rows[f.epTag(pre+"q")])
	out := make(map[string]routePoint, len(n))
	for k, v := range n {
		p := routePoint{calls: v, failed: min(e[k], v)}
		p.q, p.hasQ = q[k], q[k] != [2]float64{}
		out[k] = p
	}
	return out
}

// routeQuantiles — rota → p50, p90 (ms); biri eksikse satır yok.
func (f *family) routeQuantiles(rows []chstore.SpanMetricSeries) map[string][2]float64 {
	var part [2]map[string]float64
	for i, phi := range []float64{0.5, 0.9} {
		part[i] = pairValues(slices.DeleteFunc(slices.Clone(rows), func(r chstore.SpanMetricSeries) bool {
			x, err := strconv.ParseFloat(ml.GroupLabels(r.GroupKey)[phiLabel], 64)
			return err != nil || math.Abs(x-phi) > 1e-9
		}), f.svc, f.route)
	}
	out := make(map[string][2]float64, len(part[0]))
	for k, p50 := range part[0] {
		if p90, ok := part[1][k]; ok {
			out[k] = [2]float64{p50 * f.scale, p90 * f.scale}
		}
	}
	return out
}

// putRoutes — pencerenin okuması; yalnız keep'in kabul ettiği rotalar.
func (d *Detector) putRoutes(fr *frame, f *family, pts map[string]routePoint, keep func(key string) bool) {
	id := d.epID(f.idx)
	rt, er := make(map[string]ml.RTPoint, len(pts)), map[string]float64{}
	for k, p := range pts {
		if keep == nil || keep(k) {
			rt[k] = ml.RTPoint{Load: p.calls, Q: p.q}
			if p.failed > 0 {
				er[k] = p.failed
			}
		}
	}
	fr.rt[id].put(1, 0, rt)
	if f.status != "" {
		fr.er[id].put(1, 0, er)
	}
}

// ── tam tarama ──

// epFamilies — bir servisin yargılandığı ve rota etiketi olan aileler.
func (d *Detector) epFamilies() []*family {
	used := map[int]bool{}
	for _, s := range d.ep.svcs {
		used[s.fam] = true
	}
	return slices.DeleteFunc(d.present(false), func(f *family) bool { return f.route == "" || !used[f.idx] })
}

// scanDue — bu dakika taranacak aileler, en eski taranandan başlayarak ve tek
// sorguya sığdığı kadar. Taramalar 5 dakikalık dilimlere hizalıdır.
func (r *run) scanDue() []*family {
	d := r.d
	due := slices.DeleteFunc(d.epFamilies(), func(f *family) bool {
		at := d.ep.scans[f.idx].at
		return at >= r.end || r.end%scanEvery != 0 && r.end-at < scanEvery || d.wait.active(epScanKey([]*family{f}), r.now)
	})
	if len(due) == 0 {
		return nil
	}
	slices.SortStableFunc(due, func(a, b *family) int { return cmp.Compare(d.ep.scans[a.idx].at, d.ep.scans[b.idx].at) })
	n := 1
	for !d.splits.on(epSplit, r.now) && n < len(due) && len(scanQuery(due[:n+1])) <= maxQueryLen {
		n++
	}
	return due[:n]
}

func epScanKey(l []*family) string { return "endpoint:" + unit(l).name() }

func scanQuery(l []*family) string {
	var q []string
	for _, f := range l {
		q = append(q, f.scanArms()...)
	}
	return strings.Join(q, " or ")
}

// endpointJob — dakikanın tek rota sorgusu. scan: tam tarama. Sığmayan aileler
// ardışık dakikalara yayılırsa arada dar okumaya da sıra gelir.
func (r *run) endpointJob() (j []job, scan bool) {
	d := r.d
	fr := d.frames[r.end]
	if fr == nil || d.ep.scanned == r.end || d.ep.narrowed == r.end {
		return nil, false
	}
	due := r.scanDue()
	if len(due) == 0 || d.ep.scanned == r.end-minuteSec {
		if j := r.narrowJob(fr); j != nil {
			return []job{*j}, false
		}
	}
	if len(due) == 0 {
		return nil, false
	}
	return []job{r.scanJob(fr, due)}, true
}

func (r *run) scanJob(fr *frame, l []*family) job {
	d := r.d
	q := scanQuery(l)
	// Olayı açık ama taramanın dışında kalan rota adıyla sorulur: yoksa beşte bir
	// dakikası ölçülmez, hiç kapanmazdı.
	var extra []*family
	for _, f := range l {
		var open []route
		for ent, x := range d.ep.routes {
			if _, in := d.ep.scans[f.idx].loads[x.key()]; x.fam == f.idx && !in && d.routeOpen(ent) {
				open = append(open, x)
			}
		}
		slices.SortFunc(open, func(a, b route) int { return cmp.Compare(a.key(), b.key()) })
		for len(open) > 0 {
			if long := q + " or " + strings.Join(f.narrowArms(open), " or "); len(long) <= maxQueryLen {
				q, extra = long, append(extra, f)
				break
			}
			open = open[:len(open)-1]
		}
	}
	return r.query(epScanKey(l), q, func(rows map[string][]chstore.SpanMetricSeries, err error) bool {
		if err != nil {
			if len(l) > 1 && tooHeavy(err) {
				d.splits.set(epSplit, r.now) // hangisinin ağır olduğu bilinsin
				return true
			}
			return false
		}
		d.ep.scanned = r.end
		pools := make([]map[string]routePoint, len(l))
		for i, f := range l {
			pts := f.routePoints(rows, "m")
			s := epScan{at: r.end, loads: make(map[string]float64, len(pts)), total: values(rows[f.epTag("t")], f.svc)}
			for k, p := range pts {
				s.loads[k] = p.calls
			}
			d.ep.scans[f.idx] = s
			pools[i] = f.routePoints(rows, "p")
			d.putRoutes(fr, f, pts, nil)
		}
		d.selectRoutes()
		for i, f := range l {
			id := d.epID(f.idx)
			fr.ep5[f.idx].put(1, 0, pools[i])
			if slot := (r.end - 1) / slotSec; f.status != "" && !d.slots[id][slot] {
				calls, failed := map[string]float64{}, map[string]float64{}
				for k, p := range pools[i] {
					calls[k], failed[k] = p.calls, p.failed
				}
				d.addSlot(id, slot, calls, failed)
			}
		}
		for _, f := range extra {
			d.putNarrow(fr, f, rows)
		}
		return false
	})
}

// ── dar okuma ──

func (d *Detector) routeOpen(ent string) bool {
	return slices.ContainsFunc(epMeasures, func(m string) bool { return d.isOpen(epKeyOf(m, ent)) })
}

func (d *Detector) serviceOpen(svc string) bool {
	return slices.ContainsFunc(epMeasures, func(m string) bool { return d.isOpen(svcKey(svc, m)) })
}

// near — değer olağan ile eşiğin ortasını geçti. Eşiğin düz yarısı işe
// yaramazdı: 100 ms'den yavaş her rota kendi eşiğinin yarısını zaten aşar.
func near(measure string, value, load, base float64) bool {
	thr := detect.Decide(measure, []detect.Sample{{Value: value, Load: load, OK: true}}, base, detect.Pool{}).Threshold
	return value >= base+(thr-base)/2
}

// watch — dar okumanın rotaları, önemliden önemsize.
func (r *run) watch() []route {
	d := r.d
	type cand struct {
		route
		rank int
		load float64
	}
	hours := d.baseHours(r.hour())
	var l []cand
	for ent, x := range d.ep.routes {
		p, ok := d.lastRoute(x, r.end)
		c := cand{x, 3, p.calls}
		switch {
		case d.routeOpen(ent):
			c.rank = 0
		case d.serviceOpen(x.svc):
			c.rank = 1
		case ok && detect.EndpointEligible(p.calls, d.ep.svcs[x.svc].load):
			k := seriesKey{d.epID(x.fam), x.key()}
			b := d.baselineOf(k, hours)
			if b.errOK && near(pc.MErr, p.failed/p.calls, p.calls, b.err) && d.poolCount(k) >= minPools ||
				b.respOK && p.hasQ && (near(pc.MMedian, p.q[0], p.calls, b.p50) || near(pc.MP90, p.q[1], p.calls, b.p90)) {
				c.rank = 2
			}
		}
		if c.rank < 3 {
			l = append(l, c)
		}
	}
	slices.SortFunc(l, func(a, b cand) int {
		return cmp.Or(cmp.Compare(a.rank, b.rank), cmp.Compare(b.load, a.load), cmp.Compare(a.key(), b.key()))
	})
	out := make([]route, len(l))
	for i, c := range l {
		out[i] = c.route
	}
	return out
}

// lastRoute — son 5 dakikadaki en yeni ölçüm.
func (d *Detector) lastRoute(x route, end int64) (routePoint, bool) {
	id, key := d.epID(x.fam), x.key()
	for i := range int64(poolMinutes) {
		fr := d.frames[end-i*minuteSec]
		if fr == nil {
			continue
		}
		if p, ok := fr.rt[id].m[key]; ok {
			return routePoint{calls: p.Load, failed: min(fr.er[id].m[key], p.Load), q: p.Q, hasQ: p.Q != [2]float64{}}, true
		}
	}
	return routePoint{}, false
}

func (r *run) narrowJob(fr *frame) *job {
	d := r.d
	l := r.watch()
	d.ep.narrow, d.ep.narrowLeft = 0, len(l)
	by := map[int][]route{}
	query := func() string {
		var q []string
		for _, i := range slices.Sorted(maps.Keys(by)) {
			q = append(q, d.fams[i].narrowArms(by[i])...)
		}
		return strings.Join(q, " or ")
	}
	q := ""
	for _, x := range l {
		if f := d.fams[x.fam]; f.state != famPresent || f.route == "" {
			continue
		}
		old := by[x.fam]
		by[x.fam] = append(slices.Clone(old), x)
		next := query()
		if len(next) > maxQueryLen {
			if by[x.fam] = old; len(old) == 0 {
				delete(by, x.fam)
			}
			break
		}
		q = next
		d.ep.narrow++
	}
	if d.ep.narrowLeft -= d.ep.narrow; q == "" {
		return nil
	}
	j := r.query(narrowKey, q, func(rows map[string][]chstore.SpanMetricSeries, err error) bool {
		if err == nil {
			d.ep.narrowed = r.end
			for i := range by {
				d.putNarrow(fr, d.fams[i], rows)
			}
		}
		return false
	})
	return &j
}

func (d *Detector) putNarrow(fr *frame, f *family, rows map[string][]chstore.SpanMetricSeries) {
	tracked := func(key string) bool { return d.tracked(key) }
	pts := f.routePoints(rows, "o")
	d.putRoutes(fr, f, pts, tracked)
	pool := map[string]routePoint{}
	for k, q := range f.routeQuantiles(rows[f.epTag("rq")]) {
		if tracked(k) {
			pool[k] = routePoint{q: q, hasQ: true}
		}
	}
	fr.ep5[f.idx].put(1, 0, pool)
}

// ── seçim ──

func (d *Detector) tracked(key string) bool {
	svc, name, _ := strings.Cut(key, keySep)
	_, ok := d.ep.routes[EndpointID(svc, name)]
	return ok
}

// selectRoutes — son taramaların, servisinin ailesindeki en yoğun 2.000 rotası
// ve olayı açık olanlar.
func (d *Detector) selectRoutes() {
	type cand struct {
		route
		load float64
	}
	var l []cand
	for fam, s := range d.ep.scans {
		for k, load := range s.loads {
			svc, name, _ := strings.Cut(k, keySep)
			if now, ok := d.ep.svcs[svc]; ok && now.fam == fam {
				l = append(l, cand{route{svc, name, fam}, load})
			}
		}
	}
	slices.SortFunc(l, func(a, b cand) int { return cmp.Or(cmp.Compare(b.load, a.load), cmp.Compare(a.key(), b.key())) })
	out := make(map[string]route, min(len(l), maxRoutes))
	per := map[string]int{}
	for _, c := range l {
		ent := EndpointID(c.svc, c.name)
		if (per[c.svc] >= maxRoutesPerSvc || len(out) >= maxRoutes) && !d.routeOpen(ent) {
			continue
		}
		per[c.svc]++
		out[ent] = c.route
	}
	for k, ep := range d.eps {
		if !ep.open || !strings.HasPrefix(k.ent, endpointPrefix) {
			continue
		}
		if _, ok := out[k.ent]; ok {
			continue
		}
		x, ok := d.ep.routes[k.ent]
		if !ok {
			x.svc, x.name, ok = splitEndpoint(k.ent)
		}
		if now, seen := d.ep.svcs[x.svc]; ok && seen {
			x.fam = now.fam
			out[k.ent] = x
		} else if _, had := d.ep.routes[k.ent]; had {
			out[k.ent] = x
		}
	}
	d.ep.routes = out
}

// ── taban ──

func (r *run) epHourJobs(h int64) []job {
	d := r.d
	fr, end := d.hourFrame(h), h+hourSec
	var out []job
	for _, f := range d.epFamilies() {
		if !fr.rt[d.epID(f.idx)].missing(1, 0) {
			continue
		}
		out = append(out, r.query("taban endpoint:"+f.pin.ID, strings.Join(f.topArms("m", hourSec, r.end-end), " or "),
			func(rows map[string][]chstore.SpanMetricSeries, err error) bool {
				if err != nil {
					return false
				}
				pts := f.routePoints(rows, "m")
				maps.DeleteFunc(pts, func(_ string, p routePoint) bool { return p.calls > 0 && !p.hasQ }) // süresiz satır medyanı bozardı
				d.putRoutes(fr, f, pts, nil)
				return false
			}))
	}
	return out
}

func (r *run) epSpreadJobs(want, limit int) []job {
	d := r.d
	if len(d.ep.routes) == 0 {
		return nil
	}
	var l []slotSeries
	for _, f := range d.epFamilies() {
		if f.status != "" {
			l = append(l, slotSeries{idx: d.epID(f.idx), name: "endpoint:" + f.pin.ID, offs: &d.ep.offs[f.idx], most: epOffsets, keep: depKeepSlots,
				expr: func(off int64, failed bool) string {
					if failed {
						return f.routeCount(slotSec, off, true) + " > 0"
					}
					return f.routeTop(slotSec, off)
				},
				values: func(rows []chstore.SpanMetricSeries) map[string]float64 { return pairValues(rows, f.svc, f.route) }})
		}
	}
	return r.slotJobs(l, want, limit)
}

func (d *Detector) clearEndpoints(fr *frame) {
	for i := range d.fams {
		fr.rt[d.epID(i)], fr.er[d.epID(i)] = cell[ml.RTPoint]{}, cell[float64]{}
	}
}

// ── karar ──

func (d *Detector) judgeEndpoints(r *run, hours []int64, res *Result) {
	d.selectRoutes()
	d.coverEndpoints(r, &res.Coverage)
	open := map[string]bool{}
	for k, ep := range d.eps {
		if ep.open && strings.HasPrefix(k.ent, endpointPrefix) {
			open[k.ent] = true
		}
	}
	for ent := range d.ep.routes {
		open[ent] = true
	}
	for _, ent := range slices.Sorted(maps.Keys(open)) {
		x, ok := d.ep.routes[ent]
		if !ok { // devralındı ve servisi henüz görülmedi
			for _, m := range epMeasures {
				d.track(epKeyOf(m, ent), nil, r, &res.Events)
			}
			continue
		}
		if d.judgeRoute(r, ent, x, hours, res) {
			res.Coverage.RoutesLearning++
		}
	}
}

// judgeRoute — learning: tabanı ya da oynaklığı yok, göreli karar verilmedi.
func (d *Detector) judgeRoute(r *run, ent string, x route, hours []int64, res *Result) (learning bool) {
	id, key := d.epID(x.fam), x.key()
	k := seriesKey{id, key}
	b := d.baselineOf(k, hours)
	// Açık olay, geçmişi yetmez olunca bölümün kendi tabanıyla sürer.
	ref := func(measure string, v [2]float64, ok bool) ([2]float64, bool) {
		return d.eps[epKeyOf(measure, ent)].ref(id, r.hour(), v, ok)
	}
	var pool routePoint
	poolOK, asked := false, false
	last := 0.0
	if fr := d.frames[r.end]; fr != nil {
		pool, poolOK = fr.ep5[x.fam].m[key]
		asked = pool.calls > 0 // yalnız tam tarama sayıyı da okur
		last = fr.rt[id].m[key].Load
	}
	eligible := detect.EndpointEligible(last, d.ep.svcs[x.svc].load)
	ring := func(value func(p ml.RTPoint, failed float64) (float64, bool), needErr bool) []detect.Sample {
		return d.ring(r.end, func(fr *frame) detect.Sample {
			p, ok := fr.rt[id].m[key]
			if !ok || !(p.Load > 0) || needErr && !fr.er[id].full() {
				return detect.Sample{}
			}
			failed := min(fr.er[id].m[key], p.Load)
			v, ok := value(p, failed)
			return detect.Sample{Value: v, Load: p.Load, Failed: failed, OK: ok}
		})
	}
	judge := func(measure string, ok bool, y *reading, fill func()) {
		ek := epKeyOf(measure, ent)
		if !ok {
			d.track(ek, nil, r, &res.Events)
			return
		}
		y.fam, y.svc = id, x.svc
		y.v = detect.Decide(measure, y.ring, y.base, detect.Pool{})
		if d.isOpen(ek) || y.v.Violations >= 2 {
			fill()
			y.v = detect.Decide(measure, y.ring, y.base, y.pool)
		}
		if !d.isOpen(ek) && !eligible {
			return
		}
		d.track(ek, y, r, &res.Events)
	}

	pools := d.poolCount(k)
	errBase, errOK := ref(pc.MErr, [2]float64{b.err}, b.errOK)
	spread, pooled := d.spreadIn(d.eps[epKeyOf(pc.MErr, ent)], k)
	e := &reading{base: errBase[0], ring: ring(func(p ml.RTPoint, failed float64) (float64, bool) { return failed / p.Load, true }, true)}
	judge(pc.MErr, errOK && pooled, e, func() {
		if e.pool = errPool(e.ring); asked {
			e.pool = detect.Pool{Value: pool.failed / pool.calls, Calls: pool.calls, Failed: pool.failed, OK: true}
		}
		e.pool.Expected = max(e.base, floorRate) * e.pool.Calls
		e.pool.Spread = spread()
	})
	for i, measure := range epMeasures[1:] {
		base, ok := ref(measure, [2]float64{b.p50, b.p90}, b.respOK)
		y := &reading{base: base[i], ring: ring(func(p ml.RTPoint, _ float64) (float64, bool) { return p.Q[i], p.Q != [2]float64{} }, false)}
		judge(measure, ok, y, func() {
			y.pool = detect.Pool{Value: pool.q[i], Calls: pool.calls, OK: poolOK && pool.hasQ}
			if !asked {
				for _, s := range y.ring[ringSize-poolMinutes:] {
					y.pool.Calls += s.Load
				}
			}
		})
	}
	return !b.respOK || d.fams[x.fam].status != "" && (!b.errOK || pools < minPools)
}

// coverEndpoints — ölçülen: son 5 dakikada en az bir kez okunan izlenen rota.
func (d *Detector) coverEndpoints(r *run, c *chstore.ProblemEngineCoverage) {
	for _, x := range d.ep.routes {
		if _, ok := d.lastRoute(x, r.end); ok {
			c.RoutesMeasured++
		}
	}
	noRoute, noStatus, total := map[int]bool{}, map[int]bool{}, 0.0
	for svc, now := range d.ep.svcs {
		f := d.fams[now.fam]
		if f.state != famPresent {
			continue
		}
		noRoute[now.fam] = noRoute[now.fam] || f.route == ""
		noStatus[now.fam] = noStatus[now.fam] || f.route != "" && f.status == ""
		total += d.ep.scans[now.fam].total[svc]
	}
	c.Routes = max(int(math.Round(total)), len(d.ep.routes))
	c.RoutesDropped = c.Routes - len(d.ep.routes)
	if d.ep.narrowed == r.end {
		c.RoutesNarrow = d.ep.narrow
	}
	if d.ep.scanned != r.end {
		c.RoutesUnasked = d.ep.narrowLeft
	}
	oldest := int64(0)
	for _, f := range d.epFamilies() {
		if at := d.ep.scans[f.idx].at; at > 0 && (oldest == 0 || at < oldest) {
			oldest = at
		}
	}
	if oldest > 0 {
		c.RouteScanAgeSec = int64(r.now.Sub(time.Unix(oldest, 0)) / time.Second)
	}
	for _, i := range slices.Sorted(maps.Keys(noRoute)) {
		if noRoute[i] {
			c.Unmeasured = append(c.Unmeasured, "endpoint ("+d.fams[i].pin.ID+"): rota etiketi yok")
		}
		if noStatus[i] {
			c.Unmeasured = append(c.Unmeasured, "endpoint hata oranı ("+d.fams[i].pin.ID+"): durum etiketi yok")
		}
	}
}
