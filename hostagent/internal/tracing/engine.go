// Package tracing switches the .NET Framework automatic instrumentation on
// and off for the IIS application pools chosen in agent.yaml
// (docs/agent/iis-tracing-plan.md). It never restarts a pool by itself, it
// can take back all it writes, and where a precondition is missing it writes
// nothing and says why. Decisions are pure (facts.go, state.go, plan.go);
// this file does the work around them, System touches Windows.
package tracing

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/cilcenk/coremetry/hostagent/internal/config"
	"github.com/cilcenk/coremetry/hostagent/internal/evlog"
	"github.com/cilcenk/coremetry/hostagent/internal/iispool"
	"github.com/cilcenk/coremetry/hostagent/internal/intent"
	"github.com/cilcenk/coremetry/hostagent/internal/netasm"
)

var (
	// ErrUnsupported — there is no IIS on this operating system.
	ErrUnsupported = errors.New("tracing: not supported on this OS")
	// ErrNoIIS — applicationHost.config does not exist.
	ErrNoIIS = errors.New("IIS is not installed")
	// ErrChanged — somebody else wrote applicationHost.config, or started a
	// pool, meanwhile.
	ErrChanged = errors.New("IIS was changed by somebody else meanwhile")
)

// System is the server: every read and write outside the state file.
type System interface {
	// Locked runs f while no other agent process on this machine does.
	Locked(ctx context.Context, f func() error) error
	Facts() (Facts, error)
	// ReadConfig returns applicationHost.config, ErrNoIIS without one.
	ReadConfig() ([]byte, error)
	// ReplaceConfig puts next in place of old, permissions kept. When the
	// file is not old any more, what somebody else wrote stays: ErrChanged. If
	// next was in the file for a moment nevertheless, mend (may be nil) says
	// what is put back for theirs.
	ReplaceConfig(old, next []byte, mend func(theirs []byte) []byte) error
	// CheckConfig asks IIS itself to read the application pools.
	CheckConfig(ctx context.Context) error
	Workers() ([]Worker, error)
	Events(ctx context.Context, since time.Time) ([]Event, error)
	// WatchCrashes calls seen for every worker process that ends badly, and
	// every pool IIS closes for that, as soon as Windows logs it. It returns
	// when ctx ends, or with an error when it cannot (go on) listening.
	WatchCrashes(ctx context.Context, seen func(Event)) error
	// Application reads what the application in dir says about its libraries.
	// Files whose name in bin is not ours are not opened. Nothing is changed.
	Application(dir string, ours func(name string) bool) (AppFiles, error)
	// PoolStates — by iispool.Key; what is not known is left out.
	PoolStates(ctx context.Context) (map[string]PoolState, error)
	// RecyclePool restarts one pool. Only Engine.Recycle calls it.
	RecyclePool(ctx context.Context, pool string) error
}

// PoolState as IIS reports it.
type PoolState string

const (
	Started PoolState = "Started"
	Stopped PoolState = "Stopped"
)

// Package is the .NET instrumentation that comes with the agent.
type Package interface {
	Root() string // folder of all versions
	Home() string // folder of this version; "" = not part of this build
	// Libs — the assemblies in it, by lower-case name.
	Libs(netRelease uint32) (map[string]netasm.Name, error)
	// Occupied — a file in the global assembly cache that is not ours and
	// would be loaded in the place of one of ours; "" = none.
	Occupied(netRelease uint32) (string, error)
	// Ensure unpacks and registers it unless that is done.
	Ensure(ctx context.Context, netRelease uint32) error
	// Shadowing — assemblies that an earlier agent registered for the whole
	// server and that take the place of the applications' own. StopShadowing
	// takes them back.
	Shadowing() ([]string, error)
	StopShadowing(ctx context.Context) error
}

// Options wire the engine to the server.
type Options struct {
	System  System
	Package Package
	// Load reads agent.yaml anew.
	Load func() (*config.Config, error)
	// Intent is what Coremetry says; false = not known (yet).
	Intent                    func() (intent.Intent, bool)
	StateDir, HostID, Machine string
	Log                       *log.Logger
	Events                    *evlog.Log
	Now                       func() time.Time
	Every                     time.Duration // between rounds (5 min)
	Sleep                     func(context.Context, time.Duration) error
}

// PoolStatus is one line of the list.
type PoolStatus struct {
	Name    string
	Sites   []string
	X86     bool
	Service string // service.name it has, or would get
	// Selected in agent.yaml. A pool Coremetry switched off is selected too;
	// its Reason says so.
	Selected bool
	State    State
	Reason   Reason // also for a pool that is not selected: why it cannot be
	// Notes — what the look at its applications found besides the Reason: it
	// does not stand in the way of tracing. Only in Look, or when the pool is
	// written in this round.
	Notes []string
	// Written — its variables are in applicationHost.config.
	Written   bool
	WrittenAt time.Time // of the last change to the pool, also of taking back
	// Guarded — the recycle setting written with them is still there.
	Guarded bool
	Workers int // running processes
	// Restart — what was written, or taken back, waits for the pool to
	// restart. Recycle takes only these.
	Restart bool
	Run     PoolState // only in Look; "" = not known
}

// Selectable — could the pool be traced if it were selected?
func (p PoolStatus) Selectable() bool { return p.State != Blocked }

// Report is the state of all pools of the server.
type Report struct {
	Pools []PoolStatus
	// Server — why nothing can be traced on this server at all.
	Server Reason
	// Missing — named in agent.yaml, not on this server.
	Missing []string
	// Unread — IIS may not have read the last change. Until it has, no
	// recycle setting is taken away and Recycle refuses.
	Unread bool
	// Shadowed — these pools hold on to what an earlier agent registered for
	// the whole server, see unshadow. Only in Look.
	Shadowed []string
}

// Pool finds one by name; case does not matter.
func (r Report) Pool(name string) (PoolStatus, bool) {
	for _, p := range r.Pools {
		if iispool.Key(p.Name) == iispool.Key(name) {
			return p, true
		}
	}
	return PoolStatus{}, false
}

// SameName groups the selected pools that share a service name. That may be
// intended (one application, two pools), so it is only worth a hint.
func (r Report) SameName() [][]string {
	by := map[string][]string{}
	var order []string
	for _, p := range r.Pools {
		if p.Selected {
			if by[p.Service] == nil {
				order = append(order, p.Service)
			}
			by[p.Service] = append(by[p.Service], p.Name)
		}
	}
	var out [][]string
	for _, n := range order {
		if len(by[n]) > 1 {
			out = append(out, by[n])
		}
	}
	return out
}

// Engine — safe for concurrent use.
type Engine struct {
	o    Options
	kick chan struct{}

	mu       sync.Mutex
	selected bool // agent.yaml chose a pool when it could last be read
	last     Report
	err      error
	lines    map[string]string // last logged state per pool
	quiet    time.Time         // no write before, see write
	retry    time.Time         // no rewrite before, see confirm

	// See rescue.go.
	recent []Event              // crashes the watcher has seen
	urgent time.Time            // a rescue was asked for then, zero = none
	tried  map[string]time.Time // by pool: the write it was asked for
	cancel context.CancelFunc   // of the round that Run has under way
}

// New prepares the engine; it touches nothing.
func New(o Options) *Engine {
	if o.Log == nil {
		o.Log = log.New(io.Discard, "", 0)
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Every <= 0 {
		o.Every = 5 * time.Minute
	}
	if o.Sleep == nil {
		o.Sleep = sleep
	}
	if o.Intent == nil {
		o.Intent = func() (intent.Intent, bool) { return intent.Intent{}, true }
	}
	return &Engine{o: o, kick: make(chan struct{}, 1), lines: map[string]string{}, tried: map[string]time.Time{}}
}

// Kick asks for a round now; it never blocks.
func (e *Engine) Kick() {
	select {
	case e.kick <- struct{}{}:
	default:
	}
}

// Run keeps the pools as agent.yaml and Coremetry want them until ctx ends.
// It has a round every five minutes, when kicked, and right after a crash of a
// traced pool: IIS closes a pool after five crashes in five minutes, and by
// then the variables must be gone (tripped). The crash that is one too many
// does not wait for a round, see rescue.
func (e *Engine) Run(ctx context.Context) {
	ctx, cancel := context.WithCancel(ctx)
	var watch sync.WaitGroup
	watch.Go(func() { e.watch(ctx) })
	defer func() { cancel(); watch.Wait() }()
	t := time.NewTicker(e.o.Every)
	defer t.Stop()
	for {
		if err := e.turn(ctx); errors.Is(err, ErrUnsupported) {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-e.kick:
		}
	}
}

// watch listens for crashes until ctx ends. Without it the net is as slow as
// the rounds, so it is tried again. It runs from the start, also while no pool
// is selected: "pools select -recycle-pools" may put the first one to work long
// before the next round reads agent.yaml.
func (e *Engine) watch(ctx context.Context) {
	said := ""
	for {
		err := e.o.System.WatchCrashes(ctx, e.crashed)
		if ctx.Err() != nil || errors.Is(err, ErrUnsupported) {
			return
		}
		if text := fmt.Sprintf("crashes are noticed only every %s: %v", e.o.Every, err); text != said {
			said = text
			e.o.Log.Printf("iis-tracing: %s", text)
		}
		if sleep(ctx, e.o.Every) != nil {
			return
		}
	}
}

// crashed asks for a round when a pool that has our variables is in trouble,
// and for a rescue when that was one crash too many. They decide; pools that
// are none of our business cause no work.
func (e *Engine) crashed(ev Event) {
	seen := e.remember(ev)
	b, err := os.ReadFile(filepath.Join(e.o.StateDir, stateFile))
	if errors.Is(err, os.ErrNotExist) {
		return
	}
	var s saved
	if err != nil || json.Unmarshal(b, &s) != nil { // just being replaced: the round reads it under the lock
		e.Kick()
		return
	}
	for _, rs := range []records{s.Pools, s.Next} {
		// Halted: it was to be taken back already and that failed. Trying
		// again on every crash would not help.
		if r := rs[iispool.Key(ev.Pool)]; r.written() && r.Halt == nil {
			// A pool that IIS has closed starts nothing: no hurry.
			if _, bad := tripped(seen, ev.Pool, r.counts(), r.Old); bad && ev.ID != evDisabled {
				e.hurry(ev.Pool, r.counts())
			}
			e.Kick()
			return
		}
	}
}

// guarded — a defect here must not take the agent down.
func (e *Engine) guarded(ctx context.Context) (r Report, err error) {
	defer e.caught(&err)
	return e.Reconcile(ctx)
}

// caught is to be deferred.
func (e *Engine) caught(err *error) {
	if p := recover(); p != nil {
		*err = fmt.Errorf("internal error: %v", p)
		e.o.Log.Printf("iis-tracing: %v\n%s", *err, debug.Stack())
		e.note(Report{}, *err)
	}
}

// Reconcile does one round: it writes what is missing, takes back what is no
// longer wanted, and never restarts a pool. On an error nothing was changed
// and the report is empty.
func (e *Engine) Reconcile(ctx context.Context) (Report, error) { return e.reconcile(ctx, nil) }

// Selected is Reconcile after the operator has chosen these pools (again):
// one that was taken back after crashes, or whose variables were deleted by
// hand, gets another try. agent.yaml must hold the choice already.
func (e *Engine) Selected(ctx context.Context, pools []string) (Report, error) {
	return e.reconcile(ctx, append([]string{}, pools...))
}

func (e *Engine) reconcile(ctx context.Context, again []string) (Report, error) {
	var rep Report
	if err := e.unshadow(ctx); ctx.Err() == nil {
		e.say("cache", err, "OpenTelemetry assemblies of an earlier version stay in the global assembly cache: ")
	}
	if cfg, err := e.o.Load(); err == nil && !cfg.Tracing.Any() && !e.used() {
		e.choice(cfg)
		e.note(rep, nil)
		return rep, nil // never used on this server: not even a look at IIS
	}
	err := e.o.System.Locked(ctx, func() (err error) {
		for range 3 {
			if rep, err = e.round(ctx, again); !errors.Is(err, ErrChanged) {
				return err
			}
		}
		return err
	})
	if err != nil {
		rep = Report{}
	}
	if ctx.Err() == nil {
		e.note(rep, err)
	}
	return rep, err
}

// used — were pools ever changed here?
func (e *Engine) used() bool {
	_, err := os.Stat(filepath.Join(e.o.StateDir, stateFile))
	return !errors.Is(err, os.ErrNotExist)
}

func (e *Engine) choice(cfg *config.Config) {
	e.mu.Lock()
	e.selected = cfg.Tracing.Any()
	e.mu.Unlock()
}

// Look reports every pool of the server without changing anything. For a pool
// that is not selected, Reason says what stands against it.
func (e *Engine) Look(ctx context.Context) (Report, error) {
	var rep Report
	err := e.o.System.Locked(ctx, func() error {
		cfg, err := e.o.Load()
		if err != nil {
			return err
		}
		s, err := e.scene(ctx, cfg, true)
		if err != nil {
			return err
		}
		if s.done() {
			rep = s.rep
			return nil
		}
		ds := s.decide()
		_, _, failed := s.w.apply(s.src, ds)
		rep = s.w.report(s.w.records, ds, failed, true)
		if dlls, err := e.o.Package.Shadowing(); err == nil && len(dlls) > 0 {
			rep.Shadowed = e.shadowed(s.pools, s.w.records, s.w.workers, s.w.facts.NetRelease)
		}
		states, err := e.o.System.PoolStates(ctx)
		if err != nil {
			e.o.Log.Printf("iis-tracing: pool states unknown: %v", err)
		}
		for i := range rep.Pools {
			rep.Pools[i].Run = states[iispool.Key(rep.Pools[i].Name)]
		}
		return nil
	})
	return rep, err
}

// scene is what one round sees.
type scene struct {
	w     world
	src   []byte
	pools []iispool.Pool
	state saved
	dirty bool // the books differ from the state file
	rep   Report
	quick bool      // see rescue
	wrote time.Time // when applicationHost.config was replaced, zero = not
}

func (s *scene) done() bool { return !s.rep.Server.None() }

func (s *scene) decide() []decision {
	ds := make([]decision, len(s.pools))
	for i, p := range s.pools {
		ds[i] = s.w.decide(p)
	}
	return ds
}

// scene reads everything. cfg nil: only the books and applicationHost.config
// count (TakeBackAll). look: change nothing and do not wait.
func (e *Engine) scene(ctx context.Context, cfg *config.Config, look bool) (*scene, error) {
	st, moved, err := load(e.o.StateDir, e.o.HostID, e.o.Machine)
	if err != nil {
		return nil, fmt.Errorf("state: %w", err)
	}
	if moved != nil {
		e.o.Log.Printf("iis-tracing: %v", moved)
	}
	s := &scene{}
	s.w = world{root: e.o.Package.Root(), home: e.o.Package.Home(), records: st.Pools}
	if s.w.facts, err = e.o.System.Facts(); err != nil {
		return nil, fmt.Errorf("server not readable: %w", err)
	}
	s.w.server = s.w.facts.Host
	if cfg != nil {
		s.w.tracing, s.w.port, s.w.otlp = cfg.Tracing, cfg.Receivers.OTLPHTTPPort, cfg.Receivers.OTLP == config.OTLPOn
		if cfg.HostName != "" {
			s.w.server = cfg.HostName
		}
	}
	if why := closed(s.w.facts); !why.None() {
		s.rep.Server = why
		return s, nil
	}
	if !look {
		e.confirm(ctx, &st)
	}
	s.state, s.w.unread, s.w.now = st, !st.Unread.IsZero(), e.o.Now()
	if s.src, err = e.o.System.ReadConfig(); err != nil {
		return nil, err
	}
	if s.pools, s.w.defaultsEnv, err = iispool.Pools(s.src); err != nil {
		return nil, fmt.Errorf("applicationHost.config: %w", err)
	}
	s.w.records = settleState(s.src, s.pools, st, s.w.now)
	s.dirty = st.Next != nil
	s.w.workers, err = e.o.System.Workers()
	if cfg == nil {
		if s.w.hidden = err != nil; s.w.hidden {
			e.o.Log.Printf("iis-tracing: worker processes unknown: %v", err)
		}
		return s, nil
	}
	if err != nil {
		return nil, fmt.Errorf("worker processes: %w", err)
	}
	s.w.intent, s.w.known = e.o.Intent()
	s.w.look = func(a iispool.App) (AppFiles, Libs, error) {
		if err := ctx.Err(); err != nil { // write will not write then
			return AppFiles{}, nil, err
		}
		return e.look(a, s.w.facts.NetRelease)
	}
	since, traced := s.w.now, cfg.Tracing.Any()
	for _, r := range s.w.records {
		if r.written() {
			traced = true
			if t := r.counts(); t.Before(since) {
				since = t
			}
		}
	}
	if traced {
		if old := s.w.now.Add(-eventsBack); since.Before(old) {
			since = old
		}
		if s.w.events, err = e.o.System.Events(ctx, since); err != nil {
			if ctx.Err() != nil { // told to stop: that says nothing about the log
				return nil, ctx.Err()
			}
			// Taking back must still work; only nothing new without the net.
			s.w.blind = true
			e.o.Log.Printf("iis-tracing: crashes unknown, event log not readable: %v", err)
		}
	}
	return s, nil
}

// look reads one application, and what our package holds against it.
func (e *Engine) look(a iispool.App, netRelease uint32) (AppFiles, Libs, error) {
	if a.Dir == "" {
		return AppFiles{}, nil, errors.New("yolu applicationHost.config'te yok")
	}
	libs, err := e.o.Package.Libs(netRelease)
	if err != nil {
		return AppFiles{}, nil, fmt.Errorf("izleme paketi okunamadı: %w", err)
	}
	f, err := e.o.System.Application(a.Dir, Libs(libs).has)
	if err != nil {
		return f, libs, err
	}
	if f.Occupied, err = e.o.Package.Occupied(netRelease); err != nil {
		err = fmt.Errorf("ortak kitaplık klasörü (GAC) okunamadı: %w", err)
	}
	return f, libs, err
}

// unshadow takes back what agents up to v0.10.2734 registered for the whole
// server although it takes the place of the applications' own libraries: an
// application that is not traced at all broke by that. A pool in shadowed
// would break the other way round, at once; then everything stays.
func (e *Engine) unshadow(ctx context.Context) error {
	if dlls, err := e.o.Package.Shadowing(); err != nil || len(dlls) == 0 {
		return err
	}
	return e.o.System.Locked(ctx, func() error {
		st, _, err := load(e.o.StateDir, e.o.HostID, e.o.Machine)
		if err != nil {
			return fmt.Errorf("state: %w", err)
		}
		f, err := e.o.System.Facts()
		if err != nil {
			return err
		}
		if why := closed(f); !why.None() {
			return errors.New(why.Text)
		}
		src, err := e.o.System.ReadConfig()
		if err != nil && !errors.Is(err, ErrNoIIS) {
			return err
		}
		if err == nil {
			pools, _, err := iispool.Pools(src)
			if err != nil {
				return err
			}
			ws, err := e.o.System.Workers()
			if err != nil {
				return fmt.Errorf("worker processes: %w", err)
			}
			if held := e.shadowed(pools, settleState(src, pools, st, e.o.Now()), ws, f.NetRelease); held != nil {
				return fmt.Errorf("the applications of %q run with them now (docs/agent/windows-agent-iis-izleme.md)", held)
			}
		}
		if err := e.o.Package.StopShadowing(ctx); err != nil {
			return err
		}
		e.o.Log.Printf("iis-tracing: OpenTelemetry assemblies of an earlier version taken out of the global assembly cache; an application that failed because of them needs a restart of its pool")
		return nil
	})
}

// shadowed names the pools whose applications bring an OpenTelemetry of their
// own and run, or will start, with our profiler: an earlier agent chose them,
// and they work only with the copies in the cache. Without those they answer
// 500 at once, until they are restarted (measured).
func (e *Engine) shadowed(pools []iispool.Pool, books records, ws []Worker, netRelease uint32) (names []string) {
	for _, p := range pools {
		if !books[iispool.Key(p.Name)].written() &&
			!slices.ContainsFunc(of(ws, p.Name), func(w Worker) bool { return w.Err != "" || loaded(w.Modules, nativeDLL) }) {
			continue
		}
		if slices.ContainsFunc(p.Apps, func(a iispool.App) bool {
			f, _, err := e.look(a, netRelease)
			return err != nil || f.ownOpenTelemetry()
		}) {
			names = append(names, p.Name)
		}
	}
	return names
}

// eventsBack — how far back a round looks for crashes. Longer than any pause
// between two rounds of a running agent, and than a weekend of a stopped one.
const eventsBack = 7 * 24 * time.Hour

func sameRecords(a, b records) bool {
	x, err1 := json.Marshal(a)
	y, err2 := json.Marshal(b)
	return err1 == nil && err2 == nil && bytes.Equal(x, y)
}

// round is one pass under the lock.
func (e *Engine) round(ctx context.Context, again []string) (Report, error) {
	cfg, err := e.o.Load()
	if err != nil {
		return Report{}, fmt.Errorf("agent.yaml not readable, nothing changed: %w", err)
	}
	e.choice(cfg)
	s, err := e.scene(ctx, cfg, false)
	if err != nil {
		if errors.Is(err, ErrNoIIS) && !cfg.Tracing.Any() {
			err = nil
		}
		return Report{}, err
	}
	if s.done() {
		return s.rep, nil
	}
	for _, n := range again {
		if r := s.w.records[iispool.Key(n)]; r != nil && r.Halt != nil {
			r.Halt, r.Unsaid, s.dirty = nil, false, true
			if r.written() { // still there although it was to go: judge it from now on
				r.wrote(s.w.now)
			}
		}
	}
	ds := s.decide()
	if slices.ContainsFunc(ds, func(d decision) bool { return d.step == add || d.step == update }) {
		if err := e.o.Package.Ensure(ctx, s.w.facts.NetRelease); err != nil {
			if ctx.Err() != nil {
				return Report{}, ctx.Err()
			}
			e.o.Log.Printf("iis-tracing: .NET instrumentation not installed: %v", err)
			for i := range ds {
				if ds[i].step == add || ds[i].step == update {
					ds[i].step, ds[i].why = leave, Reason{codePackage, ".NET izleme paketi kurulamadı: " + err.Error()}
				}
			}
		}
	}
	out, next, failed := s.w.apply(s.src, ds)
	if err := e.write(ctx, s, out, next, ds); err != nil {
		return Report{}, err
	}
	rep := s.w.report(next, ds, failed, false)
	for _, d := range ds {
		still := next[iispool.Key(d.pool.Name)].written()
		if d.halt && !still && !s.wrote.IsZero() {
			if last := lastCrash(s.w.events, d.pool.Name); !last.IsZero() {
				e.o.Log.Printf("iis-tracing: %s: variables taken out %s after the last crash, by a round", d.pool.Name, ms(last, s.wrote))
			}
		}
		e.warn(d, still)
	}
	return rep, nil
}

// codePackage — our own installation failed, the pool is fine.
const codePackage = "paket-kurulamadı"

// refused — IIS did not accept the file; the old one is back.
const refused = "iis-reddetti"

// errUnread — Windows itself says IIS could not read the file, twice.
var errUnread = errors.New("IIS could not read applicationHost.config after a change (WAS 5053/5172)")

// confirm makes sure that IIS has read the last write: it gives it settle,
// asks the event log, and if IIS missed it writes the same bytes once more. As
// long as it cannot tell, st.Unread stays, and with it every recycle setting.
func (e *Engine) confirm(ctx context.Context, st *saved) {
	if st.Unread.IsZero() {
		return
	}
	err := e.confirmed(ctx, st)
	if err == nil || ctx.Err() != nil {
		return
	}
	e.o.Log.Printf("iis-tracing: last change not confirmed, no recycle setting is taken away: %v", err)
	if errors.Is(err, errUnread) {
		e.o.Events.Warning("tracing-unread", evlog.IDTracing, "coremetry-agent: "+err.Error()+". The pools keep running; see the WAS entries in the System log.")
	}
}

func (e *Engine) confirmed(ctx context.Context, st *saved) error {
	for again := false; ; again = true {
		if err := e.o.Sleep(ctx, st.Unread.Add(settle).Sub(e.o.Now())); err != nil {
			return err
		}
		events, err := e.o.System.Events(ctx, st.Unread)
		if err != nil {
			return fmt.Errorf("event log not readable: %w", err)
		}
		if !missed(events, st.Unread) {
			was := st.Unread
			st.Unread = time.Time{}
			if err := save(e.o.StateDir, *st); err != nil {
				st.Unread = was
				return err
			}
			return nil
		}
		if again {
			e.retry = e.o.Now().Add(time.Hour) // not every five minutes
		}
		if e.o.Now().Before(e.retry) {
			return errUnread
		}
		src, err := e.o.System.ReadConfig()
		if err != nil {
			return err
		}
		t := e.o.Now()
		if err := e.o.System.ReplaceConfig(src, src, nil); err != nil {
			return err
		}
		st.rewritten(t, time.Time{})
		if err := save(e.o.StateDir, *st); err != nil {
			return err
		}
	}
}

// accepted asks IIS to read the changed file. One failure may be the tool's;
// putting the old file back for nothing would change the pools again.
func (e *Engine) accepted(ctx context.Context) error {
	for try := 1; ; try++ {
		err := e.o.System.CheckConfig(ctx)
		if err == nil || try == 3 {
			return err
		}
		if e.o.Sleep(ctx, 2*time.Second) != nil {
			return err
		}
	}
}

// write brings the new text and the books to disk: what is about to happen
// first, then applicationHost.config, then what has happened. An agent that
// dies in between leaves a state settleState can read.
func (e *Engine) write(ctx context.Context, s *scene, out []byte, next records, ds []decision) error {
	st := saved{HostID: e.o.HostID, Machine: e.o.Machine, Unread: s.state.Unread}
	books := func(now, then records) error {
		st.Pools, st.Next = now, then
		if err := save(e.o.StateDir, st); err != nil {
			return fmt.Errorf("state not written: %w", err)
		}
		return nil
	}
	if bytes.Equal(out, s.src) {
		if s.dirty || !sameRecords(s.state.Pools, next) {
			return books(next, nil)
		}
		return nil
	}
	if e.o.Now().Before(e.quiet) {
		return errors.New("IIS refused the last change; the next try is within the hour")
	}
	// A file IIS cannot read already is not ours to change, and it would
	// make the check below meaningless. A rescue has no time for that; should
	// the check fail there, the old file comes back and is asked about then.
	if !s.quick {
		if err := e.o.System.CheckConfig(ctx); err != nil {
			return fmt.Errorf("IIS cannot read its own configuration, nothing changed: %w", err)
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := e.stillIdle(ds); err != nil {
		return err
	}
	// Unpacking the package may have taken minutes since the round began: the
	// time of the write is now. The pools of an unread write get it as well.
	before, now := st.Unread, e.o.Now()
	if before.IsZero() {
		st.Unread = s.w.now
	}
	st.Pools, st.Next = nil, next
	st.rewritten(now, s.w.now)
	if err := books(s.w.records, next); err != nil {
		return err
	}
	mend := func(theirs []byte) []byte {
		pools, _, err := iispool.Pools(theirs)
		if err != nil {
			return theirs
		}
		w := s.w
		w.now = e.o.Now()
		text, back := w.wayBack(out, theirs, settleState(theirs, pools, saved{Pools: s.w.records}, w.now))
		stand(back, ds)
		if err := books(next, back); err != nil { // the pools must not restart, whatever the books say
			e.o.Log.Printf("iis-tracing: %v", err)
		}
		return text
	}
	if err := e.o.System.ReplaceConfig(s.src, out, mend); err != nil {
		return err // Next stays on the books: the file tells the next round what happened
	}
	s.wrote = e.o.Now()
	// From here on it is finished, also when the agent is told to stop.
	stop := ctx
	ctx = context.WithoutCancel(ctx)
	bad := e.accepted(ctx)
	if bad == nil {
		if err := books(next, nil); err != nil {
			return err
		}
		e.retry = time.Time{}
		if s.quick { // the round after it does that; the next pool may be waiting
			return nil
		}
		e.confirm(stop, &st) // told to stop: the next round goes on with it
		s.w.unread = !st.Unread.IsZero()
		return nil
	}
	e.quiet = e.o.Now().Add(time.Hour) // not again every five minutes
	text, back := s.src, s.w.records.clone()
	if events, err := e.o.System.Events(ctx, now); err == nil && missed(events, now) {
		st.Unread = before // IIS never read it: for IIS nothing changes
	} else {
		// IIS may well have read the file, and only the check failed: a slow
		// server is enough. Without the recycle setting, taking the variables
		// out again would restart every pool just written.
		w := s.w
		w.now = e.o.Now()
		text, back = w.wayBack(out, s.src, back)
		if st.Unread = before; before.IsZero() {
			st.Unread = now
		}
		st.Pools, st.Next = nil, back
		st.rewritten(w.now, w.now)
	}
	for _, d := range ds {
		if d.step == add || d.step == update {
			back.at(d.pool.Name).Halt = &Reason{refused, "IIS değişen ayarı kabul etmedi, eski ayar geri kondu"}
		}
	}
	stand(back, ds)
	lost := books(next, back)
	if err := e.o.System.ReplaceConfig(out, text, nil); err != nil {
		// Next stays on the books: the next round finds out what is there.
		e.o.Events.Error("tracing-restore", evlog.IDTracing, fmt.Sprintf(
			"coremetry-agent: IIS does not accept applicationHost.config after a change (%v) and the previous file could not be put back (%v). Check the file.", bad, err))
		return fmt.Errorf("IIS refuses the changed file: %w; previous file NOT restored: %w", bad, err)
	}
	if s.quick && e.o.System.CheckConfig(ctx) != nil {
		e.quiet = time.Time{} // IIS cannot read theirs either: it was not the change
	}
	return errors.Join(fmt.Errorf("IIS refuses the changed file, the previous one is back: %w", bad), lost, books(back, nil))
}

// stand — the change is undone, the crashes behind it happened: the next write
// that works takes these pools back. Going back has set the time of their last
// write to now, so nobody would count the crashes again.
func stand(back records, ds []decision) {
	for _, d := range ds {
		if r := back[iispool.Key(d.pool.Name)]; d.halt && r != nil {
			why := d.why
			r.Halt, r.Unsaid = &why, true
		}
	}
}

// stillIdle — a pool that loses its variables without the recycle setting
// has no process, still. Else the round begins anew.
func (e *Engine) stillIdle(ds []decision) error {
	if !slices.ContainsFunc(ds, func(d decision) bool { return d.idle }) {
		return nil
	}
	ws, err := e.o.System.Workers()
	if err != nil {
		return fmt.Errorf("worker processes: %w", err)
	}
	for _, d := range ds {
		if d.idle && len(of(ws, d.pool.Name)) > 0 {
			return fmt.Errorf("%w (the pool %q has just started)", ErrChanged, d.pool.Name)
		}
	}
	return nil
}

// report describes the pools with the books rs. all: also say what stands
// against pools nobody selected.
func (w world) report(rs records, ds []decision, failed map[string]Reason, all bool) Report {
	rep := Report{Server: unfit(w.facts, w.defaultsEnv), Unread: w.unread}
	for _, d := range ds {
		k := iispool.Key(d.pool.Name)
		r := rs[k]
		ws := of(w.workers, d.pool.Name)
		p := PoolStatus{Name: d.pool.Name, Sites: d.pool.Sites, X86: d.pool.X86, Service: d.service, Workers: len(ws),
			Selected: w.tracing.Selects(d.pool.Name), State: NotTraced, Reason: d.why, Notes: d.notes, Written: r.written(), Guarded: r.guarded()}
		if p.Written {
			p.Service = r.value(varService)
		}
		if r != nil && r.Change != nil {
			p.WrittenAt = r.Written
		}
		bad, isBad := failed[k]
		running := slices.ContainsFunc(ws, func(x Worker) bool { return loaded(x.Modules, nativeDLL) && d.foreign == "" })
		switch {
		case p.Written && isBad:
			p.State, p.Reason = Failed, bad
		case isBad:
			p.State, p.Reason = Blocked, bad
		case p.Written:
			st, why := evidence(ws, r.Written, r.Replaced, w.now)
			if p.State = st; p.Reason.None() {
				p.Reason = why
			}
		case p.Selected && r != nil && r.Halt != nil:
			p.State, p.Reason = TakenBack, *r.Halt
		case d.chosen && d.why.Code == codePackage:
			p.State = Failed
		case d.chosen && !d.why.None():
			p.State = Blocked
		case running:
			p.State, p.Reason = Waiting, Reason{"geri-alındı", "geri alındı; havuz yeniden başlayınca izleme biter"}
		case all && !p.Selected:
			if why := w.against(d.pool, &record{}, d.foreign); !why.None() && why.Code != codeUnknown {
				p.State, p.Reason = Blocked, why
			} else if why, notes := w.apps(d.pool); !why.None() {
				p.State, p.Reason = Blocked, why
			} else {
				p.Notes = notes
			}
		}
		if all && p.Written {
			// It runs as it is: what is found now is said and nothing is taken
			// back for it.
			why, notes := w.apps(d.pool)
			if p.Notes = notes; !why.None() {
				p.Notes = append(p.Notes, why.Text)
			}
		}
		if r != nil && r.Unsure && !p.Written && p.State == NotTraced && p.Reason.None() {
			p.Reason = unsure
		}
		p.Restart = r != nil && r.Change != nil && (p.Selected || !p.Written) && p.State != Active && len(ws) > 0 && !restarted(ws, r.Written)
		rep.Pools = append(rep.Pools, p)
	}
	if w.tracing != nil {
		for _, n := range w.tracing.Pools.Names {
			if _, ok := rep.Pool(n); !ok {
				rep.Missing = append(rep.Missing, n)
			}
		}
	}
	return rep
}

// say logs a trouble once, until it changes. key is not that of a pool.
func (e *Engine) say(key string, err error, before string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	text := ""
	if err != nil && !errors.Is(err, ErrUnsupported) {
		text = before + err.Error()
	}
	if e.lines[key] != text {
		if e.lines[key] = text; text != "" {
			e.o.Log.Printf("iis-tracing: %s", text)
		}
	}
}

// note keeps the outcome for Summary and logs what is new.
func (e *Engine) note(rep Report, err error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if errors.Is(err, ErrUnsupported) {
		return
	}
	line := func(key, text string) { // keys of pools start with a slash
		if e.lines[key] != text {
			e.lines[key] = text
			if text != "" {
				e.o.Log.Printf("iis-tracing: %s", text)
			}
		}
	}
	if err != nil {
		e.err = err
		line("", "round failed: "+err.Error())
		return // the last known state stays
	}
	e.last, e.err = rep, nil
	line("", rep.Server.Text)
	missing := ""
	if len(rep.Missing) > 0 {
		missing = fmt.Sprintf("selected, but not on this server: %q", rep.Missing)
	}
	line("missing", missing)
	for _, p := range rep.Pools {
		if !p.Selected && !p.Written && p.State == NotTraced && p.Reason.None() && e.lines["/"+p.Name] == "" {
			continue
		}
		text := fmt.Sprintf("%s: %s", p.Name, p.State)
		if p.Written {
			text += " (service.name " + p.Service + ")"
		}
		if !p.Reason.None() {
			text += ": " + p.Reason.Text
		}
		line("/"+p.Name, text)
		if len(p.Notes) > 0 {
			line("/"+p.Name+"/note", p.Name+": "+strings.Join(p.Notes, "; "))
		}
	}
}

// Summary is the one line for the health report.
type Summary struct {
	Healthy bool
	Text    string
	Error   string
}

// Summary of the last round; false = nothing is selected, nothing to say.
func (e *Engine) Summary() (Summary, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return summarize(e.last, e.err, e.selected)
}

func summarize(rep Report, err error, selected bool) (Summary, bool) {
	s := Summary{Healthy: true}
	count := map[State]int{}
	n := 0
	for _, p := range rep.Pools {
		if !p.Selected && !(p.Written && p.State == Failed) {
			continue
		}
		n++
		count[p.State]++
		if p.State == Failed || p.State == TakenBack {
			s.Healthy = false
			if s.Error == "" {
				s.Error = p.Name + ": " + p.Reason.Text
			}
		}
	}
	if n == 0 && !selected {
		return Summary{}, false
	}
	var parts []string
	for _, st := range []State{Active, Waiting, Failed, TakenBack, Blocked, NotTraced} {
		if c := count[st]; c > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", c, st))
		}
	}
	s.Text = strings.Join(parts, ", ")
	switch {
	case !rep.Server.None():
		s.Text = rep.Server.Text
	case n == 0 && err != nil:
		s.Text = "durum okunamadı"
	case n == 0:
		s.Text = "seçilen havuzlar bu sunucuda yok"
	default:
		s.Text = fmt.Sprintf("%d havuz: %s", n, s.Text)
		if m := len(rep.Missing); m > 0 {
			s.Text += fmt.Sprintf("; %d seçili havuz bu sunucuda yok", m)
		}
	}
	if rep.Unread {
		s.Healthy = false
		if s.Error == "" {
			s.Error = "IIS'in son ayar değişikliğini okuduğu doğrulanamadı"
		}
	}
	if err != nil {
		s.Healthy, s.Error = false, err.Error()
	}
	return s, true
}
