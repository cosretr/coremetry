package opampsrv

import (
	"context"
	"log"
	"slices"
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
	closes map[string]chstore.OpampAgentEvent // rows'taki satır kopma: yazmadan önce sahiplik denetlenir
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
		closes: map[string]chstore.OpampAgentEvent{}, seen: map[string]struct{}{}, kick: make(chan struct{}, 1)}
}

// row — tam satır kuyruğa (version = kuyruğa giriş anı: sonra giren kazanır).
func (w *writer) row(r chstore.OpampAgentRow) {
	r.Version = uint64(time.Now().UnixNano())
	w.mu.Lock()
	w.rows[r.InstanceUID] = r
	if ev, ok := w.closes[r.InstanceUID]; ok { // kopup aynı pod'a döndü
		delete(w.closes, r.InstanceUID)
		w.events = append(w.events, ev)
	}
	n := len(w.rows)
	w.mu.Unlock()
	if n >= flushRowsAt {
		w.poke()
	}
}

// closing — kopma satırı + olayı. Sessiz kopmada ajan çoktan başka pod'a
// bağlanmış olabilir; bu pod'un geç satırı onu çevrimdışı gösterirdi.
func (w *writer) closing(r chstore.OpampAgentRow, ev chstore.OpampAgentEvent) {
	r.Version = uint64(time.Now().UnixNano())
	w.mu.Lock()
	w.rows[r.InstanceUID] = r
	w.closes[r.InstanceUID] = ev
	w.mu.Unlock()
}

// settleCloses — CH'de başka pod'a bağlı görünen ajanların kopma satırını ve
// olayını düşürür, kalan olayları döner. Okuma hatasında hepsi yazılır.
func (w *writer) settleCloses(ctx context.Context, rows map[string]chstore.OpampAgentRow, closes map[string]chstore.OpampAgentEvent) []chstore.OpampAgentEvent {
	uids := make([]string, 0, len(closes))
	for uid := range closes {
		uids = append(uids, uid)
	}
	for chunk := range slices.Chunk(uids, 500) { // LoadOpampAgents tavanı
		have, err := w.store.LoadOpampAgents(ctx, chunk)
		if err != nil {
			w.fail("kopma denetimi", err)
			break
		}
		for uid, h := range have {
			if h.Connected && h.Pod != rows[uid].Pod {
				delete(rows, uid)
				delete(closes, uid)
			}
		}
	}
	evs := make([]chstore.OpampAgentEvent, 0, len(closes))
	for _, ev := range closes {
		evs = append(evs, ev)
	}
	return evs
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
	pending, closes, events, blobs := w.rows, w.closes, w.events, w.blobs
	w.rows, w.events, w.blobs = map[string]chstore.OpampAgentRow{}, nil, nil
	w.closes = map[string]chstore.OpampAgentEvent{}
	w.mu.Unlock()
	if len(closes) > 0 {
		events = append(events, w.settleCloses(ctx, pending, closes)...)
	}
	rows := make([]chstore.OpampAgentRow, 0, len(pending))
	for _, r := range pending {
		rows = append(rows, r)
	}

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
