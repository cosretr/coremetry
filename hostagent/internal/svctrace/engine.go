// Package svctrace switches an OpenTelemetry agent on and off for the Windows
// services chosen in agent.yaml (docs/agent/windows-agent-design.md K4). It
// writes nothing but the variables of the chosen service itself
// (Services\<name>\Environment) and never starts, stops or restarts one: what
// it wrote counts from the service's own next start. It keeps what was there,
// can bring it back byte for byte, and takes its part out by itself when the
// service does not run with it. Decisions are pure (env.go, facts.go,
// plan.go, state.go), the rules of each language are behind language
// (language.go, java.go, framework.go); this file does the work around them, System touches
// Windows. Its sister for IIS application pools is package tracing.
package svctrace

import (
	"context"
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
	"github.com/cilcenk/coremetry/hostagent/internal/tracing"
)

// ErrChanged — somebody else wrote the variables of the service meanwhile.
var ErrChanged = errors.New("the variables of the service were changed by somebody else meanwhile")

// System is the server: every read and write outside the state file. It has
// no way to start or stop a service.
type System interface {
	// Locked runs f while no other agent process on this machine does; dir is
	// the folder for the lock.
	Locked(ctx context.Context, dir string, f func() error) error
	Facts() (Facts, error)
	// Services returns those of names that exist, and with others all others
	// that have a process some language knows.
	Services(ctx context.Context, names []string, others bool) ([]Service, error)
	// Program reads the files of a .NET program; ours says which libraries
	// matter.
	Program(exe string, ours func(name string) bool) (tracing.AppFiles, error)
	// Marked names the services whose variables have text in them.
	Marked(text string) ([]string, error)
	// WriteEnv puts next in the place of old; ErrChanged when old is not there
	// any more. A next that does not exist deletes the value.
	WriteEnv(name string, old, next Value) error
	// Events of the Service Control Manager, only its troubles.
	Events(ctx context.Context, since time.Time) ([]Event, error)
	// Watch calls seen for every new one until ctx ends, or returns an error
	// when it cannot (go on) listening.
	Watch(ctx context.Context, seen func(Event)) error
	// Ended — when did this process end? Zero while it runs, or when nobody
	// can tell any more: the first call must come while it runs.
	Ended(pid uint32, started time.Time) time.Time
}

// Package is the Java agent that comes with this program.
type Package interface {
	Root() string  // folder of all versions
	Jar() string   // this version; "" = not part of this build
	Ensure() error // the file is there, whole, and only administrators can change it
}

// NetPackage is the .NET instrumentation that comes with this program.
type NetPackage interface {
	Root() string // folder of all versions
	Home() string // this version; "" = not part of this build
	// Libs — the assemblies in it, by lower-case name.
	Libs(netRelease uint32) (map[string]netasm.Name, error)
	// Occupied — tracing.Package.
	Occupied(netRelease uint32) (string, error)
	There() bool // it has been unpacked, and not been taken away
	// Unpack puts it in place, whole, where only administrators can change it.
	// It does not touch the global assembly cache.
	Unpack(ctx context.Context) error
}

// Options wire the engine to the server.
type Options struct {
	System  System
	Package Package
	Net     NetPackage
	// Load reads agent.yaml anew.
	Load func() (*config.Config, error)
	// Intent is what Coremetry says; false = not known (yet).
	Intent                    func() (intent.Intent, bool)
	StateDir, HostID, Machine string
	Log                       *log.Logger
	Events                    *evlog.Log
	Now                       func() time.Time
	Every                     time.Duration // between rounds (5 min)
	Trial                     time.Duration // the same while a service is on its first start (30 s)
}

// Status is one line of the list.
type Status struct {
	Name, Display string
	Service       string // service.name it has, or would get
	Selected      bool   // in agent.yaml
	Run           RunState
	Runtime       string // "Java 17.0.9", ".NET Framework 4.8"; "" = no process
	State         State
	Reason        Reason // also for one that is not selected: why it cannot be
	Notes         []string
	Written       bool // its variables are in the registry
	WrittenAt     time.Time
	// Restart — what was written, or taken back, waits for the service's next
	// start.
	Restart bool
	trial   bool
}

// Report is the state of the services that matter here.
type Report struct {
	Services []Status
	Server   Reason   // why nothing can be traced on this server at all
	Missing  []string // named in agent.yaml, not on this server
}

// Service finds one by name; case does not matter.
func (r Report) Service(name string) (Status, bool) {
	for _, s := range r.Services {
		if same(s.Name, name) {
			return s, true
		}
	}
	return Status{}, false
}

// Engine — safe for concurrent use.
type Engine struct {
	o    Options
	kick chan struct{}

	mu       sync.Mutex
	selected bool // agent.yaml chose a service when it could last be read
	last     Report
	err      error
	lines    map[string]string // last logged state per service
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
	if o.Trial <= 0 {
		o.Trial = 30 * time.Second
	}
	if o.Intent == nil {
		o.Intent = func() (intent.Intent, bool) { return intent.Intent{}, true }
	}
	return &Engine{o: o, kick: make(chan struct{}, 1), lines: map[string]string{}}
}

// Kick asks for a round now; it never blocks.
func (e *Engine) Kick() {
	select {
	case e.kick <- struct{}{}:
	default:
	}
}

// Run keeps the services as agent.yaml and Coremetry want them until ctx
// ends. A round comes every five minutes, more often while a service is on its
// first start, when kicked, and right after one of them got into trouble:
// Windows may be about to start it again, and then the variables must be gone.
func (e *Engine) Run(ctx context.Context) {
	ctx, cancel := context.WithCancel(ctx)
	var watch sync.WaitGroup
	watch.Go(func() { e.watch(ctx) })
	defer func() { cancel(); watch.Wait() }()
	for {
		rep, err := e.guarded(ctx)
		if errors.Is(err, ErrUnsupported) {
			return
		}
		wait := e.o.Every
		if slices.ContainsFunc(rep.Services, func(s Status) bool { return s.trial }) {
			wait = min(wait, e.o.Trial)
		}
		t := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-t.C:
		case <-e.kick:
			t.Stop()
		}
	}
}

// watch listens for troubles until ctx ends. Without it the net is as slow as
// the rounds, so it is tried again.
func (e *Engine) watch(ctx context.Context) {
	for {
		err := e.o.System.Watch(ctx, e.trouble)
		if ctx.Err() != nil || errors.Is(err, ErrUnsupported) {
			return
		}
		e.say("watch", fmt.Sprintf("troubles are noticed only every %s: %v", e.o.Every, err))
		select {
		case <-ctx.Done():
			return
		case <-time.After(e.o.Every):
		}
	}
}

// trouble asks for a round when the entry is about a service that has our
// variables. The round decides; others cause no work.
func (e *Engine) trouble(ev Event) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, s := range e.last.Services {
		if s.Written && ev.about(Service{Name: s.Name, Display: s.Display}) {
			e.Kick()
			return
		}
	}
	// A console command may have written it a moment ago.
	if len(e.last.Services) == 0 && e.used() {
		e.Kick()
	}
}

// guarded — a defect here must not take the agent down.
func (e *Engine) guarded(ctx context.Context) (r Report, err error) {
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("internal error: %v", p)
			e.o.Log.Printf("service-tracing: %v\n%s", err, debug.Stack())
			e.note(Report{}, err)
		}
	}()
	return e.Reconcile(ctx)
}

// Reconcile does one round: it writes what is missing and takes back what is
// no longer wanted.
func (e *Engine) Reconcile(ctx context.Context) (Report, error) { return e.reconcile(ctx, nil) }

// Retry is Reconcile after the operator has asked for these services again:
// one that was taken back because it failed gets another try.
func (e *Engine) Retry(ctx context.Context, names []string) (Report, error) {
	return e.reconcile(ctx, names)
}

func (e *Engine) reconcile(ctx context.Context, again []string) (rep Report, err error) {
	if cfg, err := e.o.Load(); err == nil && !cfg.ServiceTracing.Any() && !e.used() {
		e.choice(cfg)
		e.note(rep, nil)
		return rep, nil // never used on this server: not even a look
	}
	err = e.o.System.Locked(ctx, e.o.StateDir, func() (err error) {
		rep, err = e.round(ctx, again)
		return err
	})
	if ctx.Err() == nil {
		e.note(rep, err)
	}
	return rep, err
}

// used — were services ever changed here?
func (e *Engine) used() bool {
	_, err := os.Stat(filepath.Join(e.o.StateDir, stateFile))
	return !errors.Is(err, os.ErrNotExist)
}

func (e *Engine) choice(cfg *config.Config) {
	e.mu.Lock()
	e.selected = cfg.ServiceTracing.Any()
	e.mu.Unlock()
}

// Look reports the selected services and every other one with a Java or .NET process,
// without changing anything. For one that is not selected, Reason says what
// stands against it.
func (e *Engine) Look(ctx context.Context) (Report, error) {
	var rep Report
	err := e.o.System.Locked(ctx, e.o.StateDir, func() error {
		cfg, err := e.o.Load()
		if err != nil {
			return err
		}
		w, st, all, err := e.scene(ctx, cfg, true)
		if err != nil {
			return err
		}
		rep = Report{Server: w.unfit(), Missing: missing(cfg.ServiceTracing, all)}
		for _, s := range all {
			r := st.Services.at(s.Name)
			d := w.decide(s, r)
			if !w.choice.Selects(s.Name) && !r.written() && d.why.None() {
				open := w
				open.choice = &config.ServiceTracing{Services: []string{s.Name}}
				if why := open.decide(s, &record{Name: s.Name}).why; why.Code != codeUnknown {
					d.why = why
				}
			}
			rep.Services = append(rep.Services, w.status(s, r, d))
		}
		return nil
	})
	return rep, err
}

// scene reads everything. cfg nil: only the books and the registry count
// (TakeBackAll). all: also services nobody selected.
func (e *Engine) scene(ctx context.Context, cfg *config.Config, all bool) (w world, st saved, svcs []Service, err error) {
	st, moved, err := load(e.o.StateDir, e.o.HostID, e.o.Machine)
	if err != nil {
		return w, st, nil, fmt.Errorf("state: %w", err)
	}
	if moved != nil {
		e.o.Log.Printf("service-tracing: %v", moved)
	}
	w = world{now: e.o.Now(), packs: map[Kind]pack{
		KindJava:      {root: e.o.Package.Root(), file: e.o.Package.Jar()},
		KindFramework: {root: e.o.Net.Root(), file: e.o.Net.Home()},
	}}
	if w.facts, err = e.o.System.Facts(); err != nil {
		return w, st, nil, fmt.Errorf("server not readable: %w", err)
	}
	w.server, w.files = w.facts.Host, e.programs(w.facts.NetRelease)
	var names []string
	if cfg != nil {
		w.choice, w.port, w.otlp = cfg.ServiceTracing, cfg.Receivers.OTLPHTTPPort, cfg.Receivers.OTLP == config.OTLPOn
		if cfg.HostName != "" {
			w.server = cfg.HostName
		}
		if w.choice != nil {
			names = append(names, w.choice.Services...)
		}
	}
	for _, r := range st.Services {
		names = append(names, r.Name)
	}
	if all || moved != nil { // what is ours without a record
		for _, l := range languages {
			marked, err := e.o.System.Marked(l.mark(w))
			if err != nil {
				return w, st, nil, fmt.Errorf("services: %w", err)
			}
			names = append(names, marked...)
		}
	}
	slices.SortFunc(names, func(a, b string) int { return strings.Compare(iispool.Key(a), iispool.Key(b)) })
	names = slices.CompactFunc(names, same)
	if svcs, err = e.o.System.Services(ctx, names, all && cfg != nil); err != nil {
		return w, st, nil, fmt.Errorf("services: %w", err)
	}
	slices.SortFunc(svcs, func(a, b Service) int { return strings.Compare(iispool.Key(a.Name), iispool.Key(b.Name)) })

	there := map[string]bool{}
	for _, s := range svcs {
		k := iispool.Key(s.Name)
		there[k] = true
		if r := st.Services[k]; r != nil || slices.ContainsFunc(names, func(n string) bool { return same(n, s.Name) }) {
			r = st.Services.at(s.Name)
			r.settle(s.Env, s, w)
			if r.written() && r.Old != nil && r.Old.Ended.IsZero() {
				r.Old.Ended = e.o.System.Ended(r.Old.PID, r.Old.Started)
			}
		}
	}
	for k := range st.Services { // deleted: nothing of ours is left
		if !there[k] {
			delete(st.Services, k)
		}
	}
	if cfg == nil {
		return w, st, svcs, nil
	}
	w.intent, w.known = e.o.Intent()
	p := w.packs[KindJava]
	switch {
	case p.file == "":
		p.broken = "bu ajan derlemesinde yok"
	case !w.facts.Admin: // unfit says so
	case all:
		// A look changes nothing; the file comes with the first write.
	default:
		if e.wanted(w, st, svcs, KindJava) {
			if err := e.o.Package.Ensure(); err != nil {
				p.broken = err.Error()
			}
		}
	}
	w.packs[KindJava] = p
	// The .NET package is large: it comes with the first write, see ready.
	// Here only one that was taken away is put back.
	n := w.packs[KindFramework]
	if n.file == "" {
		n.broken = "bu ajan derlemesinde yok"
	} else if w.facts.Admin && !all && !e.o.Net.There() && slices.ContainsFunc(svcs, func(s Service) bool {
		r := st.Services[iispool.Key(s.Name)]
		return r.written() && r.Change.Kind == KindFramework
	}) {
		if err := e.o.Net.Unpack(ctx); err != nil {
			n.broken = err.Error()
		}
	}
	w.packs[KindFramework] = n
	since, traced := w.now, false
	for _, r := range st.Services {
		if traced = traced || r.written(); r.written() && r.Written.Before(since) {
			since = r.Written
		}
	}
	if traced || w.choice.Any() {
		if old := w.now.Add(-eventsBack); since.Before(old) {
			since = old
		}
		if w.events, err = e.o.System.Events(ctx, since); err != nil {
			// Taking back must still work; only nothing new without the net.
			w.blind = true
			e.o.Log.Printf("service-tracing: troubles unknown, event log not readable: %v", err)
		}
	}
	return w, st, svcs, nil
}

// wanted — is a service of that kind selected or written?
func (e *Engine) wanted(w world, st saved, svcs []Service, k Kind) bool {
	return slices.ContainsFunc(svcs, func(s Service) bool {
		r := st.Services[iispool.Key(s.Name)]
		if !r.written() && !w.choice.Selects(s.Name) {
			return false
		}
		if r == nil {
			r = &record{}
		}
		l := r.language(s)
		return l != nil && l.kind() == k
	})
}

// programs looks at every program once in a round.
func (e *Engine) programs(netRelease uint32) func(string) (tracing.AppFiles, tracing.Libs, error) {
	type answer struct {
		files tracing.AppFiles
		err   error
	}
	seen := map[string]answer{}
	return func(exe string) (tracing.AppFiles, tracing.Libs, error) {
		libs, err := e.o.Net.Libs(netRelease)
		if err != nil {
			return tracing.AppFiles{}, nil, err
		}
		k := strings.ToLower(exe)
		a, ok := seen[k]
		if !ok {
			if a.files, a.err = e.o.System.Program(exe, tracing.Libs(libs).Has); a.err == nil {
				a.files.Occupied, a.err = e.o.Net.Occupied(netRelease)
			}
			seen[k] = a
		}
		return a.files, libs, a.err
	}
}

// ready puts the package that c points to in place, just before c is written.
func (e *Engine) ready(ctx context.Context, c Change) error {
	if c.Kind != KindFramework {
		return nil // Java: scene did
	}
	return e.o.Net.Unpack(ctx)
}

// eventsBack — how far back a round looks for troubles.
const eventsBack = 7 * 24 * time.Hour

func missing(c *config.ServiceTracing, svcs []Service) []string {
	var out []string
	if c != nil {
		for _, n := range c.Services {
			if !slices.ContainsFunc(svcs, func(s Service) bool { return same(s.Name, n) }) {
				out = append(out, n)
			}
		}
	}
	return out
}

// round is one pass under the lock.
func (e *Engine) round(ctx context.Context, again []string) (Report, error) {
	cfg, err := e.o.Load()
	if err != nil {
		return Report{}, fmt.Errorf("agent.yaml not readable, nothing changed: %w", err)
	}
	e.choice(cfg)
	w, st, svcs, err := e.scene(ctx, cfg, false)
	if err != nil {
		return Report{}, err
	}
	rep := Report{Server: w.unfit(), Missing: missing(cfg.ServiceTracing, svcs), Services: []Status{}}
	var errs []error
	for _, s := range svcs {
		r := st.Services.at(s.Name)
		if slices.ContainsFunc(again, func(n string) bool { return same(n, s.Name) }) && r.Halt != nil {
			if r.Halt = nil; r.written() { // still there although it was to go: judge it from now on
				r.Written = w.now
			}
		}
		l := r.language(s)
		if l != nil && r.written() && !r.Proven && proven(l, r, s, w.now) {
			r.Proven = true
		}
		d := w.decide(s, r)
		if d.step == write {
			if err := e.ready(ctx, d.change); err != nil {
				d.step, d.why = leave, Reason{Code: codeFile, Text: l.title() + " izleme dosyası kullanılamıyor: " + err.Error()}
			}
		}
		if err := ctx.Err(); err != nil {
			return rep, errors.Join(err, save(e.o.StateDir, st))
		}
		err := e.carryOut(&s, r, &d, st)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", s.Name, err))
		}
		rep.Services = append(rep.Services, w.status(s, r, d))
		if d.halt {
			msg := "coremetry-agent took its %s tracing out of the Windows service %q and will not try again until it is asked to (coremetry-agent services retry). It did not restart the service. Reason: %s"
			if err != nil {
				msg = "coremetry-agent wants to take its %s tracing out of the Windows service %q and cannot; it tries again every five minutes. Reason: %s"
			}
			e.o.Events.Warning("service-tracing-"+iispool.Key(s.Name), evlog.IDTracing, fmt.Sprintf(msg, l.title(), s.Name, rep.Services[len(rep.Services)-1].Reason.Text))
		}
	}
	return rep, errors.Join(append(errs, save(e.o.StateDir, st))...)
}

// carryOut does what was decided for s and keeps the books: what is about to
// happen first, then the registry, then what has happened. An agent that dies
// in between leaves a state settle can read.
func (e *Engine) carryOut(s *Service, r *record, d *decision, st saved) error {
	if d.resume {
		r.Halt = nil
	}
	if d.halt {
		why := d.why
		r.Halt = &why
	}
	var next Value
	switch d.step {
	case leave:
		return nil
	case takeBack:
		v, err := remove(s.Env, *r.Change)
		if err != nil {
			return e.failed(d, err)
		}
		next, r.Next = v, &Change{Kind: r.Change.Kind, After: v}
	case write:
		next = d.change.After
		c := d.change
		r.Next = &c
		// The process of now has the old variables. When those were ours and
		// not proven yet, its end counts as well.
		if !r.written() || r.Proven {
			r.Old = nil
			if s.PID != 0 {
				r.Old = &process{PID: s.PID, Started: s.Started}
				e.o.System.Ended(s.PID, s.Started) // from now on it is watched
			}
		}
		r.Written, r.AutoName, r.Proven = e.o.Now(), d.auto, false
	}
	if err := save(e.o.StateDir, st); err != nil {
		r.Next = nil
		return e.failed(d, fmt.Errorf("state not written: %w", err))
	}
	if err := e.o.System.WriteEnv(s.Name, s.Env, next); err != nil {
		if errors.Is(err, ErrChanged) {
			r.Next = nil // nothing was written; the next round sees theirs
		}
		return e.failed(d, err)
	}
	s.Env = next
	r.Change, r.Next = r.Next, nil
	if d.step == takeBack {
		r.Change = nil
	}
	return save(e.o.StateDir, st)
}

func (e *Engine) failed(d *decision, err error) error {
	d.step, d.why = leave, Reason{Code: "yazılamadı", Text: "servisin ayarı değiştirilemedi: " + err.Error()}
	return err
}

// status describes a service with what the books say now.
func (w world) status(s Service, r *record, d decision) Status {
	p := Status{Name: s.Name, Display: s.Display, Service: d.service, Selected: w.choice.Selects(s.Name), Run: s.State,
		State: tracing.NotTraced, Reason: d.why, Notes: d.notes, Written: r.written()}
	l := r.language(s)
	old := l != nil && l.runs(w, s)
	if l != nil {
		p.Runtime = l.version(s)
	}
	switch {
	case l == nil:
		p.WrittenAt, p.State = r.Written, tracing.Failed
	case p.Written:
		p.WrittenAt = r.Written
		var why Reason
		p.State, why = evidence(l, r, s, w.now)
		if p.Reason.None() {
			p.Reason = why
		} else if d.why.Code == "yazılamadı" || d.why.Code == "biçim" {
			p.State = tracing.Failed
		}
		p.Restart = s.PID != 0 && !s.Started.After(r.Written)
		p.trial = !r.Proven && s.PID != 0 && s.Started.After(r.Written) && w.now.Sub(s.Started) < 2*proofTime
	case p.Selected && r.Halt != nil:
		p.State, p.Reason, p.Restart = tracing.TakenBack, *r.Halt, old
		if s.State == Stopped {
			p.Reason.Text += "; servis duruyor, siz başlatmalısınız"
		}
	case old:
		p.State, p.Reason, p.Restart = tracing.Waiting, Reason{Code: "geri-alındı", Text: "geri alındı; servis yeniden başlayınca izleme biter"}, true
		if d.chosen && !d.why.None() && l.kind() != KindJava { // Java's list says it as it always did
			p.Reason = Reason{Code: d.why.Code, Text: d.why.Text + "; servis yeniden başlayınca izleme biter"}
		}
	case p.Selected && d.why.Code == codeFile, d.why.Code == "yazılamadı":
		p.State = tracing.Failed
	case !d.why.None() && d.why.Code != tracing.CodeRemoteOff:
		p.State = tracing.Blocked
	}
	return p
}

// Left is a service that could not be brought back to what it was.
type Left struct{ Service, Reason string }

// TakeBackAll takes everything out of the registry again. It needs no
// agent.yaml and restarts nothing: a running service keeps sending until its
// own next restart. Stop the agent service first, or its next round writes
// the services that are still selected again.
func (e *Engine) TakeBackAll(ctx context.Context) (done []string, left []Left, err error) {
	err = e.o.System.Locked(ctx, e.o.StateDir, func() error {
		_, st, svcs, err := e.scene(ctx, nil, true)
		if err != nil {
			return err
		}
		for _, s := range svcs {
			r := st.Services.at(s.Name)
			if r.Next != nil { // settle could not tell, see errKind
				left = append(left, Left{s.Name, errKind.Error()})
				continue
			}
			if !r.written() { // a Halt stays: only the operator asks again
				continue
			}
			d := decision{step: takeBack}
			if err := e.carryOut(&s, r, &d, st); err != nil {
				left = append(left, Left{s.Name, d.why.Text})
				continue
			}
			done = append(done, s.Name)
		}
		return save(e.o.StateDir, st)
	})
	if errors.Is(err, ErrUnsupported) {
		err = nil
	}
	return done, left, err
}

// say logs a line once, until it changes.
func (e *Engine) say(key, text string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.line(key, text)
}

func (e *Engine) line(key, text string) {
	if e.lines[key] != text {
		if e.lines[key] = text; text != "" {
			e.o.Log.Printf("service-tracing: %s", text)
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
	e.err = err
	if err != nil {
		e.line("", "round failed: "+err.Error())
		if rep.Services == nil {
			return // the last known state stays
		}
	} else {
		e.line("", rep.Server.Text)
	}
	e.last = rep
	text := ""
	if len(rep.Missing) > 0 {
		text = fmt.Sprintf("selected, but not on this server: %q", rep.Missing)
	}
	e.line("missing", text)
	for _, s := range rep.Services { // their keys start with a slash
		if !s.Selected && !s.Written && s.State == tracing.NotTraced && e.lines["/"+s.Name] == "" {
			continue
		}
		text := fmt.Sprintf("%s: %s", s.Name, s.State)
		if s.Written {
			text += " (service.name " + s.Service + ")"
		}
		if !s.Reason.None() {
			text += ": " + s.Reason.Text
		}
		if len(s.Notes) > 0 {
			text += "; " + strings.Join(s.Notes, "; ")
		}
		e.line("/"+s.Name, text)
	}
}

// Summary of the last round for the health report; false = nothing is
// selected, nothing to say.
func (e *Engine) Summary() (tracing.Summary, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return summarize(e.last, e.err, e.selected)
}

func summarize(rep Report, err error, selected bool) (tracing.Summary, bool) {
	out := tracing.Summary{Healthy: true}
	count, n := map[State]int{}, 0
	for _, s := range rep.Services {
		if !s.Selected && (!s.Written || s.State != tracing.Failed) {
			continue
		}
		n++
		count[s.State]++
		if s.State == tracing.Failed || s.State == tracing.TakenBack {
			if out.Healthy = false; out.Error == "" {
				out.Error = s.Name + ": " + s.Reason.Text
			}
		}
	}
	if n == 0 && !selected {
		return tracing.Summary{}, false
	}
	var parts []string
	for _, st := range []State{tracing.Active, tracing.Waiting, tracing.Failed, tracing.TakenBack, tracing.Blocked, tracing.NotTraced} {
		if c := count[st]; c > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", c, st))
		}
	}
	switch {
	case !rep.Server.None():
		out.Text = rep.Server.Text
	case n == 0 && err != nil:
		out.Text = "durum okunamadı"
	case n == 0:
		out.Text = "seçilen servisler bu sunucuda yok"
	default:
		out.Text = fmt.Sprintf("%d servis: %s", n, strings.Join(parts, ", "))
		if m := len(rep.Missing); m > 0 {
			out.Text += fmt.Sprintf("; %d seçili servis bu sunucuda yok", m)
		}
	}
	if err != nil {
		out.Healthy, out.Error = false, err.Error()
	}
	return out, true
}
