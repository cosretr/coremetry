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
	"fmt"
	"io"
	"log"
	"reflect"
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
}

// Health component names.
const (
	ComponentCollector = "otelcol" // published by v0.10.2698
	ComponentIntent    = "remote-config"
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
	// Render builds the Collector YAML from local config + intent.
	Render func(intent.Intent) ([]byte, error)
	// Verify checks the Collector binary (collector.sha256); nil = no pin.
	Verify func() error
	// Install validates the YAML and swaps it in; on an error the file in
	// use is untouched. Restore writes a YAML that already ran, unvalidated.
	Install func(context.Context, []byte) error
	Restore func([]byte) error
	// Current reads the installed file (false = none).
	Current func() ([]byte, bool)
	// Start starts the Collector on the installed file.
	Start func() Collector

	Log    *log.Logger
	Events *evlog.Log
	Now    func() time.Time

	Window time.Duration // time to prove itself after a change (2 min)
	Settle time.Duration // uptime that counts as running (30 s)
	Tick   time.Duration
}

// maxTrialExits — this many exits inside the window end the trial early.
const maxTrialExits = 3

// target is one desired state: an intent and what it renders to.
type target struct {
	files map[string]intent.File // nil = local configuration only
	in    intent.Intent
	yaml  []byte
}

type trial struct {
	target
	hash     []byte
	deadline time.Time
}

type offered struct {
	files map[string]intent.File
	hash  []byte
}

// Engine — Run owns all fields except the ones under mu.
type Engine struct {
	o     Options
	begun time.Time

	good    target // last confirmed
	trial   *trial
	col     Collector
	off     bool   // the Collector is stopped on purpose
	yaml    []byte // installed
	problem string // why no Collector could be started
	retryAt time.Time
	retry   *supervisor.Backoff
	remote  Remote
	// answered: remote is a final answer of this process, not one read from
	// disk. After a service restart a failed intent gets one more try.
	answered bool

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

func (e *Engine) start() {
	e.problem, e.off = "", false
	e.col = e.o.Start()
}

// boot brings up the last good intent, or the local configuration alone.
func (e *Engine) boot(ctx context.Context) {
	files, remote, err := loadState(e.o.StateDir)
	if err != nil {
		e.o.Log.Printf("remote config: stored state ignored: %v", err)
	}
	e.remote = remote
	if files != nil {
		in, err := intent.ParseMap(files)
		if err != nil {
			e.o.Log.Printf("remote config: stored intent ignored: %v", err)
		} else {
			e.good = target{files: files, in: in}
			e.o.Log.Printf("remote config: running the stored intent %s", short(intent.Hash(files)))
		}
	}
	e.startGood(ctx)
	e.publish()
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
		fail("render", err)
		return
	}
	if err := e.o.Install(ctx, b); err != nil {
		prev, ok := e.o.Current()
		if !ok {
			fail("config", err)
			return
		}
		e.o.Log.Printf("new collector config rejected, keeping previous: %v", err)
		b = prev
	}
	e.yaml, e.good.yaml = b, b
	e.start()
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
		e.handle(ctx, *of)
		e.publish()
	}
}

// handle decides about one offered config.
func (e *Engine) handle(ctx context.Context, of offered) {
	if e.trial != nil && bytes.Equal(e.trial.hash, of.hash) {
		e.setApplying(of.hash)
		return
	}
	// The server repeats an offer until it sees the hash come back. A final
	// answer stands: a failed intent is not tried again and again.
	if e.answered && bytes.Equal(e.remote.Hash, of.hash) {
		return
	}
	name := short(hex.EncodeToString(of.hash))
	reject := func(err error) {
		e.finish(of.hash, Failed, "not applied, the running configuration is unchanged: "+err.Error())
		e.o.Log.Printf("remote config %s rejected: %s", name, e.remote.Error)
	}
	if want := intent.Hash(of.files); len(of.files) > 0 && want != hex.EncodeToString(of.hash) {
		reject(fmt.Errorf("config_hash does not match the content (computed %s)", short(want)))
		return
	}
	in, err := intent.ParseMap(of.files)
	if err != nil {
		reject(err)
		return
	}
	next := target{files: of.files, in: in}
	if in.AgentOff() {
		// The kill switch depends on nothing: no rendering, no validation.
		e.trial = nil
		e.stop()
		e.off, e.problem = true, ""
		next.yaml = e.yaml
		e.good = next
		e.finish(of.hash, Applied, "")
		e.o.Log.Printf("remote config %s: agent off, Collector stopped", name)
		return
	}
	if next.yaml, err = e.o.Render(in); err != nil {
		reject(err)
		return
	}
	if e.col != nil && bytes.Equal(next.yaml, e.yaml) {
		if e.trial != nil {
			// Same Collector config as the one on trial: its clock goes on.
			e.trial.target, e.trial.hash = next, of.hash
			e.setApplying(of.hash)
			return
		}
		e.good = next
		e.finish(of.hash, Applied, "")
		e.o.Log.Printf("remote config %s applied, Collector config unchanged", name)
		return
	}
	e.setApplying(of.hash)
	e.publish() // validation may take a while
	if err := e.verify(); err != nil {
		reject(err)
		return
	}
	if err := e.o.Install(ctx, next.yaml); err != nil {
		if ctx.Err() != nil {
			return // stopping: no verdict about the intent
		}
		reject(err)
		return
	}
	e.o.Log.Printf("remote config %s: restarting the Collector", name)
	e.stop()
	e.yaml = next.yaml
	e.start()
	e.trial = &trial{target: next, hash: of.hash, deadline: e.o.Now().Add(e.o.Window)}
}

func (e *Engine) setApplying(hash []byte) {
	e.answered = false
	e.remote = Remote{Hash: hash, State: Applying}
}

// finish records a final answer and stores it with the last good intent.
func (e *Engine) finish(hash []byte, st State, msg string) {
	e.answered = true
	e.remote = Remote{Hash: hash, State: st, Error: clip(collectorcfg.RedactText(msg), 1500)}
	e.save()
}

func (e *Engine) save() {
	if err := saveState(e.o.StateDir, e.good.files, e.remote); err != nil {
		e.o.Log.Printf("remote config: state not saved: %v", err)
	}
}

// step runs once per tick: boot retry, trial verdict, health.
func (e *Engine) step(ctx context.Context) {
	now := e.o.Now()
	switch {
	case e.trial != nil:
		e.judge(ctx, now)
	case e.col == nil && !e.off && !now.Before(e.retryAt):
		e.startGood(ctx)
	}
	e.publish()
}

func (e *Engine) judge(ctx context.Context, now time.Time) {
	st, tr := e.col.Status(), e.trial
	settle := min(e.o.Settle, e.o.Window)
	switch {
	case st.Exits >= maxTrialExits:
		e.rollback(ctx, fmt.Sprintf("the Collector exited %d times", st.Exits), st)
	case now.Before(tr.deadline):
	case st.Running && now.Sub(st.Since) >= settle:
		e.trial, e.good = nil, tr.target
		if bytes.Equal(e.remote.Hash, tr.hash) {
			e.finish(tr.hash, Applied, "")
		} else {
			e.save() // the status is about a newer, rejected intent
		}
		e.o.Log.Printf("remote config %s applied", short(hex.EncodeToString(tr.hash)))
	default:
		e.rollback(ctx, "the Collector was not healthy within "+e.o.Window.String(), st)
	}
}

// rollback returns to the last confirmed target.
func (e *Engine) rollback(ctx context.Context, why string, st supervisor.Status) {
	tr := e.trial
	e.trial = nil
	tail := e.col.Tail()
	if st.LastErr != "" {
		why += " (" + st.LastErr + ")"
	}
	if tail != "" {
		why += ": " + tail
	}
	e.stop()
	switch {
	case e.good.in.AgentOff():
		e.off = true
	case e.good.yaml == nil: // nothing ever ran: try the local config again
		e.startGood(ctx)
	default:
		if err := e.o.Restore(e.good.yaml); err != nil {
			// The file on disk is the bad one; go through the normal path.
			e.o.Log.Printf("rollback: %v", err)
			e.startGood(ctx)
			break
		}
		e.yaml = e.good.yaml
		e.start()
	}
	if bytes.Equal(e.remote.Hash, tr.hash) {
		e.finish(tr.hash, Failed, "rolled back to the last good configuration: "+why)
	}
	e.o.Log.Printf("remote config %s rolled back: %s", short(hex.EncodeToString(tr.hash)), collectorcfg.RedactText(why))
}

// publish updates the snapshot and signals a difference.
func (e *Engine) publish() {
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
	if later := in.Inactive(); len(later) > 0 {
		h.Components[ComponentIntent] = Component{Healthy: true,
			Status: "accepted and stored, not active in this version: " + strings.Join(later, ", ")}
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
