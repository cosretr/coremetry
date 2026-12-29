package app

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	"github.com/cilcenk/coremetry/hostagent/internal/collectorcfg"
	"github.com/cilcenk/coremetry/hostagent/internal/config"
	"github.com/cilcenk/coremetry/hostagent/internal/control"
	"github.com/cilcenk/coremetry/hostagent/internal/delivery"
	"github.com/cilcenk/coremetry/hostagent/internal/evlog"
	"github.com/cilcenk/coremetry/hostagent/internal/intent"
	"github.com/cilcenk/coremetry/hostagent/internal/logrotate"
	"github.com/cilcenk/coremetry/hostagent/internal/opampclient"
	"github.com/cilcenk/coremetry/hostagent/internal/platform"
	"github.com/cilcenk/coremetry/hostagent/internal/supervisor"
	"github.com/cilcenk/coremetry/hostagent/internal/svctrace"
	"github.com/cilcenk/coremetry/hostagent/internal/tracing"
)

// tuning shortens the times in tests.
type tuning struct {
	window, settle, tick, retry time.Duration
	conn                        opampclient.Timing
	env                         []string // extra environment of the Collector
	iis                         tracing.System
}

// runManaged is Run with an opamp block: the control engine owns the
// Collector, the OpAMP client only reports and hands intents over. Neither
// waits for the other, so telemetry starts without Coremetry.
func runManaged(ctx context.Context, cfg *config.Config, logger *log.Logger, events *evlog.Log, tu tuning) error {
	out, err := logrotate.Open(filepath.Join(cfg.LogDir, "otelcol.log"), config.LogMaxBytes, config.LogBackups)
	if err != nil {
		return err
	}
	defer out.Close()
	if err := os.MkdirAll(cfg.StateDir, 0o750); err != nil {
		return err
	}
	token := opampclient.TokenSource(cfg.OpAMP) // before the first child process, see there
	file := filepath.Join(cfg.StateDir, CollectorConfigName)
	verify := CollectorVerifier(cfg)
	spec := supervisor.Spec{Binary: CollectorBinary(cfg), Args: []string{"--config=" + file},
		Env: append(cfg.ChildEnv(), tu.env...), Output: out, Verify: verify}
	id := newIdentity(ctx, cfg, verify, logger)
	pools, stopTracing := startTracing(ctx, cmp.Or(tu.iis, tracing.NewSystem()), svctrace.NewSystem(), cfg, true, logger, events)
	defer stopTracing()
	eng := control.New(control.Options{
		StateDir: cfg.StateDir, HostID: id.base.HostID, Machine: id.base.Machine, RemoteOff: !cfg.OpAMP.RemoteAllowed(),
		Render: func(in intent.Intent) ([]byte, error) {
			b, _, err := collectorcfg.Render(renderInput(cfg, in, logger))
			return b, err
		},
		Verify:  verify,
		Install: func(ctx context.Context, b []byte) error { return installRemote(ctx, cfg, file, b, logger) },
		Restore: func(b []byte) error { return control.WriteAtomic(file, b, 0o640) },
		Current: func() ([]byte, bool) { b, err := os.ReadFile(file); return b, err == nil },
		Start:   func() control.Collector { return control.StartSupervised(spec, logger, events) },
		// Does the central Collector take the data?
		Delivery:  deliveryOf(cfg),
		Receivers: receiversOf(cfg), WindowsEvents: eventsOf(cfg),
		// Which pools are traced is chosen on the server; Coremetry can switch
		// it off and rename.
		OnIntent: pools.heard, Extra: pools.component,
		Log: logger, Events: events,
		Window: tu.window, Settle: tu.settle, Tick: tu.tick, Retry: tu.retry,
	})
	conn := opampclient.New(opampclient.Options{
		Config: cfg.OpAMP, StateDir: cfg.StateDir, Agent: eng, Identity: id.get, Token: token,
		Log: logger, Events: events, Timing: tu.conn,
	})
	events.Info("started", evlog.IDStarted, "coremetry-agent "+Version+" started.")
	go watchReceivers(ctx, cfg, logger, events, receiversTick)
	done := make(chan struct{})
	go func() {
		defer close(done)
		firstReport(ctx, eng, id)
		conn.Run(ctx)
	}()
	eng.Run(ctx) // returns when the Collector has stopped
	select {
	case <-done:
	case <-time.After(opampStopWait):
		logger.Printf("opamp: still disconnecting after %s; stopping anyway", opampStopWait)
	}
	logger.Printf("coremetry-agent stopped")
	events.Info("stopped", evlog.IDStopped, "coremetry-agent stopped.")
	return nil
}

// deliveryOf reads the built-in Collector's note; a separately installed one
// writes none.
func deliveryOf(cfg *config.Config) func(time.Time) (control.Component, bool) {
	if !cfg.Collector.Embedded() {
		return nil
	}
	path := delivery.Path(cfg.StateDir)
	return func(now time.Time) (control.Component, bool) {
		r, ok := delivery.Read(path)
		return r.Component(now), ok
	}
}

// opampStopWait — how long stopping waits for the goodbye to the server;
// well inside the service's own stop budget.
const opampStopWait = 6 * time.Second

// firstReport waits up to 10 s for the Collector's first start and version,
// so the first thing Coremetry hears is not "starting".
func firstReport(ctx context.Context, eng *control.Engine, id *identity) {
	end := time.Now().Add(10 * time.Second)
	for time.Now().Before(end) && ctx.Err() == nil {
		if eng.Settled() && !id.asking() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// renderInput lays the intent over the local configuration. Only the
// receiver switches and the interval are taken from it; everything else —
// gateway, proxy, CA, environment, the local OTLP receiver — stays local.
func renderInput(cfg *config.Config, in intent.Intent, logger *log.Logger) collectorcfg.Input {
	c := *cfg
	if in.CollectionInterval != "" {
		c.Receivers.CollectionInterval = in.CollectionInterval
	}
	if in.Receivers.IIS != "" {
		c.Receivers.IIS = in.Receivers.IIS
	}
	out := collectorcfg.Input{Cfg: &c, IIS: resolveIIS(&c, logger), Host: collectorHost(&c, logger),
		HostMetricsOff: in.Receivers.HostMetrics == intent.Off, PerfCountersOff: in.Receivers.PerfCounters == intent.Off}
	if in.Receivers.EventLogSet {
		out.Channels = append([]string{}, in.Receivers.EventLog...) // non-nil: [] means none
	}
	return out
}

// installRemote — installCollectorConfig, and whose fault an error is: only
// the Collector's own "no" to the file speaks against the settings.
func installRemote(ctx context.Context, cfg *config.Config, file string, b []byte, logger *log.Logger) error {
	err := installCollectorConfig(ctx, cfg, file, b, logger)
	var exit *exec.ExitError
	if errors.As(err, new(rejectedConfig)) && errors.As(err, &exit) && exit.Exited() {
		return control.Rejected(err)
	}
	return err
}

// DescribeRemote — the last settings from Coremetry, for the check command;
// "" when there never were any.
func DescribeRemote(cfg *config.Config) string {
	id := hostIdentity(cfg, log.New(io.Discard, "", 0))
	s := control.Describe(cfg.StateDir, id.HostID, id.Machine)
	if s != "" && !cfg.OpAMP.RemoteAllowed() {
		return "ignored (opamp.remote_config: off); last: " + s
	}
	return s
}

// identity is the S2 description. The Collector version is asked for in the
// background, and again when the binary changes.
type identity struct {
	base   opampclient.Identity
	bin    supervisor.Binary
	verify func() error
	log    *log.Logger
	ctx    context.Context

	mu      sync.Mutex
	stamp   string // of the binary asked last
	busy    bool
	version string
}

func newIdentity(ctx context.Context, cfg *config.Config, verify func() error, logger *log.Logger) *identity {
	i := &identity{ctx: ctx, bin: CollectorBinary(cfg), verify: verify, log: logger, base: hostIdentity(cfg, logger)}
	i.refresh()
	return i
}

// hostIdentity — what does not change while the agent runs.
func hostIdentity(cfg *config.Config, logger *log.Logger) opampclient.Identity {
	id := opampclient.Identity{Version: Version, Environment: cfg.Environment, Fleet: cfg.OpAMP.Fleet, HostName: cfg.HostName,
		OSType: runtime.GOOS, Arch: runtime.GOARCH, OSDescription: platform.OSDescription()}
	id.Machine, _ = os.Hostname()
	if id.HostName == "" {
		id.HostName = id.Machine
	}
	var err error
	if id.HostID, err = platform.HostID(); err != nil {
		logger.Printf("opamp: host.id unknown: %v", err)
	}
	return id
}

func (i *identity) get() opampclient.Identity {
	i.refresh()
	i.mu.Lock()
	defer i.mu.Unlock()
	id := i.base
	id.CollectorVersion = i.version
	return id
}

// asking — the running Collector version query is not back yet.
func (i *identity) asking() bool {
	i.mu.Lock()
	defer i.mu.Unlock()
	return i.busy
}

func (i *identity) refresh() {
	fi, err := os.Stat(i.bin.Path)
	i.mu.Lock()
	defer i.mu.Unlock()
	if err != nil {
		i.stamp, i.version = "", ""
		return
	}
	stamp := fmt.Sprint(fi.Size(), fi.ModTime().UnixNano())
	if i.busy || stamp == i.stamp {
		return
	}
	i.busy = true
	go func() {
		var v string
		var err error
		if i.verify != nil {
			err = i.verify()
		}
		if err == nil {
			v, err = supervisor.Version(i.ctx, i.bin)
		}
		if err != nil && i.ctx.Err() == nil {
			i.log.Printf("collector version unknown: %v", err)
		}
		i.mu.Lock()
		i.busy, i.stamp, i.version = false, stamp, v
		i.mu.Unlock()
	}()
}
