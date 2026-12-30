package svctrace

import (
	"bytes"
	"context"
	"errors"
	"log"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/hostagent/internal/config"
	"github.com/cilcenk/coremetry/hostagent/internal/intent"
	"github.com/cilcenk/coremetry/hostagent/internal/netasm"
	"github.com/cilcenk/coremetry/hostagent/internal/tracing"
)

// fakeSCM behaves like Windows: a process gets the variables of the server
// and of its service when it starts, and keeps them.
type fakeSCM struct {
	now      time.Time
	facts    Facts
	svcs     map[string]*Service
	version  map[string]string
	events   []Event
	eventErr error
	pid      uint32
	ended    map[uint32]time.Time
	watched  map[uint32]bool
	writes   int
	writeErr error
	looks    int
	noAgent  bool // the Java agent, or the profiler, does not load
	// net — these services run .NET: what their processes look like.
	net   map[string][]NetProcess
	files map[string]tracing.AppFiles // by program
	fails map[string]error
	reads int // of programs
}

func (f *fakeSCM) Locked(_ context.Context, _ string, g func() error) error { return g() }
func (f *fakeSCM) Facts() (Facts, error)                                    { f.looks++; return f.facts, nil }
func (f *fakeSCM) Services(_ context.Context, names []string, java bool) ([]Service, error) {
	var out []Service
	for n, s := range f.svcs {
		if slices.ContainsFunc(names, func(o string) bool { return same(o, n) }) || java && slices.ContainsFunc(languages, func(l language) bool { return l.knows(*s) }) {
			out = append(out, *s)
		}
	}
	return out, nil
}
func (f *fakeSCM) Program(exe string, _ func(string) bool) (tracing.AppFiles, error) {
	f.reads++
	return f.files[exe], f.fails[exe]
}
func (f *fakeSCM) Marked(text string) (out []string, err error) {
	for n, s := range f.svcs {
		es, _ := s.Env.entries()
		if strings.Contains(strings.Join(es, "\n"), text) {
			out = append(out, n)
		}
	}
	return out, nil
}
func (f *fakeSCM) WriteEnv(name string, old, next Value) error {
	if f.writeErr != nil {
		return f.writeErr
	}
	if !f.svcs[name].Env.equal(old) {
		return ErrChanged
	}
	f.writes++
	f.svcs[name].Env = next
	return nil
}
func (f *fakeSCM) Events(_ context.Context, since time.Time) (out []Event, err error) {
	for _, e := range f.events {
		if !e.Time.Before(since) {
			out = append(out, e)
		}
	}
	return out, f.eventErr
}
func (f *fakeSCM) Watch(ctx context.Context, _ func(Event)) error { <-ctx.Done(); return ctx.Err() }
func (f *fakeSCM) Ended(pid uint32, _ time.Time) time.Time {
	if at, ok := f.ended[pid]; ok {
		if f.watched[pid] {
			return at
		}
		return time.Time{}
	}
	f.watched[pid] = true
	return time.Time{}
}

// stop ends the process of a service; a trouble goes to the log.
func (f *fakeSCM) stop(name string, trouble int) {
	s := f.svcs[name]
	f.ended[s.PID] = f.now
	s.State, s.PID, s.Java, s.Net, s.Started = Stopped, 0, nil, nil, time.Time{}
	if trouble != 0 {
		f.now = f.now.Add(20 * time.Millisecond)
		f.event(name, trouble)
	}
}

func (f *fakeSCM) event(name string, id int) {
	f.events = append(f.events, Event{Time: f.now, ID: id, Texts: []string{f.svcs[name].Display, "1"}})
}

func (f *fakeSCM) start(name string) {
	s := f.svcs[name]
	f.pid++
	s.State, s.PID, s.Started = Running, f.pid, f.now
	es, _ := s.Env.entries()
	env := slices.Clone(es)
	for _, v := range f.facts.Machine {
		if _, own := find(es, v.Name); !own {
			env = append(env, v.Name+"="+v.Value)
		}
	}
	s.Java, s.Net = nil, nil
	for _, p := range f.net[name] {
		p.PID, p.Started, p.Env, p.Modules = f.pid, f.now, append(slices.Clone(p.Env), env...), slices.Clone(p.Modules)
		if on, _ := find(env, "COR_ENABLE_PROFILING"); on == "1" && p.Runtime == NetFramework && !f.noAgent {
			dll, _ := find(env, varPath64)
			p.Modules = append(p.Modules, dll)
		}
		s.Net = append(s.Net, p)
	}
	if f.net[name] != nil {
		return
	}
	j := JVM{PID: f.pid, Started: f.now, Line: `java -jar app.jar`, Env: env, Version: f.version[name], Modules: []string{`C:\jdk\bin\server\jvm.dll`}}
	if o, _ := find(env, varJava); strings.Contains(o, "-javaagent:") && !f.noAgent {
		j.Modules = append(j.Modules, `C:\jdk\bin\instrument.dll`)
	}
	s.Java = []JVM{j}
}

type fakeJar struct{ err error }

func (fakeJar) Root() string     { return testRoot }
func (fakeJar) Jar() string      { return testJar }
func (j *fakeJar) Ensure() error { return j.err }

const (
	testNetRoot = `D:\Coremetry\Agent\dotnet`
	testHome    = testNetRoot + `\1.21.0`
)

type fakeNet struct {
	home    string
	err     error
	there   bool
	unpacks int
	gac     string // Occupied
}

func (n *fakeNet) Occupied(uint32) (string, error) { return n.gac, nil }

func (*fakeNet) Root() string   { return testNetRoot }
func (n *fakeNet) Home() string { return n.home }
func (n *fakeNet) There() bool  { return n.there }
func (n *fakeNet) Libs(uint32) (map[string]netasm.Name, error) {
	return map[string]netasm.Name{
		"opentelemetry":                       {Name: "OpenTelemetry", Version: netasm.Version{1}, Token: "7bd6737fe5b67e3c"},
		"system.diagnostics.diagnosticsource": {Name: "System.Diagnostics.DiagnosticSource", Version: netasm.Version{11, 0, 0, 1}, Token: "cc7b13ffcd2ddd51"},
	}, nil
}
func (n *fakeNet) Unpack(context.Context) error {
	n.unpacks++
	n.there = n.there || n.err == nil
	return n.err
}

// bench is an engine on such a server.
type bench struct {
	t      *testing.T
	scm    *fakeSCM
	jar    *fakeJar
	net    *fakeNet
	dir    string
	cfg    *config.Config
	in     intent.Intent
	known  bool
	log    bytes.Buffer
	engine *Engine
}

func newBench(t *testing.T, selected ...string) *bench {
	b := &bench{t: t, dir: t.TempDir(), known: true, jar: &fakeJar{}, net: &fakeNet{home: testHome},
		scm: &fakeSCM{now: time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC), pid: 100, svcs: map[string]*Service{}, version: map[string]string{}, net: map[string][]NetProcess{}, files: map[string]tracing.AppFiles{}, fails: map[string]error{},
			ended: map[uint32]time.Time{}, watched: map[uint32]bool{},
			facts: Facts{Host: "WEB01", Admin: true, ServiceAccount: "LocalSystem", NetRelease: 528040, Boot: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)}}}
	b.cfg = &config.Config{ServiceTracing: &config.ServiceTracing{Services: selected}}
	b.cfg.Receivers.OTLP, b.cfg.Receivers.OTLPHTTPPort = config.OTLPOn, 4318
	b.service("Orders", Value{})
	b.fresh()
	return b
}

func (b *bench) service(name string, env Value) {
	b.scm.svcs[name] = &Service{Name: name, Display: name + " Service", Single: true, Env: env}
	b.scm.version[name] = "17.0.9"
	b.scm.start(name)
}

// fresh is the agent after its own restart.
func (b *bench) fresh() {
	b.engine = New(Options{System: b.scm, Package: b.jar, Net: b.net, StateDir: b.dir, HostID: "h", Machine: "WEB01",
		Load: func() (*config.Config, error) {
			if b.cfg == nil {
				return nil, errors.New("no config")
			}
			return b.cfg, nil
		},
		Intent: func() (intent.Intent, bool) { return b.in, b.known },
		Log:    log.New(&b.log, "", 0), Now: func() time.Time { return b.scm.now }})
}

// after lets time pass and does a round.
func (b *bench) after(d time.Duration, name string) Status {
	b.t.Helper()
	b.scm.now = b.scm.now.Add(d)
	rep, err := b.engine.Reconcile(context.Background())
	if err != nil {
		b.t.Fatalf("round: %v", err)
	}
	s, _ := rep.Service(name)
	return s
}

func (b *bench) want(s Status, state State, code string) {
	b.t.Helper()
	if s.State != state || s.Reason.Code != code {
		b.t.Fatalf("%s: %s %+v, want %s %q", s.Name, s.State, s.Reason, state, code)
	}
}

func (b *bench) env(name string) []string {
	b.t.Helper()
	es, err := b.scm.svcs[name].Env.entries()
	if err != nil {
		b.t.Fatal(err)
	}
	return es
}
