package problemdetect

// sources.go — servis dışı ölçülerin (bağımlılık, kuyruk, havuz, iş yükü)
// belleği ve etiket keşfi.

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/ml"
	pc "github.com/cilcenk/coremetry/internal/problemcore"
	"github.com/cilcenk/coremetry/internal/runtimesig"
)

// keySep — ikili anahtarın ayracı; servis ve hedef adında bulunamaz.
const keySep = "\x00"

func pairKey(svc, target string) string { return svc + keySep + target }
func topicKey(svc, topic string) string { return svc + keySep + topic }

// source — etiketi keşfedilen bir metrik.
type source struct {
	name     string
	state    famState
	svc, sub string // servis etiketi; hedef, topic ya da havuz etiketi
	hasErr   bool   // error_type görüldü (etiket adında ya da satırda); geri alınmaz
	partial  bool   // son keşif eksik kümeyle bitti
	next     time.Time
	find     func(ctx context.Context, vm VM, from, to time.Time) (svc, sub string, hasErr bool, err error)
}

// aux — servis dışı ölçülerin belleği.
type aux struct {
	deps      []*depFam
	pairs     map[string]*depFam // izlenen çiftler: pairKey → aile
	pairsCut  int                // tavana takılan çift
	depSeries int                // havuzu tutulan çift serisi
	latCycle  int                // süre turunun sorgu sayısı
	latAsked  map[string]int64   // süre grubu → son sorulduğu dakika

	lagSrc, poolSrc *source
	topics          map[string]*topicState
	lagAt           int64 // topics'in işlendiği dakika

	clusters  map[string]*clusterState
	workloads map[string]*workloadState
}

func newAux(redFams int) *aux {
	a := &aux{pairs: map[string]*depFam{}, latAsked: map[string]int64{}, topics: map[string]*topicState{},
		clusters: map[string]*clusterState{}, workloads: map[string]*workloadState{}}
	for i, f := range ml.DepFamilies() {
		a.deps = append(a.deps, &depFam{id: redFams + i, f: f, offs: depOffsets, source: source{name: "bağımlılık:" + f.ID,
			find: func(ctx context.Context, vm VM, from, to time.Time) (string, string, bool, error) {
				return ml.DiscoverDepLabels(ctx, vm, f, from, to)
			}}})
	}
	byLabel := func(name, metric, label string) *source {
		return &source{name: name, find: func(ctx context.Context, vm VM, from, to time.Time) (string, string, bool, error) {
			svc, ok, err := ml.DiscoverServiceLabel(ctx, vm, metric, label, from, to)
			if !ok {
				svc = ""
			}
			return svc, label, false, err
		}}
	}
	active, _, _ := runtimesig.HikariPoolMetrics()
	a.lagSrc = byLabel("kafka lag", ml.KafkaLagMetric, ml.KafkaTopicLabel)
	a.poolSrc = byLabel("havuz", active, poolLabel)
	return a
}

func (a *aux) sources() []*source {
	out := make([]*source, 0, len(a.deps)+2)
	for _, f := range a.deps {
		out = append(out, &f.source)
	}
	return append(out, a.lagSrc, a.poolSrc)
}

// discoverAux — discover'ın servis dışı karşılığı. Yer yoksa sonraki dakika
// denenir; atlanan iş sayılmaz.
func (r *run) discoverAux(first bool) []job {
	var out []job
	left := r.d.bud.left(r.now) - r.keep
	for _, s := range r.d.sources() {
		if (s.state == famUnknown) != first || r.now.Before(s.next) {
			continue
		}
		if left -= discoverCost; left < 0 {
			break
		}
		var svc, sub string
		var hasErr, partial bool
		out = append(out, job{key: "etiket:" + s.name, cost: discoverCost,
			read: func(ctx context.Context) (err error) {
				to := time.Unix(r.end, 0)
				svc, sub, hasErr, err = s.find(ctx, labelVM{r.d.o.VM, &partial}, to.Add(-15*time.Minute), to)
				return err
			},
			done: func(err error) bool {
				state := famPresent
				if err == nil && partial && s.state == famPresent { // eksik kümede görülmeyen etiket yok sayılmaz
					svc, sub = s.svc, s.sub
				}
				switch {
				case err != nil: // eski etiket kalır
					s.next = r.now.Add(labelsErr)
					return false
				case svc == "" || sub == "":
					state, svc, sub = famAbsent, "", ""
					s.next = r.now.Add(labelsGone)
				default:
					s.next = r.now.Add(labelsOK)
				}
				if s.state != famUnknown && (s.state != state || s.svc != svc || s.sub != sub) {
					r.d.forgetAux(s)
				}
				s.state, s.svc, s.sub, s.hasErr, s.partial = state, svc, sub, s.hasErr || hasErr, partial
				return false
			}})
	}
	return out
}

// clearAux — saatin servis dışı okuması atılır; s nil değilse yalnız onunki.
func (d *Detector) clearAux(fr *frame, s *source) {
	for i, f := range d.deps {
		if s == nil || s == &f.source {
			fr.rt[f.id], fr.er[f.id] = cell[ml.RTPoint]{}, cell[float64]{}
			fr.lat[i], fr.lat5[i] = cell[quantiles]{}, cell[quantiles]{}
		}
	}
	if s == nil || s == d.lagSrc {
		fr.lag = cell[float64]{}
	}
	if s == nil || s == d.poolSrc {
		fr.pool = cell[poolPoint]{}
	}
}

// forgetAux — kaynağın etiketi değişti: saatleri yeniden okunur.
func (d *Detector) forgetAux(s *source) {
	for _, fr := range d.hours {
		d.clearAux(fr, s)
	}
}

// pruneAux — çift, topic ve rota saatlerinden yalnız şimdiki ve sonraki saatin
// tabanı tutulur: hepsi tutulsa bellek servis tabanının onlarca katı olurdu.
func (d *Detector) pruneAux(end int64) {
	hour := (end - 1) / hourSec * hourSec
	keep := append(d.baseHours(hour), d.baseHours(hour+hourSec)...)
	for h, fr := range d.hours {
		if !slices.Contains(keep, h) {
			d.clearAux(fr, nil)
			d.clearEndpoints(fr)
		}
	}
	d.depSeries, d.ep.series = 0, 0
	for k := range d.pools {
		switch {
		case k.fam >= d.epBase():
			d.ep.series++
		case k.fam >= len(d.fams):
			d.depSeries++
		}
	}
	for k, t := range d.topics {
		if ep := d.eps[lagKey(pc.MLagCut, t.svc, t.topic)]; t.misses > blindMax && (ep == nil || !ep.open) {
			delete(d.topics, k)
		}
	}
	for id, w := range d.workloads {
		if w.seen < end-workloadKeep && !d.anyOpen(id) {
			delete(d.workloads, id)
		}
	}
}

// auxMinutes — son dakikanın işleri; önceki iki dakikanınki yalnız yer varsa.
func (r *run) auxMinutes() []job {
	var out []job
	left := r.d.bud.left(r.now) - r.hold
	for i := range int64(backfill + 1) {
		end := r.end - i*minuteSec
		fr := r.d.frames[end]
		if fr == nil {
			break
		}
		r.d.settle(fr)
		jobs := append(r.depJobs(fr, "", end, minuteSec), r.satJobs(fr, end)...)
		if i == 0 {
			jobs = r.turns(jobs)
		}
		for _, j := range jobs {
			if i == 0 || left >= j.cost {
				out, left = append(out, j), left-j.cost
			}
		}
	}
	return out
}

// auxHourJobs — h saatinin bağımlılık ve lag tabanı.
func (r *run) auxHourJobs(h int64) []job {
	fr, end := r.d.hourFrame(h), h+hourSec
	out := append(r.depJobs(fr, basePrefix, end, hourSec), r.latHourJobs(fr, h)...)
	return append(out, r.lagHourJobs(fr, end)...)
}

// judgeAux — servis dışı olaylar ve kapsamaları.
func (d *Detector) judgeAux(r *run, res *Result) {
	d.selectPairs(r.end)
	hours := d.baseHours(r.hour())
	d.judgePairs(r, hours, res)
	d.judgeTopics(r, hours, res)
	d.judgePools(r, res)
	d.judgeWorkloads(r, res)
	d.judgeEndpoints(r, hours, res)
}

// auxQuery — split: ağır gelirse bölünecek işin adı; "" = bölünmez.
func (r *run) auxQuery(key string, q []string, split string, done func(rows map[string][]chstore.SpanMetricSeries)) job {
	return r.query(key, strings.Join(q, " or "), func(rows map[string][]chstore.SpanMetricSeries, err error) bool {
		if err != nil {
			if split != "" && tooHeavy(err) {
				r.d.splits.set(split, r.now) // hangisinin ağır olduğu bilinsin
				return true
			}
			return false
		}
		done(rows)
		return false
	})
}
