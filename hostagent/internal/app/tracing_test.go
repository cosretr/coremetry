package app

import (
	"bytes"
	"context"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/hostagent/internal/control"
	"github.com/cilcenk/coremetry/hostagent/internal/opamptest"
	"github.com/cilcenk/coremetry/hostagent/internal/svctrace"
	"github.com/cilcenk/coremetry/hostagent/internal/tracing"
)

// readOnlyIIS serves one pool and fails the test when anything is written.
type readOnlyIIS struct {
	tracing.System // nil: whatever is not below must not be called
	t              *testing.T
	mu             sync.Mutex
	rounds         int
}

func (f *readOnlyIIS) Locked(_ context.Context, g func() error) error {
	f.mu.Lock()
	f.rounds++
	f.mu.Unlock()
	return g()
}
func (f *readOnlyIIS) Facts() (tracing.Facts, error) {
	return tracing.Facts{Host: "WEB01", Admin: true, IISMajor: 10, NetRelease: 528049}, nil
}
func (f *readOnlyIIS) ReadConfig() ([]byte, error) {
	return []byte(`<configuration><system.applicationHost><applicationPools><add name="Shop" managedRuntimeVersion="v2.0" /></applicationPools></system.applicationHost></configuration>`), nil
}
func (f *readOnlyIIS) Workers() ([]tracing.Worker, error) { return nil, nil }
func (f *readOnlyIIS) Events(context.Context, time.Time) ([]tracing.Event, error) {
	return nil, nil
}
func (f *readOnlyIIS) WatchCrashes(ctx context.Context, _ func(tracing.Event)) error {
	<-ctx.Done()
	return ctx.Err()
}
func (f *readOnlyIIS) ReplaceConfig(_, _ []byte, _ func([]byte) []byte) error {
	f.t.Error("applicationHost.config written")
	return tracing.ErrUnsupported
}

func agentYAML(t *testing.T, x *e2e, tracingBlock string) {
	t.Helper()
	file := filepath.Join(t.TempDir(), "agent.yaml")
	// The loop reads the file anew: only the tracing block and the receiver count.
	body := "gateway: {endpoint: 'otel-gateway.example.internal:4317'}\nenvironment: prep\n" + tracingBlock
	if err := os.WriteFile(file, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	x.cfg.File = file
}

// The pools are one component of the health report, and what Coremetry says
// reaches them.
func TestManagedReportsPools(t *testing.T) {
	x := newE2E(t)
	iis := &readOnlyIIS{t: t}
	x.iis = iis
	agentYAML(t, x, "tracing: {iis_pools: [Shop]}\n")
	x.run(t)
	status := func(a opamptest.Agent) string {
		return a.Health.GetComponentHealthMap()[control.ComponentTracing].GetStatus()
	}
	// No pool of this kind can be traced, whatever the build: it is only named.
	x.wait(t, "pool named", func(a opamptest.Agent) bool { return status(a) == "1 havuz: 1 engelli" })
	x.srv.Publish(map[string]string{"10-base-a.yaml": "instrumentation: off\n"})
	a := x.wait(t, "switched off", func(a opamptest.Agent) bool { return status(a) == "1 havuz: 1 izlenmiyor" })
	if _, there := a.Health.GetComponentHealthMap()[control.ComponentIntent]; there {
		t.Error("instrumentation is still called inactive")
	}
	x.srv.Publish(map[string]string{"10-base-a.yaml": "instrumentation: auto\n"})
	x.wait(t, "on again", func(a opamptest.Agent) bool { return status(a) == "1 havuz: 1 engelli" })
	x.srv.Publish(map[string]string{"10-base-a.yaml": "agent: off\n"})
	x.wait(t, "agent off", func(a opamptest.Agent) bool { return status(a) == "1 havuz: 1 izlenmiyor" })
}

func TestNoPoolNoComponent(t *testing.T) {
	x := newE2E(t)
	iis := &readOnlyIIS{t: t}
	x.iis = iis
	agentYAML(t, x, "")
	x.run(t)
	x.wait(t, "running", func(a opamptest.Agent) bool { return collectorState(a) == "running" })
	if _, there := x.agent().Health.GetComponentHealthMap()[control.ComponentTracing]; there {
		t.Error("a component without a pool")
	}
	iis.mu.Lock()
	defer iis.mu.Unlock()
	if iis.rounds > 0 {
		t.Error("looked at IIS although no pool was ever selected")
	}
}

// Off Windows the loop ends by itself and says nothing.
func TestStartTracingElsewhere(t *testing.T) {
	x := newE2E(t)
	agentYAML(t, x, "tracing: {iis_pools: all}\n")
	var buf bytes.Buffer
	l, stop := startTracing(context.Background(), &elsewhere{}, svctrace.NewSystem(), x.cfg, false, log.New(&buf, "", 0), nil)
	time.Sleep(50 * time.Millisecond)
	stop()
	if l.component() != nil || strings.Contains(buf.String(), "iis-tracing") {
		t.Errorf("%v %s", l.component(), &buf)
	}
	x.cfg.File = ""
	if l, stop = startTracing(context.Background(), &elsewhere{}, svctrace.NewSystem(), x.cfg, false, log.New(io.Discard, "", 0), nil); l.eng != nil || l.component() != nil {
		t.Error("a loop without a file")
	}
	stop()
}

type elsewhere struct{ tracing.System }

func (elsewhere) Locked(context.Context, func() error) error { return tracing.ErrUnsupported }
func (elsewhere) WatchCrashes(context.Context, func(tracing.Event)) error {
	return tracing.ErrUnsupported
}

// The console engine finds the state dir and what Coremetry said last.
func TestConsoleTracing(t *testing.T) {
	x := newE2E(t)
	agentYAML(t, x, "tracing: {iis_pools: [Shop]}\n")
	e := Tracing(x.cfg.File, t.TempDir(), nil, nil)
	if e == nil {
		t.Fatal("no engine")
	}
	if e = Tracing(filepath.Join(t.TempDir(), "missing.yaml"), t.TempDir(), nil, nil); e == nil {
		t.Fatal("no engine without a config file")
	}
}
