package k8sevents

import (
	"context"
	"log"
	"sync/atomic"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// writer — oturumun tek yazıcısı. Hata veren yığın bırakılmaz, yeniden denenir;
// kuyruk dolunca izlemeler bekler (geri basınç). Aynı satırın iki kez yazılması
// zararsızdır: okuyan event_uid'e göre toplar.
type writer struct {
	store Store
	t     Timing
	queue chan queued
	// stopping kapanınca yeniden deneme biter; kalan tek deneme hakkı alır.
	stopping chan struct{}
	done     chan struct{}

	written, lost atomic.Uint64
	// Yazılamayan en eski satırın alındığı an (unix-ns, 0 = yok): failing düzelince
	// sıfırlanır, dropped (dururken bırakılan) sıfırlanmaz.
	failing, dropped atomic.Int64
}

// unwrittenSince — bu andan beri alınan olaylar tabloda olmayabilir; sıfır = sorun yok.
func (w *writer) unwrittenSince() time.Time {
	f, d := w.failing.Load(), w.dropped.Load()
	if f == 0 || (d != 0 && d < f) {
		f = d
	}
	if f == 0 {
		return time.Time{}
	}
	return time.Unix(0, f).UTC()
}

// queued — bir satır ve alındığı an.
type queued struct {
	row *chstore.K8sEvent
	at  time.Time
}

func newWriter(store Store, t Timing) *writer {
	return &writer{store: store, t: t, queue: make(chan queued, t.Queue),
		stopping: make(chan struct{}), done: make(chan struct{})}
}

func (w *writer) run(ctx context.Context) {
	defer close(w.done)
	batch := make([]*chstore.K8sEvent, 0, w.t.BatchRows)
	var oldest time.Time
	tick := time.NewTicker(w.t.FlushEvery)
	defer tick.Stop()
	flush := func() {
		if len(batch) > 0 {
			w.write(ctx, batch, oldest)
			batch = make([]*chstore.K8sEvent, 0, w.t.BatchRows)
		}
	}
	for {
		select {
		case ev, ok := <-w.queue:
			if !ok {
				flush()
				if n := w.lost.Load(); n > 0 {
					log.Printf("[k8s-events] dururken %d olay yazılamadı; yeniden başlayınca son %s yeniden okunur", n, historyOverlap)
				}
				return
			}
			if len(batch) == 0 {
				oldest = ev.at
			}
			if batch = append(batch, ev.row); len(batch) >= w.t.BatchRows {
				flush()
			}
		case <-tick.C:
			flush()
		}
	}
}

func (w *writer) write(ctx context.Context, batch []*chstore.K8sEvent, oldest time.Time) {
	for fails := 0; ; fails++ {
		ictx, cancel := context.WithTimeout(ctx, w.t.InsertTimeout)
		err := w.store.InsertK8sEvents(ictx, batch)
		cancel()
		if err == nil {
			w.written.Add(uint64(len(batch)))
			if w.failing.Swap(0) != 0 {
				log.Printf("[k8s-events] ClickHouse yazımı düzeldi")
			}
			return
		}
		select {
		case <-w.stopping:
			w.dropped.CompareAndSwap(0, oldest.UnixNano())
			w.lost.Add(uint64(len(batch)))
			return
		default:
		}
		if w.failing.CompareAndSwap(0, oldest.UnixNano()) {
			log.Printf("[k8s-events] ClickHouse'a yazılamadı, yeniden denenecek: %v", err)
		}
		select {
		case <-w.stopping: // son bir deneme daha
		case <-time.After(backoff(fails, w.t.RetryMin, w.t.RetryMax)):
		}
	}
}

// stop — üreticiler durduktan SONRA çağrılır; en çok FinalFlush sürer.
func (w *writer) stop(cancel context.CancelFunc) {
	close(w.queue)
	t := time.AfterFunc(w.t.FinalFlush, cancel)
	<-w.done
	t.Stop()
	cancel()
}
