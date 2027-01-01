package k8sevents

import (
	"context"
	"errors"
	"log"
	"math/rand/v2"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/kubeapi"
	"github.com/cilcenk/coremetry/internal/thanos"
)

const (
	// historyOverlap — listede, tablodaki en yeni kayıttan bu kadar geriye gidilir.
	historyOverlap = 5 * time.Minute
	// maxFuture — zamanı bundan ileride olan olay yazılmaz (bozuk saat).
	maxFuture = 24 * time.Hour
	// coverageGap — Kubernetes olayları varsayılan 1 saat tutar: bundan uzun
	// kopukluğu yeni liste kapatamaz, Since baştan başlar.
	coverageGap = time.Hour
	// maxStall — tek izlemede kuyruk beklemesi bunu aşarsa okunan satırlar tampondan
	// gelir: yer imi "şu an"ı göstermez, kapsamı ilerletmez.
	maxStall = 30 * time.Second
)

var errStoreRead = errors.New("ClickHouse'taki son kayıt okunamadı, yeniden denenecek")

// clusterWatch — tek cluster'ın LIST + WATCH döngüsü. st dışındaki alanlara
// yalnız kendi goroutine'i dokunur.
type clusterWatch struct {
	target thanos.KubeTarget
	d      Deps
	t      Timing
	queue  chan<- queued
	slots  chan struct{} // aynı anda listelenen cluster sayısı (bellek)
	cancel context.CancelFunc
	done   chan struct{}

	seen   seenSet
	minute time.Time
	inMin  int
	rv     string        // izlemenin süreceği sürüm; boş = önce liste
	opened bool          // bu izleme denemesi kabul edildi
	stall  time.Duration // bu izlemede kuyruğu beklemekle geçen süre

	mu          sync.Mutex
	st          ClusterStatus
	floodLogged uint64
	floodAt     time.Time
}

func (c *clusterWatch) status() ClusterStatus {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.st
}

func (c *clusterWatch) update(f func(*ClusterStatus)) {
	c.mu.Lock()
	f(&c.st)
	c.mu.Unlock()
}

func (c *clusterWatch) fail(state string, err error) {
	msg := strings.TrimPrefix(err.Error(), "cluster "+c.target.Name+": ")
	code, status := kubeapi.CodeOf(err)
	switch {
	case errors.Is(err, errStoreRead):
		code = CodeStore
	case code == "":
		code = state
	}
	c.mu.Lock()
	changed := c.st.State != state || c.st.Error != msg
	c.st.State, c.st.Error, c.st.ErrorCode, c.st.HTTPStatus = state, msg, code, status
	c.mu.Unlock()
	if changed {
		log.Printf("[k8s-events] %s: %s", c.target.Name, msg)
	}
}

// alive — sunucu izlemeyi kabul etti ya da bir satır gönderdi; current: yer imi.
func (c *clusterWatch) alive(current bool) {
	c.opened = true
	now := time.Now().UTC()
	c.mu.Lock()
	changed := c.st.State != StateListening
	c.st.State, c.st.Error, c.st.ErrorCode, c.st.HTTPStatus, c.st.LastContact = StateListening, "", "", 0, now
	c.mu.Unlock()
	if current && c.stall <= maxStall {
		c.cover(now)
	}
	if changed {
		log.Printf("[k8s-events] %s: olaylar dinleniyor", c.target.Name)
	}
}

// closedCleanly — süresi dolup hatasız kapanan izleme, hiç olay gelmese de kapandığı
// ana kadar eksiksizdir (sessiz cluster'da yer imi gelmeyebilir). Kapanışı geç fark
// etmiş olabiliriz: kuyrukta beklenen süre düşülür, sunucudan istenen süre aşılmaz.
func (c *clusterWatch) closedCleanly(began, ended time.Time) {
	if c.stall <= maxStall {
		c.cover(earlier(began.Add(kubeapi.WatchFor), ended.Add(-c.stall)))
	}
}

// cover — t anına kadarki olaylar eksiksiz alındı.
func (c *clusterWatch) cover(t time.Time) {
	c.update(func(s *ClusterStatus) {
		if t.After(s.Covered) {
			s.Covered = t.UTC()
		}
	})
}

// earlier — SAF. Olayın zamanı düğüm saatinden gelir, ileride olabilir; kopukluktan
// sonra tekrar oynatılan olay ise eskidir: ikisinin erkeni güvenlidir.
func earlier(a, b time.Time) time.Time {
	if b.Before(a) {
		return b
	}
	return a
}

func (c *clusterWatch) run(ctx context.Context) {
	defer close(c.done)
	api, err := c.d.Dial(c.target)
	if err != nil {
		c.fail(StateUnreachable, err) // ayar hatası: kayıt değişince yeniden kurulur
		<-ctx.Done()
		return
	}
	defer api.Close()
	for fails := 0; ctx.Err() == nil; {
		var (
			err     error
			healthy bool
		)
		if c.rv == "" {
			c.rv, err = c.list(ctx, api)
		}
		if err == nil {
			began := time.Now()
			c.opened, c.stall = false, 0
			c.rv, err = api.WatchEvents(ctx, c.rv, c.alive, func(ev kubeapi.Event) error { return c.accept(ctx, ev) })
			healthy = c.opened && time.Since(began) >= c.t.Healthy
			if healthy && err == nil {
				c.closedCleanly(began, time.Now())
			}
		}
		if ctx.Err() != nil {
			return
		}
		if healthy {
			fails = 0
		}
		denied := errors.Is(err, kubeapi.ErrUnauthorized) || errors.Is(err, kubeapi.ErrForbidden)
		wait := backoff(fails, c.t.RetryMin, c.t.RetryMax)
		switch {
		case errors.Is(err, kubeapi.ErrGone):
			c.rv = ""
			if fails == 0 {
				wait = 0
			} else {
				c.fail(StateUnreachable, err) // liste de izleme de tutmuyor
			}
		case denied:
			c.fail(StateNoPermission, err)
			wait = c.t.DeniedRetry + rand.N(c.t.DeniedRetry/10+1)
		case healthy:
			// Çalışmış izleme bitti (sunucu süresi, ölü ya da kesilen bağlantı):
			// kaldığı yerden sürer; gerçek arıza bir sonraki denemede görünür.
			continue
		case errors.Is(err, errStoreRead):
			c.fail(StateWaiting, err)
		case err != nil:
			c.fail(StateUnreachable, err)
		}
		fails++
		if !sleep(ctx, wait) {
			return
		}
	}
}

// list — mevcut olayları yazar, izlemenin başlayacağı sürümü döner. Önce bellekte
// toplanır, ESKİDEN YENİYE kuyruğa verilir: yarıda kalırsa tablodaki en yeni kayıt
// yine "buraya kadar tamam" demektir ve bir sonraki liste oradan sürer.
func (c *clusterWatch) list(ctx context.Context, api API) (string, error) {
	covered := c.status().Covered
	gapped := time.Since(covered) > coverageGap
	if gapped { // eski Since artık doğru değil; liste bitene dek söylenmez
		c.update(func(s *ClusterStatus) {
			s.Since = time.Time{}
			if s.State == StateListening {
				s.State = StateWaiting
			}
		})
	}
	select {
	case c.slots <- struct{}{}:
		defer func() { <-c.slots }()
	case <-ctx.Done():
		return "", ctx.Err()
	}
	began := time.Now()
	newest, err := c.d.Store.K8sEventsNewest(ctx, c.target.ClusterID, began.Add(-c.d.Settings().Retention), began)
	if err != nil {
		if ctx.Err() == nil {
			log.Printf("[k8s-events] %s: %v", c.target.Name, err)
		}
		return "", errStoreRead
	}
	var cutoff time.Time
	if !newest.IsZero() {
		// En yeni kaydın zamanı düğüm saatindendir; saati ileri bir düğüm sınırı
		// okunmamış olayların önüne taşımasın: bizim saatimizle ölçülen kapsam tavandır.
		if !covered.IsZero() {
			newest = earlier(newest, covered)
		}
		cutoff = newest.Add(-historyOverlap)
	}
	var (
		kept    []kubeapi.Event
		dropped uint64
		losses  = c.status().Losses
		keep    = began.Add(-c.d.Settings().Retention)
	)
	// Sınırı aşan listenin EN YENİLERİ kalır. newest'ten eskiler tabloda zaten var
	// (yalnız örtüşme payı için yeniden okunur): atılınca kayıp sayılmaz.
	trim := func() {
		slices.SortStableFunc(kept, func(a, b kubeapi.Event) int { return a.Last.Compare(b.Last) })
		if over := len(kept) - c.t.PerMinute; over > 0 {
			for _, ev := range kept[:over] {
				if !ev.Last.After(newest) {
					continue
				}
				dropped++
				losses = addLoss(losses, ev.Last, ev.Last, keep)
			}
			kept = slices.Delete(kept, 0, over)
		}
	}
	rv, err := api.ListEvents(ctx, func(page []kubeapi.Event) error {
		c.update(func(s *ClusterStatus) { s.LastContact = time.Now().UTC() })
		for _, ev := range page {
			stampMissing(&ev)
			if !ev.Last.After(cutoff) || c.seen.has(ev) || !c.inRange(ev) {
				continue
			}
			kept = append(kept, ev)
		}
		if len(kept) > 2*c.t.PerMinute {
			trim()
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	trim()
	c.update(func(s *ClusterStatus) { s.Flooded, s.Losses = s.Flooded+dropped, losses })
	for _, ev := range kept {
		if err := c.enqueue(ctx, ev); err != nil {
			return "", err
		}
	}
	c.update(func(s *ClusterStatus) {
		if s.Since.IsZero() {
			s.Since = began.UTC()
		}
		if gapped && !covered.IsZero() {
			s.Losses = addLoss(s.Losses, covered, began, keep)
		}
	})
	c.cover(began)
	return rv, nil
}

// accept — izlemeden gelen tek olay. Hata yalnız durdurulunca döner.
func (c *clusterWatch) accept(ctx context.Context, ev kubeapi.Event) error {
	stampMissing(&ev)
	if c.seen.has(ev) || !c.inRange(ev) {
		return nil
	}
	received := time.Now()
	if m := received.Truncate(time.Minute); !m.Equal(c.minute) {
		c.minute, c.inMin = m, 0
	}
	if c.inMin >= c.t.PerMinute {
		keep := received.Add(-c.d.Settings().Retention)
		c.update(func(s *ClusterStatus) { s.Flooded, s.Losses = s.Flooded+1, addLoss(s.Losses, ev.Last, ev.Last, keep) })
	} else {
		c.inMin++
		if err := c.enqueue(ctx, ev); err != nil {
			return err
		}
		c.stall += time.Since(received)
	}
	c.cover(earlier(received, ev.Last))
	return nil
}

// enqueue — kuyruk doluysa bekler: düşürmek yerine izleme yavaşlar.
func (c *clusterWatch) enqueue(ctx context.Context, ev kubeapi.Event) error {
	select {
	case c.queue <- queued{toRow(c.target.ClusterID, ev), time.Now()}:
	case <-ctx.Done():
		return ctx.Err()
	}
	c.seen.add(ev)
	c.update(func(s *ClusterStatus) { s.Received++ })
	return nil
}

func (c *clusterWatch) inRange(ev kubeapi.Event) bool {
	now := time.Now()
	if ev.Last.After(now.Add(-c.d.Settings().Retention)) && ev.Last.Before(now.Add(maxFuture)) {
		return true
	}
	c.seen.add(ev) // yeniden listelenince ikinci kez sayılmasın
	c.update(func(s *ClusterStatus) { s.OutOfRange++ })
	return false
}

// logFlood — sınır aşımı dakikada en çok bir satır.
func (c *clusterWatch) logFlood(now time.Time) {
	c.mu.Lock()
	n := c.st.Flooded - c.floodLogged
	if n == 0 || now.Sub(c.floodAt) < time.Minute {
		c.mu.Unlock()
		return
	}
	c.floodLogged, c.floodAt = c.st.Flooded, now
	c.mu.Unlock()
	log.Printf("[k8s-events] %s: %d olay yazılmadı, dakikada %d olay sınırı aşıldı", c.target.Name, n, c.t.PerMinute)
}

// stampMissing — hiç zamanı olmayan olay görüldüğü anı alır.
func stampMissing(ev *kubeapi.Event) {
	if ev.Last.IsZero() {
		ev.Last = time.Now().UTC()
	}
}

func toRow(clusterID string, ev kubeapi.Event) *chstore.K8sEvent {
	row := &chstore.K8sEvent{
		Cluster: clusterID, Namespace: ev.Namespace, Kind: ev.Kind, Name: ev.Name, Time: ev.Last,
		Type: ev.Type, Reason: ev.Reason, Message: ev.Message, Count: ev.Count,
		EventUID: ev.UID, ObjectUID: ev.ObjectUID, Node: ev.Node, Component: ev.Component,
		AttrKeys: []string{}, AttrValues: []string{}, ResKeys: []string{}, ResValues: []string{},
	}
	if !ev.First.IsZero() {
		row.AttrKeys = []string{chstore.K8sEventFirstAttr}
		row.AttrValues = []string{ev.First.UTC().Format(time.RFC3339Nano)}
	}
	return row
}

// seenSet — (uid, resourceVersion) belleği; iki kuşak, en çok 2 × seenMax kayıt.
type seenSet struct{ cur, old map[string]struct{} }

const seenMax = 20000

func seenKey(ev kubeapi.Event) string { return ev.UID + "/" + ev.ResourceVersion }

func (s *seenSet) has(ev kubeapi.Event) bool {
	k := seenKey(ev)
	if _, ok := s.cur[k]; ok {
		return true
	}
	_, ok := s.old[k]
	return ok
}

func (s *seenSet) add(ev kubeapi.Event) {
	if s.cur == nil || len(s.cur) >= seenMax {
		s.old, s.cur = s.cur, make(map[string]struct{})
	}
	s.cur[seenKey(ev)] = struct{}{}
}

// backoff — lo × 2^n, en çok hi; yarısı rastgele, lo'nun altına inmez.
func backoff(n int, lo, hi time.Duration) time.Duration {
	d := hi
	if n < 20 {
		d = min(lo<<n, hi)
	}
	return max(lo, d/2+rand.N(d/2+1))
}

// sleep — ctx biterse false.
func sleep(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}
