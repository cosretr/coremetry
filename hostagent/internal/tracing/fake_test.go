package tracing

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log"
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/hostagent/internal/config"
	"github.com/cilcenk/coremetry/hostagent/internal/evlog"
	"github.com/cilcenk/coremetry/hostagent/internal/iispool"
	"github.com/cilcenk/coremetry/hostagent/internal/intent"
	"github.com/cilcenk/coremetry/hostagent/internal/netasm"
)

const iisConfig = `<?xml version="1.0" encoding="UTF-8"?>
<configuration>
    <system.applicationHost>
        <applicationPools>
            <add name="OrdersPool" />
            <add name="Payments Api" enable32BitAppOnWin64="true">
                <environmentVariables>
                    <add name="REGION" value="tr" />
                </environmentVariables>
            </add>
            <add name="CorePool" managedRuntimeVersion="" />
            <add name="Strict">
                <recycling disallowRotationOnConfigChange="false" />
            </add>
            <add name="Calm">
                <recycling disallowRotationOnConfigChange="true" />
            </add>
            <add name="DefaultAppPool" />
            <applicationPoolDefaults managedRuntimeVersion="v4.0" />
        </applicationPools>
        <sites>
            <site name="Shop Site" id="1">
                <application path="/" applicationPool="OrdersPool"><virtualDirectory path="/" physicalPath="C:\shop" /></application>
                <application path="/pay" applicationPool="Payments Api"><virtualDirectory path="/" physicalPath="C:\pay" /></application>
            </site>
            <site name="Web Home" id="2">
                <application path="/"><virtualDirectory path="/" physicalPath="C:\home" /></application>
            </site>
        </sites>
    </system.applicationHost>
</configuration>
`

const testRoot = `D:\Coremetry\Agent\dotnet`

// fakeIIS behaves like the server that was measured: a pool whose settings
// change is restarted unless the new file says not to. IIS can miss a write;
// it then compares the next one with what it read last, and pools start with
// that.
type fakeIIS struct {
	t        *testing.T
	mu       sync.Mutex
	now      time.Time
	file     []byte
	miss     int    // IIS misses that many of the next writes
	seen     []byte // what IIS read last, if that is not the file
	facts    Facts
	workers  []Worker
	gone     func() []Worker // instead of workers: they end while somebody waits
	events   []Event
	pid      uint32
	recycled []string // by a configuration change: must never happen
	asked    []string // by Recycle
	replaced int
	files    map[string]AppFiles // Application, by folder
	unread   map[string]error    // folders that cannot be read
	shadow   []string            // Shadowing
	stopErr  error               // StopShadowing
	occupied string              // Occupied
	gacErr   error
	extra    []string // modules of every process
	states   map[string]PoolState

	checks   int
	checkErr func(n int) error
	readErr  error
	eventErr error
	watch    func(ctx context.Context, seen func(Event)) error // WatchCrashes: nil = quiet
	onWrite  func() error                                      // just before the file is replaced
	theirs   func(string) string                               // somebody commits this in the last moment before
	afterErr error                                             // the file is replaced, then the agent "dies"
	slept    time.Duration
	slow     func() // while the package is unpacked
	calls    []string
	// busy — called with the context at each step that can take long; blocks
	// as long as it likes. Its error is that of the step.
	busy func(ctx context.Context, step string) error

	// the agent around it
	cfg     *config.Config
	loadErr error
	in      intent.Intent
	known   bool
	ensured int
	pkgErr  error
	home    string
	dir     string
	host    string
	log     bytes.Buffer
	sink    sink
}

type sink struct{ got []string }

func (s *sink) add(id uint32, m string) error {
	s.got = append(s.got, fmt.Sprint(id, " ", m))
	return nil
}
func (s *sink) Info(id uint32, m string) error    { return s.add(id, m) }
func (s *sink) Warning(id uint32, m string) error { return s.add(id, m) }
func (s *sink) Error(id uint32, m string) error   { return s.add(id, m) }
func (s *sink) Close() error                      { return nil }

func newIIS(t *testing.T, selected ...string) *fakeIIS {
	f := &fakeIIS{t: t, now: time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC), file: []byte(iisConfig),
		facts: Facts{Host: "WEB01", Admin: true, ServiceAccount: "LocalSystem", IISMajor: 10, NetRelease: 528049},
		files: map[string]AppFiles{}, unread: map[string]error{}, known: true, home: testRoot + `\1.21.0`, dir: t.TempDir(), host: "WEB01",
		cfg: &config.Config{Receivers: config.Receivers{OTLP: config.OTLPOn, OTLPHTTPPort: 4318}}, states: map[string]PoolState{}}
	f.choose(selected...)
	t.Cleanup(func() {
		if len(f.recycled) > 0 {
			t.Errorf("pools restarted by a configuration change: %q", f.recycled)
		}
	})
	return f
}

func (f *fakeIIS) choose(pools ...string) {
	c := *f.cfg
	c.Tracing = nil
	if len(pools) == 1 && pools[0] == "*" {
		c.Tracing = &config.Tracing{Pools: config.PoolChoice{All: true}}
	} else if pools != nil {
		c.Tracing = &config.Tracing{Pools: config.PoolChoice{Names: pools}}
	}
	f.cfg = &c
}

func (f *fakeIIS) name(pool, service string) {
	c, tr := *f.cfg, *f.cfg.Tracing
	tr.ServiceNames = map[string]string{pool: service}
	c.Tracing, f.cfg = &tr, &c
}

func (f *fakeIIS) engine() *Engine {
	return New(Options{System: f, Package: f, StateDir: f.dir, HostID: "id-" + f.host, Machine: f.host,
		Load:   func() (*config.Config, error) { return f.cfg, f.loadErr },
		Intent: func() (intent.Intent, bool) { return f.in, f.known },
		Log:    log.New(&f.log, "", 0), Events: evlog.New(&f.sink, func() time.Time { return f.now }),
		Now: func() time.Time { f.mu.Lock(); defer f.mu.Unlock(); return f.now },
		Sleep: func(ctx context.Context, d time.Duration) error {
			if d > 0 {
				if err := f.did(ctx, "wait"); err != nil {
					return err
				}
			}
			if ctx.Err() == nil && d > 0 {
				f.slept += d
				f.forward(d)
			}
			return ctx.Err()
		}})
}

func (f *fakeIIS) pool(name string) iispool.Pool { return f.poolIn(f.file, name) }

func (f *fakeIIS) view() []byte {
	if f.seen != nil {
		return f.seen
	}
	return f.file
}

func (f *fakeIIS) poolIn(file []byte, name string) iispool.Pool {
	ps, _, err := iispool.Pools(file)
	if err != nil {
		f.t.Fatal(err)
	}
	for _, p := range ps {
		if p.Name == name {
			return p
		}
	}
	f.t.Fatalf("no pool %s", name)
	return iispool.Pool{}
}

// start gives the pool a new process with its environment of now; clr: a
// request has come in.
func (f *fakeIIS) start(name string, clr bool) *Worker {
	f.workers = append([]Worker{}, f.workers...)
	for i, w := range f.workers {
		if w.Pool == name {
			f.workers = append(f.workers[:i], f.workers[i+1:]...)
			break
		}
	}
	f.pid++
	w := Worker{PID: 1000 + f.pid, Pool: name, Started: f.now, Modules: append([]string{`C:\Windows\System32\inetsrv\w3wp.exe`}, f.extra...)}
	if clr {
		w.Modules = append(w.Modules, `C:\Windows\Microsoft.NET\Framework64\v4.0.30319\clr.dll`)
		if p := f.poolIn(f.view(), name).Env["COR_PROFILER_PATH_64"]; p != "" {
			w.Modules = append(w.Modules, p)
		}
	}
	f.workers = append(f.workers, w)
	return &f.workers[len(f.workers)-1]
}

func (f *fakeIIS) forward(d time.Duration) { f.mu.Lock(); f.now = f.now.Add(d); f.mu.Unlock() }

// did — a slow step begins.
func (f *fakeIIS) did(ctx context.Context, step string) error {
	f.calls = append(f.calls, step)
	if f.busy != nil {
		return f.busy(ctx, step)
	}
	return nil
}

// ----- System

func (f *fakeIIS) Locked(_ context.Context, g func() error) error { return g() }
func (f *fakeIIS) Facts() (Facts, error)                          { return f.facts, nil }
func (f *fakeIIS) ReadConfig() ([]byte, error)                    { return bytes.Clone(f.file), f.readErr }
func (f *fakeIIS) Workers() ([]Worker, error) {
	f.calls = append(f.calls, "workers")
	if f.gone != nil {
		return f.gone(), nil
	}
	return f.workers, nil
}

func (f *fakeIIS) ReplaceConfig(old, next []byte, mend func([]byte) []byte) error {
	f.calls = append(f.calls, "replace")
	if f.onWrite != nil {
		if err := f.onWrite(); err != nil {
			return err
		}
	}
	if !bytes.Equal(old, f.file) {
		return ErrChanged
	}
	if f.theirs != nil { // our file is there for a moment, then theirs again
		other := []byte(f.theirs(string(f.file)))
		f.theirs = nil
		f.commit(next)
		if mend != nil {
			other = mend(other)
		}
		f.commit(other)
		return ErrChanged
	}
	if f.replaced++; f.miss > 0 {
		f.miss--
		if f.seen == nil {
			f.seen = f.file
		}
		f.file = bytes.Clone(next)
		f.events = append(f.events, Event{Time: f.now.Add(time.Second), ID: evNoRead}, Event{Time: f.now.Add(time.Second), ID: evUnread})
		return f.afterErr
	}
	f.commit(next)
	return f.afterErr
}

// commit — IIS reads next, and restarts what it says is to be restarted.
func (f *fakeIIS) commit(next []byte) {
	before, _, err1 := iispool.Pools(f.view())
	after, _, err2 := iispool.Pools(next)
	if err1 != nil || err2 != nil {
		f.t.Fatal(err1, err2)
	}
	for _, p := range after {
		i := slices.IndexFunc(before, func(b iispool.Pool) bool { return b.Name == p.Name })
		if i >= 0 && !maps.Equal(before[i].Env, p.Env) && !p.KeepOnChange && len(of(f.workers, p.Name)) > 0 {
			f.recycled = append(f.recycled, p.Name)
		}
	}
	f.file, f.seen = bytes.Clone(next), nil
}

func (f *fakeIIS) CheckConfig(ctx context.Context) error {
	if err := f.did(ctx, "check"); err != nil {
		return err
	}
	f.checks++
	if f.checkErr != nil {
		return f.checkErr(f.checks)
	}
	return nil
}

func (f *fakeIIS) Events(ctx context.Context, since time.Time) ([]Event, error) {
	if err := f.did(ctx, "events"); err != nil {
		return nil, err
	}
	if f.eventErr != nil {
		return nil, f.eventErr
	}
	var out []Event
	for _, e := range f.events {
		if !e.Time.Before(since) {
			out = append(out, e)
		}
	}
	return out, nil
}

func (f *fakeIIS) WatchCrashes(ctx context.Context, seen func(Event)) error {
	if f.watch != nil {
		return f.watch(ctx, seen)
	}
	<-ctx.Done()
	return ctx.Err()
}

func (f *fakeIIS) Application(dir string, _ func(string) bool) (AppFiles, error) {
	return f.files[dir], f.unread[dir]
}
func (f *fakeIIS) PoolStates(context.Context) (map[string]PoolState, error) { return f.states, nil }
func (f *fakeIIS) RecyclePool(_ context.Context, pool string) error {
	f.asked = append(f.asked, pool)
	f.start(pool, true)
	return nil
}

// ----- Package

func (f *fakeIIS) Root() string                                { return testRoot }
func (f *fakeIIS) Home() string                                { return f.home }
func (f *fakeIIS) Libs(uint32) (map[string]netasm.Name, error) { return testLibs, nil }
func (f *fakeIIS) Occupied(uint32) (string, error)             { return f.occupied, f.gacErr }
func (f *fakeIIS) Shadowing() ([]string, error)                { return f.shadow, nil }
func (f *fakeIIS) StopShadowing(context.Context) error {
	if f.stopErr == nil {
		f.shadow = nil
	}
	return f.stopErr
}
func (f *fakeIIS) Ensure(ctx context.Context, _ uint32) error {
	if err := f.did(ctx, "package"); err != nil {
		return err
	}
	if f.ensured++; f.slow != nil {
		f.slow()
	}
	return f.pkgErr
}

// ----- helpers

func round(t *testing.T, e *Engine) Report {
	t.Helper()
	r, err := e.Reconcile(context.Background())
	if err != nil {
		t.Fatalf("round: %v", err)
	}
	return r
}

func want(t *testing.T, r Report, pool string, st State, code string) PoolStatus {
	t.Helper()
	p, ok := r.Pool(pool)
	if !ok || p.State != st || p.Reason.Code != code {
		t.Fatalf("%s: %s / %q (%s), want %s / %q", pool, p.State, p.Reason.Code, p.Reason.Text, st, code)
	}
	return p
}

var errBoom = errors.New("boom")

func has(s string, parts ...string) bool {
	for _, p := range parts {
		if !strings.Contains(s, p) {
			return false
		}
	}
	return true
}
