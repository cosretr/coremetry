package opampsrv

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"sync"
	"time"

	"github.com/cilcenk/coremetry/internal/cache"
)

// notify.go — API → opamp pod'u bildirimi (token, iptal, konfig). Redis varsa
// pub/sub; yoksa Publish sessizce hiçbir şey yapmaz, bu yüzden aynı süreçteki
// sunucuya (all modu) doğrudan verilir, o da yoksa hata döner: çağıran "anında
// bildirildi" demesin (uzlaştırma ≤ 60 sn'de yakalar).

var errNoBus = errors.New("bildirim yolu yok: ne Redis ne bu süreçte OpAMP sunucusu var")

var local = struct {
	mu   sync.Mutex
	byDB map[string]map[*Server]struct{}
}{byDB: map[string]map[*Server]struct{}{}}

// joinLocal — Start'tan ctx bitene kadar süreç içi bildirim hedefi.
func (s *Server) joinLocal(ctx context.Context) {
	local.mu.Lock()
	if local.byDB[s.opt.DB] == nil {
		local.byDB[s.opt.DB] = map[*Server]struct{}{}
	}
	local.byDB[s.opt.DB][s] = struct{}{}
	local.mu.Unlock()
	context.AfterFunc(ctx, func() {
		local.mu.Lock()
		defer local.mu.Unlock()
		delete(local.byDB[s.opt.DB], s)
	})
}

func publish(ctx context.Context, c cache.Cache, db string, n notice) error {
	if !cache.IsNoop(c) {
		b, _ := json.Marshal(n)
		return c.Publish(ctx, Channel(db), b)
	}
	local.mu.Lock()
	defer local.mu.Unlock()
	if len(local.byDB[db]) == 0 {
		return errNoBus
	}
	for s := range local.byDB[db] {
		select {
		case s.notices <- n:
		default: // dolu kuyruk: tik yakalar
		}
	}
	return nil
}

func (s *Server) handleNotice(ctx context.Context, n notice) {
	switch n.Kind {
	case "revoke", "tokens":
		if err := s.refreshTokens(ctx); err != nil {
			log.Printf("[opamp] iptal sonrası token tazeleme: %v", err)
		}
	case "config":
		s.waits.add(n.LayerID, n.Revision)
	case "claim": // yoklama bekler: bildirim döngüsünü tutmasın
		go s.remoteClaim(ctx, n)
	case "clone":
		go s.remoteClone(ctx, n)
	}
}

func (s *Server) localLoop(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case n := <-s.notices:
			s.handleNotice(ctx, n)
		}
	}
}

func (s *Server) subscribeLoop(ctx context.Context) {
	wait := func(d time.Duration) {
		select {
		case <-ctx.Done():
		case <-time.After(d):
		}
	}
	for ctx.Err() == nil {
		// Redis açılışta yoksa abone olma: no-op kanala bağlanan abonelik,
		// Redis sonradan gelince (SwitchableCache) ona geçmez.
		if cache.IsNoop(s.cache) {
			wait(5 * time.Second)
			continue
		}
		ch, err := s.cache.Subscribe(ctx, Channel(s.opt.DB))
		if err != nil {
			wait(5 * time.Second)
			continue
		}
		for msg := range ch {
			var n notice
			if json.Unmarshal(msg, &n) == nil {
				s.handleNotice(ctx, n)
			}
		}
		wait(time.Second) // abonelik koptu; yeniden bağlan
	}
}
