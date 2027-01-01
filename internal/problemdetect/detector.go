// Package problemdetect — Problem motoru v2'nin kendi tespiti
// (docs/anomaly/problem-motoru-v2.md §2.2, §4.2, §8b): servis hata oranını,
// yanıt süresini, yükü, rotaları, bağımlılıkları ve doygunluğu VictoriaMetrics'ten, iş
// yükü çökmelerini Thanos'tan okur, problemcore/detect kurallarıyla olay
// üretir. Hiçbir şey yazmaz; bellek liderlik süresincedir.
//
// Ölçülemeyen hiçbir şey sağlıklı sayılmaz: sorgu hatası, kesik ya da kısmi
// cevap, bekleme, eksik etiket ve satırı gelmeyen servis örneği OK = false
// yapar, açık olay StBlind ile taşınır.
package problemdetect

import (
	"context"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/cilcenk/coremetry/internal/anomaly"
	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/entity"
	"github.com/cilcenk/coremetry/internal/ml"
	pc "github.com/cilcenk/coremetry/internal/problemcore"
	"github.com/cilcenk/coremetry/internal/problemcore/detect"
	"github.com/cilcenk/coremetry/internal/vmetrics"
)

const (
	minuteSec = 60
	hourSec   = 3600
	daySec    = 24 * hourSec
	minuteNs  = int64(time.Minute)

	dataLag    = 120 * time.Second // collector dışa aktarımı + VM gecikmesi
	ringSize   = 12                // bellekteki dakika
	backfill   = 2                 // atlanan dakikanın geri tamamlandığı tik
	keepDays   = 8                 // saat ve arıza belleği
	maxErrors  = 5
	srcVM      = "vm"
	srcThanos  = "thanos"
	seriesCap  = 40_000
	labelsOK   = time.Hour        // bulunan etiket
	labelsGone = 15 * time.Minute // VM'de olmayan aile
	labelsErr  = time.Minute      // düşen keşif
	incRetry   = 10 * time.Minute
)

// VM — tespitin VictoriaMetrics'ten istedikleri (*vmetrics.Service karşılar).
type VM interface {
	Configured() bool
	MetricLabelMap() vmetrics.LabelMap
	MetricLabelNamesIn(ctx context.Context, metric string, from, to time.Time) ([]string, bool, error)
	MetricLabelValuesIn(ctx context.Context, metric, label string, from, to time.Time, limit int) ([]string, bool, error)
	QueryPromQLInstantCapped(ctx context.Context, query string, at time.Time, maxSeries int) ([]chstore.SpanMetricSeries, error)
}

// Incident — serviste bilinen arıza dönemi; tabana girmez.
type Incident struct {
	Service  string
	From, To time.Time
}

// Live — canlı dizinin cluster görüntüleri (problemengine.Live'ın bir yüzü).
type Live interface {
	ClusterViews(ctx context.Context) ([]*entity.LiveView, bool)
}

// Options — VM dışındakiler nil olabilir.
type Options struct {
	VM       VM
	Thanos   ml.ThanosQuerier // nil: iş yükü tespiti yok
	Live     Live             // pod → iş yükü → servis bağı
	IsBatch  func(service string) bool
	Calendar func() (chstore.AnomalyCalendarConfig, *time.Location)
	// Incidents — hata dönerse liste kullanılmaz, taban yalnız medyana dayanır.
	Incidents func(ctx context.Context, from, to time.Time) ([]Incident, error)
}

// Result — bir tikin olayları ve kapsaması.
type Result struct {
	Events   []pc.Event
	Blind    []pc.Scope // sorgusu düşen cluster'lar
	Coverage chstore.ProblemEngineCoverage
	// Measured — izlenen her çağıran × hedef; false: bilinmiyor.
	Measured map[MeasuredKey]bool
}

// Detector — tek liderin dedektörü. Tick, Adopt ve Reset sırayla koşar.
type Detector struct {
	o  Options
	mu sync.Mutex

	bud  budget // Reset'te korunur: tavan dakikanındır, liderliğin değil
	wait backoff

	*memory
}

// memory — Reset'in attığı her şey.
type memory struct {
	fams    []*family
	first   int64              // okunan ilk dakikanın sonu
	frames  map[int64]*frame   // dakika sonu → okuma
	hours   map[int64]*frame   // saat başı → okuma
	cuts    map[string][]cut   // sorgu birimi → servis bölmesi
	heavy   map[string]bool    // bölmesi ağır cevaptan doğan birim: süresi dolunca birleşir
	ask     map[string]*family // bölünmek için servis listesi beklenen birimler
	asked   map[string]bool    // listesi alınıp bölünemeyen birimler
	splits  halvings           // aile aile ya da servis servis bölünmüş sorgular
	lastFam map[string]int     // servis → yükü görülen son aile

	pools  map[seriesKey][]slotPool
	slots  []map[int64]bool // aile → okunmuş 5 dakikalık dilimler
	anchor int64            // geçmişten okunacak en yeni dilim
	spread map[seriesKey]float64
	hour   int64 // spread'in hesaplandığı saat

	known   map[string][]span // Options.Incidents'tan
	own     map[series][]span // kendi kapanan olaylarımız
	open    map[series]int64  // açık olayı olan seri → en erken başlangıç (unix sn)
	held    map[string]*held  // seri adı → olay sürerken ve sonrasında tutulan tabanlar
	incAt   time.Time
	incFail bool

	eps map[epKey]*episode
	*aux
	ep *epMemory
	lv *levelMemory

	early map[seriesKey]detect.Sample // bu tikte erken okunan dakika
	long  map[seriesKey]*longRing
	notes map[epKey]note // son tikin kararları (Explain)
	late  lateness

	need []int // servislerin kullandığı aileler, kalabalıktan aza
	thin bool  // geçmiş havuzu yetmeyen seri var
	slow bool  // bütçe dar, geçmiş bitmedi: dakikalık okuma bir yer daha bırakır
}

// New — sorgu atmaz.
func New(o Options) *Detector {
	d := &Detector{o: o}
	d.Reset()
	return d
}

// Reset — bütün bellek ve geri çekilme sıfırlanır; sorgu atılmaz.
func (d *Detector) Reset() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.wait = backoff{}
	m := &memory{frames: map[int64]*frame{}, hours: map[int64]*frame{}, cuts: map[string][]cut{}, heavy: map[string]bool{},
		ask: map[string]*family{}, asked: map[string]bool{}, splits: halvings{}, lastFam: map[string]int{}, open: map[series]int64{}, held: map[string]*held{},
		pools: map[seriesKey][]slotPool{}, spread: map[seriesKey]float64{}, known: map[string][]span{},
		own: map[series][]span{}, eps: map[epKey]*episode{}, long: map[seriesKey]*longRing{}, notes: map[epKey]note{}}
	for i, pin := range anomaly.REDFamilyPins() {
		m.fams = append(m.fams, &family{idx: i, pin: pin, scale: ml.PinMsScale(pin), offs: maxOffsets})
		m.slots = append(m.slots, map[int64]bool{})
	}
	m.aux = newAux(len(m.fams))
	for range len(m.deps) + len(m.fams) { // bağımlılık ve rota aileleri
		m.slots = append(m.slots, map[int64]bool{})
	}
	m.ep, m.lv = newEpMemory(len(m.fams)), newLevelMemory()
	d.memory = m
}

// Tick — tamamlanan dakikayı okur, tabanı ilerletir ve olayları verir. Sorgu
// hatası tikin hatası değildir: Coverage.Errors'a yazılır.
func (d *Detector) Tick(ctx context.Context, now time.Time) (Result, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	began := time.Now()
	ctx, cancel := context.WithTimeout(ctx, tickBudget)
	defer cancel()

	r := &run{d: d, now: now, end: now.Add(-dataLag).Truncate(time.Minute).Unix() - d.late.start(now)*minuteSec}
	if d.first == 0 {
		d.first, d.anchor = r.end, r.end/slotSec-1
	}
	d.markOpen()
	d.rejoin(now)
	pods := r.readClusters(ctx) // Thanos; VM sorgularıyla yan yana
	if d.o.VM == nil || !d.o.VM.Configured() {
		r.fail("VictoriaMetrics yapılandırılmamış")
	} else {
		r.exec(ctx, append(r.discover(true), r.listNames()...))
		r.hold = 1 // bağımlılık süresine ve rotalara her dakika bir istek
		r.exec(ctx, r.minutes())
		d.late.settle(r.empty, r.filled, now)
		d.early = nil
		r.exec(ctx, r.earlyMinute())
		r.exec(ctx, r.discoverAux(true))
		if d.slow {
			r.hold = 2 // bir de geçmişe: bağımlılık aileleri sırayla okunur
		}
		r.exec(ctx, r.auxMinutes())
		r.hold = 0
		r.refreshIncidents(ctx)
		d.poolFromFrames(r.end)
	}
	views := d.views(r.end)
	d.needFrom(views, r)
	d.setServices(views)
	if d.o.VM != nil && d.o.VM.Configured() {
		// Rota sorgusuna ve bağımlılık süresine yer: etiket tazelemesi tarama
		// dakikasını bekler, dar okumayı ancak kendine de yer kalıyorsa.
		keep := 1 + min(len(d.pairs), 1)
		if len(r.scanDue()) > 0 || len(d.ep.routes) > 0 && d.bud.left(now)-keep >= discoverCost {
			r.keep = keep
		} else if d.bud.left(now) >= keep+discoverCost || r.end/minuteSec%10 != 0 {
			r.keep = keep // dar bütçede etiket 10 dakikada bir tazelenir
		}
		r.exec(ctx, r.discover(false))
		r.exec(ctx, r.discoverAux(false))
		lat := r.latencyJobs()
		ep, scan := r.endpointJob()
		// Rota sorgusu son sıradadır. Tarama yine de 5 dakikada bir yer alır; dar
		// okuma ancak taban doldurmaya da yer kalıyorsa.
		first := min(len(lat), 1)
		early := r.end/minuteSec%10 == 7 // dolu bütçede de 10 dakikada bir sıra gelir
		if early {
			r.exec(ctx, r.levelJobs(min(1, d.bud.left(now))))
		}
		reserve, tail := first, append(slices.Clone(lat[:first]), ep...)
		left := d.bud.left(now)
		d.slow = left <= 2 && len(r.fillJobs(1)) > 0
		switch turn := r.end / minuteSec % 4; {
		case left == 2 && d.slow:
			if reserve = min(len(tail), 1); turn%2 == 1 {
				slices.Reverse(tail)
			}
		case left == 1:
			// Tek yer kaldı: geçmiş, süre ve rota sırayla alır. Yoksa hiç koşamayan
			// tarama hep sırası gelmiş kalır, geçmişi süresiz bekletirdi.
			if turn%2 == 0 && d.slow {
				reserve, tail = 0, nil
			} else if reserve = min(len(tail), 1); turn == 3 {
				slices.Reverse(tail)
			}
		case scan:
			reserve++
		case len(ep) > 0 && left-reserve >= 2:
			reserve++
		}
		r.exec(ctx, r.fillJobs(d.bud.left(now)-reserve))
		r.exec(ctx, tail)
		rest := lat[first:]
		r.exec(ctx, rest[:min(len(rest), d.bud.left(now))])
		if !early { // dakikada en çok bir
			r.exec(ctx, r.levelJobs(min(1, d.bud.left(now))))
		}
	}
	pods()
	d.prune(r.end)

	res := Result{}
	settled := d.acceptLevels(r)
	res.Events, res.Coverage = d.judge(views, r)
	res.Events = append(settled, res.Events...)
	d.judgeAux(r, &res)
	d.countPending(&res)
	c := &res.Coverage
	c.Queries, c.DurationMs = d.bud.usedAt(now), time.Since(began).Milliseconds()
	c.Skipped, c.Errors, c.Backoff, c.IncidentsUnknown = r.skipped, r.errs, d.wait.names(now), d.incFail
	return res, nil
}

func (d *Detector) prune(end int64) {
	for k := range d.frames {
		if k <= end-ringSize*minuteSec {
			delete(d.frames, k)
		}
	}
	maps.DeleteFunc(d.long, func(_ seriesKey, h *longRing) bool { return h.end < end-detect.LongRing*minuteSec })
	old := end - keepDays*daySec
	for k := range d.hours {
		if k < old {
			delete(d.hours, k)
		}
	}
	for s, l := range d.own {
		if l = slices.DeleteFunc(l, func(x span) bool { return x.to < old }); len(l) == 0 {
			delete(d.own, s)
		} else {
			d.own[s] = l
		}
	}
	for name := range d.held {
		if d.healthy(name) {
			delete(d.held, name)
		}
	}
	oldest := func(fam int) int64 { return end/slotSec - int64(d.keepOf(fam)) }
	for i := range d.slots {
		for k := range d.slots[i] {
			if k < oldest(i) {
				delete(d.slots[i], k)
			}
		}
	}
	for k, l := range d.pools {
		if l = slices.DeleteFunc(l, func(p slotPool) bool { return p.slot < oldest(k.fam) }); len(l) == 0 {
			delete(d.pools, k)
		} else {
			d.pools[k] = l
		}
	}
	d.pruneAux(end)
	d.pruneLevels(end)
}
