package api

// hosts_list_last.go — v0.10.2720: the last complete host list, kept in the
// two-layer cache (Redis + process) next to the 60 s slot.
//
// When a new read fails or comes back with parts missing, the page gets the last
// complete list of the same source and range, at most hostsLastMax old, and
// `stale` says how old it is. An incomplete list never replaces a complete one.
// A failed read is remembered for hostsRetryTTL: the backend that could not
// answer is not asked again by every request. Nothing runs here without a
// request; the page warmer sends one only after a visit (hosts_warm.go).

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"slices"
	"time"

	"github.com/cilcenk/coremetry/internal/cache"
)

const (
	hostsLastMax  = 10 * time.Minute
	hostsLastNear = 5 * time.Minute // `to` this close to now asks for the live copy
	hostsRetryTTL = 30 * time.Second
	hostsSlotWait = time.Second // Redis write a request waits for
)

// HostListStale — the list is an earlier measurement.
type HostListStale struct {
	AgeSec int64 `json:"ageSec"`
}

// hostListAttempt — one read as stored: the list, or why there is none.
type hostListAttempt struct {
	At       time.Time `json:"at"`
	List     *HostList `json:"list,omitempty"`
	Err      string    `json:"err,omitempty"`
	Upstream bool      `json:"upstream,omitempty"`
}

// storedErr — a remembered failure; keeps the 502 class of the first one.
type storedErr struct {
	msg      string
	upstream bool
}

func (e storedErr) Error() string        { return e.msg }
func (e storedErr) Is(target error) bool { return e.upstream && target == errUpstream }

// hostListComplete — SAF. keep_unread leaves no value and no total wrong, only
// the choice of the rows at the cap: such a list is kept like a complete one.
func hostListComplete(l *HostList) bool {
	return l != nil && !slices.ContainsFunc(l.Gaps, func(g string) bool { return g != hostsGapKeep })
}

// hostListCurrent — SAF. Every value and every reporting host is there; only
// hosts that stopped, or exact sample times, are missing. Current numbers beat an
// older whole list, so this one is shown and cached, but never kept as complete.
func hostListCurrent(l *HostList) bool {
	return l != nil && !slices.ContainsFunc(l.Gaps, func(g string) bool {
		return g != hostsGapOlder && g != hostsGapSeen && g != hostsGapKeep
	})
}

// hostsLastKey — SAF: source and range length for a range that ends about now,
// the range itself for one in the past.
func hostsLastKey(source string, from, to, now time.Time) string {
	const prefix = "hosts-last:v1:"
	if d := now.Sub(to); d <= hostsLastNear && d >= -hostsLastNear {
		return prefix + source + ":live:" + to.Sub(from).Round(cacheKeyGrid).String()
	}
	return prefix + source + ":" + cacheBucketAt(from, to, now)
}

// hostsLastWritable — SAF: a list that ended some minutes ago must not replace
// the live copy.
func hostsLastWritable(from, to, now time.Time) bool {
	_, live := cacheLiveWindow(from, to, now)
	return live || now.Sub(to) > hostsLastNear
}

// hostsListRead — the read behind the list's slot; /api/hosts/kinds uses the
// same. retry (the page's refresh) asks the backend even right after a failure.
func (s *Server) hostsListRead(src metricSource, from, to time.Time, retry bool) func(ctx context.Context) (any, error) {
	if src.Name() == metricSourceCH || s.cache == nil {
		return func(ctx context.Context) (any, error) { return s.readHosts(ctx, src, from, to) }
	}
	return func(ctx context.Context) (any, error) {
		if retry {
			forgetFailedHostSysPlan(src)
		}
		return s.hostsOrLast(ctx, src.Name(), hostsListKey(src, from, to)+":try", from, to, retry, func(ctx context.Context) (*HostList, error) {
			return s.readHosts(ctx, src, from, to)
		})
	}
}

func (s *Server) hostsOrLast(ctx context.Context, source, tryKey string, from, to time.Time, retry bool, read func(context.Context) (*HostList, error)) (any, error) {
	lastKey := hostsLastKey(source, from, to, time.Now())
	var list *HostList
	var err error
	if a, ok := s.peekHosts(ctx, tryKey, hostsRetryTTL); ok && !retry {
		list = a.List
		if list == nil {
			err = storedErr{a.Err, a.Upstream}
		}
	} else {
		list, err = read(ctx)
		if ctx.Err() != nil {
			return nil, ctx.Err() // the caller left: nothing to remember
		}
		now := time.Now()
		if err == nil && hostListComplete(list) {
			if hostsLastWritable(from, to, now) {
				if keep := s.keepHosts(lastKey, hostListAttempt{At: now, List: list}, hostsLastMax); keep != nil {
					go keep(context.WithoutCancel(ctx), 2*time.Second)
				}
			}
			return list, nil
		}
		if err == nil && hostListCurrent(list) {
			return list, nil
		}
		a := hostListAttempt{At: now, List: list}
		if err != nil {
			log.Printf("[hosts] list could not be read: %v", err)
			a = hostListAttempt{At: now, Err: err.Error(), Upstream: errors.Is(err, errUpstream)}
		}
		if keep := s.keepHosts(tryKey, a, hostsRetryTTL); keep != nil {
			keep(ctx, hostsSlotWait)
		}
	}
	if last, ok := s.peekHosts(ctx, lastKey, hostsLastMax); ok && last.List != nil {
		last.List.Stale = &HostListStale{AgeSec: int64(time.Since(last.At).Seconds())}
		return uncacheable(last.List), nil
	}
	if err != nil {
		return nil, err
	}
	return uncacheable(list), nil
}

func (s *Server) peekHosts(ctx context.Context, key string, maxAge time.Duration) (hostListAttempt, bool) {
	var a hostListAttempt
	body, ok := s.cachePeek(ctx, key)
	if !ok || json.Unmarshal(body, &a) != nil || time.Since(a.At) > maxAge {
		return hostListAttempt{}, false
	}
	return a, true
}

// keepHosts — both layers, for maxAge. Without Redis the process keeps it as
// long. The list is encoded before this returns (the response encodes the same
// one); the returned func, if any, is the Redis write.
func (s *Server) keepHosts(key string, a hostListAttempt, maxAge time.Duration) func(ctx context.Context, wait time.Duration) {
	sanitizeFloats(a.List)
	body, err := json.Marshal(a)
	if err != nil {
		log.Printf("[hosts] keep %s: %v", key, err)
		return nil
	}
	if cache.IsNoop(s.cache) {
		s.l1.set(key, body, maxAge)
		return nil
	}
	s.l1.set(key, body, l1TTL)
	return func(ctx context.Context, wait time.Duration) {
		ctx, cancel := context.WithTimeout(ctx, wait)
		defer cancel()
		// storeL2 keeps a value staleFactor × ttl.
		s.storeL2(ctx, key, body, maxAge/staleFactor, s.cacheGenOf(ctx, key))
	}
}
