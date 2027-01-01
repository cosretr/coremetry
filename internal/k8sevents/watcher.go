// Package k8sevents — Kubernetes olaylarını her cluster'ın API sunucusundan okuyup
// k8s_events tablosuna yazar (docs/DECISIONS.md 2027-01-01). Yalnız liderde koşar;
// cluster başına bir LIST + WATCH döngüsü (cluster.go), tek yazıcı (writer.go).
package k8sevents

import (
	"context"
	"log"
	"os"
	"time"

	"github.com/cilcenk/coremetry/internal/cache"
	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/kubeapi"
	"github.com/cilcenk/coremetry/internal/thanos"
)

// LockKey — lider kilidi.
const LockKey = "coremetry:lock:k8s-events"

// PerMinute — cluster başına dakikada yazılan en çok olay.
const PerMinute = 10000

// API — kubeapi.Client'ın kullanılan yüzü.
type API interface {
	ListEvents(ctx context.Context, page func([]kubeapi.Event) error) (string, error)
	WatchEvents(ctx context.Context, resourceVersion string, alive func(current bool), on func(kubeapi.Event) error) (string, error)
	Close()
}

// Store — chstore.Store'un kullanılan yüzü.
type Store interface {
	InsertK8sEvents(ctx context.Context, events []*chstore.K8sEvent) error
	K8sEventsNewest(ctx context.Context, cluster string, from, to time.Time) (time.Time, error)
}

// Registry — cluster kaydı (*thanos.Service).
type Registry interface {
	KubeTargets() []thanos.KubeTarget
	KubePendings() []thanos.KubePending
}

// Deps — dış bağlar.
type Deps struct {
	Store    Store
	Registry Registry
	Settings func() chstore.K8sEventsState
	Cache    cache.Cache
	Dial     func(thanos.KubeTarget) (API, error) // nil: gerçek istemci
}

// Timing — süreler ve sınırlar; testler kısaltır.
type Timing struct {
	Tick, Reconcile, Publish             time.Duration
	FlushEvery, InsertTimeout            time.Duration
	FinalFlush                           time.Duration // durunca son yazımın tavanı
	RetryMin, RetryMax, DeniedRetry      time.Duration
	Healthy                              time.Duration // bundan uzun süren izleme çalışmış sayılır
	BatchRows, Queue, PerMinute, Listing int
}

func defaultTiming() Timing {
	return Timing{
		Tick: time.Second, Reconcile: 30 * time.Second, Publish: 10 * time.Second,
		FlushEvery: 5 * time.Second, InsertTimeout: 30 * time.Second, FinalFlush: 5 * time.Second,
		RetryMin: time.Second, RetryMax: 2 * time.Minute, DeniedRetry: 5 * time.Minute, Healthy: 10 * time.Second,
		BatchRows: 1000, Queue: 10000, PerMinute: PerMinute, Listing: 4,
	}
}

// Watcher — gözetmen. Alanlara yalnız Run'ın goroutine'i dokunur.
type Watcher struct {
	d    Deps
	t    Timing
	host string
	s    *session
	// last — oturum kapalıyken bilinen son cluster durumları (Since devralınır).
	last map[string]ClusterStatus
	lost uint64
}

func New(d Deps) *Watcher {
	if d.Dial == nil {
		d.Dial = func(t thanos.KubeTarget) (API, error) {
			return kubeapi.New(kubeapi.Target{ClusterID: t.ClusterID, Name: t.Name, URL: t.URL, Token: t.Token, CACert: t.CACert, Insecure: t.Insecure})
		}
	}
	host, _ := os.Hostname()
	return &Watcher{d: d, t: defaultTiming(), host: host}
}

// WaitActive — en az bir cluster'da API erişimi açılana dek bekler: varsayılan
// kurulumda lider kilidi ve Redis anahtarı oluşmaz. ctx biterse false.
func (w *Watcher) WaitActive(ctx context.Context) bool {
	for len(w.d.Registry.KubeTargets())+len(w.d.Registry.KubePendings()) == 0 {
		if !sleep(ctx, w.t.Reconcile) {
			return false
		}
	}
	return ctx.Err() == nil
}

// Run — ctx bitene dek; dönerken izlemeler durmuş, kuyruk yazılmış olur.
// Liderlik her Tick'te bakılır: kaybedilince hepsi durur.
func (w *Watcher) Run(ctx context.Context, isLeader func() bool) {
	tick := time.NewTicker(w.t.Tick)
	defer tick.Stop()
	defer w.stopSession()
	var reconciled, published time.Time
	leading := false
	for ctx.Err() == nil {
		now := time.Now()
		switch st := w.d.Settings(); {
		case !isLeader():
			w.stopSession()
			if leading {
				leading, w.last = false, nil
				local.Store(nil) // durum artık yeni liderin
			}
		default:
			if !leading {
				leading, published = true, time.Time{}
				w.inherit(ctx)
			}
			if !st.Settings.Enabled || !st.TableReady {
				w.stopSession()
			} else {
				if w.s == nil {
					w.s, reconciled = w.newSession(ctx), time.Time{}
				}
				if now.Sub(reconciled) >= w.t.Reconcile {
					reconciled, published = now, time.Time{}
					w.reconcile()
				}
				for _, c := range w.s.clusters {
					c.logFlood(now)
				}
			}
			if now.Sub(published) >= w.t.Publish {
				published = now
				PublishStatus(ctx, w.d.Cache, w.snapshot())
			}
		}
		select {
		case <-ctx.Done():
		case <-tick.C:
		}
	}
}

// session — bir liderlik + açık ayar süresi: yazıcı ve cluster döngüleri.
type session struct {
	ctx         context.Context
	cancel      context.CancelFunc
	writer      *writer
	writeCancel context.CancelFunc
	slots       chan struct{}
	clusters    map[string]*clusterWatch
}

func (w *Watcher) newSession(ctx context.Context) *session {
	s := &session{writer: newWriter(w.d.Store, w.t), slots: make(chan struct{}, w.t.Listing), clusters: map[string]*clusterWatch{}}
	s.ctx, s.cancel = context.WithCancel(ctx)
	// Kapanışta son yazım iptal edilmiş ctx ile yapılamaz; tavanı writer.stop koyar.
	wctx, wcancel := context.WithCancel(context.WithoutCancel(ctx))
	s.writeCancel = wcancel
	go s.writer.run(wctx)
	return s
}

// written — kapsam yazılamayan en eski satırı aşamaz: o satırlar yalnız bellekte.
func (s *session) written(st ClusterStatus) ClusterStatus {
	if t := s.writer.unwrittenSince(); !t.IsZero() {
		st.Covered = earlier(st.Covered, t)
	}
	return st
}

func (w *Watcher) stopSession() {
	s := w.s
	if s == nil {
		return
	}
	s.cancel()
	close(s.writer.stopping)
	for _, c := range s.clusters {
		<-c.done
	}
	s.writer.stop(s.writeCancel)
	for id, c := range s.clusters {
		w.remember(id, s.written(c.status()))
	}
	w.lost += s.writer.lost.Load()
	w.s = nil
	log.Printf("[k8s-events] okuma durdu (%d cluster)", len(s.clusters))
}

func (w *Watcher) remember(id string, st ClusterStatus) {
	if w.last == nil {
		w.last = map[string]ClusterStatus{}
	}
	st.State, st.Error, st.ErrorCode, st.HTTPStatus = StateWaiting, "", "", 0
	w.last[id] = st
}

// inherit — önceki liderin kapsama bilgisi; sayaçlar baştan başlar.
func (w *Watcher) inherit(ctx context.Context) {
	w.last = nil
	if st := LoadStatus(ctx, w.d.Cache); st != nil {
		for _, c := range st.Clusters {
			w.remember(c.ID, ClusterStatus{ID: c.ID, Name: c.Name, LastContact: c.LastContact, Since: c.Since, Covered: c.Covered, Losses: c.Losses})
		}
	}
}

// reconcile — çalışan döngüleri kayda uydurur: kaldırılan durur, değişen yeniden başlar.
func (w *Watcher) reconcile() {
	want := map[string]thanos.KubeTarget{}
	for _, t := range w.d.Registry.KubeTargets() {
		want[t.ClusterID] = t
	}
	var stopped []*clusterWatch
	for id, c := range w.s.clusters {
		if t, ok := want[id]; !ok || t != c.target {
			c.cancel()
			stopped = append(stopped, c)
			delete(w.s.clusters, id)
		}
	}
	for _, c := range stopped {
		<-c.done
		w.remember(c.target.ClusterID, w.s.written(c.status()))
	}
	for id, t := range want {
		if w.s.clusters[id] != nil {
			continue
		}
		st := w.last[id]
		st.ID, st.Name, st.State = id, t.Name, StateWaiting
		ctx, cancel := context.WithCancel(w.s.ctx)
		c := &clusterWatch{target: t, d: w.d, t: w.t, queue: w.s.writer.queue, slots: w.s.slots, cancel: cancel, done: make(chan struct{}), st: st}
		c.floodLogged = st.Flooded
		w.s.clusters[id] = c
		go c.run(ctx)
	}
}

// snapshot — yayınlanacak durum: kayıttaki açık cluster'lar, kayıt sırasıyla.
func (w *Watcher) snapshot() *Status {
	st := &Status{UpdatedAt: time.Now().UTC(), Host: w.host, Clusters: []ClusterStatus{}, Capacity: w.t.Queue, Lost: w.lost}
	if w.s != nil {
		wr := w.s.writer
		st.Queued, st.Written, st.WriteFailing = len(wr.queue), wr.written.Load(), wr.failing.Load() != 0
	}
	for _, t := range w.d.Registry.KubeTargets() {
		c := w.last[t.ClusterID]
		if w.s != nil && w.s.clusters[t.ClusterID] != nil {
			c = w.s.written(w.s.clusters[t.ClusterID].status())
		} else {
			c.State = StateWaiting
		}
		c.ID, c.Name = t.ClusterID, t.Name
		st.Clusters = append(st.Clusters, c)
	}
	for _, p := range w.d.Registry.KubePendings() {
		c := w.last[p.ClusterID]
		c.ID, c.Name, c.State, c.Error, c.ErrorCode = p.ClusterID, p.Name, StateWaiting, p.Reason, p.Code
		st.Clusters = append(st.Clusters, c)
	}
	return st
}
