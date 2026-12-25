package app

import (
	"context"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/cilcenk/coremetry/hostagent/internal/collectorcfg"
	"github.com/cilcenk/coremetry/hostagent/internal/config"
	"github.com/cilcenk/coremetry/hostagent/internal/control"
	"github.com/cilcenk/coremetry/hostagent/internal/evlog"
	"github.com/cilcenk/coremetry/hostagent/internal/intent"
	"github.com/cilcenk/coremetry/hostagent/internal/logrotate"
	"github.com/cilcenk/coremetry/hostagent/internal/opampclient"
	"github.com/cilcenk/coremetry/hostagent/internal/platform"
	"github.com/cilcenk/coremetry/hostagent/internal/supervisor"
)

// tuning shortens the times in tests.
type tuning struct {
	window, settle, tick time.Duration
	conn                 opampclient.Timing
	env                  []string // extra environment of the Collector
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
	file := filepath.Join(cfg.StateDir, CollectorConfigName)
	verify := CollectorVerifier(cfg)
	spec := supervisor.Spec{Path: cfg.Collector.Path, Args: []string{"--config=" + file},
		Env: append(cfg.ChildEnv(), tu.env...), Output: out, Verify: verify}
	if cfg.OpAMP.TokenEnv != "" {
		spec.Env = append(spec.Env, cfg.OpAMP.TokenEnv+"=") // the Collector has no use for the token
	}
	eng := control.New(control.Options{
		StateDir: cfg.StateDir,
		Render: func(in intent.Intent) ([]byte, error) {
			b, _, err := collectorcfg.Render(renderInput(cfg, in, logger))
			return b, err
		},
		Verify:  verify,
		Install: func(ctx context.Context, b []byte) error { return installCollectorConfig(ctx, cfg, file, b) },
		Restore: func(b []byte) error { return control.WriteAtomic(file, b, 0o640) },
		Current: func() ([]byte, bool) { b, err := os.ReadFile(file); return b, err == nil },
		Start:   func() control.Collector { return control.StartSupervised(spec, logger, events) },
		Log:     logger, Events: events,
		Window: tu.window, Settle: tu.settle, Tick: tu.tick,
	})
	id := newIdentity(ctx, cfg, verify, logger)
	conn := opampclient.New(opampclient.Options{
		Config: cfg.OpAMP, StateDir: cfg.StateDir, Agent: eng, Identity: id.get,
		Log: logger, Events: events, Timing: tu.conn,
	})
	events.Info("started", evlog.IDStarted, "coremetry-agent "+Version+" started.")
	var wg sync.WaitGroup
	wg.Go(func() {
		id.wait(ctx, 10*time.Second) // so the first report is complete
		conn.Run(ctx)
	})
	eng.Run(ctx) // returns when the Collector has stopped
	wg.Wait()
	logger.Printf("coremetry-agent stopped")
	events.Info("stopped", evlog.IDStopped, "coremetry-agent stopped.")
	return nil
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
	out := collectorcfg.Input{Cfg: &c, IIS: resolveIIS(&c, logger),
		HostMetricsOff: in.Receivers.HostMetrics == intent.Off, PerfCountersOff: in.Receivers.PerfCounters == intent.Off}
	if in.Receivers.EventLogSet {
		out.Channels = append([]string{}, in.Receivers.EventLog...) // non-nil: [] means none
	}
	return out
}

// installCollectorConfig validates b (unless disabled) and swaps it in; on
// an error the file in use is untouched.
func installCollectorConfig(ctx context.Context, cfg *config.Config, file string, b []byte) error {
	if old, err := os.ReadFile(file); err == nil && string(old) == string(b) {
		return nil
	}
	tmp := file + ".new"
	if err := os.WriteFile(tmp, b, 0o640); err != nil {
		return err
	}
	if !cfg.Collector.SkipValidate {
		if err := supervisor.Validate(ctx, cfg.Collector.Path, tmp); err != nil {
			_ = os.Remove(tmp)
			return err
		}
	}
	return os.Rename(tmp, file)
}

// identity is the S2 description. The Collector version is asked for in the
// background, and again when the binary changes.
type identity struct {
	base   opampclient.Identity
	path   string
	verify func() error
	log    *log.Logger
	ctx    context.Context

	mu      sync.Mutex
	stamp   string // of the binary asked last
	busy    bool
	version string
}

func newIdentity(ctx context.Context, cfg *config.Config, verify func() error, logger *log.Logger) *identity {
	host := cfg.HostName
	if host == "" {
		host, _ = os.Hostname()
	}
	v := strings.TrimPrefix(Version, "v")
	i := &identity{ctx: ctx, path: cfg.Collector.Path, verify: verify, log: logger, base: opampclient.Identity{
		Version: v, Environment: cfg.Environment, Fleet: cfg.OpAMP.Fleet, HostName: host,
		HostID: platform.HostID(), OSDescription: platform.OSDescription(),
	}}
	i.refresh()
	return i
}

func (i *identity) get() opampclient.Identity {
	i.refresh()
	i.mu.Lock()
	defer i.mu.Unlock()
	id := i.base
	id.Packages = map[string]string{opampclient.PackageAgent: id.Version}
	if i.version != "" {
		id.Packages[opampclient.PackageCollector] = i.version
	}
	return id
}

// wait gives the running version query up to d.
func (i *identity) wait(ctx context.Context, d time.Duration) {
	t := time.NewTimer(d)
	defer t.Stop()
	for {
		i.mu.Lock()
		busy := i.busy
		i.mu.Unlock()
		if !busy {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			return
		case <-time.After(20 * time.Millisecond):
		}
	}
}

func (i *identity) refresh() {
	fi, err := os.Stat(i.path)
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
			v, err = platform.CollectorVersion(i.ctx, i.path)
		}
		if err != nil && i.ctx.Err() == nil {
			i.log.Printf("collector version unknown: %v", err)
		}
		i.mu.Lock()
		i.busy, i.stamp, i.version = false, stamp, v
		i.mu.Unlock()
	}()
}
