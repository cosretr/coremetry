package k8sevents

// Kapsama (Since / Covered / Losses): "kesintisiz dinleniyor" sözü yalnız olayların
// gerçekten eksiksiz alındığı andan ölçülür.

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/cache/cachetest"
	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/kubeapi"
	"github.com/cilcenk/coremetry/internal/thanos"
)

// watchOn — gerçek istemciyle tek cluster döngüsü, verilen başlangıç durumuyla.
func watchOn(t *testing.T, h http.HandlerFunc, st ClusterStatus, rv string) (*clusterWatch, *fakeStore, chan queued) {
	t.Helper()
	srv := httptest.NewServer(h)
	r := newRig(t, nil)
	r.w.d.Dial = New(Deps{}).d.Dial
	q := make(chan queued, 100)
	ctx, cancel := context.WithCancel(context.Background())
	c := &clusterWatch{target: thanos.KubeTarget{ClusterID: "c1", Name: "cluster-a", URL: srv.URL, Token: "tok"},
		d: r.w.d, t: r.w.t, queue: q, slots: make(chan struct{}, 1), cancel: cancel, done: make(chan struct{}), st: st, rv: rv}
	t.Cleanup(func() { cancel(); <-c.done; srv.Close() })
	go c.run(ctx)
	return c, r.store, q
}

func waitFor(t *testing.T, what string, f func() bool) { (&rig{t: t}).eventually(what, f) }

func hang(w http.ResponseWriter, r *http.Request) {
	w.(http.Flusher).Flush()
	<-r.Context().Done()
}

// Üç saat ulaşılamayan sunucu izlemeye 200 deyip ardından 410 satırı gönderir:
// 200 kapsama sayılmaz, Since ileri gider.
func TestGoneAfterOutageMovesSince(t *testing.T) {
	now := time.Now()
	c, _, _ := watchOn(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Query().Get("watch") == "":
			fmt.Fprint(w, `{"kind":"EventList","metadata":{"resourceVersion":"90"},"items":[]}`)
		case r.URL.Query().Get("resourceVersion") == "5":
			fmt.Fprintln(w, `{"type":"ERROR","object":{"kind":"Status","code":410}}`)
		default:
			hang(w, r)
		}
	}, ClusterStatus{ID: "c1", State: StateUnreachable, Since: now.Add(-4 * time.Hour), Covered: now.Add(-3 * time.Hour), LastContact: now.Add(-3 * time.Hour)}, "5")
	waitFor(t, "yeniden dinliyor", func() bool { s := c.status(); return s.State == StateListening && !s.Covered.Before(now) })
	s := c.status()
	if s.Since.Before(now) || !s.LostIn(now.Add(-2*time.Hour), now) || s.LostIn(now.Add(-5*time.Hour), now.Add(-4*time.Hour)) {
		t.Errorf("%+v", s)
	}
}

// Yeni lider: ilk sayfa gelir, ikincisi 500 döner, yeniden deneme başarır.
func TestHalfListAfterLeaderChangeMovesSince(t *testing.T) {
	now, failed := time.Now(), false
	c, _, _ := watchOn(t, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		switch {
		case q.Get("watch") != "":
			hang(w, r)
		case q.Get("continue") == "":
			fmt.Fprintf(w, `{"kind":"EventList","metadata":{"resourceVersion":"90","continue":"x"},"items":[{"metadata":{"uid":"a","resourceVersion":"1"},"lastTimestamp":%q}]}`, now.UTC().Format(time.RFC3339))
		case !failed:
			failed = true
			w.WriteHeader(http.StatusInternalServerError)
		default:
			fmt.Fprint(w, `{"kind":"EventList","metadata":{"resourceVersion":"90"},"items":[]}`)
		}
	}, ClusterStatus{ID: "c1", State: StateWaiting, Since: now.Add(-4 * time.Hour), Covered: now.Add(-3 * time.Hour)}, "")
	waitFor(t, "dinliyor", func() bool { return c.status().State == StateListening })
	if s := c.status(); s.Since.Before(now) || len(s.Losses) != 1 {
		t.Errorf("%+v", s)
	}
}

// Sessiz cluster: izlemeler olaysız ve yer imsiz, temiz kapanır; ardından 410 gelir.
// Dinleme hiç durmadı: Since oynamaz, kayıp yazılmaz.
func TestQuietCleanWatchesKeepCoverage(t *testing.T) {
	now := time.Now()
	since := now.Add(-5 * time.Hour).UTC()
	var gone atomic.Bool
	c, _, _ := watchOn(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Query().Get("watch") == "":
			fmt.Fprint(w, `{"kind":"EventList","metadata":{"resourceVersion":"90"},"items":[]}`)
		case r.URL.Query().Get("resourceVersion") == "90":
			hang(w, r)
		case time.Since(now) > 500*time.Millisecond: // eski kapsam artık bir saatten eski
			gone.Store(true)
			fmt.Fprintln(w, `{"type":"ERROR","object":{"kind":"Status","code":410}}`)
		default:
			w.(http.Flusher).Flush()
			time.Sleep(50 * time.Millisecond)
		}
	}, ClusterStatus{ID: "c1", State: StateListening, Since: since, Covered: now.Add(300*time.Millisecond - coverageGap)}, "5")
	waitFor(t, "410 sonrası dinliyor", func() bool {
		s := c.status()
		return gone.Load() && s.State == StateListening && time.Since(s.Covered) < time.Minute && s.Covered.After(now.Add(500*time.Millisecond))
	})
	if s := c.status(); !s.Since.Equal(since) || len(s.Losses) != 0 {
		t.Errorf("%+v", s)
	}
}

// Temiz kapanış gerçek bir duraksamayı gizlemez: kuyruk beklemesi düşülür, donmuş
// süreç sunucudan istenen izleme süresinden fazlasını kapsamaz.
func TestCleanCloseDoesNotHideStall(t *testing.T) {
	began := time.Now().Add(-3 * time.Hour)
	for _, x := range []struct {
		name               string
		stall, ended, want time.Duration // began'dan itibaren
	}{
		{"normal", 0, time.Minute, time.Minute},
		{"kısa bekleme", 10 * time.Second, time.Minute, 50 * time.Second},
		{"uzun bekleme", maxStall + time.Second, 2 * time.Minute, 0},
		{"donmuş süreç", 0, 3 * time.Hour, kubeapi.WatchFor},
	} {
		c := &clusterWatch{stall: x.stall, st: ClusterStatus{Covered: began.UTC()}}
		c.closedCleanly(began, began.Add(x.ended))
		if got := c.status().Covered.Sub(began); got != x.want {
			t.Errorf("%s: %v, istenen %v", x.name, got, x.want)
		}
	}
}

// Yarıda kesilen ya da hemen kapanan izleme kapsamı ilerletmez.
func TestBrokenOrShortWatchDoesNotCover(t *testing.T) {
	for name, step := range map[string]watchStep{
		"kesildi": {hold: 30 * time.Millisecond, err: errors.New("sunucu bağlantıyı yarıda kesti")},
		"kısa":    {hold: time.Millisecond},
	} {
		api := &fakeAPI{steps: []watchStep{step}}
		r := newRig(t, map[string]*fakeAPI{"t": api})
		if name == "kısa" {
			r.w.t.Healthy = time.Minute
		}
		r.w.d.Dial = func(thanos.KubeTarget) (API, error) { return api, nil }
		old := time.Now().Add(-10 * time.Minute).UTC()
		ctx, cancel := context.WithCancel(context.Background())
		c := &clusterWatch{target: target("c1", "t"), d: r.w.d, t: r.w.t, queue: make(chan queued, 1), slots: make(chan struct{}, 1),
			done: make(chan struct{}), st: ClusterStatus{Covered: old}, rv: "5"}
		go c.run(ctx)
		waitFor(t, "ikinci izleme", func() bool { _, from := api.snap(); return len(from) == 2 })
		cancel()
		<-c.done
		if got := c.status().Covered; !got.Equal(old) {
			t.Errorf("%s: %v", name, got)
		}
	}
}

// Kuyruk uzun süre dolu kalırsa tampondaki yer imi "şu an"ı göstermez; olayın kendisi
// de alındığı andan ileri götürmez.
func TestBlockedWriteDoesNotAdvanceCoverage(t *testing.T) {
	old := time.Now().Add(-2 * time.Hour).UTC()
	c := &clusterWatch{d: Deps{Settings: func() chstore.K8sEventsState { return chstore.K8sEventsState{Retention: 24 * time.Hour} }},
		t: defaultTiming(), queue: make(chan queued, 9), st: ClusterStatus{State: StateListening, Covered: old}}
	c.stall = maxStall + time.Second
	c.alive(true)
	if got := c.status(); !got.Covered.Equal(old) || got.LastContact.IsZero() {
		t.Errorf("beklemiş izlemenin yer imi: %+v", got)
	}
	replayed := old.Add(time.Minute)
	if err := c.accept(context.Background(), kubeapi.Event{UID: "a", Last: replayed}); err != nil || !c.status().Covered.Equal(replayed) {
		t.Errorf("tekrar oynatılan olay kendi zamanına kadar kapsar: %v %v", c.status().Covered, err)
	}
	before := time.Now()
	_ = c.accept(context.Background(), kubeapi.Event{UID: "b", Last: before.Add(time.Hour)})
	if got := c.status().Covered; got.After(time.Now()) || got.Before(before) {
		t.Errorf("saati ileri düğüm: %v", got)
	}
	c.stall = 0
	before = time.Now()
	c.alive(true)
	if c.status().Covered.Before(before) {
		t.Error("yer imi kapsamı ilerletmeli")
	}
}

// ClickHouse yazılamazken bellekteki satırlar kapsanmış sayılmaz; kayıt duruncaya dek
// ve durduktan sonra da.
func TestUnwrittenRowsCapCoverage(t *testing.T) {
	api := &fakeAPI{steps: []watchStep{{events: []kubeapi.Event{ev("a", "1", 0)}, hold: time.Hour}}}
	r := newRig(t, map[string]*fakeAPI{"t": api}, target("c1", "t"))
	r.store.fail = true
	r.start()
	r.eventually("yazım hatası", func() bool { st := local.Load(); return st != nil && st.WriteFailing })
	r.eventually("sınırlı kapsam", func() bool { return !r.state("c1").Covered.IsZero() })
	capped := r.state("c1").Covered
	r.stop()
	// capped olay işlenirken okunmuş olabilir: kapsam alındığı ana dek mikrosaniyeler
	// ilerler. Sınırın kendisi aşağıda birebir ölçülür.
	if got := r.w.last["c1"].Covered; r.w.lost != 1 || got.After(capped.Add(time.Second)) || got.IsZero() {
		t.Errorf("kayıp %d, kapsam %v, yazılamayan %v", r.w.lost, got, capped)
	}
	w := newWriter(nil, defaultTiming())
	w.failing.Store(20)
	w.dropped.Store(10)
	if got := (&session{writer: w}).written(ClusterStatus{Covered: time.Unix(5, 0)}).Covered; got.UnixNano() != 10 {
		t.Errorf("en eski yazılamayan satır: %v", got)
	}
}

// Saati 20 dakika ileri bir düğümün kaydı, okunmamış olayları sınırın altında bırakmaz.
func TestFastNodeClockDoesNotHideEvents(t *testing.T) {
	now := time.Now()
	r := newRig(t, map[string]*fakeAPI{"t": {events: []kubeapi.Event{ev("saglam", "2", 15*time.Minute), ev("eski", "1", 40*time.Minute)}}}, target("c1", "t"))
	r.store.rows = []*chstore.K8sEvent{{Cluster: "c1", EventUID: "ileri", Time: now.Add(-time.Second)}} // 20 dk önce yazıldı
	r.w.d.Cache = cachetest.NewMem()
	PublishStatus(context.Background(), r.w.d.Cache, &Status{Clusters: []ClusterStatus{{ID: "c1", Since: now.Add(-9 * time.Hour), Covered: now.Add(-20 * time.Minute)}}})
	r.start()
	r.eventually("yazım", func() bool { return len(r.store.uids()) == 2 })
	r.stop()
	if got := r.store.uids(); !slices.Equal(got, []string{"ileri", "saglam"}) {
		t.Errorf("%v", got)
	}
}

// Sel yüzünden yazılmayanın aralığı yayınlanır ve lider değişince kaybolmaz.
func TestDropsSurviveLeaderChange(t *testing.T) {
	shared := cachetest.NewMem()
	api := &fakeAPI{events: []kubeapi.Event{ev("l1", "1", 30*time.Minute), ev("l2", "1", 10*time.Minute), ev("l3", "1", 9*time.Minute)},
		steps: []watchStep{{events: []kubeapi.Event{ev("w1", "1", 0), ev("w2", "1", 0), ev("w3", "1", 0), ev("w4", "1", 0), ev("w5", "1", 0)}, hold: time.Hour}}}
	r := newRig(t, map[string]*fakeAPI{"t": api}, target("c1", "t"))
	r.w.d.Cache, r.w.t.PerMinute = shared, 2
	r.start()
	r.eventually("sel", func() bool { s := r.state("c1"); return s.Received+s.Flooded == 8 })
	r.stop()
	local.Store(nil)

	next := newRig(t, map[string]*fakeAPI{"t": {}}, target("c1", "t"))
	next.w.d.Cache = shared
	next.start()
	next.eventually("yeni lider dinliyor", func() bool { return next.state("c1").State == StateListening })
	s, now := next.state("c1"), time.Now()
	if !s.LostIn(now.Add(-31*time.Minute), now.Add(-29*time.Minute)) || !s.LostIn(now.Add(-time.Minute), now) || s.LostIn(now.Add(-25*time.Minute), now.Add(-15*time.Minute)) {
		t.Errorf("%+v", s.Losses)
	}
}

func TestLossesBounded(t *testing.T) {
	base := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	at := func(m int) time.Time { return base.Add(time.Duration(m) * time.Minute) }
	var ls []Loss
	for i := range 3 * maxLosses {
		prev := slices.Clone(ls)
		next := addLoss(ls, at(10*i), at(10*i), base)
		if !slices.Equal(prev, ls) {
			t.Fatal("yayınlanmış dilim değişmemeli")
		}
		ls = next
	}
	c := ClusterStatus{Losses: ls}
	for i := range 3 * maxLosses {
		if !c.LostIn(at(10*i), at(10*i+1)) {
			t.Fatalf("%d. kayıp unutuldu", i)
		}
	}
	if len(ls) != maxLosses {
		t.Errorf("%d aralık", len(ls))
	}
	if got := addLoss([]Loss{{at(0), at(1)}}, at(1), at(1), base); len(got) != 1 || !got[0].To.Equal(at(2)) {
		t.Errorf("bitişik dakikalar birleşmeli: %v", got)
	}
	if got := addLoss([]Loss{{at(0), at(1)}}, at(90), at(90), at(60)); len(got) != 1 {
		t.Errorf("saklama dışı aralık düşmeli: %v", got)
	}
}

// Sunucu sürekli hata yanıtı veriyorsa neden "ulaşılamıyor" değil, hatanın kendisidir.
func TestStatusCarriesErrorCode(t *testing.T) {
	c, _, _ := watchOn(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusServiceUnavailable) }, ClusterStatus{State: StateWaiting}, "")
	waitFor(t, "hata", func() bool { return c.status().State == StateUnreachable })
	if s := c.status(); s.ErrorCode != kubeapi.CodeAPIError || s.HTTPStatus != 503 || strings.Contains(s.Error, "cluster-a") {
		t.Errorf("%+v", s)
	}
}

// Yeniden listelemede sınırı aşan ama tabloda zaten olan olay kayıp sayılmaz;
// tablodakinden yeni olup yazılmayan sayılır.
func TestRelistTrimCountsOnlyUnwritten(t *testing.T) {
	for _, c := range []struct {
		name   string
		newest time.Duration
		want   uint64
	}{{"hepsi tabloda", 0, 0}, {"biri tabloda yok", 150 * time.Second, 1}} {
		t.Run(c.name, func(t *testing.T) {
			r := newRig(t, map[string]*fakeAPI{"t": {events: []kubeapi.Event{
				ev("a", "1", 4*time.Minute), ev("b", "1", 3*time.Minute), ev("c", "1", 2*time.Minute), ev("d", "1", time.Minute), ev("e", "1", 30*time.Second)}}}, target("c1", "t"))
			r.w.t.PerMinute = 2
			r.store.rows = []*chstore.K8sEvent{{Cluster: "c1", EventUID: "tablodaki", Time: time.Now().Add(-c.newest)}}
			r.start()
			r.eventually("dinliyor", func() bool { return r.state("c1").State == StateListening })
			if s := r.state("c1"); s.Flooded != c.want || (len(s.Losses) > 0) != (c.want > 0) {
				t.Errorf("yazılmayan %d, kayıp %+v", s.Flooded, s.Losses)
			}
		})
	}
}
