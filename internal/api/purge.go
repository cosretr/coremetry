package api

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"sync"
	"time"

	"github.com/cilcenk/coremetry/internal/auth"
	"github.com/cilcenk/coremetry/internal/chstore"
)

// purge.go — the "factory reset" admin action: it TRUNCATEs every
// observability-DATA table in ClickHouse (spans / logs / metrics + all
// aggregation, topology, trace and derived-analysis tables) while preserving
// ALL configuration (system_settings/LDAP, alert rules, saved views, users,
// dashboards, monitors, status page, notification channels — and audit_log
// itself). Admin-only; audited. Best-effort: the result reports per-table
// successes / skips / errors so the UI can show exactly what happened.
//
// v0.10.2632 — operator-reported: "Purge all telemetry data" answered
// "gateway timeout". The purge ran INSIDE the POST: one ON CLUSTER TRUNCATE
// per table, minutes in total (each statement waits up to the distributed
// DDL budget when a replica does not answer). v0.8.413 had detached it from
// the request context, so the purge itself finished — but the answer still
// travelled on that one request, and the gateway in front of the app cut it
// long before. The operator saw a timeout, never the result, and a second
// click started a second run.
//
// Now the POST only STARTS the run; it waits a few seconds (purgeStartGrace)
// so a healthy cluster answers with the result in one round trip, and
// otherwise answers "running". Progress and the final result are read from
// a status endpoint:
//
//	POST /api/admin/purge-telemetry         → 200 + result if it ended within the grace, else 202 + running status
//	GET  /api/admin/purge-telemetry/status  → status (idle | running | done | interrupted)
//
// One run at a time: process-local guard + a shared lock, so a second click
// (or a second pod) reports the run in flight instead of starting another.
// The status lives in the shared cache so any pod can answer the poll; with
// no Redis the process-local copy answers.

func init() {
	registerRoutesExtra("purge-telemetry-status", (*Server).registerPurgeStatusRoutes)
}

func (s *Server) registerPurgeStatusRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/admin/purge-telemetry/status", auth.RequireRole(auth.RoleAdmin, s.purgeTelemetryStatus))
}

const (
	purgeStatusKey = "admin:purge-telemetry:status"
	purgeLockKey   = "admin:purge-telemetry:lock"
	// Umbrella so a wedged keeper cannot pin the goroutine forever. Sized for
	// the degraded case: every statement waiting the full DDL budget for a
	// replica that does not answer.
	purgeUmbrella = 45 * time.Minute
	// A running status with no heartbeat for this long means the pod that ran
	// it is gone (a heartbeat lands before every table; one statement waits
	// at most the DDL budget, well under this).
	purgeStaleAfter = 3 * time.Minute
	purgeStatusTTL  = 7 * 24 * time.Hour

	purgeIdle        = "idle"
	purgeRunning     = "running"
	purgeDone        = "done"
	purgeInterrupted = "interrupted"
)

// purgeStatus is what the Danger zone polls. Times are unix nanoseconds.
type purgeStatus struct {
	State      string               `json:"state"`
	StartedAt  int64                `json:"startedAt,omitempty"`
	UpdatedAt  int64                `json:"updatedAt,omitempty"`
	FinishedAt int64                `json:"finishedAt,omitempty"`
	By         string               `json:"by,omitempty"`
	Done       int                  `json:"done"`
	Total      int                  `json:"total"`
	Result     *chstore.PurgeResult `json:"result,omitempty"`
}

// purgeStatusView — PURE. What a reader is told: an empty status is "idle";
// a "running" one whose last heartbeat is older than purgeStaleAfter is
// "interrupted" (the pod stopped mid-run; nothing is running any more).
func purgeStatusView(st purgeStatus, now time.Time) purgeStatus {
	if st.State == "" {
		st.State = purgeIdle
	}
	if st.State == purgeRunning && now.Sub(time.Unix(0, st.UpdatedAt)) > purgeStaleAfter {
		st.State = purgeInterrupted
	}
	return st
}

// purgeNewer — PURE. Of the process-local and the shared copy, the one with
// the later heartbeat (the shared copy may come from another pod; the local
// one is the only copy when there is no Redis).
func purgeNewer(a, b purgeStatus) purgeStatus {
	if b.UpdatedAt > a.UpdatedAt {
		return b
	}
	return a
}

// purgeStartGrace — how long the POST waits for a run that ends quickly.
// Far below any gateway timeout; a var so tests keep it short.
var purgeStartGrace = 5 * time.Second

// purgeLocal — this process's copy of the status and the in-process guard.
var purgeLocal struct {
	sync.Mutex
	st purgeStatus
}

// purgeRunFn — the run itself; a seam so the start / status contract is
// testable without ClickHouse.
var purgeRunFn = func(s *Server, ctx context.Context, onStep func(done, total int)) (chstore.PurgeResult, error) {
	return s.store.PurgeTelemetry(ctx, onStep)
}

func (s *Server) purgeSharedLoad(ctx context.Context) (purgeStatus, bool) {
	if s.cache == nil {
		return purgeStatus{}, false
	}
	raw, ok, err := s.cache.Get(ctx, purgeStatusKey)
	if err != nil || !ok {
		return purgeStatus{}, false
	}
	var st purgeStatus
	if json.Unmarshal(raw, &st) != nil {
		return purgeStatus{}, false
	}
	return st, true
}

// purgeSave records the status locally and in the shared cache; while the
// run is in flight it also refreshes the shared lock (same window as the
// staleness rule, so a dead pod frees the lock by itself).
func (s *Server) purgeSave(st purgeStatus) {
	purgeLocal.Lock()
	purgeLocal.st = st
	purgeLocal.Unlock()
	if s.cache == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if raw, err := json.Marshal(st); err == nil {
		_ = s.cache.Set(ctx, purgeStatusKey, raw, purgeStatusTTL)
	}
	if st.State == purgeRunning {
		_ = s.cache.Set(ctx, purgeLockKey, []byte(st.By), purgeStaleAfter)
	} else {
		_ = s.cache.Del(ctx, purgeLockKey)
	}
}

func (s *Server) purgeCurrent(ctx context.Context, now time.Time) purgeStatus {
	purgeLocal.Lock()
	st := purgeLocal.st
	purgeLocal.Unlock()
	if shared, ok := s.purgeSharedLoad(ctx); ok {
		st = purgeNewer(st, shared)
	}
	return purgeStatusView(st, now)
}

// purgeTelemetry — POST /api/admin/purge-telemetry. Starts the run and
// answers within purgeStartGrace: the result if it already ended, else 202
// + the running status. A run already in flight is reported, not doubled.
func (s *Server) purgeTelemetry(w http.ResponseWriter, r *http.Request) {
	now := time.Now()
	cur := s.purgeCurrent(r.Context(), now)
	if cur.State == purgeRunning {
		writeJSONStatus(w, http.StatusAccepted, cur)
		return
	}
	claims := auth.FromContext(r.Context())
	by := ""
	if claims != nil {
		by = claims.Email
	}
	// Shared lock: two pods (or two fast clicks on two pods) start one run.
	// A cache error does not block a deliberate factory reset — TRUNCATE is
	// idempotent, a rare double run only costs time.
	if s.cache != nil {
		if won, err := s.cache.SetNX(r.Context(), purgeLockKey, []byte(by), purgeStaleAfter); err == nil && !won {
			if shared, ok := s.purgeSharedLoad(r.Context()); ok {
				cur = purgeStatusView(shared, now)
			}
			if cur.State != purgeRunning {
				cur = purgeStatus{State: purgeRunning, StartedAt: now.UnixNano(), UpdatedAt: now.UnixNano()}
			}
			writeJSONStatus(w, http.StatusAccepted, cur)
			return
		}
	}
	purgeLocal.Lock()
	if purgeStatusView(purgeLocal.st, now).State == purgeRunning { // lost an in-process race
		st := purgeLocal.st
		purgeLocal.Unlock()
		writeJSONStatus(w, http.StatusAccepted, st)
		return
	}
	st := purgeStatus{State: purgeRunning, StartedAt: now.UnixNano(), UpdatedAt: now.UnixNano(), By: by}
	purgeLocal.st = st
	purgeLocal.Unlock()
	s.purgeSave(st)
	ip := clientIP(r)
	// Audit the START too: the end entry is written by the background run,
	// and a pod that stops mid-run would otherwise leave no trace.
	s.auditAs(claims, ip, "telemetry.purge_start", "clickhouse", s.purgeTargetID(), "")
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		s.purgeRun(claims, ip, st)
	}()
	code := http.StatusOK
	select {
	case <-finished:
	case <-time.After(purgeStartGrace):
		code = http.StatusAccepted
	}
	purgeLocal.Lock()
	st = purgeLocal.st
	purgeLocal.Unlock()
	writeJSONStatus(w, code, st)
}

func (s *Server) purgeTargetID() string {
	if s.store == nil {
		return ""
	}
	return s.store.DatabaseName()
}

// purgeRun — the detached run. Once started it runs to completion even if
// the tab closes; every table lands a heartbeat, the end lands the result
// and the audit entry (a partial purge is still a state mutation the
// operator must see in the preserved audit trail).
func (s *Server) purgeRun(claims *auth.Claims, ip string, st purgeStatus) {
	ctx, cancel := context.WithTimeout(context.Background(), purgeUmbrella)
	defer cancel()
	var res chstore.PurgeResult
	func() {
		defer func() {
			if p := recover(); p != nil {
				log.Printf("[api] telemetry purge panicked: %v", p)
				res.Errors = append(res.Errors, fmt.Sprintf("purge stopped unexpectedly: %v", p))
			}
		}()
		// err is reflected in res.Errors / res.Aborted; the full result is
		// reported either way.
		res, _ = purgeRunFn(s, ctx, func(done, total int) {
			st.Done, st.Total, st.UpdatedAt = done, total, time.Now().UnixNano()
			s.purgeSave(st)
		})
	}()
	if res.TablesPurged == nil {
		res.TablesPurged = []string{}
	}
	end := time.Now().UnixNano()
	st.State, st.Result, st.UpdatedAt, st.FinishedAt = purgeDone, &res, end, end
	s.purgeSave(st)
	// Deliberately NOT calling cacheInvalidatePrefix("") here: the cache keys are
	// not namespaced and share the Redis keyspace with the leader locks (and
	// possibly a co-tenant app), so a MATCH * UNLINK would release every leader
	// lock cluster-wide and could wipe unrelated keys. The hot reads carry short
	// TTLs (≤30s), so the UI converges to the emptied tables within one cache
	// window — an acceptable wait for a rare, explicit factory reset.
	s.auditAs(claims, ip, "telemetry.purge", "clickhouse", s.purgeTargetID(),
		fmt.Sprintf("purged=%d skipped=%d errors=%d aborted=%t not_attempted=%d",
			len(res.TablesPurged), len(res.Skipped), len(res.Errors), res.Aborted != "", len(res.NotAttempted)))
}

// purgeTelemetryStatus — GET /api/admin/purge-telemetry/status.
func (s *Server) purgeTelemetryStatus(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, s.purgeCurrent(r.Context(), time.Now()))
}
