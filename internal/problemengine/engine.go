// Package problemengine — Problem motoru v2'nin kabuğu
// (docs/anomaly/problem-motoru-v2.md §4, §5, §8 D4).
//
// Dakikada bir, yalnız worker liderinde: eski motorun ürettiği olayları
// (ml_events ve problems) okur, saf çekirdeğe (problemcore) verir ve iki
// motorun karşılaştırmasını yazar. Gölgede YAZDIĞI TEK ŞEY system_settings'teki
// iki problem_engine_* blob'udur (Writer arayüzü; test kilitler). Problem satırı
// ve bildirim yalnız `on` kipinde, ayrı bir yüzden çıkar (Publisher, live.go);
// kip `on`dan inince onları kapatan da o yüzdür (standdown.go).
//
// Ayarda detect=own iken (varsayılan) servis, rota, bağımlılık ve kuyruk
// ölçülerini motorun kendi dedektörü (problemdetect) verir; eski motorun aynı
// aileleri okunmaz.
package problemengine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"log"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/entity"
	pc "github.com/cilcenk/coremetry/internal/problemcore"
	"github.com/cilcenk/coremetry/internal/problemcore/detect"
	"github.com/cilcenk/coremetry/internal/problemdetect"
)

const (
	// LockKey — lider kilidi.
	LockKey = "coremetry:lock:problem-engine"

	tickEvery     = time.Minute
	tickTimeout   = 2 * tickEvery
	slowEvery     = 5 * time.Minute  // topoloji ve sayım okuması, blob yazımı
	reportEvery   = 15 * time.Minute // değişmeyen rapor da bu aralıkla yazılır: ekrandaki an motorun çalıştığını gösterir
	resolvedSince = 30 * time.Minute
	historyFor    = 7 * 24 * time.Hour
	day           = 24 * time.Hour

	mlLimit       = 5000
	resolvedLimit = 2000 // chstore ResolvedProblemsBetween tavanı
	relLimit      = 5000
	relMaxIDs     = 500
	maxEpisodes   = 64 // imza başına
)

// Reader — motorun bütün okumaları.
type Reader interface {
	ProblemEngineMLEvents(ctx context.Context, now time.Time, limit int) (rows []chstore.MLEvent, truncated bool, err error)
	ProblemEngineDetectorCounts(ctx context.Context, dayStart time.Time) (map[string]int, error)
	OpenProblemsSnapshot(ctx context.Context) (*chstore.OpenProblems, error)
	ResolvedProblemsBetween(ctx context.Context, from, to time.Time) ([]chstore.Problem, error)
	EntityRelationsFor(ctx context.Context, rel string, ids []string, byChild bool, at time.Time, limit int) ([]entity.Relation, error)
	GetProblemEngineIndex(ctx context.Context) ([]byte, bool, error)
	GetProblemEngineShadow(ctx context.Context) (json.RawMessage, bool, error)
	GetProblemEngineHistory(ctx context.Context) ([]chstore.EngineHistoryRow, error)
	GetMLConfig(ctx context.Context) chstore.MLConfig
}

// Writer — motorun bütün yazımları.
type Writer interface {
	SaveProblemEngineShadow(ctx context.Context, r chstore.ProblemEngineShadow) error
	SaveProblemEngineIndex(ctx context.Context, raw []byte) error
	SaveProblemEngineHistory(ctx context.Context, rows []chstore.EngineHistoryRow) error
}

// Live — canlı dizin (Redis). evaluator.GraphLiveSource ile aynı yüz.
type Live interface {
	ClusterViews(ctx context.Context) ([]*entity.LiveView, bool)
	HostView(ctx context.Context) (*entity.LiveView, bool)
}

// Detector — motorun kendi tespiti (problemdetect.Detector).
type Detector interface {
	Tick(ctx context.Context, now time.Time) (problemdetect.Result, error)
	Reset()
}

// adopter — lider devrinde öncekinin açık olaylarını kimliğinden taşıyabilen
// dedektör.
type adopter interface {
	Adopt(ids []string, now time.Time)
}

// carrier — kabul ettiği yeni olağanları ve açık yük olaylarını dizinde
// devreden dedektör.
type carrier interface {
	Carry() problemdetect.Carry
	Resume(c problemdetect.Carry, now time.Time)
	HoldLoad(entities []string)
}

// Engine — gölge motor. Tick aynı anda tek kez koşar.
type Engine struct {
	r      Reader
	live   Live
	w      Writer
	leader interface{ IsLeader() bool }
	cfg    pc.Config
	det    Detector // nil: kendi tespiti yok

	pub   Publisher // nil: `on` kipi koşmaz (live.go)
	send  SendFunc
	quiet func(chstore.Problem) bool
	down  int // geri dönüş temizliğinin kalan tiki (standdown.go)
	hush  int // bildirimi kapanan motorun düşen açılışları geri verme tiki

	mu   sync.Mutex
	term *term // liderlik süresince; nil = lider değil ya da kapalı
}

// term — tek liderlik döneminin belleği. Lider değişince ya da motor
// kapanınca bütünüyle atılır.
type term struct {
	st       *pc.State       // nil: dizin henüz okunmadı
	inherit  map[string]bool // devralınan kimlikler; yalnız ilk tikte dolu
	reseeded int

	topo   *topology
	topoAt time.Time
	seen   map[string]bool // topolojisi okunmuş servisler
	relN   int
	relR   int
	relErr string
	liveOK bool
	hostOK bool

	capped    []string
	capsKnown bool
	capsAt    time.Time

	closed map[string]int64 // olay anahtarı → son kapanış; süreğenlik için

	hist  map[string][]pc.Episode // imza → biten bölümler
	mag   map[string]float64      // Problem → en büyük büyüklük
	prio  map[string]string       // Problem → son "gönderilen" öncelik
	sends []send
	drops map[int64]map[string]int // saat → tavandan düşenler

	skipped, failed, writeFailed int

	own      bool                // son tikin kaynağı
	ownKnown bool                // own geçerli (ilk tik koştu)
	adopted  bool                // devralınan olaylar dedektöre verildi
	hung     detect.Hung         // kendi tespitinden türeyen asılı servisler
	failing  map[string]failing  // bağımlılık hatası: varlık + ham hedef → bittiği görülmemiş hata
	owned    map[string]pc.Event // değişebilir kaynağın (ownedDetector ya da det) açık olayları
	coverage *chstore.ProblemEngineCoverage
	fatal    map[string]*fatalCount // çözülemeyen ad satırları (karar 6)
	carry    problemdetect.Carry    // dedektörün son başarılı tikinden
	detErr   string                 // günlüğe yazılmış son dedektör hatası

	ledger  *ledger                          // yalnız kendi tespitinde (karar 3)
	history *chstore.ProblemEngineTransition // önceki raporun dönemi; ledger bundan sürer
	multi   map[string]int                   // birden çok cluster'da koşan servis → cluster sayısı

	blindSince int64  // hiçbir servis ölçülemiyor; rapordan sürer
	blindWhy   string // son neden
	sighted    bool   // bu dönemde en az bir servis ölçüldü

	index  blobGate
	shadow blobGate
	// shadowDetect — son yazılan raporun olay kaynağı; değişince rapor beklemez.
	shadowDetect string
	lastRead     chstore.ProblemEngineRead

	past   *past           // nil: henüz okunmadı (history.go)
	live   *published      // yalnız `on` kipinde (live.go)
	mark   liveRow         // dizindeki işaret: `on` ve bildirim ne zaman açıldı
	dueNow []string        // bu tikte bildirilen ya da bildirilecek olanların önceliği
	muted  map[string]bool // bildirimsiz kaynağın (Oracle gölge kipi) açık olayları
}

type send struct {
	at   int64
	prio string
}

// blobGate — blob yalnız içeriği değişince ve en çok slowEvery'de bir yazılır.
type blobGate struct {
	sum uint64
	at  time.Time
}

func (g *blobGate) due(sum uint64, now time.Time) bool {
	return sum != g.sum && (g.at.IsZero() || now.Sub(g.at) >= slowEvery)
}

func digest(b []byte) uint64 {
	h := fnv.New64a()
	_, _ = h.Write(b)
	return h.Sum64()
}

// New — live nil olabilir (node ve host bağı kurulmaz).
func New(r Reader, live Live, w Writer, leader interface{ IsLeader() bool }) *Engine {
	return &Engine{r: r, live: live, w: w, leader: leader, cfg: pc.DefaultConfig()}
}

// SetDetector — Start'tan önce, bir kez.
func (e *Engine) SetDetector(d Detector) { e.det = d }

// drop — liderlik belleğini ve dedektörünkini atar. e.mu tutulurken çağrılır.
func (e *Engine) drop() {
	e.term = nil
	if e.det != nil {
		e.det.Reset()
	}
}

// tickPhase — tik, dakika sınırından bu kadar sonra koşar: dakika tamamlanır
// tamamlanmaz okunur. Rastgele fazda her açılış ortalama yarım dakika gecikirdi.
const tickPhase = 3 * time.Second

// untilTick — SAF: sıradaki tike kalan süre.
func untilTick(now time.Time) time.Duration {
	next := now.Truncate(tickEvery).Add(tickPhase)
	if !next.After(now) {
		next = next.Add(tickEvery)
	}
	return next.Sub(now)
}

// Start — dakikada bir tik; ctx bitince döner.
func (e *Engine) Start(ctx context.Context) {
	t := time.NewTimer(untilTick(time.Now()))
	defer t.Stop()
	lastErr := ""
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			began := time.Now()
			msg := ""
			if err := e.safeTick(ctx, began); err != nil {
				msg = err.Error()
			}
			if msg != "" && msg != lastErr {
				log.Printf("[problem-engine] tik atlandı: %s", msg)
			}
			lastErr = msg
			e.overran(time.Since(began))
			t.Reset(untilTick(time.Now()))
		}
	}
}

// overran — süresini aşan tikten sonra kaçan tikleri sayar.
func (e *Engine) overran(took time.Duration) {
	n := int(took / tickEvery)
	if n == 0 {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.term != nil {
		e.term.skipped += n
	}
}

// safeTick — gölge motorun hatası worker'ı düşürmez: durum atılır, sonraki tik
// dizinden kurar.
func (e *Engine) safeTick(ctx context.Context, now time.Time) (err error) {
	defer func() {
		if r := recover(); r != nil {
			e.mu.Lock()
			e.drop()
			e.mu.Unlock()
			err = fmt.Errorf("panik: %v", r)
		}
	}()
	tctx, cancel := context.WithTimeout(ctx, tickTimeout)
	defer cancel()
	return e.Tick(tctx, now)
}

// Tick — tek adım. Kapalıyken ve lider değilken hiçbir okuma yapmaz.
func (e *Engine) Tick(ctx context.Context, now time.Time) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	set := chstore.CurrentProblemEngine()
	if !e.leader.IsLeader() {
		e.drop()
		e.down, e.hush = standDownTicks, standDownTicks
		return nil
	}
	on := set.Mode == chstore.ProblemEngineOn
	if on && e.pub == nil {
		return errors.New("on kipi: Problem yazıcısı bağlı değil")
	}
	var down error
	switch {
	case set.Notifies():
		e.down, e.hush = standDownTicks, standDownTicks
	case on:
		e.down = standDownTicks
		down = e.handBack(ctx, now)
	default:
		down = e.standDown(ctx, now)
	}
	if !set.Runs() {
		e.drop()
		return down
	}
	return errors.Join(down, e.run(ctx, set, on, now))
}

func (e *Engine) run(ctx context.Context, set chstore.ProblemEngineSetting, on bool, now time.Time) error {
	if e.term == nil {
		e.term = &term{closed: map[string]int64{}, hist: map[string][]pc.Episode{}, mag: map[string]float64{},
			prio: map[string]string{}, drops: map[int64]map[string]int{}, owned: map[string]pc.Event{}}
	}
	t := e.term
	in, err := e.read(ctx, t, set.OwnDetect() && e.det != nil, now)
	if err != nil {
		t.failed++ // eksik girdiyle karar verilmez
		return err
	}
	if t.st == nil {
		var rows []chstore.Problem
		if on {
			rows = in.pm
		}
		if err := e.restore(ctx, t, in.batch, rows, now); err != nil {
			t.failed++
			return err
		}
	}
	if !on {
		t.live, t.mark = nil, liveRow{}
	} else if t.live == nil || set.Notify != (t.mark.Loud > 0) {
		if err := e.takeOver(ctx, t, in, set.Notify, now); err != nil {
			t.failed++ // önceki liderin yazdıkları bilinmeden karar ve bildirim yok
			return err
		}
	}
	var topo pc.Topology = t.topo
	if in.partial {
		topo = cutTopology{t.topo}
	}
	ops := pc.Step(t.st, now, in.batch, topo, e.cfg)
	t.countReseeded(now)
	t.countDrops(now)
	cur := t.withMembers()
	var suppressed int
	var failed error
	if on {
		if suppressed, failed = e.publish(ctx, t, in, ops, cur, now); errors.Is(failed, errLostLeader) {
			e.drop()
			return failed
		}
	} else {
		suppressed = t.wouldSend(ops, now)
	}
	failed = errors.Join(failed, e.remember(ctx, t, in, ops, now))
	state := t.byID()
	for _, p := range cur { // kopyalar bildirimden önce alındı
		if q := state[p.ID]; q != nil {
			p.Notified, p.PreNotified, p.Frequent = q.Notified, q.PreNotified, q.Frequent
		}
	}
	rep := Compare(in.old, cur, now)
	t.account(in, cur, t.openedBy(ops, cur), e.det, now)
	t.look(now)
	t.fill(&rep, in, suppressed, now)
	return errors.Join(failed, e.write(ctx, t, rep, now))
}

// input — bir tikin okunan ve eşlenen girdisi.
type input struct {
	batch    pc.Batch
	old      []chstore.Problem
	resolved []chstore.Problem // son 30 dakikada kapanan eski kayıtlar
	pm       []chstore.Problem // motorun kendi açık satırları
	pmClosed []chstore.Problem // son 30 dakikada kapananları
	partial  bool              // olay okuması kesildi: bu tikte bağ kurulmaz
	unmapped map[string]int
	none     int        // hedefi hiçbir varlığa uymayan
	many     int        // birden çok varlığa uyan
	owned    []pc.Event // etkin kaynağın olayları
	blind    []pc.Scope // kendi tespitinin okuyamadığı cluster'lar
	measured map[problemdetect.MeasuredKey]bool
}

func (e *Engine) read(ctx context.Context, t *term, own bool, now time.Time) (input, error) {
	began := time.Now()
	in := input{unmapped: map[string]int{}}
	rows, truncated, err := e.r.ProblemEngineMLEvents(ctx, now, mlLimit)
	if err != nil {
		return in, err
	}
	snap, err := e.r.OpenProblemsSnapshot(ctx)
	if err != nil {
		return in, fmt.Errorf("açık problemler: %w", err)
	}
	resolved, err := e.r.ResolvedProblemsBetween(ctx, now.Add(-resolvedSince), now)
	if err != nil {
		return in, fmt.Errorf("kapanan problemler: %w", err)
	}

	in.old = make([]chstore.Problem, 0, snap.Len())
	var legacy []pc.Event
	pods := map[string]string{} // olay kimliği → pod adı
	add := func(p chstore.Problem, done bool) {
		ev, ok := FromLegacyProblem(p, done)
		if !ok {
			if !done {
				in.unmapped[legacyFamily(p.RuleID)]++
			}
			return
		}
		if p.Pod != "" {
			pods[ev.ID] = p.Pod
		}
		legacy = append(legacy, ev)
	}
	t.muted = map[string]bool{}
	for _, p := range snap.All() { // görüntü paylaşımlı: yalnız kopya okunur
		if chstore.IsEngineProblem(p.RuleID) {
			in.pm = append(in.pm, *p)
			continue
		}
		if e.quiet != nil && e.quiet(*p) {
			t.muted[p.ID] = true
		}
		in.old = append(in.old, *p)
		add(*p, false)
	}
	for _, p := range resolved {
		if chstore.IsEngineProblem(p.RuleID) {
			in.pmClosed = append(in.pmClosed, p)
			continue
		}
		in.resolved = append(in.resolved, p)
		add(p, true)
	}

	for _, r := range rows {
		if own && ownedDetector(r.Detector) {
			continue
		}
		ev, ok := FromMLEvent(r, nil) // hedef topolojiden sonra çözülür
		if !ok {
			if r.Stage != chstore.MLStageClosed {
				in.unmapped["ml:"+r.Detector]++
			}
			continue
		}
		// Sahibi susmuş açık satır (dedektör kapandı, lider değişti) ölçüm
		// değildir: temiz de ihlal de sayılmaz.
		if ev.State == pc.StOpen && !chstore.MLEventOpen(r, now.UnixNano()) {
			ev.State = pc.StBlind
		}
		if r.Pod != "" && ev.Measure == mPodOutlier {
			pods[ev.ID] = r.Pod
		}
		if ownedDetector(r.Detector) {
			in.owned = append(in.owned, ev)
			continue
		}
		in.batch.Events = append(in.batch.Events, ev)
	}
	if err := e.detect(ctx, t, own, &in, now); err != nil {
		return in, err
	}
	in.dropOwnPools()
	from := len(in.batch.Events)
	in.batch.Events = append(in.batch.Events, t.switched(own, in.owned, now)...)
	to := len(in.batch.Events)
	in.batch.Events = append(in.batch.Events, legacy...)
	in.batch.Blind = append(in.batch.Blind, in.blind...)
	e.refreshTopology(ctx, t, in.batch.Events, now)
	t.topo.setMeasured(in.measured)
	if own && t.coverage != nil {
		t.coverage.TargetsUnknown, t.coverage.TargetsMany = t.topo.unresolved()
	}
	e.refreshCaps(ctx, t, now)

	for i := range in.batch.Events {
		ev := &in.batch.Events[i]
		if ev.TargetRaw != "" {
			id, n := ResolveTarget(ev.TargetRaw, t.topo.targets[ev.Entity])
			ev.Target = id
			switch {
			case ev.State == pc.StClosed:
			case n == 0:
				in.none++
			case n > 1:
				in.many++
			}
		}
		if name := pods[ev.ID]; name != "" {
			if id, ok := t.topo.podID(name); ok {
				ev.Entity, ev.Kind = id, "pod"
			}
		}
		if ev.Class == pc.ClsMonitor && ev.State == pc.StOpen {
			in.batch.Blind = append(in.batch.Blind, pc.Scope{Source: ev.Source, Cluster: ev.Cluster})
		}
	}
	if own {
		in.batch.Events = append(in.batch.Events, t.hungServices(in.batch.Events[from:to], now)...)
		if c, ok := e.det.(carrier); ok {
			c.HoldLoad(append(t.hung.Open(), t.failingTargets(in.batch.Events[from:to], now)...))
		}
	}
	t.fatalOpens(in.batch.Events, now)
	t.markChronic(in.batch.Events, now)
	in.partial = truncated || len(resolved) >= resolvedLimit

	t.lastRead = chstore.ProblemEngineRead{MLRows: len(rows), OpenRows: len(in.old), ResolvedRows: len(resolved),
		Relations: t.relN, RelationReads: t.relR, DurationMs: time.Since(began).Milliseconds(),
		MLTruncated: truncated, ResolvedTruncated: len(resolved) >= resolvedLimit,
		TopologyTruncated: t.topo.truncated, TopologyError: t.relErr, LiveOK: t.liveOK, HostOK: t.hostOK}
	return in, nil
}

// markChronic — 24 saattir açık ya da son 24 saatte aynı (varlık, ölçü) olayı
// kapanmış.
func (t *term) markChronic(evs []pc.Event, now time.Time) {
	key := func(e *pc.Event) string { return e.Entity + "|" + e.Measure + "|" + e.TargetRaw }
	from := now.Add(-day).UnixNano()
	for k, at := range t.closed {
		if at < from {
			delete(t.closed, k)
		}
	}
	for i := range evs {
		e := &evs[i]
		if e.State != pc.StOpen {
			continue
		}
		end, ok := t.closed[key(e)]
		if (e.StartNs > 0 && e.StartNs <= from) || (ok && e.StartNs > end) {
			e.Chronic = true
		}
	}
	for i := range evs {
		if e := &evs[i]; e.State == pc.StClosed && e.EndNs >= from && e.EndReason != reasonSwitched {
			t.closed[key(e)] = max(t.closed[key(e)], e.EndNs)
		}
	}
}

// refreshTopology — 5 dakikada bir; ayrıca topolojisi hiç okunmamış bir servis
// olay verdiğinde (bağ yalnız olay ilk görüldüğünde aranır: bekletilirse aynı
// arıza iki Problem açardı) ve son okuma hata verdiyse. Okuma başarısızsa ya da
// kesildiyse topoloji "eksik" işaretlenir ve çekirdek o tikte bağ kurmaz. Tavana
// takılan okuma her tikte yinelenmez: aynı kümeyle yine kesilirdi. Yalnız bilgi
// olayı veren servis hiç okunmaz: bağ kurmaz, yüzlercesi tavanı doldururdu.
func (e *Engine) refreshTopology(ctx context.Context, t *term, evs []pc.Event, now time.Time) {
	svcs, others := map[string]bool{}, map[string]bool{}
	for _, ev := range evs {
		switch {
		case ev.State == pc.StClosed || ev.Class == pc.ClsInfo:
		case ev.Service != "":
			svcs[entity.ServiceID(ev.Service)] = true
		case ev.Kind == "db" || ev.Kind == "queue" || ev.Kind == "ext":
			others[ev.Entity] = true
		}
	}
	unseen := false
	for id := range svcs {
		unseen = unseen || !t.seen[id]
	}
	if t.topo != nil && t.relErr == "" && !unseen && now.Sub(t.topoAt) < slowEvery {
		return
	}
	t.topoAt, t.relN, t.relR, t.relErr = now, 0, 0, ""

	var rels []entity.Relation
	truncated := false
	fetch := func(rel string, set map[string]bool, byChild bool) []entity.Relation {
		if len(set) == 0 || t.relErr != "" {
			return nil
		}
		ids := sortedKeys(set)
		if len(ids) > relMaxIDs {
			ids, truncated = ids[:relMaxIDs], true
		}
		t.relR++
		out, err := e.r.EntityRelationsFor(ctx, rel, ids, byChild, time.Time{}, relLimit)
		if err != nil {
			t.relErr, truncated = err.Error(), true
			return nil
		}
		truncated = truncated || len(out) >= relLimit
		t.relN += len(out)
		rels = append(rels, out...)
		return out
	}
	// 1. çağrılanlar; 2. kuyruk düğümünün tüketicileri; 3. çağıranlar (olayın
	// varlığı ve bağımlılık hedefleri); 4. servis → iş yükü.
	called := map[string]bool{}
	bySvc := map[string][]string{}
	for _, r := range fetch(entity.RelCalls, svcs, false) {
		bySvc[r.ParentID] = append(bySvc[r.ParentID], r.ChildID)
		if strings.HasPrefix(r.ChildID, "queue:") {
			called[r.ChildID] = true
		}
	}
	fetch(entity.RelCalls, called, false)
	callersOf := map[string]bool{}
	for id := range svcs {
		callersOf[id] = true
	}
	for id := range others {
		callersOf[id] = true
	}
	for _, ev := range evs {
		if id, n := ResolveTarget(ev.TargetRaw, bySvc[ev.Entity]); n == 1 && ev.State != pc.StClosed {
			callersOf[id] = true
		}
	}
	fetch(entity.RelCalls, callersOf, true)
	fetch(entity.RelServes, svcs, true)

	var views []*entity.LiveView
	t.liveOK, t.hostOK = false, false
	if e.live != nil {
		if vs, ok := e.live.ClusterViews(ctx); ok {
			views, t.liveOK = append(views, vs...), true
			t.multi = multiCluster(vs)
		}
		if h, ok := e.live.HostView(ctx); ok && h != nil {
			views, t.hostOK = append(views, h), true
		}
	}
	t.topo = newTopology(rels, views, truncated, callersOf)
	t.seen = svcs
}

func sortedKeys(m map[string]bool) []string { return slices.Sorted(maps.Keys(m)) }

// refreshCaps — günlük olay tavanına değen dedektörler (5 dk'da bir). Tavan
// UTC günüyle sayılır (ml dedektörleri).
func (e *Engine) refreshCaps(ctx context.Context, t *term, now time.Time) {
	if !t.capsAt.IsZero() && now.Sub(t.capsAt) < slowEvery {
		return
	}
	t.capsAt = now
	n, err := e.r.ProblemEngineDetectorCounts(ctx, now.UTC().Truncate(day))
	t.capped, t.capsKnown = nil, err == nil
	if err != nil {
		return
	}
	limit := e.r.GetMLConfig(ctx).DailyEventCap
	for d, c := range n {
		if limit > 0 && c >= limit {
			t.capped = append(t.capped, d)
		}
	}
	slices.Sort(t.capped)
}

// restore — liderliğin ilk tiki: kimlikler dizinden gelir. Dizin okunamıyorsa
// karar verilmez; bozuksa boş başlanır ve yeniden tohumlananlar sayılır.
// rows: `on` kipinde motorun açık satırları; dizinde olmayanı da devralınır.
func (e *Engine) restore(ctx context.Context, t *term, in pc.Batch, rows []chstore.Problem, now time.Time) error {
	raw, ok, err := e.r.GetProblemEngineIndex(ctx)
	if err != nil {
		return fmt.Errorf("kimlik dizini: %w", err)
	}
	var idx []pc.IndexEntry
	if ok {
		if idx, err = decodeIndex(raw); err != nil {
			log.Printf("[problem-engine] %v; kimlikler yeniden tohumlanıyor", err)
		}
		t.index.sum = digest(raw)
		t.mark = decodeLive(raw)
		t.inheritFatal(idx, in.Events)
	}
	idx = adoptRows(idx, rows, in.Events)
	if err := e.lastReport(ctx, t, idx); err != nil {
		return err
	}
	var open []pc.Event // ölçülemeyenler de: çekirdek yalnız dizinde adı geçeni devralır
	for _, ev := range in.Events {
		if ev.State == pc.StOpen || ev.State == pc.StBlind {
			open = append(open, ev)
		}
	}
	t.st = pc.Restore(idx, open, t.topo, e.cfg, now)
	if ok {
		t.inherit = map[string]bool{}
		for _, x := range idx {
			t.inherit[x.ProblemID] = true
		}
	}
	return nil
}

// lastReport — önceki rapordan devralınan Problemlerin son başlığı ve geçiş
// kararının birikimi. Rapor okunamazsa tik yinelenir: okunmadan yazılan yeni rapor
// 7 günlük birikimi silerdi. Bozuk rapor taşınmaz.
func (e *Engine) lastReport(ctx context.Context, t *term, idx []pc.IndexEntry) error {
	raw, ok, err := e.r.GetProblemEngineShadow(ctx)
	if err != nil {
		return fmt.Errorf("önceki rapor: %w", err)
	}
	var rep chstore.ProblemEngineShadow
	if !ok || json.Unmarshal(raw, &rep) != nil {
		return nil
	}
	t.history = rep.Transition
	t.blindSince, t.blindWhy = rep.BlindSince, rep.BlindWhy
	t.sighted = rep.BlindSince > 0 || rep.Coverage != nil && rep.Coverage.Measured > 0
	by := make(map[string]string, len(rep.Rows))
	for _, x := range rep.Rows {
		by[x.ID] = x.Title
	}
	for i := range idx {
		idx[i].Title = by[idx[i].ProblemID]
	}
	return nil
}

// account — geçiş kararının birikimi; yalnız motor kendisi ölçerken.
func (t *term) account(in input, cur []*pc.Problem, opened map[string]int, det Detector, now time.Time) {
	due := t.dueNow
	t.dueNow = nil
	if !t.own {
		t.ledger, t.history = nil, nil // kesintisiz dönem bitti
		return
	}
	if t.ledger == nil {
		t.ledger, t.history = newLedger(t.history), nil
	}
	t.ledger.tick(in.old, in.resolved, covered(t.notifying(cur), in.old, in.resolved), opened, func(p chstore.Problem) string { return t.whyNot(det, p) }, now)
	t.ledger.sent(due, now)
}

// notifying — v2'nin bildireceği Problemler. Yalnız kullanıcı kuralından doğan
// Problem eski bir kaydı karşılamış sayılmaz: v2 onu bildirmez.
func (t *term) notifying(cur []*pc.Problem) []*pc.Problem {
	return slices.DeleteFunc(slices.Clone(cur), func(p *pc.Problem) bool { return !t.sendable(p.ID) })
}

// countReseeded — devirden sonraki ilk adımda, dizinde olmayan ama dizinin
// yazım aralığından eski Problemler: kimlikleri önceki liderinkiyle aynı
// olmayabilir.
func (t *term) countReseeded(now time.Time) {
	if t.inherit == nil {
		return
	}
	for _, p := range t.st.Problems() {
		if (p.Status == "open" || p.Status == "analysis") && !t.inherit[p.ID] && now.UnixNano()-p.StartNs > int64(slowEvery) {
			t.reseeded++
		}
	}
	t.inherit = nil
}

// withMembers — karşılaştırmanın girdisi: Problemlerin kopyası, etkilenenlere
// üye olayların varlıkları eklenmiş (çekirdek Affected'da yalnız başka
// Problemin üyesi olanları tutar). Yalnız bilgi olayı olan varlık etkilenmiş
// sayılmaz.
func (t *term) withMembers() []*pc.Problem {
	ps := t.st.Problems()
	out := make([]*pc.Problem, 0, len(ps))
	for _, p := range ps {
		c := *p
		set := map[string]bool{}
		for _, id := range p.Affected {
			set[id] = true
		}
		for _, e := range t.st.Events(p.ID) {
			if e.Class != pc.ClsInfo {
				set[e.Entity] = true
			}
		}
		delete(set, p.Root.Entity)
		c.Affected = sortedKeys(set)
		out = append(out, &c)
	}
	return out
}

// oldChannel — eski yolda kendi bildirimi olan ya da bildirimsizliği operatör
// kararı olan aile: v2 bunlar için göndermez (§5 tablosu).
func oldChannel(e *pc.Event) bool {
	return e.Class == pc.ClsCustom || e.Class == pc.ClsMonitor || e.Kind == "host" || (e.Kind == fleetKind && e.Source == srcVM)
}

// magnitude — açan olayların tabana (yoksa eşiğe) göre en büyük katı.
func magnitude(evs []*pc.Event) float64 {
	m := 0.0
	for _, e := range evs {
		if !e.Opens {
			continue
		}
		ref := e.Base
		if ref <= 0 {
			ref = e.Threshold
		}
		if ref > 0 {
			m = max(m, max(e.Peak, e.Observed)/ref)
		}
	}
	return m
}

// wouldSend — gölgenin "gönderirdim" sayacı. Bildirim GÖNDERİLMEZ; yalnız kural
// sorulur. Dönen sayı: açık olup tutulan Problem (sık tekrar, bakım).
func (t *term) wouldSend(ops []pc.Op, now time.Time) (suppressed int) {
	due, suppressed := t.due(now)
	for _, p := range due {
		t.sent(p, now)
	}
	t.episodes(ops, now)
	return suppressed
}

// sent — Problem bildirildi (gölgede: bildirilirdi).
func (t *term) sent(p *pc.Problem, now time.Time) {
	p.Notified = true
	t.prio[p.ID] = p.Priority
	t.sends = append(t.sends, send{now.UnixNano(), p.Priority})
	t.dueNow = append(t.dueNow, p.Priority)
}

// due — şu an bildirilmesi gereken Problemler: açılış ya da P1'e yükseliş.
func (t *term) due(now time.Time) (out []*pc.Problem, suppressed int) {
	for _, p := range t.st.Problems() {
		if p.Status != "open" {
			continue
		}
		evs := t.st.Events(p.ID)
		t.mag[p.ID] = max(t.mag[p.ID], magnitude(evs))
		past := t.hist[pc.Signature(p)]
		p.Frequent = pc.IsFrequent(past, p.StartNs)
		if !t.sendable(p.ID) {
			continue
		}
		if (p.Notified || p.PreNotified) && t.prio[p.ID] == "" { // devralınan Problem
			t.prio[p.ID] = p.Priority
		}
		hist := append(slices.Clone(past), pc.Episode{StartNs: p.StartNs, Priority: t.prio[p.ID], Magnitude: t.mag[p.ID]})
		if ok, _ := pc.ShouldNotify(p, hist, now); ok {
			out = append(out, p)
		} else if !p.Notified && !p.PreNotified {
			suppressed++
		}
	}
	return out, suppressed
}

// episodes — biten bölümler geçmişe geçer; eskiyen sayaçlar düşer.
func (t *term) episodes(ops []pc.Op, now time.Time) {
	nowNs := now.UnixNano()
	byID := t.byID()
	for _, op := range ops {
		p := byID[op.ProblemID]
		if p == nil || (op.Kind != "closed" && op.Kind != "merged" && op.Kind != "transient") {
			continue
		}
		if op.Kind == "closed" && op.Note != pc.ReasonBrief { // bildirilmeyen kısa arıza "sık tekrar" saymaz
			sig := pc.Signature(p)
			h := append(t.hist[sig], pc.Episode{StartNs: p.StartNs, EndNs: p.EndNs, Priority: p.Priority, Magnitude: t.mag[p.ID]})
			t.hist[sig] = h[max(0, len(h)-maxEpisodes):]
		}
		delete(t.mag, p.ID)
		delete(t.prio, p.ID)
	}
	for sig, h := range t.hist {
		if h = slices.DeleteFunc(h, func(x pc.Episode) bool { return x.EndNs < nowNs-int64(historyFor) }); len(h) == 0 {
			delete(t.hist, sig)
		} else {
			t.hist[sig] = h
		}
	}
	t.sends = slices.DeleteFunc(t.sends, func(s send) bool { return s.at < nowNs-int64(day) })
}

func (t *term) byID() map[string]*pc.Problem {
	out := map[string]*pc.Problem{}
	for _, p := range t.st.Problems() {
		out[p.ID] = p
	}
	return out
}

func (t *term) countDrops(now time.Time) {
	hour := now.Unix() / 3600
	for h := range t.drops {
		if h <= hour-24 {
			delete(t.drops, h)
		}
	}
	for k, n := range t.st.Dropped() {
		if t.drops[hour] == nil {
			t.drops[hour] = map[string]int{}
		}
		t.drops[hour][k] += n
	}
}

// fill — karşılaştırmaya motorun kendi sayaçlarını ekler.
func (t *term) fill(r *chstore.ProblemEngineShadow, in input, suppressed int, now time.Time) {
	r.Mode = chstore.ProblemEngineShadowMode
	if t.live != nil {
		r.Mode, r.Live = chstore.ProblemEngineOn, t.live.report()
		r.Live.NotifySince = t.mark.Loud
	}
	r.Detect, r.Coverage = chstore.ProblemEngineDetectLegacy, nil
	if t.own {
		r.Detect, r.Coverage = chstore.ProblemEngineDetectOwn, t.coverage
	}
	r.BlindSince, r.BlindWhy = t.blindSince, t.blindWhy
	if t.ledger != nil {
		r.Transition = t.ledger.report(t.multi, t.liveOK, t.coverage)
	}
	r.Read = t.lastRead
	r.Read.SkippedTicks, r.Read.FailedTicks, r.Read.WriteFailures = t.skipped, t.failed, t.writeFailed
	r.WeakMembers, r.TotalMembers = t.st.WeakMembers()
	if r.TotalMembers > 0 {
		r.WeakShare = float64(r.WeakMembers) / float64(r.TotalMembers)
	}
	if t.capped != nil {
		r.CappedDetectors = t.capped
	}
	r.CapsKnown, r.Reseeded = t.capsKnown, t.reseeded
	r.WouldSend, r.Suppressed = len(t.sends), suppressed
	r.WouldSendBy = map[string]int{}
	for _, s := range t.sends {
		r.WouldSendBy[s.prio]++
	}
	r.Unmapped, r.TargetUnknown, r.TargetMany = in.unmapped, in.none, in.many
	r.CoreDropped = map[string]int{}
	for _, m := range t.drops {
		for k, n := range m {
			r.CoreDropped[k] += n
		}
	}
	for _, b := range in.batch.Blind {
		s := b.Source
		if b.Cluster != "" {
			s += "@" + b.Cluster
		}
		if !slices.Contains(r.Blind, s) {
			r.Blind = append(r.Blind, s)
		}
	}
	slices.Sort(r.Blind)
}

// look — motor körleşti mi: kendi tespitinde hiçbir servis ölçülemiyor ve bunun
// nedeni yeni kurulum (hiç servis yok, hata da yok) değil.
func (t *term) look(now time.Time) {
	c := t.coverage
	if !t.own || c == nil || c.Measured > 0 || !t.sighted && c.Services == 0 && len(c.Errors)+len(c.Backoff) == 0 {
		t.sighted = t.sighted || t.own && c != nil && c.Measured > 0
		t.blindSince, t.blindWhy = 0, ""
		return
	}
	if t.blindSince == 0 {
		t.blindSince = now.UnixNano()
	}
	switch {
	case len(c.Errors) > 0:
		t.blindWhy = c.Errors[0]
	case t.blindWhy == "": // bekleme sırasında hata yazılmaz, son neden kalır
		t.blindWhy = "servis ölçümü gelmiyor"
	}
}

// write — iki blob; her biri kendi kapısından geçer ve biri yazılamasa da öteki
// denenir. Yazılamayan sayılır, sonraki tikte yeniden denenir.
func (e *Engine) write(ctx context.Context, t *term, rep chstore.ProblemEngineShadow, now time.Time) error {
	dropped, failed := e.writeIndex(ctx, t, false, now)
	rep.IndexDropped = dropped
	rep.Read.WriteFailures = t.writeFailed
	sum, err := reportSum(rep)
	if err != nil {
		return errors.Join(failed, err)
	}
	stale := !t.shadow.at.IsZero() && now.Sub(t.shadow.at) >= reportEvery
	if t.shadow.due(sum, now) || stale || rep.Detect != t.shadowDetect {
		if err := e.w.SaveProblemEngineShadow(ctx, rep); err != nil {
			t.writeFailed++
			return errors.Join(failed, fmt.Errorf("gölge raporu yazılamadı: %w", err))
		}
		t.shadow, t.shadowDetect = blobGate{sum, now}, rep.Detect
	}
	return failed
}

// writeIndex — kimlik dizini. force: aralık beklenmez (`on` kipinde satırdan önce).
func (e *Engine) writeIndex(ctx context.Context, t *term, force bool, now time.Time) (dropped int, err error) {
	raw, dropped, err := encodeLive(t.st.Index(), t.carry, t.mark, chstore.ProblemEngineBlobMax)
	if err != nil {
		return dropped, err
	}
	sum := digest(raw)
	if !t.index.due(sum, now) && (!force || sum == t.index.sum) {
		return dropped, nil
	}
	if err := e.w.SaveProblemEngineIndex(ctx, raw); err != nil {
		t.writeFailed++
		return dropped, fmt.Errorf("kimlik dizini yazılamadı: %w", err)
	}
	t.index = blobGate{sum, now}
	return dropped, nil
}

// reportSum — her tikte kendiliğinden değişen alanlar (an, süre, okunan satır
// sayısı, tarama yaşı) içerik sayılmaz.
func reportSum(r chstore.ProblemEngineShadow) (uint64, error) {
	r.At = 0
	r.Read.DurationMs, r.Read.MLRows, r.Read.OpenRows, r.Read.ResolvedRows, r.Read.Relations, r.Read.RelationReads = 0, 0, 0, 0, 0, 0
	if r.Coverage != nil {
		c := *r.Coverage
		c.Queries, c.DurationMs, c.RouteScanAgeSec, c.RoutesNarrow = 0, 0, 0, 0
		r.Coverage = &c
	}
	if r.Transition != nil {
		c := *r.Transition
		c.LastAt, c.Days = 0, slices.Clone(c.Days)
		for i := range c.Days {
			c.Days[i].Minutes = 0
		}
		r.Transition = &c
	}
	b, err := json.Marshal(r)
	return digest(b), err
}
