package opampsrv

import (
	"context"
	"log"
	"sync"
	"sync/atomic"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// writer — pod başına tek CH yazıcısı: satırlar UID başına birleşir (son
// durum kazanır), olaylar ve gövdeler sırayla birikir; FlushEvery'de bir
// toplu INSERT. Hata olunca tampon korunur (tavanla) ve sonraki tikte
// yeniden denenir.
type writer struct {
	store Store
	every time.Duration

	mu     sync.Mutex
	rows   map[string]chstore.OpampAgentRow
	events []chstore.OpampAgentEvent
	blobs  []chstore.OpampConfigBlob
	seen   map[string]struct{} // bu pod'un yazdığı blob hash'leri

	kick    chan struct{}
	flushMu sync.Mutex

	rowsWritten, eventsWritten, errors atomic.Int64
}

const (
	maxPendingRows   = 50_000
	maxPendingEvents = 100_000
	maxSeenBlobs     = 10_000
	flushRowsAt      = 5_000
)

func newWriter(st Store, every time.Duration) *writer {
	return &writer{store: st, every: every, rows: map[string]chstore.OpampAgentRow{},
		seen: map[string]struct{}{}, kick: make(chan struct{}, 1)}
}

// row — tam satır kuyruğa (version = kuyruğa giriş anı: sonra giren kazanır).
func (w *writer) row(r chstore.OpampAgentRow) {
	r.Version = uint64(time.Now().UnixNano())
	w.mu.Lock()
	w.rows[r.InstanceUID] = r
	n := len(w.rows)
	w.mu.Unlock()
	if n >= flushRowsAt {
		w.poke()
	}
}

func (w *writer) event(e chstore.OpampAgentEvent) {
	w.mu.Lock()
	if len(w.events) < maxPendingEvents {
		w.events = append(w.events, e)
	}
	w.mu.Unlock()
}

func (w *writer) blob(b chstore.OpampConfigBlob) {
	w.mu.Lock()
	w.blobs = append(w.blobs, b)
	w.mu.Unlock()
}

// blobOnce — hash bu pod'da ilk kez mi görülüyor (true → yazılmalı).
func (w *writer) blobOnce(hash string) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	if _, ok := w.seen[hash]; ok {
		return false
	}
	if len(w.seen) >= maxSeenBlobs {
		w.seen = map[string]struct{}{}
	}
	w.seen[hash] = struct{}{}
	return true
}

func (w *writer) poke() {
	select {
	case w.kick <- struct{}{}:
	default:
	}
}

func (w *writer) run(ctx context.Context) {
	t := time.NewTicker(w.every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-w.kick:
		}
		w.flush(ctx)
	}
}

// close — son boşaltma (run döngüsü hâlâ koşuyor olabilir; flushMu sıralar).
func (w *writer) close(ctx context.Context) {
	fctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	w.flush(fctx)
}

func (w *writer) flush(ctx context.Context) {
	w.flushMu.Lock()
	defer w.flushMu.Unlock()
	w.mu.Lock()
	if len(w.rows) == 0 && len(w.events) == 0 && len(w.blobs) == 0 {
		w.mu.Unlock()
		return
	}
	rows := make([]chstore.OpampAgentRow, 0, len(w.rows))
	for _, r := range w.rows {
		rows = append(rows, r)
	}
	events, blobs := w.events, w.blobs
	w.rows, w.events, w.blobs = map[string]chstore.OpampAgentRow{}, nil, nil
	w.mu.Unlock()

	if err := w.store.InsertOpampBlobs(ctx, blobs); err != nil {
		w.fail("blobs", err)
		w.mu.Lock()
		for _, b := range blobs {
			delete(w.seen, b.Hash) // sonraki raporda yeniden yazılır
		}
		w.mu.Unlock()
	}
	if err := w.store.InsertOpampAgents(ctx, rows); err != nil {
		w.fail("agents", err)
		w.mu.Lock()
		for _, r := range rows {
			if _, newer := w.rows[r.InstanceUID]; !newer && len(w.rows) < maxPendingRows {
				w.rows[r.InstanceUID] = r
			}
		}
		w.mu.Unlock()
	} else {
		w.rowsWritten.Add(int64(len(rows)))
	}
	if err := w.store.InsertOpampEvents(ctx, events); err != nil {
		w.fail("events", err)
		w.mu.Lock()
		if len(w.events)+len(events) <= maxPendingEvents {
			w.events = append(events, w.events...)
		}
		w.mu.Unlock()
	} else {
		w.eventsWritten.Add(int64(len(events)))
	}
}

func (w *writer) fail(what string, err error) {
	if w.errors.Add(1)%100 == 1 { // log seli olmasın
		log.Printf("[opamp] CH yazımı (%s): %v", what, err)
	}
}
