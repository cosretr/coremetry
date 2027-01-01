package k8sevents

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/cache"
	"github.com/cilcenk/coremetry/internal/cache/cachetest"
	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/kubeapi"
	"github.com/cilcenk/coremetry/internal/thanos"
)

// fakeAPI — betikli sunucu: her LIST events'i, her WATCH sıradaki adımı verir.
// Adım bitince izleme ctx'e dek açık kalır.
type fakeAPI struct {
	mu      sync.Mutex
	events  []kubeapi.Event
	listErr error
	steps   []watchStep
	lists   int
	from    []string // WATCH'ların başladığı sürüm
	closed  atomic.Bool
}

type watchStep struct {
	events []kubeapi.Event
	rv     string
	err    error
	hold   time.Duration
}

func (f *fakeAPI) ListEvents(_ context.Context, page func([]kubeapi.Event) error) (string, error) {
	f.mu.Lock()
	f.lists++
	evs, err, n := slices.Clone(f.events), f.listErr, f.lists
	f.mu.Unlock()
	if err != nil {
		return "", err
	}
	for chunk := range slices.Chunk(evs, 500) {
		if err := page(chunk); err != nil {
			return "", err
		}
	}
	return fmt.Sprintf("list-%d", n), nil
}

func (f *fakeAPI) WatchEvents(ctx context.Context, rv string, alive func(bool), on func(kubeapi.Event) error) (string, error) {
	f.mu.Lock()
	f.from = append(f.from, rv)
	var st *watchStep
	if len(f.steps) > 0 {
		st, f.steps = &f.steps[0], f.steps[1:]
	}
	f.mu.Unlock()
	if st == nil {
		alive(false)
		<-ctx.Done()
		return rv, ctx.Err()
	}
	if st.hold > 0 || len(st.events) > 0 {
		alive(false)
	}
	for _, e := range st.events {
		if err := on(e); err != nil {
			return rv, err
		}
	}
	sleep(ctx, st.hold)
	if st.rv != "" {
		rv = st.rv
	}
	return rv, st.err
}

func (f *fakeAPI) Close() { f.closed.Store(true) }

func (f *fakeAPI) snap() (lists int, from []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.lists, slices.Clone(f.from)
}

type fakeStore struct {
	mu      sync.Mutex
	rows    []*chstore.K8sEvent
	batches []int
	fail    bool
	newErr  error
}

func (f *fakeStore) InsertK8sEvents(_ context.Context, evs []*chstore.K8sEvent) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fail {
		return errors.New("insert")
	}
	f.rows, f.batches = append(f.rows, evs...), append(f.batches, len(evs))
	return nil
}

func (f *fakeStore) K8sEventsNewest(_ context.Context, cluster string, from, to time.Time) (time.Time, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out time.Time
	for _, r := range f.rows {
		if r.Cluster == cluster && r.Time.After(out) && !r.Time.Before(from) && !r.Time.After(to) {
			out = r.Time
		}
	}
	return out, f.newErr
}

func (f *fakeStore) set(fn func()) { f.mu.Lock(); fn(); f.mu.Unlock() }

func (f *fakeStore) uids() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := []string{}
	for _, r := range f.rows {
		out = append(out, r.EventUID)
	}
	return out
}

type fakeRegistry struct {
	mu      sync.Mutex
	targets []thanos.KubeTarget
	pending []thanos.KubePending
}

func (f *fakeRegistry) KubeTargets() []thanos.KubeTarget {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.targets)
}
func (f *fakeRegistry) KubePendings() []thanos.KubePending { return f.pending }
func (f *fakeRegistry) set(t ...thanos.KubeTarget)         { f.mu.Lock(); f.targets = t; f.mu.Unlock() }

type rig struct {
	t      *testing.T
	w      *Watcher
	reg    *fakeRegistry
	store  *fakeStore
	apis   map[string]*fakeAPI // token → sunucu
	leader atomic.Bool
	on     atomic.Bool
	stop   func()
}

func target(id, token string) thanos.KubeTarget {
	return thanos.KubeTarget{ClusterID: id, Name: "cluster-" + id, URL: "https://api.invalid:6443", Token: token}
}

func newRig(t *testing.T, apis map[string]*fakeAPI, targets ...thanos.KubeTarget) *rig {
	t.Helper()
	local.Store(nil)
	r := &rig{t: t, reg: &fakeRegistry{targets: targets}, store: &fakeStore{}, apis: apis}
	r.leader.Store(true)
	r.on.Store(true)
	noop, _ := cache.NewNoop()
	r.w = New(Deps{Store: r.store, Registry: r.reg, Cache: noop,
		Settings: func() chstore.K8sEventsState {
			return chstore.K8sEventsState{Settings: chstore.K8sEventsSettings{Enabled: r.on.Load()}, TableReady: true, Retention: 14 * 24 * time.Hour}
		},
		Dial: func(k thanos.KubeTarget) (API, error) { return apis[k.Token], nil },
	})
	ms := time.Millisecond
	r.w.t = Timing{Tick: 2 * ms, Reconcile: 5 * ms, Publish: 2 * ms, FlushEvery: 5 * ms, InsertTimeout: time.Second, FinalFlush: 200 * ms,
		RetryMin: ms, RetryMax: 5 * ms, DeniedRetry: time.Hour, Healthy: 15 * ms, BatchRows: 1000, Queue: 100, PerMinute: PerMinute, Listing: 2}
	return r
}

func (r *rig) start() {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); r.w.Run(ctx, r.leader.Load) }()
	r.stop = sync.OnceFunc(func() { cancel(); <-done })
	r.t.Cleanup(r.stop)
}

func (r *rig) eventually(what string, f func() bool) {
	r.t.Helper()
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(time.Millisecond) {
		if f() {
			return
		}
	}
	r.t.Fatalf("olmadı: %s", what)
}

func (r *rig) state(id string) ClusterStatus { c, _ := local.Load().Cluster(id); return c }

func ev(uid, rv string, ago time.Duration) kubeapi.Event {
	return kubeapi.Event{UID: uid, ResourceVersion: rv, Namespace: "shop", Kind: "Pod", Name: "checkout-1", Type: "Warning",
		Reason: "BackOff", Count: 1, First: time.Now().Add(-ago - time.Hour), Last: time.Now().Add(-ago)}
}

func TestListThenWatchThenResume(t *testing.T) {
	api := &fakeAPI{events: []kubeapi.Event{ev("b", "2", time.Minute), ev("a", "1", time.Hour)},
		steps: []watchStep{
			{events: []kubeapi.Event{ev("b", "2", time.Minute), ev("c", "3", 0)}, rv: "3", hold: 20 * time.Millisecond},
			{rv: "4", hold: 20 * time.Millisecond, err: errors.New("sunucu bağlantıyı yarıda kesti")},
		}}
	r := newRig(t, map[string]*fakeAPI{"t": api}, target("c1", "t"))
	r.start()
	r.eventually("üç izleme", func() bool { _, from := api.snap(); return len(from) == 3 })
	r.eventually("yazım", func() bool { return len(r.store.uids()) == 3 })
	r.stop()
	lists, from := api.snap()
	if lists != 1 || !slices.Equal(from, []string{"list-1", "3", "4"}) {
		t.Errorf("kaldığı yerden sürmeli: %d liste, %v", lists, from)
	}
	// Liste eskiden yeniye yazılır, izlemenin tekrarı atılır.
	if got := r.store.uids(); !slices.Equal(got, []string{"a", "b", "c"}) {
		t.Errorf("satırlar %v", got)
	}
	row := r.store.rows[0]
	if row.Cluster != "c1" || row.AttrKeys[0] != chstore.K8sEventFirstAttr || row.AttrValues[0] == "" {
		t.Errorf("satır %+v", row)
	}
	if !api.closed.Load() {
		t.Error("istemci kapatılmalı")
	}
}

func TestGoneRelists(t *testing.T) {
	api := &fakeAPI{events: []kubeapi.Event{ev("a", "1", time.Minute)}, steps: []watchStep{{err: fmt.Errorf("x: %w", kubeapi.ErrGone)}}}
	r := newRig(t, map[string]*fakeAPI{"t": api}, target("c1", "t"))
	r.start()
	r.eventually("ikinci liste", func() bool { n, _ := api.snap(); return n == 2 })
	r.eventually("dinliyor", func() bool { return r.state("c1").State == StateListening })
	r.stop()
	if got := r.store.uids(); !slices.Equal(got, []string{"a"}) {
		t.Errorf("yeniden liste yinelememeli: %v", got)
	}
}

func TestNoDuplicateHistoryAfterRestart(t *testing.T) {
	old, recent := ev("eski", "1", time.Hour), ev("yeni", "2", time.Minute)
	r := newRig(t, map[string]*fakeAPI{"t": {events: []kubeapi.Event{old, recent}}}, target("c1", "t"))
	r.store.rows = []*chstore.K8sEvent{{Cluster: "c1", EventUID: "tablodaki", Time: time.Now().Add(-2 * time.Minute)}}
	r.start()
	r.eventually("yazım", func() bool { return len(r.store.uids()) == 2 })
	r.stop()
	if got := r.store.uids(); !slices.Equal(got, []string{"tablodaki", "yeni"}) {
		t.Errorf("%v", got)
	}
}

func TestStoreReadFailureDoesNotList(t *testing.T) {
	api := &fakeAPI{}
	r := newRig(t, map[string]*fakeAPI{"t": api}, target("c1", "t"))
	r.store.newErr = errors.New("host-x:9000 timeout")
	r.start()
	r.eventually("hata görünür", func() bool { return r.state("c1").Error == errStoreRead.Error() })
	if n, _ := api.snap(); n != 0 || r.state("c1").State != StateWaiting || r.state("c1").ErrorCode != CodeStore {
		t.Errorf("son kayıt bilinmeden listelenmemeli: %d, %+v", n, r.state("c1"))
	}
}

func TestConfigChangeAndRemoval(t *testing.T) {
	a, b := &fakeAPI{}, &fakeAPI{}
	r := newRig(t, map[string]*fakeAPI{"a": a, "b": b}, target("c1", "a"))
	r.start()
	r.eventually("ilk", func() bool { return r.state("c1").State == StateListening })
	since := r.state("c1").Since
	r.reg.set(target("c1", "b"))
	r.eventually("yeni token", func() bool { n, _ := b.snap(); return n == 1 && a.closed.Load() })
	r.eventually("dinliyor", func() bool { return r.state("c1").State == StateListening })
	if since.IsZero() || !r.state("c1").Since.Equal(since) {
		t.Errorf("kısa kesinti kapsamı sıfırlamamalı: %v → %v", since, r.state("c1").Since)
	}
	r.reg.set()
	r.eventually("kaldırıldı", func() bool { _, ok := local.Load().Cluster("c1"); return !ok && b.closed.Load() })
}

func TestLeadershipAndSwitchStopEverything(t *testing.T) {
	for name, off := range map[string]func(*rig){
		"liderlik": func(r *rig) { r.leader.Store(false) },
		"anahtar":  func(r *rig) { r.on.Store(false) },
	} {
		t.Run(name, func(t *testing.T) {
			api := &fakeAPI{steps: []watchStep{{events: []kubeapi.Event{ev("a", "1", 0)}, hold: time.Hour}}}
			r := newRig(t, map[string]*fakeAPI{"t": api}, target("c1", "t"))
			r.w.t.FlushEvery = time.Hour // yalnız kapanıştaki son yazım
			r.start()
			r.eventually("olay alındı", func() bool { return r.state("c1").Received == 1 })
			off(r)
			r.eventually("durdu", api.closed.Load)
			r.eventually("son yazım", func() bool { return len(r.store.uids()) == 1 })
			n, _ := api.snap()
			time.Sleep(20 * time.Millisecond)
			if m, _ := api.snap(); m != n {
				t.Error("dururken yeniden bağlanmamalı")
			}
			if name == "liderlik" && local.Load() != nil {
				t.Error("lider olmayan pod eski durumunu göstermemeli")
			}
		})
	}
}

func TestNonLeaderNeverDials(t *testing.T) {
	api := &fakeAPI{}
	r := newRig(t, map[string]*fakeAPI{"t": api}, target("c1", "t"))
	r.leader.Store(false)
	r.start()
	time.Sleep(20 * time.Millisecond)
	if n, from := api.snap(); n != 0 || len(from) != 0 {
		t.Error("lider olmayan pod bağlanmamalı")
	}
}

func TestFloodGuard(t *testing.T) {
	var burst []kubeapi.Event
	for i := range 30 {
		burst = append(burst, ev(fmt.Sprint("w", i), "1", 0))
	}
	api := &fakeAPI{events: []kubeapi.Event{ev("l3", "1", time.Minute), ev("l1", "1", 3*time.Minute), ev("l2", "1", 2*time.Minute)},
		steps: []watchStep{{events: burst, hold: time.Hour}}}
	r := newRig(t, map[string]*fakeAPI{"t": api}, target("c1", "t"))
	r.w.t.PerMinute = 2
	r.start()
	// Liste: en yeni 2; izleme: dakikada 2 (dakika dönerse 2 daha).
	r.eventually("sel sayıldı", func() bool { s := r.state("c1"); return s.Received+s.Flooded == 33 })
	r.stop()
	got := r.store.uids()
	if len(got) < 4 || len(got) > 6 || !slices.Equal(got[:2], []string{"l2", "l3"}) {
		t.Errorf("%v", got)
	}
}

func TestBackpressureLosesNothing(t *testing.T) {
	var burst []kubeapi.Event
	for i := range 50 {
		burst = append(burst, ev(fmt.Sprint(i), "1", 0))
	}
	api := &fakeAPI{steps: []watchStep{{events: burst, hold: time.Hour}}}
	r := newRig(t, map[string]*fakeAPI{"t": api}, target("c1", "t"))
	r.w.t.Queue, r.w.t.BatchRows = 5, 5
	r.store.fail = true
	r.start()
	r.eventually("yazım hatası görünür", func() bool { st := local.Load(); return st != nil && st.WriteFailing && st.Queued == 5 })
	time.Sleep(20 * time.Millisecond)
	if n := r.state("c1").Received; n > 11 {
		t.Errorf("kuyruk doluyken izleme beklemeli, %d alındı", n)
	}
	r.store.set(func() { r.store.fail = false })
	r.eventually("hepsi yazıldı", func() bool { return len(r.store.uids()) == 50 })
	r.eventually("düzeldi", func() bool { return !local.Load().WriteFailing })
	for _, n := range r.store.batches {
		if n > 5 {
			t.Errorf("yığın %d satır", n)
		}
	}
}

// Kapanışta ClickHouse hâlâ kapalıysa süreç asılı kalmaz.
func TestStopIsBoundedWhenWritesFail(t *testing.T) {
	api := &fakeAPI{steps: []watchStep{{events: []kubeapi.Event{ev("a", "1", 0)}, hold: time.Hour}}}
	r := newRig(t, map[string]*fakeAPI{"t": api}, target("c1", "t"))
	r.store.fail = true
	r.start()
	r.eventually("yazım hatası", func() bool { st := local.Load(); return st != nil && st.WriteFailing })
	began := time.Now()
	r.stop()
	if d := time.Since(began); d > 2*time.Second || r.w.lost != 1 {
		t.Errorf("%v sürdü, kayıp %d", d, r.w.lost)
	}
}

func TestDeniedAndUnreachableStates(t *testing.T) {
	denied := &fakeAPI{listErr: fmt.Errorf("cluster cluster-c1: %w", kubeapi.ErrForbidden)}
	down := &fakeAPI{listErr: errors.New("cluster cluster-c2: host adı çözülemedi")}
	r := newRig(t, map[string]*fakeAPI{"a": denied, "b": down}, target("c1", "a"), target("c2", "b"))
	r.reg.pending = []thanos.KubePending{{ClusterID: "c3", Name: "cluster-c3", Code: kubeapi.CodeTokenRef, Reason: "token yok"}}
	r.start()
	r.eventually("yeniden deneme", func() bool { n, _ := down.snap(); return n > 3 })
	if n, _ := denied.snap(); n != 1 {
		t.Errorf("yetkisiz cluster sık denenmemeli: %d", n)
	}
	r.eventually("yetki durumu", func() bool {
		return r.state("c1").State == StateNoPermission && r.state("c1").Error == kubeapi.ErrForbidden.Error() && r.state("c1").ErrorCode == StateNoPermission
	})
	if s := r.state("c2"); s.State != StateUnreachable || s.ErrorCode != kubeapi.CodeUnreachable || s.Error != "host adı çözülemedi" {
		t.Errorf("%+v", s)
	}
	if s := r.state("c3"); s.State != StateWaiting || s.ErrorCode != kubeapi.CodeTokenRef || s.Error != "token yok" {
		t.Errorf("%+v", s)
	}
}

func TestOutOfRangeCountedOnce(t *testing.T) {
	api := &fakeAPI{events: []kubeapi.Event{ev("eski", "1", 20*24*time.Hour), ev("ileri", "2", -48*time.Hour), ev("a", "3", 0)},
		steps: []watchStep{{err: kubeapi.ErrGone}}}
	r := newRig(t, map[string]*fakeAPI{"t": api}, target("c1", "t"))
	r.start()
	r.eventually("ikinci liste", func() bool { n, _ := api.snap(); return n == 2 })
	r.eventually("dinliyor", func() bool { return r.state("c1").State == StateListening })
	r.stop()
	if s := r.w.last["c1"]; s.OutOfRange != 2 || !slices.Equal(r.store.uids(), []string{"a"}) {
		t.Errorf("%+v %v", s, r.store.uids())
	}
}

// Yeni lider kapsama başlangıcını devralır; uzun kopuklukta baştan başlar.
func TestSinceInheritedAcrossLeaders(t *testing.T) {
	start := time.Now().Add(-48 * time.Hour).UTC().Truncate(time.Second)
	for _, c := range []struct {
		gap  time.Duration
		kept bool
	}{{5 * time.Minute, true}, {3 * time.Hour, false}} {
		r := newRig(t, map[string]*fakeAPI{"t": {}}, target("c1", "t"))
		shared := cachetest.NewMem()
		r.w.d.Cache = shared
		PublishStatus(context.Background(), shared, &Status{Clusters: []ClusterStatus{{ID: "c1", Since: start, Covered: time.Now().Add(-c.gap), LastContact: time.Now()}}})
		local.Store(nil) // başka pod
		r.start()
		r.eventually("dinliyor", func() bool { return r.state("c1").State == StateListening })
		s := r.state("c1")
		if s.Since.Equal(start) != c.kept || s.LostIn(time.Now().Add(-2*time.Hour), time.Now()) == c.kept {
			t.Errorf("kopukluk %v: %+v", c.gap, s)
		}
		r.stop()
		local.Store(nil)
		if st := LoadStatus(context.Background(), shared); st == nil || st.Clusters[0].State != StateListening {
			t.Errorf("öbür pod durumu Redis'ten görmeli: %+v", st)
		}
	}
}

func TestWaitActive(t *testing.T) {
	r := newRig(t, nil)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if r.w.WaitActive(ctx) {
		t.Error("açık cluster yokken beklemeli")
	}
	r.reg.set(target("c1", "t"))
	if !r.w.WaitActive(context.Background()) {
		t.Error("açılınca başlamalı")
	}
}

func TestBackoffBounds(t *testing.T) {
	for n := range 70 {
		if d := backoff(n, time.Second, 2*time.Minute); d < time.Second || d > 2*time.Minute+time.Nanosecond {
			t.Fatalf("%d: %v", n, d)
		}
	}
}

func TestSeenSetBounded(t *testing.T) {
	var s seenSet
	for i := range 3*seenMax + 5 {
		s.add(kubeapi.Event{UID: fmt.Sprint(i)})
	}
	if len(s.cur)+len(s.old) > 2*seenMax || !s.has(kubeapi.Event{UID: fmt.Sprint(3 * seenMax)}) || s.has(kubeapi.Event{UID: "0"}) {
		t.Error("sınır ya da bellek yanlış")
	}
}

// Gerçek istemci (kubeapi) + HTTP: liste ve akış uçtan uca tabloya iner.
func TestRealClientEndToEnd(t *testing.T) {
	obj := func(uid, rv string) string {
		return fmt.Sprintf(`{"metadata":{"uid":%q,"resourceVersion":%q},"involvedObject":{"kind":"Pod","namespace":"shop","name":"checkout-1"},"type":"Warning","reason":"BackOff","message":"m","count":3,"lastTimestamp":%q}`,
			uid, rv, time.Now().UTC().Format(time.RFC3339))
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.URL.Query().Get("watch") == "" {
			_, _ = fmt.Fprintf(w, `{"kind":"EventList","metadata":{"resourceVersion":"10"},"items":[%s]}`, obj("a", "9"))
			return
		}
		_, _ = fmt.Fprintf(w, "{\"type\":\"ADDED\",\"object\":%s}\n", obj("b", "11"))
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer srv.Close()
	r := newRig(t, nil, thanos.KubeTarget{ClusterID: "c1", Name: "cluster-a", URL: srv.URL, Token: "tok"},
		thanos.KubeTarget{ClusterID: "c2", Name: "cluster-b", URL: srv.URL, Token: "yanlis"})
	r.w.d.Dial = New(Deps{}).d.Dial
	r.start()
	r.eventually("iki satır", func() bool { return len(r.store.uids()) == 2 })
	r.eventually("yetki", func() bool { return r.state("c2").State == StateNoPermission })
	if s := r.state("c1"); s.State != StateListening || s.LastContact.IsZero() {
		t.Errorf("%+v", s)
	}
	r.stop()
	if row := r.store.rows[1]; row.EventUID != "b" || row.Count != 3 || row.Name != "checkout-1" {
		t.Errorf("%+v", row)
	}
}
