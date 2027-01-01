package api

// service_deploys_fill.go — servisin deploy işaretlerini istek yolunu
// bekletmeden okur (api.go'dan taşındı, 2026-12-31). Okumanın durumu da döner:
// "henüz okunuyor" ve "okunamadı", "deploy yok"tan ayrılır.

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

type deploysState int

const (
	deploysReady   deploysState = iota // liste okundu (boş olabilir)
	deploysPending                     // arka plan okuması sürüyor
	deploysFailed                      // son okuma hata verdi
)

// deployFailTTL — okuma hatası bu kadar hatırlanır: bu sürede gelen istekler
// aynı ağır sorguyu yeniden başlatmaz (retry=true hariç).
const deployFailTTL = 30 * time.Second

// serviceDeploysNonBlocking returns the service's deploy markers from
// cache, and on a miss kicks a background fill instead of waiting for
// one.
//
// v0.9.244 (operator-reported: /api/services/<svc>/bundle took 17.41s in
// prod). Of the bundle's four fan-out legs this is the only one that
// scans RAW spans, and it scans a 48h lookback (deployLookback — the
// v0.9.205 phantom-marker fix) under `max_execution_time = 15`. At prod
// span volume it burned the full 15s for essentially every service, and
// because the fan-out joins on wg.Wait() that single leg gated the whole
// response while the other three finished in ~200ms.
//
// Measured on local CH (2026-07-25): the query costs ~58ms over 205k
// rows and is linear in rows scanned — the per-row cost is dominated by
// decompressing res_keys/res_values, and ClickHouse already does a good
// job on the multiIf (a fingerprint-first rewrite benchmarked SLOWER,
// 65ms, so it was dropped). Prod's 15s therefore means tens of millions
// of rows per service, which no query-shape change fixes. Making the
// slot async is what actually returns the bundle to the speed of its
// fast legs; a version/deploy MV is the real fix for the query itself
// and is queued separately.
//
// A nil slot is already the established degradation here — the previous
// code left out.Deploys nil on any error and the Deploy History panel
// renders empty rather than breaking. So a cold first view loses nothing
// it wasn't already losing in prod, and every later view is a cache hit.
func (s *Server) serviceDeploysNonBlocking(
	ctx context.Context, svc string, from, to time.Time,
) []chstore.Deploy {
	deps, _ := s.serviceDeploysWithState(ctx, svc, from, to, false, 0)
	return deps
}

// serviceDeploysWithState — aynı okuma + durumu. retry: kullanıcı "yeniden
// dene" dedi, hatırlanan hata yok sayılır. wait: okuma bu süre içinde biterse
// sonucu aynı yanıtta döner; 0 = hiç bekleme (bundle sözleşmesi).
func (s *Server) serviceDeploysWithState(
	ctx context.Context, svc string, from, to time.Time, retry bool, wait time.Duration,
) ([]chstore.Deploy, deploysState) {
	key := fmt.Sprintf("svc-deploys:v1:svc=%s:w=%s", svc, deployWindowBucket(from, to))
	return cachedOrFill(ctx, s, key, deployCacheTTL, wait, retry, func(fctx context.Context) ([]chstore.Deploy, error) {
		return s.store.GetServiceDeploys(fctx, svc, from, to)
	})
}

// rolloutFillTTL — rollout listesi deploy'dan kısa saklanır: süren bir çıkışın
// pod sayıları dakikalar içinde değişir.
const rolloutFillTTL = 2 * time.Minute

// serviceRolloutsWithState — serviceRolloutsFor + aynı arka plan okuması. Pod
// değişimi ham spans'tan okunur ve prod'da saniyeler sürer; "sürüyor" yanıtından
// sonraki her soruş taramayı baştan başlatmasın (2027-01-01).
func (s *Server) serviceRolloutsWithState(
	ctx context.Context, svc string, from, to time.Time, retry bool, wait time.Duration,
) (*chstore.RolloutsResult, deploysState) {
	key := fmt.Sprintf("svc-rollouts:v1:svc=%s:src=%s:w=%s", svc, s.serviceRolloutsSrc(), deployWindowBucket(from, to))
	return cachedOrFill(ctx, s, key, rolloutFillTTL, wait, retry, func(fctx context.Context) (*chstore.RolloutsResult, error) {
		return s.serviceRolloutsFor(fctx, svc, from, to)
	})
}

// cachedOrFill — önbellekten, yoksa istekten bağımsız arka plan okumasından.
func cachedOrFill[T any](
	ctx context.Context, s *Server, key string, ttl, wait time.Duration, retry bool, read func(context.Context) (T, error),
) (T, deploysState) {
	var zero T
	if raw, ok, err := s.cache.Get(ctx, key); err == nil && ok && len(raw) > 0 {
		var v T
		if json.Unmarshal(raw, &v) == nil {
			return v, deploysReady
		}
	}
	failKey := key + ":fail"
	if !retry {
		if _, failed, err := s.cache.Get(ctx, failKey); err == nil && failed {
			return zero, deploysFailed
		}
	}
	type result struct {
		v   any
		err error
	}
	done := make(chan result, 1)
	go func() {
		// singleflight under the cache key: one service watched by
		// several operators (or polled by one tab) must not fan out
		// into N concurrent 48h scans.
		v, err, _ := s.sf.Do("fill:"+key, func() (any, error) {
			// Fresh context — the request that triggered this fill may have
			// already returned, so the request context is cancelled.
			fctx, cancel := context.WithTimeout(context.Background(), deployFillBudget)
			defer cancel()
			v, err := read(fctx)
			// fctx süresi dolmuş olabilir: önbellek kendi bağlamıyla yazılır.
			mctx, mcancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer mcancel()
			if err != nil {
				log.Printf("[svc-changes] fill %s: %v", key, err)
				_ = s.cache.Set(mctx, failKey, []byte("1"), deployFailTTL)
				return nil, err
			}
			body, err := json.Marshal(v)
			if err != nil {
				log.Printf("[svc-changes] marshal %s: %v", key, err)
				return nil, err
			}
			if err := s.cache.Set(mctx, key, body, ttl); err != nil {
				log.Printf("[svc-changes] cache %s: %v", key, err)
			}
			return v, nil
		})
		done <- result{v, err}
	}()
	if wait <= 0 {
		return zero, deploysPending
	}
	t := time.NewTimer(wait)
	defer t.Stop()
	select {
	case r := <-done:
		if r.err != nil {
			return zero, deploysFailed
		}
		v, _ := r.v.(T)
		return v, deploysReady
	case <-t.C:
	case <-ctx.Done():
	}
	return zero, deploysPending
}
