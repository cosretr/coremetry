package tracing

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/cilcenk/coremetry/hostagent/internal/config"
	"github.com/cilcenk/coremetry/hostagent/internal/evlog"
	"github.com/cilcenk/coremetry/hostagent/internal/iispool"
)

// This file is the short way out for a pool that keeps crashing. A round looks
// at every process, asks the event log and has IIS check its file first; that
// took three to five seconds after the third crash, as long as the application
// needed to crash again. And it may stand behind another round that waits for
// IIS or unpacks the package. The rule is the same (tripped), only what it is
// asked about differs: the crashes as Windows reported them to the watcher.
// Whatever this cannot do, or not finish, the round after it does.

// maxRecent — crashes the watcher remembers.
const maxRecent = 1000

// remember keeps the crashes of the last crashWindow.
func (e *Engine) remember(ev Event) []Event {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.recent = append(e.recent, ev)
	e.recent = slices.DeleteFunc(e.recent, func(x Event) bool { return ev.Time.Sub(x.Time) > crashWindow })
	if n := len(e.recent) - maxRecent; n > 0 {
		e.recent = slices.Delete(e.recent, 0, n)
	}
	return slices.Clone(e.recent)
}

// hurry asks for a rescue, and ends a round that is under way: like a stop of
// the agent, that leaves nothing half done. Once per write to the pool; one
// that cannot be rescued must not keep the rounds from their work.
func (e *Engine) hurry(pool string, written time.Time) {
	e.mu.Lock()
	defer e.mu.Unlock()
	k := iispool.Key(pool)
	if t, again := e.tried[k]; again && t.Equal(written) {
		return
	}
	e.tried[k] = written
	if e.urgent.IsZero() {
		e.urgent = e.o.Now()
	}
	if e.cancel != nil {
		e.cancel()
	}
}

// turn is what Run does each time: the rescue if one is asked for, then a
// round, which ends early when a rescue is asked for meanwhile.
func (e *Engine) turn(ctx context.Context) error {
	select { // the round that begins now is the one asked for
	case <-e.kick:
	default:
	}
	e.mu.Lock()
	asked := e.urgent
	e.urgent = time.Time{}
	e.mu.Unlock()
	if !asked.IsZero() {
		if err := e.rescue(ctx, asked); err != nil && ctx.Err() == nil {
			e.o.Log.Printf("iis-tracing: a crashing pool could not be taken back at once, the round does it: %v", err)
		}
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	e.mu.Lock()
	if !e.urgent.IsZero() { // since: crashed has kicked, or is about to
		cancel()
	}
	e.cancel = cancel
	e.mu.Unlock()
	defer func() {
		e.mu.Lock()
		e.cancel = nil
		e.mu.Unlock()
	}()
	if ctx.Err() != nil {
		return nil
	}
	_, err := e.guarded(ctx)
	return err
}

// rescue takes the variables out of the pools that crash too often. asked is
// when the watcher asked for it.
func (e *Engine) rescue(ctx context.Context, asked time.Time) (err error) {
	defer e.caught(&err)
	return e.o.System.Locked(ctx, func() (err error) {
		locked := e.o.Now()
		for range 3 {
			if err = e.rescued(ctx, asked, locked); !errors.Is(err, ErrChanged) {
				return err
			}
		}
		return err
	})
}

// errRound — a pool that cannot be changed without a look at its processes.
var errRound = errors.New("the pool forbids changes without a restart")

// rescued is one pass under the lock. It reads the books and
// applicationHost.config anew, so what the operator did meanwhile counts.
func (e *Engine) rescued(ctx context.Context, asked, locked time.Time) error {
	cfg, err := e.o.Load()
	if err != nil {
		return fmt.Errorf("agent.yaml not readable, nothing changed: %w", err)
	}
	s, err := e.crashScene(cfg)
	if err != nil {
		return err
	}
	var ds []decision
	for _, p := range s.pools {
		r := s.w.records[iispool.Key(p.Name)]
		if !r.written() || r.Halt != nil && !r.Unsaid {
			continue
		}
		why, bad := tripped(s.w.events, p.Name, r.counts(), r.Old)
		if r.Unsaid { // the write just before this one was undone
			why, bad = *r.Halt, true
		}
		if bad {
			selected := cfg.Tracing.Selects(p.Name)
			ds = append(ds, decision{pool: p, step: takeBack, why: why, halt: selected, chosen: selected, foreign: r.Foreign})
		}
	}
	var left error
	if _, _, failed := s.w.apply(s.src, ds); len(failed) > 0 {
		left = errRound // nothing of it goes on the books here
		ds = slices.DeleteFunc(ds, func(d decision) bool { return !failed[iispool.Key(d.pool.Name)].None() })
	}
	if len(ds) == 0 {
		return left // a round was faster, or the operator
	}
	out, next, _ := s.w.apply(s.src, ds)
	read := e.o.Now()
	if err := e.write(ctx, s, out, next, ds); err != nil {
		return err
	}
	for _, d := range ds {
		last := lastCrash(s.w.events, d.pool.Name)
		e.o.Log.Printf("iis-tracing: %s: variables taken out %s after the last crash (noticed %s, lock %s, read %s, written %s; IIS's check afterwards %s)", d.pool.Name,
			ms(last, s.wrote), ms(last, asked), ms(asked, locked), ms(locked, read), ms(read, s.wrote), ms(s.wrote, e.o.Now()))
	}
	e.explain(ctx, s.w.records, ds)
	for _, d := range ds {
		e.warn(d, false)
	}
	return left
}

// crashScene is scene with only what a rescue needs.
func (e *Engine) crashScene(cfg *config.Config) (*scene, error) {
	st, moved, err := load(e.o.StateDir, e.o.HostID, e.o.Machine)
	if err != nil {
		return nil, fmt.Errorf("state: %w", err)
	}
	if moved != nil {
		e.o.Log.Printf("iis-tracing: %v", moved)
	}
	// hidden: nobody has looked at the processes. unread stays what it is.
	s := &scene{quick: true, state: st, dirty: st.Next != nil}
	s.w = world{now: e.o.Now(), tracing: cfg.Tracing, root: e.o.Package.Root(), home: e.o.Package.Home(), hidden: true, unread: !st.Unread.IsZero()}
	if s.w.facts, err = e.o.System.Facts(); err != nil {
		return nil, fmt.Errorf("server not readable: %w", err)
	}
	if why := closed(s.w.facts); !why.None() {
		return nil, errors.New(why.Text)
	}
	if s.src, err = e.o.System.ReadConfig(); err != nil {
		return nil, err
	}
	if s.pools, s.w.defaultsEnv, err = iispool.Pools(s.src); err != nil {
		return nil, fmt.Errorf("applicationHost.config: %w", err)
	}
	s.w.records = settleState(s.src, s.pools, st, s.w.now)
	e.mu.Lock()
	s.w.events = slices.Clone(e.recent)
	e.mu.Unlock()
	return s, nil
}

// explainWait — for the event log, once the variables are gone.
const explainWait = 5 * time.Second

// explain adds what the watcher does not hear: the module that crashed. was
// are the books from before the write.
func (e *Engine) explain(ctx context.Context, was records, ds []decision) {
	ctx, cancel := context.WithTimeout(ctx, explainWait)
	defer cancel()
	since := e.o.Now()
	for _, d := range ds {
		if t := was[iispool.Key(d.pool.Name)].counts(); t.Before(since) {
			since = t
		}
	}
	events, err := e.o.System.Events(ctx, since)
	if err != nil {
		return // the reason is on the books already, without that name
	}
	st, moved, err := load(e.o.StateDir, e.o.HostID, e.o.Machine)
	if err != nil || moved != nil {
		return
	}
	for i := range ds {
		k := iispool.Key(ds[i].pool.Name)
		if why, bad := tripped(events, ds[i].pool.Name, was[k].counts(), was[k].Old); bad {
			ds[i].why = why
			if r := st.Pools[k]; r != nil && r.Halt != nil {
				r.Halt = &why
			}
		}
	}
	if err := save(e.o.StateDir, st); err != nil {
		e.o.Log.Printf("iis-tracing: state not written: %v", err)
	}
}

// warn tells the Windows event log that a pool was taken back. still: its
// variables are there, they could not be changed.
func (e *Engine) warn(d decision, still bool) {
	if !d.halt {
		return
	}
	msg := "coremetry-agent switched tracing off for the IIS application pool %q and will not try again until the pool is selected again. Reason: %s"
	if still {
		msg = "coremetry-agent wants to switch tracing off for the IIS application pool %q but cannot change the pool without restarting it (disallowRotationOnConfigChange=false). Stop the pool, and it is done within five minutes. Reason: %s"
	}
	e.o.Events.Warning("tracing-"+iispool.Key(d.pool.Name), evlog.IDTracing, fmt.Sprintf(msg, d.pool.Name, d.why.Text))
}

// lastCrash of the pool among events, zero without one.
func lastCrash(events []Event, pool string) (t time.Time) {
	for _, ev := range events {
		if (ev.ID == evDied || ev.ID == evFatal) && iispool.Key(ev.Pool) == iispool.Key(pool) && ev.Time.After(t) {
			t = ev.Time
		}
	}
	return t
}

func ms(from, to time.Time) time.Duration { return to.Sub(from).Round(time.Millisecond) }
