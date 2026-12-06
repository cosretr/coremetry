package api

// User presence — "who's online" for the admin Users page (v0.8.403).
//
// SEMANTICS: a user is ONLINE when any authenticated API request carried
// their identity within the last 5 minutes. Every open Coremetry tab
// polls (health 5s, everything else 10-30s), so "logged in with a tab
// open" ≈ online — which is exactly the operator's ask. Closing the tab
// or logging out ages the stamp out within 5 minutes (the Redis key TTL
// equals the online window, so a present stamp ⇔ online; lastSeenAt is
// therefore only available while the user is/was recently online —
// absent means "not seen in the last 5 minutes" a.k.a. never/unknown).
//
// WRITE PATH — stamped from the middleware chain INSIDE
// auth.Middleware (see Start(): s.presence.middleware(mux)), i.e. after
// claims resolve, covering both the JWT and trusted-header paths.
// Fire-and-forget and throttled:
//
//   - THROTTLE: an in-proc per-pod map remembers the last stamp per
//     user; requests within 60s of the previous stamp skip Redis
//     entirely. The UI's pollers fire every 10-30s — without the
//     throttle presence would multiply Redis writes per open tab.
//     Per-pod (not shared): a fleet of N api pods writes at most N
//     stamps/user/minute — bounded and irrelevant next to cache traffic.
//   - FIRE-AND-FORGET: the Redis SET runs in a goroutine with its own
//     bounded ctx. Zero added latency on the request path, and a
//     degraded Redis means presence is silently unavailable — NEVER an
//     auth-path error (same posture as the L2 cache: best-effort).
//
// READ PATH — listUsers batch-reads every page user's stamp with ONE
// MGET (chunked at 256 keys so a pathological user count stays bounded)
// and enriches each row with online + lastSeenAt (unix ns).

import (
	"context"
	"log"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/cilcenk/coremetry/internal/auth"
	"github.com/cilcenk/coremetry/internal/cache"
)

const (
	// presenceKeyPrefix + userID → decimal unix-ns of the last stamp.
	presenceKeyPrefix = "coremetry:presence:"
	// presenceTTL is the Redis key lifetime — how long "last seen"
	// survives after the user goes quiet. 24h so the Users page can
	// say "2h ago" instead of dropping to "—" five minutes after
	// logout; presenceOnlineWindow below (5m) is what actually
	// decides ONLINE. (v0.8.403 integration call on the agent's
	// design flag.)
	presenceTTL = 24 * time.Hour
	// presenceOnlineWindow — stamp fresher than this = online.
	presenceOnlineWindow = 5 * time.Minute
	// presenceStampEvery — in-proc throttle: at most one Redis write
	// per user per pod per minute. Must stay well under presenceTTL
	// (5m) or an active user's key could expire between stamps.
	presenceStampEvery = 60 * time.Second
	// presenceMGetChunk bounds a single MGET's argument list.
	presenceMGetChunk = 256
	// presenceMaxTracked caps the throttle map. Real deployments have
	// tens-to-hundreds of users; hitting the cap resets the map, which
	// only costs one extra stamp per user — self-healing, never grows
	// unbounded on a long-lived pod.
	presenceMaxTracked = 8192
	// presenceGoodMaxAge — v0.10.2541: Redis okuması başarısızken son BAŞARILI
	// okumanın damgaları bu yaşa kadar kullanılır. Çevrimiçi penceresinden
	// (5 dk) kısa: bayat bir "çevrimiçi" en çok bu kadar yaşar.
	presenceGoodMaxAge = 2 * time.Minute
	// presenceWarnEvery — bozulmuş okuma log satırının en sık aralığı.
	presenceWarnEvery = time.Minute
)

// presenceTracker owns the throttle state + cache handle. One per
// Server, constructed in NewServer.
type presenceTracker struct {
	cache cache.Cache
	now   func() time.Time // injectable for tests

	mu   sync.Mutex
	last map[string]time.Time // userID → last Redis stamp (this pod)
	// pages — v0.10.2601: kullanıcı başına son yazılan sayfa (presence_page.go); mu altında.
	pages pageTracker

	// v0.10.2541 (operatör-raporlu: "online user bazen 7 bazen 40, aynı dakika
	// içinde") — Redis okuması düşünce sayı sessizce "yalnız bu pod'a gelen
	// kullanıcılar"a iniyordu. good: son başarılı MGET'lerin damgaları
	// (userID → unix ns; 0 = "damga yok" da bir cevaptır); goodAt: o okumanın
	// zamanı; warnAt: son uyarı satırı.
	good   map[string]int64
	goodAt time.Time
	warnAt time.Time
}

func newPresenceTracker(c cache.Cache) *presenceTracker {
	return &presenceTracker{
		cache: c,
		now:   time.Now,
		last:  make(map[string]time.Time),
	}
}

// shouldStamp is the pure throttle decision: true when this request
// must write a Redis stamp for userID, false when the previous stamp
// is younger than presenceStampEvery. Records the stamp time on a true
// return (decide + mark are one atomic step so concurrent requests for
// the same user can't both win).
func (p *presenceTracker) shouldStamp(userID string, now time.Time) bool {
	if userID == "" {
		return false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if last, ok := p.last[userID]; ok && now.Sub(last) < presenceStampEvery {
		return false
	}
	if len(p.last) >= presenceMaxTracked {
		p.last = make(map[string]time.Time)
	}
	p.last[userID] = now
	return true
}

// stamp records "userID is active now" — throttled, fire-and-forget.
// Never returns an error and never blocks the caller on Redis: the
// write happens in a goroutine with its own bounded ctx (same pattern
// as copilot's RecordUsage goroutine — the response must not wait for
// bookkeeping).
func (p *presenceTracker) stamp(userID string) {
	now := p.now()
	if !p.shouldStamp(userID, now) {
		return
	}
	val := []byte(strconv.FormatInt(now.UnixNano(), 10))
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		// Error deliberately dropped: degraded Redis = presence
		// silently unavailable, never an auth-path failure or log spam
		// (the cache layer already logs its own connectivity story).
		_ = p.cache.Set(ctx, presenceKeyPrefix+userID, val, presenceTTL)
	}()
}

// middleware sits INSIDE auth.Middleware (claims already resolved) and
// stamps presence for every authenticated request. Unauthenticated
// SkipPath traffic flows through with nil claims — no stamp.
func (p *presenceTracker) middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if c := auth.FromContext(r.Context()); c != nil {
			p.stamp(c.UserID)
			if h := r.Header.Get(presencePageHeader); h != "" { // v0.10.2601 — açık sayfa (presence_page.go)
				p.stampPage(c.UserID, h)
			}
		}
		next.ServeHTTP(w, r)
	})
}

// lastSeen batch-reads the presence stamps for userIDs. One MGET per
// 256-key chunk. Returns userID → stamp unix-ns; users without a live
// stamp are simply absent. Best-effort (presence unavailable ≠ users page
// broken), but no longer silent — v0.10.2541: a failed chunk is retried
// once, then filled from this pod's last successful read (≤ 2 min old), and
// the degraded read is logged at most once a minute.
func (p *presenceTracker) lastSeen(ctx context.Context, userIDs []string) map[string]int64 {
	out := make(map[string]int64, len(userIDs))
	now := p.now()
	var failed int
	var firstErr error
	for start := 0; start < len(userIDs); start += presenceMGetChunk {
		chunk := userIDs[start:min(start+presenceMGetChunk, len(userIDs))]
		keys := make([]string, len(chunk))
		for i, id := range chunk {
			keys[i] = presenceKeyPrefix + id
		}
		vals, err := p.cache.MGet(ctx, keys)
		if (err != nil || len(vals) != len(keys)) && ctx.Err() == nil {
			// v0.10.2541 — tek yeniden deneme: MGET idempotent, geçici bir
			// zaman aşımı sayıyı pod-yerel alt kümeye düşürmesin.
			vals, err = p.cache.MGet(ctx, keys)
		}
		if err != nil || len(vals) != len(keys) {
			failed++
			if firstErr == nil {
				firstErr = err
			}
			p.fillFromGood(out, chunk, now)
			continue
		}
		fresh := make(map[string]int64, len(chunk))
		for i, v := range vals {
			fresh[chunk[i]] = 0
			if len(v) == 0 {
				continue
			}
			if ns, perr := strconv.ParseInt(string(v), 10, 64); perr == nil && ns > 0 {
				out[chunk[i]] = ns
				fresh[chunk[i]] = ns
			}
		}
		p.rememberGood(fresh, now)
	}
	p.warnDegraded(failed, firstErr, now)
	return mergePresence(out, p.localStamps(userIDs), now.UnixNano())
}

// rememberGood — başarılı bir MGET parçasının damgalarını saklar (v0.10.2541).
// Tavan presenceMaxTracked; aşılırsa harita sıfırlanır (kendi kendini onarır).
// Redis'siz pod'da (Noop: her şey boş döner) saklanmaz: o cevap bir okuma değil.
func (p *presenceTracker) rememberGood(fresh map[string]int64, now time.Time) {
	if cache.IsNoop(p.cache) {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.good == nil || len(p.good)+len(fresh) > presenceMaxTracked {
		p.good = make(map[string]int64, len(fresh))
	}
	for id, ns := range fresh {
		p.good[id] = ns
	}
	p.goodAt = now
}

// fillFromGood — okunamayan parçanın kullanıcılarını son başarılı okumadan
// doldurur; o okuma presenceGoodMaxAge'den eskiyse hiçbir şey yazmaz (yerel
// damgalar yine mergePresence ile eklenir).
func (p *presenceTracker) fillFromGood(out map[string]int64, ids []string, now time.Time) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.good == nil || now.Sub(p.goodAt) > presenceGoodMaxAge {
		return
	}
	for _, id := range ids {
		if ns := p.good[id]; ns > 0 {
			out[id] = ns
		}
	}
}

// warnDegraded — varlık okuması bu pod'da eksikse dakikada en çok BİR satır.
// Sessiz geri-düşme, operatörün "sayı neden oynuyor" sorusunu cevapsız
// bırakıyordu: (a) Redis okuması hata verdi / zaman aşımına düştü, (b) pod
// Redis'siz (Noop) çalışıyor ve yalnız kendi gördüğü kullanıcıları biliyor.
func (p *presenceTracker) warnDegraded(failed int, err error, now time.Time) {
	noop := cache.IsNoop(p.cache)
	if failed == 0 && !noop {
		return
	}
	p.mu.Lock()
	due := now.Sub(p.warnAt) >= presenceWarnEvery
	if due {
		p.warnAt = now
	}
	p.mu.Unlock()
	if !due {
		return
	}
	if noop {
		log.Printf("[presence] bu pod Redis'siz çalışıyor: çevrimiçi listesi yalnız BU pod'a gelen kullanıcıları gösterir (öbür pod'lardakiler görünmez)")
		return
	}
	log.Printf("[presence] Redis okuması başarısız (%d parça, yeniden denemeden sonra): %v — son başarılı okuma (≤%s) + bu pod'un yerel damgaları kullanıldı",
		failed, err, presenceGoodMaxAge)
}

// localStamps — bu pod'un throttle haritasındaki son damgalar (v0.10.1735).
// Redis yokken (Noop önbellek: MGet her şeyi boş döner) ya da bir Redis
// kesintisinde varlık bu haritadan okunur: tek pod'lu kurulumda tam, çok
// pod'luda en azından bu pod'a gelen istekler.
func (p *presenceTracker) localStamps(userIDs []string) map[string]int64 {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make(map[string]int64, len(userIDs))
	for _, id := range userIDs {
		if t, ok := p.last[id]; ok {
			out[id] = t.UnixNano()
		}
	}
	return out
}

// mergePresence — SAF (v0.10.1735): Redis damgaları + yerel geri-düşme;
// kullanıcı başına EN YENİ damga kazanır. presenceTTL'den eski yerel damga
// alınmaz (Redis anahtarı o yaşta zaten düşmüş olurdu — iki kaynak aynı
// "son görülme" ufkunu taşısın).
func mergePresence(redis, local map[string]int64, nowNs int64) map[string]int64 {
	for id, ns := range local {
		if ns <= 0 || nowNs-ns >= presenceTTL.Nanoseconds() {
			continue
		}
		if ns > redis[id] {
			redis[id] = ns
		}
	}
	return redis
}

// presenceOnline is the pure stamp→flag mapping: a positive stamp
// younger than the online window = online. A stamp slightly in the
// future (cross-pod clock skew) also reads as online — the diff is
// negative, comfortably under the window.
func presenceOnline(stampNs, nowNs int64) bool {
	return stampNs > 0 && nowNs-stampNs < presenceOnlineWindow.Nanoseconds()
}
