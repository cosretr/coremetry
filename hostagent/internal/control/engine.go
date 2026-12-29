// Package control runs the Collector under remote management: it applies
// the intent Coremetry sends, watches the result and goes back to the last
// good configuration when it does not work (design docs: opamp-server-design
// §S4 "Coremetry ajanı", windows-agent-design K3 / K13). It knows nothing
// about the connection: without Coremetry it keeps running what it has.
package control

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"maps"
	"reflect"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"github.com/cilcenk/coremetry/hostagent/internal/collectorcfg"
	"github.com/cilcenk/coremetry/hostagent/internal/evlog"
	"github.com/cilcenk/coremetry/hostagent/internal/intent"
	"github.com/cilcenk/coremetry/hostagent/internal/supervisor"
)

// State of the last offered remote config (OpAMP RemoteConfigStatus).
type State string

const (
	Unset    State = ""
	Applying State = "applying"
	Applied  State = "applied"
	Failed   State = "failed"
)

// Remote — which remote config the state is about, and why it failed.
type Remote struct {
	Hash  []byte // as the server sent it
	State State
	Error string
	// Asked grows when Coremetry offers the same config again although it was
	// answered: the answer got lost and is sent once more.
	Asked int
}

// rejected marks a failure that is the fault of the settings. It stands for
// this run of the agent; every other failure (a locked file, a full disk, a
// refused Collector binary) is tried again.
type rejected struct{ error }

func (r rejected) Unwrap() error { return r.error }

// Rejected wraps err as the fault of the settings.
func Rejected(err error) error { return rejected{err} }

// IsRejected — err speaks against the settings.
func IsRejected(err error) bool { return errors.As(err, new(rejected)) }

// Health component names.
const (
	ComponentCollector = "otelcol" // published by v0.10.2698
	ComponentIntent    = "remote-config"
	ComponentTracing   = "iis-tracing" // only while an IIS application pool is selected
	// ComponentServices — only while a Windows service is selected.
	ComponentServices = "service-tracing"
	// ComponentDelivery — does the central Collector accept the data? Only
	// with the built-in Collector. Coremetry reads the name, the statuses and
	// the prefix (internal/opamp/delivery.go).
	ComponentDelivery = "delivery"
	DeliveryPrefix    = "delivery: " // of the agent's own last error
	DeliveryWaiting   = "waiting for the first delivery"
	DeliveryOK        = "delivering"
	DeliveryFailing   = "not delivering"
	// ComponentReceivers — only while a receiver of the built-in Collector
	// does not run (its port is taken, an IIS counter is missing).
	ComponentReceivers = "receivers"
	ReceiversDown      = "not running: "
	// ComponentEvents — only while the central Collector takes no logs and the
	// selected Windows events (receivers.events) are the only ones. Healthy.
	ComponentEvents = "windows-events"
	EventsRefused   = "not sent, the central Collector does not take logs: "
)

// Component is one entry of the health report.
type Component struct {
	Healthy   bool
	Status    string
	LastError string
	Start     time.Time // zero = not running
}

// Health — the agent itself plus its components (§S5).
type Health struct {
	Component
	Components map[string]Component
}

// Report is everything the connection tells Coremetry.
type Report struct {
	Effective []byte // rendered Collector YAML, credentials removed
	Remote    Remote
	Health    Health
}

// Collector is one supervised generation of the child process.
type Collector interface {
	Status() supervisor.Status
	Stop()        // returns when the process is gone
	Tail() string // last output lines, for the failure reason
}

// Options wire the engine to the host. Zero durations take the defaults.
type Options struct {
	StateDir string
	// HostID and Machine tell a server cloned from this one apart: stored
	// settings of another machine are not used.
	HostID, Machine string
	// RemoteOff — opamp.remote_config: off. Offers are dropped and stored
	// settings are neither used nor touched.
	RemoteOff bool
	// Render builds the Collector YAML from local config + intent. An error is
	// the fault of the intent.
	Render func(intent.Intent) ([]byte, error)
	// Verify checks the Collector binary (collector.sha256); nil = no pin.
	Verify func() error
	// Install validates the YAML and swaps it in; on an error the file in
	// use is untouched; Rejected when the YAML is to blame. Restore writes a
	// YAML that already ran, unvalidated.
	Install func(context.Context, []byte) error
	Restore func([]byte) error
	// Current reads the installed file (false = none).
	Current func() ([]byte, bool)
	// Start starts the Collector on the installed file.
	Start func() Collector
	// Delivery — is the data arriving? nil or false = not known.
	Delivery func(time.Time) (Component, bool)
	// Receivers — what does not run in a Collector that does; nil or false =
	// nothing known.
	Receivers func() (Component, bool)
	// OnIntent hears the confirmed intent at the start and whenever it
	// changes; nil = nobody asks. It is narrowed by a newer one that is valid
	// but cannot be applied for a reason of this host: switching off does not
	// wait for the Collector. known is false while a stored one cannot be
	// read: then nobody can say what Coremetry took away. Must not block.
	OnIntent func(in intent.Intent, known bool)
	// Extra adds health components of other parts of the agent; nil = none.
	Extra func() map[string]Component
	// WindowsEvents — ComponentEvents; false or nil = nothing to say.
	WindowsEvents func() (Component, bool)

	Log    *log.Logger
	Events *evlog.Log
	Now    func() time.Time

	Window time.Duration // time to prove itself after a change (2 min)
	Settle time.Duration // uptime that counts as running (30 s)
	Tick   time.Duration
	Retry  time.Duration // after a failure that is not the settings' fault (5 min)
	Undo   time.Duration // between attempts to put the old file back (10 s)
}

// maxTrialExits — this many exits inside the window end the trial early.
const maxTrialExits = 3

// target is one desired state: an intent and what it renders to.
type target struct {
	files map[string]intent.File // nil = local configuration only
	in    intent.Intent
	yaml  []byte
	old   bool // see offered
}

type trial struct {
	target
	hash     []byte
	deadline time.Time
	wasUp    bool // the Collector ran before; else its failure says nothing
	wasOff   bool // it was switched off before: nor does it here
	again    bool // see offered
}

type offered struct {
	files map[string]intent.File
	hash  []byte
	again bool // our own retry; the status stays what it is until the outcome
	old   bool // the one on disk (kept), not one that was offered since
}

// Engine — Run owns all fields except the ones under mu.
type Engine struct {
	o     Options
	begun time.Time

	good target // last confirmed
	// kept is the intent on disk. It differs from good when it could not be
	// used at the start; stale = for a reason that passes.
	kept    map[string]intent.File
	keptIn  intent.Intent
	unknown bool // there is one on disk that cannot be read
	// waiting is a newer one, valid, that this host could not apply; it stays
	// on disk until an intent is confirmed.
	waiting   map[string]intent.File
	waitingIn intent.Intent
	told      *string
	stale     bool
	again     *offered // failed for a reason of the host; due at againAt
	againAt   time.Time
	// dirty: a config that failed is still installed and running because the
	// good one could not be put back; tried again at undoAt.
	dirty    bool
	undoAt   time.Time
	trial    *trial
	col      Collector
	off      bool   // the Collector is stopped on purpose
	yaml     []byte // installed
	problem  string // why no Collector could be started
	retryAt  time.Time
	retry    *supervisor.Backoff
	remote   Remote
	answered bool   // remote is a final answer
	lastKey  string // of the Event Log
	turn     int

	mu      sync.Mutex
	next    *offered
	report  Report
	offers  chan struct{}
	changed chan struct{}
}

// New prepares the engine; Run starts the Collector.
func New(o Options) *Engine {
	if o.Log == nil {
		o.Log = log.New(io.Discard, "", 0)
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	def := func(d *time.Duration, v time.Duration) {
		if *d <= 0 {
			*d = v
		}
	}
	def(&o.Window, 2*time.Minute)
	def(&o.Settle, 30*time.Second)
	def(&o.Tick, time.Second)
	def(&o.Retry, 5*time.Minute)
	def(&o.Undo, 10*time.Second)
	e := &Engine{o: o, begun: o.Now(), retry: supervisor.DefaultBackoff(),
		offers: make(chan struct{}, 1), changed: make(chan struct{}, 1)}
	e.report = Report{Health: Health{Component: Component{Status: "starting", Start: e.begun}}}
	return e
}

// Report returns the current snapshot; its slices and maps are not reused.
func (e *Engine) Report() Report {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.report
}

// Settled — the first start of the Collector has been tried.
func (e *Engine) Settled() bool {
	h := e.Report().Health.Components[ComponentCollector]
	return h.Start != (time.Time{}) || h.LastError != "" || h.Status == "disabled"
}

// Changed is signalled (coalesced) when Report has a new value.
func (e *Engine) Changed() <-chan struct{} { return e.changed }

// Offer hands over a remote config; it never blocks and the newest wins.
func (e *Engine) Offer(files map[string]intent.File, hash []byte) {
	if e.o.RemoteOff {
		return
	}
	e.mu.Lock()
	e.next = &offered{files: files, hash: bytes.Clone(hash)}
	e.mu.Unlock()
	signal(e.offers)
}

func signal(ch chan struct{}) {
	select {
	case ch <- struct{}{}:
	default:
	}
}

// Run blocks until ctx ends, then stops the Collector.
func (e *Engine) Run(ctx context.Context) {
	e.boot(ctx)
	t := time.NewTicker(e.o.Tick)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			e.stop()
			if e.trial != nil || e.dirty { // the next start must not find it
				e.putBack()
			}
			return
		case <-e.offers:
			e.takeOffer(ctx)
		case <-t.C:
			e.step(ctx)
		}
	}
}

func (e *Engine) stop() {
	if e.col != nil {
		e.col.Stop()
		e.col = nil
	}
}

// putBack restores the file of the good config; true = done.
func (e *Engine) putBack() bool {
	if e.good.yaml == nil {
		return true
	}
	if err := e.o.Restore(e.good.yaml); err != nil {
		e.o.Log.Printf("remote config: previous Collector config not restored: %v", err)
		return false
	}
	return true
}

func (e *Engine) start() {
	e.problem, e.off = "", false
	e.col = e.o.Start()
}

// boot brings up the last good intent, or the local configuration alone. An
// earlier failure is not restored: the Collector, the agent or agent.yaml may
// have changed since. Coremetry sees an older hash, offers again, and the
// intent gets one more try.
func (e *Engine) boot(ctx context.Context) {
	if e.o.RemoteOff {
		e.o.Log.Printf("remote config: off in agent.yaml (opamp.remote_config); this agent only reports")
	} else if files, in := e.stored(); files != nil {
		e.kept, e.keptIn, e.good = files, in, target{files: files, in: in}
		e.remote, e.answered = Remote{Hash: hashOf(files), State: Applied}, true
		e.o.Log.Printf("remote config: running the stored intent %s", short(intent.Hash(files)))
		if in.AgentOff() {
			e.o.Log.Printf("the Collector stays off: switched off from Coremetry (opamp.remote_config: off in agent.yaml ignores that)")
		}
	}
	e.startGood(ctx)
	e.publish()
}

// stored reads the last good intent; nil = none that is usable here.
func (e *Engine) stored() (map[string]intent.File, intent.Intent) {
	ignored := func(why any) (map[string]intent.File, intent.Intent) {
		e.o.Log.Printf("remote config: stored intent ignored: %v", why)
		return nil, intent.Intent{}
	}
	s, files, err := loadState(e.o.StateDir)
	switch {
	case err != nil:
		e.unknown = true
		return ignored(err)
	case files == nil && len(s.Waiting) == 0:
		return nil, intent.Intent{}
	case !s.sameHost(e.o.HostID, e.o.Machine):
		return ignored(otherMachine)
	}
	if w := unpacked(s.Waiting); w != nil {
		if in, err := intent.ParseMap(w); err != nil {
			e.unknown = true
			e.o.Log.Printf("remote config: stored intent that waits for this host ignored: %v", err)
		} else {
			e.waiting, e.waitingIn = w, in
		}
	}
	if files == nil {
		return nil, intent.Intent{}
	}
	in, err := intent.ParseMap(files)
	if err != nil {
		e.unknown = true
		return ignored(err)
	}
	if e.o.HostID == "" { // not readable this time: the file keeps what it knows
		e.o.HostID = s.HostID
	}
	return files, in
}

// startGood installs and starts e.good; on failure step retries it.
func (e *Engine) startGood(ctx context.Context) {
	if e.good.in.AgentOff() {
		e.off, e.problem = true, ""
		if b, ok := e.o.Current(); ok {
			e.yaml = b
		}
		e.good.yaml = e.yaml
		return
	}
	fail := func(what string, err error) {
		d := e.retry.Next(0)
		e.problem, e.retryAt = what+": "+err.Error(), e.o.Now().Add(d)
		if what == "refused" { // the line of the unmanaged agent
			e.o.Log.Printf("collector start refused: %v; retrying in %s", err, d)
		} else {
			e.o.Log.Printf("collector not started: %s; retrying in %s", e.problem, d)
		}
		e.o.Events.Error("collector-refused", evlog.IDFatal,
			"coremetry-agent cannot start the Collector: "+e.problem+". It keeps trying. Further repeats are suppressed for an hour.")
	}
	// Validation executes the binary too: verify it first.
	if err := e.verify(); err != nil {
		fail("refused", err)
		return
	}
	b, err := e.o.Render(e.good.in)
	if err != nil {
		if e.good.files == nil {
			fail("render", err)
			return
		}
		err = Rejected(err)
	} else {
		err = e.o.Install(ctx, b)
	}
	if err != nil {
		if ctx.Err() != nil {
			return
		}
		prev, ok := e.o.Current()
		if e.good.files != nil && IsRejected(err) {
			// agent.yaml always works without Coremetry's settings. The stored
			// intent stays on disk: the next start tries it again.
			hash := hashOf(e.good.files)
			e.good = target{}
			e.answer(hash, Failed, "these settings do not work with this host's agent.yaml or Collector any more: "+err.Error())
			e.startGood(ctx)
			return
		}
		if !ok {
			fail("config", err)
			return
		}
		if e.good.files != nil {
			// The file in use runs; the stored intent is tried again later.
			of := offered{files: e.good.files, hash: hashOf(e.good.files), old: true}
			e.good, e.stale = target{}, true
			if e.again == nil { // else something newer waits already
				e.hostFault(of, "not applied: "+err.Error())
			}
		} else {
			e.o.Log.Printf("new collector config rejected, keeping previous: %v", err)
		}
		b = prev
	}
	e.yaml, e.good.yaml = b, b
	e.start()
	if e.again != nil && !e.stale {
		e.againAt = e.o.Now() // the host is in order again
	}
}

func (e *Engine) verify() error {
	if e.o.Verify == nil {
		return nil
	}
	return e.o.Verify()
}

func (e *Engine) takeOffer(ctx context.Context) {
	e.mu.Lock()
	of := e.next
	e.next = nil
	e.mu.Unlock()
	if of != nil {
		e.guarded(ctx, *of)
		e.publish()
	}
}

// guarded — one bad offer must not take the next one, or the off switch, down.
func (e *Engine) guarded(ctx context.Context, of offered) {
	defer func() {
		if r := recover(); r != nil {
			e.o.Log.Printf("remote config: internal error: %v\n%s", r, debug.Stack())
			e.reject(of, fmt.Errorf("internal error: %v", r))
		}
	}()
	e.handle(ctx, of)
}

// reject is the final answer to settings that are wrong.
func (e *Engine) reject(of offered, err error) {
	e.answerOffer(of, err.Error())
	if !e.stale {
		return
	}
	if h := hashOf(e.kept); bytes.Equal(h, of.hash) {
		e.stale = false // a verdict on the stored ones after all
	} else { // the new ones are no good: back to the ones before
		e.again, e.againAt = &offered{files: e.kept, hash: h, old: true}, e.o.Now().Add(e.o.Retry)
	}
}

func hashOf(files map[string]intent.File) []byte {
	h, _ := hex.DecodeString(intent.Hash(files))
	return h
}

// answerOffer records a failure; of our own retry only when no newer config
// has been answered since.
func (e *Engine) answerOffer(of offered, msg string) {
	if of.again {
		e.answer(of.hash, Failed, msg)
	} else {
		e.finish(of.hash, Failed, msg)
	}
}

// answer is finish for something older: when the status is about a newer
// config by now, it stays and the outcome is only logged and stored.
func (e *Engine) answer(hash []byte, st State, msg string) {
	if bytes.Equal(e.remote.Hash, hash) {
		e.finish(hash, st, msg)
		return
	}
	e.o.Log.Printf("remote config %s %s: %q", short(hex.EncodeToString(hash)), st, collectorcfg.RedactText(msg))
	e.save()
}

// hostFault answers for settings that failed for a reason of this host, and
// tries them again until something newer is offered.
func (e *Engine) hostFault(of offered, why string) {
	e.again, e.againAt = &offered{files: of.files, hash: of.hash, old: of.old}, e.o.Now().Add(e.o.Retry)
	if in, err := intent.ParseMap(of.files); err == nil && !of.old {
		e.waiting, e.waitingIn = of.files, in
	}
	e.answerOffer(of, fmt.Sprintf("%s (not the fault of the settings; tried again every %s)", why, e.o.Retry))
}

// handle decides about one offered config.
func (e *Engine) handle(ctx context.Context, of offered) {
	reject := func(err error) {
		e.reject(of, fmt.Errorf("not applied, the running configuration is unchanged: %w", err))
	}
	if !of.again {
		if e.trial != nil && bytes.Equal(e.trial.hash, of.hash) {
			asked := e.remote.Asked
			e.setApplying(of.hash)
			e.remote.Asked = asked + 1
			return
		}
		// The server repeats an offer until it sees the hash come back. The
		// answer stands for this run; it is only sent again.
		if e.answered && bytes.Equal(e.remote.Hash, of.hash) {
			e.remote.Asked++
			return
		}
		e.again = nil
	}
	name := short(hex.EncodeToString(of.hash))
	if want := intent.Hash(of.files); len(of.files) > 0 && want != hex.EncodeToString(of.hash) {
		reject(fmt.Errorf("config_hash does not match the content (computed %s)", short(want)))
		return
	}
	in, err := intent.ParseMap(of.files)
	if err != nil {
		reject(err)
		return
	}
	next := target{files: of.files, in: in, old: of.old}
	if in.AgentOff() {
		// The kill switch depends on nothing: no rendering, no validation.
		next.yaml = e.yaml
		unproven := e.trial != nil || e.dirty
		e.stop()
		if unproven {
			next.yaml = e.good.yaml
			e.putBack() // the next start writes the file anew in any case
		}
		e.trial, e.dirty = nil, false
		e.off, e.problem = true, ""
		e.confirm(next)
		e.finishOffer(of)
		return
	}
	if next.yaml, err = e.o.Render(in); err != nil {
		reject(err)
		return
	}
	if e.col != nil && !e.dirty && bytes.Equal(next.yaml, e.yaml) {
		if e.trial != nil {
			// Same Collector config as the one on trial: its clock goes on.
			e.trial.target, e.trial.hash, e.trial.again = next, of.hash, of.again
			e.setApplying(of.hash)
			return
		}
		e.confirm(next)
		e.finishOffer(of)
		return
	}
	if !of.again {
		e.setApplying(of.hash)
		e.publish() // validation may take a while
	}
	if err := e.verify(); err != nil {
		e.hostFault(of, "not applied, the Collector binary is refused: "+err.Error())
		return
	}
	if err := e.o.Install(ctx, next.yaml); err != nil {
		switch {
		case ctx.Err() != nil: // stopping: no verdict about the intent
		case IsRejected(err):
			reject(err)
		default:
			e.hostFault(of, "not applied, the running configuration is unchanged: "+err.Error())
		}
		return
	}
	tr := &trial{target: next, hash: of.hash, wasUp: e.wasUp(), wasOff: e.off, again: of.again}
	if e.trial != nil {
		tr.wasUp, tr.wasOff = e.trial.wasUp, e.trial.wasOff
	}
	e.o.Log.Printf("remote config %s: restarting the Collector", name)
	e.stop()
	e.yaml, e.dirty = next.yaml, false
	e.start()
	tr.deadline = e.o.Now().Add(e.o.Window)
	e.trial = tr
}

// wasUp: did the Collector run before the change? While it is failing already
// a new config that does not come up either says nothing about the settings.
func (e *Engine) wasUp() bool {
	if e.off || e.dirty {
		return true
	}
	if e.col == nil {
		return false
	}
	st := e.col.Status()
	return st.Running && (st.LastErr == "" || e.o.Now().Sub(st.Since) >= e.o.Settle)
}

func (e *Engine) confirm(t target) {
	e.good, e.kept, e.keptIn, e.stale, e.unknown = t, t.files, t.in, false, false
	if e.again == nil && !t.old { // else what waits is newer than t
		e.waiting, e.waitingIn = nil, intent.Intent{}
	}
}

func (e *Engine) finishOffer(of offered) {
	if of.again {
		e.answer(of.hash, Applied, "")
	} else {
		e.finish(of.hash, Applied, "")
	}
}

func (e *Engine) setApplying(hash []byte) {
	e.answered = false
	e.remote = Remote{Hash: hash, State: Applying, Asked: e.remote.Asked}
}

// finish records a final answer and stores it with the last good intent.
func (e *Engine) finish(hash []byte, st State, msg string) {
	e.answered = true
	e.remote = Remote{Hash: hash, State: st, Error: clip(collectorcfg.RedactText(msg), 1500), Asked: e.remote.Asked}
	e.save()
	// The Event Log drops repeats of a key: only the same outcome in a row is
	// a repeat, off → on → off is not.
	name := short(hex.EncodeToString(hash))
	if k := name + string(st); k != e.lastKey {
		e.lastKey = k
		e.turn++
	}
	key := fmt.Sprintf("remote-%d", e.turn)
	switch {
	case st == Failed:
		e.o.Log.Printf("remote config %s failed: %q", name, e.remote.Error)
		e.o.Events.Warning(key, evlog.IDRemoteFailed, "Settings from Coremetry were not applied: "+e.remote.Error)
	case e.good.in.AgentOff():
		e.o.Log.Printf("remote config %s applied: agent off, Collector stopped", name)
		e.o.Events.Info(key, evlog.IDRemote, "Coremetry switched the Collector off. No telemetry is sent from this host until it is switched on again.")
	default:
		e.o.Log.Printf("remote config %s applied", name)
		e.o.Events.Info(key, evlog.IDRemote, "Settings from Coremetry applied.")
	}
}

func (e *Engine) save() {
	if err := saveState(e.o.StateDir, e.o.HostID, e.o.Machine, e.kept, e.waiting, e.remote); err != nil {
		e.o.Log.Printf("remote config: not stored for the next start: %v", err)
	}
}

// step runs once per tick: boot retry, trial verdict, a late way back, a new
// try after a failure of the host, health.
func (e *Engine) step(ctx context.Context) {
	now := e.o.Now()
	switch {
	case e.trial != nil:
		e.judge(ctx, now)
	case e.col == nil && !e.off:
		if !now.Before(e.retryAt) {
			e.startGood(ctx)
		}
	case e.dirty:
		if !now.Before(e.undoAt) {
			e.undo()
		}
	case e.again != nil && !now.Before(e.againAt):
		of := *e.again
		of.again, e.again = true, nil
		e.guarded(ctx, of)
	}
	e.publish()
}

func (e *Engine) judge(ctx context.Context, now time.Time) {
	st, tr := e.col.Status(), e.trial
	// One early hiccup is fine, dying again and again is not.
	need := min(max(e.o.Settle, e.o.Window/2), e.o.Window)
	switch {
	case st.Refused:
		e.rollback(ctx, "the Collector binary is refused", st, true)
	case st.Exits >= maxTrialExits:
		e.rollback(ctx, fmt.Sprintf("the Collector exited %d times", st.Exits), st, false)
	case now.Before(tr.deadline):
	case st.Running && now.Sub(st.Since) >= need:
		e.trial = nil
		e.confirm(tr.target)
		e.answer(tr.hash, Applied, "")
	default:
		e.rollback(ctx, "the Collector was not healthy within "+e.o.Window.String(), st, false)
	}
}

// rollback returns to the last confirmed target.
func (e *Engine) rollback(ctx context.Context, why string, st supervisor.Status, host bool) {
	tr := e.trial
	e.trial = nil
	tail := e.col.Tail()
	if st.LastErr != "" {
		why += " (" + st.LastErr + ")"
	}
	if tail != "" {
		why += ": " + tail
	}
	if !tr.wasUp {
		why += "; it was not running before either"
	}
	back := "rolled back to the last good configuration: "
	if !e.undo() {
		back = "the previous configuration could not be put back yet: "
	}
	if e.good.yaml == nil && !e.off { // nothing ever ran: try the local config again
		e.startGood(ctx)
	}
	of := offered{files: tr.files, hash: tr.hash, again: tr.again, old: tr.old}
	switch {
	case !tr.again && !bytes.Equal(e.remote.Hash, tr.hash): // something newer was answered: over with this one
		e.answer(tr.hash, Failed, back+why)
	case host || !tr.wasUp || tr.wasOff:
		// No verdict on the settings. And "on" must not end in off for good.
		e.hostFault(of, back+why)
	default:
		e.reject(of, errors.New(back+why))
	}
}

// undo ends a failed trial: the good file, then a restart on it. The failed
// config keeps running while the file cannot be written (false).
func (e *Engine) undo() bool {
	ok := e.putBack()
	if e.good.in.AgentOff() { // needs no file, it is written anew before it is used
		e.stop()
		e.off, e.dirty = true, false
		return true
	}
	if !ok {
		e.dirty, e.undoAt = true, e.o.Now().Add(e.o.Undo)
		return false
	}
	e.stop()
	e.dirty = false
	if e.good.yaml != nil {
		e.yaml = e.good.yaml
		e.start()
	}
	return true
}

// tell passes the confirmed intent on. It is the one on disk, also while the
// Collector cannot use it: what Coremetry switched off elsewhere stays off,
// and what it switches off now does not wait for the Collector.
func (e *Engine) tell() {
	if e.o.OnIntent == nil {
		return
	}
	if k := fmt.Sprint(e.unknown, intent.Hash(e.kept), intent.Hash(e.waiting)); e.told == nil || *e.told != k {
		e.told = &k
		e.o.OnIntent(e.keptIn.Narrowed(e.waitingIn), !e.unknown)
	}
}

// publish updates the snapshot and signals a difference.
func (e *Engine) publish() {
	e.tell()
	r := Report{Effective: collectorcfg.Redact(e.yaml), Remote: e.remote, Health: e.health()}
	if e.yaml == nil {
		r.Effective = nil
	}
	e.mu.Lock()
	same := reflect.DeepEqual(r, e.report)
	e.report = r
	e.mu.Unlock()
	if !same {
		signal(e.changed)
	}
}

func (e *Engine) health() Health {
	var c Component
	switch {
	case e.off:
		c.Status = "disabled"
	case e.col == nil:
		c.Status, c.LastError = "not started", e.problem
	default:
		st := e.col.Status()
		c.LastError = st.LastErr
		settled := st.Running && (st.Exits == 0 || e.o.Now().Sub(st.Since) >= e.o.Settle)
		switch {
		case settled:
			c = Component{Healthy: true, Status: "running", Start: st.Since}
		case st.Refused:
			c.Status = "not started"
		default:
			c.Status = "restarting"
		}
	}
	c.LastError = clip(collectorcfg.RedactText(c.LastError), 500)
	in := e.good.in
	if e.trial != nil {
		in = e.trial.in
	}
	h := Health{
		// agent: off is the wanted state, so the agent itself is healthy.
		Component:  Component{Healthy: c.Healthy || e.off, Status: "running", LastError: c.LastError, Start: e.begun},
		Components: map[string]Component{ComponentCollector: c},
	}
	switch {
	case e.off:
		h.Status = "collector disabled by remote config (agent: off)"
	case !c.Healthy:
		h.Status = "collector " + c.Status
	}
	if c.Healthy && e.o.Delivery != nil {
		if d, ok := e.o.Delivery(e.o.Now()); ok {
			d.LastError = clip(collectorcfg.RedactText(d.LastError), 500)
			h.Components[ComponentDelivery] = d
			if !d.Healthy {
				h.Healthy, h.Status, h.LastError = false, d.Status, DeliveryPrefix+d.LastError
			}
		}
	}
	if c.Healthy && e.o.Receivers != nil {
		if r, ok := e.o.Receivers(); ok {
			r.LastError = clip(collectorcfg.RedactText(r.LastError), 500)
			h.Components[ComponentReceivers] = r
			if h.Healthy { // no data at all is the worse news
				h.Healthy, h.Status, h.LastError = false, "receivers "+r.Status, r.LastError
			}
		}
	}
	if c.Healthy && e.o.WindowsEvents != nil {
		if w, ok := e.o.WindowsEvents(); ok {
			w.Status = clip(collectorcfg.RedactText(w.Status), 500)
			h.Components[ComponentEvents] = w
		}
	}
	if later := in.Inactive(); len(later) > 0 {
		h.Components[ComponentIntent] = Component{Healthy: true,
			Status: "accepted and stored, not active in this version: " + strings.Join(later, ", ")}
	}
	if e.o.Extra != nil {
		maps.Copy(h.Components, e.o.Extra())
	}
	return h
}

func short(h string) string {
	if len(h) > 12 {
		return h[:12]
	}
	return h
}

func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return strings.ToValidUTF8(s[:n], "") + "…"
}
