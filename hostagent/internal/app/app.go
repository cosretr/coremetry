// Package app wires the agent: config → Collector config → supervised
// Collector. Shared by the console and the Windows service entry points.
package app

import (
	"context"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/hostagent/internal/collectorcfg"
	"github.com/cilcenk/coremetry/hostagent/internal/config"
	"github.com/cilcenk/coremetry/hostagent/internal/evlog"
	"github.com/cilcenk/coremetry/hostagent/internal/hardening"
	"github.com/cilcenk/coremetry/hostagent/internal/logrotate"
	"github.com/cilcenk/coremetry/hostagent/internal/opampclient"
	"github.com/cilcenk/coremetry/hostagent/internal/platform"
	"github.com/cilcenk/coremetry/hostagent/internal/supervisor"
)

// Version is set by -ldflags "-X …/internal/app.Version=…".
var Version = "dev"

// CollectorConfigName — the rendered file under state_dir.
const CollectorConfigName = "collector.yaml"

// OpenLogger opens the agent's rotating log (plus extra, e.g. stderr in
// console mode).
func OpenLogger(dir string, extra io.Writer) (*log.Logger, io.Closer, error) {
	w, err := logrotate.Open(filepath.Join(dir, "agent.log"), config.LogMaxBytes, config.LogBackups)
	if err != nil {
		return nil, nil, err
	}
	var out io.Writer = w
	if extra != nil {
		out = io.MultiWriter(w, extra)
	}
	return log.New(out, "", log.LstdFlags|log.LUTC), w, nil
}

// RenderFor resolves IIS and renders the Collector config.
func RenderFor(cfg *config.Config, logger *log.Logger) ([]byte, string, error) {
	installed, perr := platform.IISInstalled()
	iis := platform.ResolveIIS(cfg.Receivers.IIS, installed, perr)
	if logger != nil {
		logger.Printf("iis receiver: mode=%s installed=%v probe_err=%v → %v", cfg.Receivers.IIS, installed, perr, iis)
	}
	return collectorcfg.Render(collectorcfg.Input{Cfg: cfg, IIS: iis})
}

// WriteCollectorConfig renders, validates (unless disabled) and atomically
// replaces state_dir/collector.yaml. On validation failure the previous
// file stays in place and is used; with no previous file it is an error.
func WriteCollectorConfig(ctx context.Context, cfg *config.Config, logger *log.Logger) (string, error) {
	if err := os.MkdirAll(cfg.StateDir, 0o750); err != nil {
		return "", err
	}
	b, sum, err := RenderFor(cfg, logger)
	if err != nil {
		return "", err
	}
	final := filepath.Join(cfg.StateDir, CollectorConfigName)
	if old, err := os.ReadFile(final); err == nil && string(old) == string(b) {
		logger.Printf("collector config unchanged sha256=%s", sum)
		return final, nil
	}
	tmp := final + ".new"
	if err := os.WriteFile(tmp, b, 0o640); err != nil {
		return "", err
	}
	if !cfg.Collector.SkipValidate {
		if verr := supervisor.Validate(ctx, cfg.Collector.Path, tmp); verr != nil {
			_ = os.Remove(tmp)
			if _, err := os.Stat(final); err == nil {
				logger.Printf("new collector config rejected, keeping previous: %v", verr)
				return final, nil
			}
			return "", verr
		}
	}
	if err := replaceFile(tmp, final); err != nil {
		return "", err
	}
	logger.Printf("collector config written sha256=%s path=%s", sum, final)
	return final, nil
}

// replaceFile — os.Rename that waits out a reader. On Windows a file that
// is open for reading (the OpAMP client reports it, a virus scanner looks
// at it) cannot be replaced; failing here would keep the Collector down.
func replaceFile(tmp, final string) error {
	var err error
	for range 20 {
		if err = os.Rename(tmp, final); err == nil {
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	return err
}

// CollectorVerifier — the pre-start check for collector.sha256 (nil when
// no pin is configured).
func CollectorVerifier(cfg *config.Config) func() error {
	if cfg.Collector.SHA256 == "" {
		return nil
	}
	path, want := cfg.Collector.Path, cfg.Collector.SHA256
	return func() error { return hardening.VerifySHA256(path, want) }
}

// PermissionTargets — the paths the agent trusts: its config file, the
// data dir (the config's folder), the log and state dirs (E:\Logs\… on
// the organisation layout), the Collector binary and the folder it sits in.
func PermissionTargets(cfgPath string, cfg *config.Config) []hardening.Target {
	out := []hardening.Target{
		{What: "config file", Path: cfgPath},
		{What: "data dir", Path: filepath.Dir(cfgPath), Dir: true},
		{What: "log dir", Path: cfg.LogDir, Dir: true},
		{What: "state dir", Path: cfg.StateDir, Dir: true},
		{What: "collector", Path: cfg.Collector.Path},
		{What: "collector dir", Path: filepath.Dir(cfg.Collector.Path), Dir: true},
	}
	if cfg.OpAMP != nil && cfg.OpAMP.TokenFile != "" {
		out = append(out, hardening.Target{What: "opamp token file", Path: cfg.OpAMP.TokenFile, Secret: true})
	}
	return out
}

// AuditPermissions warns (agent log + one Event Log warning) when a
// trusted path is writable by non-admin principals. It never refuses to
// start: existing installs keep running (operator 2026-12-16). Returns the
// findings for the check command.
func AuditPermissions(cfgPath string, cfg *config.Config, logger *log.Logger, events *evlog.Log) []hardening.Finding {
	findings, errs := hardening.Audit(PermissionTargets(cfgPath, cfg), hardening.ReadDACL, hardening.AccountName)
	for _, err := range errs {
		logger.Printf("permission check skipped: %v", err)
	}
	if len(findings) == 0 {
		return nil
	}
	msgs := make([]string, len(findings))
	for i, f := range findings {
		msgs[i] = f.String()
		logger.Printf("warning: %s", msgs[i])
	}
	events.Warning("permissions", evlog.IDWarning,
		"coremetry-agent: a path it trusts is open to non-admin principals; whoever can write it controls what this service (LocalSystem by default) runs or sends, and whoever can read the token file can register agents. Restrict it to Administrators and SYSTEM.\r\n"+
			strings.Join(msgs, "\r\n"))
	return findings
}

// Run is the agent's main loop; returns when ctx ends (nil) or on a
// startup error.
func Run(ctx context.Context, cfg *config.Config, logger *log.Logger, events *evlog.Log) error {
	logger.Printf("coremetry-agent %s starting: gateway=%s protocol=%s environment=%s", Version,
		cfg.Gateway.Endpoint, cfg.Gateway.Protocol, cfg.Environment)
	sup := supervisor.New(supervisor.Spec{
		Path:   cfg.Collector.Path,
		Env:    cfg.ChildEnv(),
		Verify: CollectorVerifier(cfg),
	}, logger, events)
	oa, stopOpAMP := startOpAMP(ctx, cfg, sup, logger)
	defer stopOpAMP()
	// "<collector> validate" executes the binary too: verify it first.
	if !sup.WaitVerified(ctx) {
		logger.Printf("coremetry-agent stopped")
		return nil
	}
	if oa != nil {
		go func() { // reported only; the Collector does not wait for it
			v, err := supervisor.Version(ctx, cfg.Collector.Path)
			if err != nil {
				logger.Printf("opamp: collector version unknown: %v", err)
				return
			}
			oa.SetCollectorVersion(v)
		}()
	}
	cfgPath, err := WriteCollectorConfig(ctx, cfg, logger)
	if err != nil {
		events.Error("config", evlog.IDFatal, "coremetry-agent cannot start the Collector: "+err.Error())
		return fmt.Errorf("collector config: %w", err)
	}
	out, err := logrotate.Open(filepath.Join(cfg.LogDir, "otelcol.log"), config.LogMaxBytes, config.LogBackups)
	if err != nil {
		return err
	}
	defer out.Close()
	sup.Spec.Args = []string{"--config=" + cfgPath}
	sup.Spec.Output = out
	events.Info("started", evlog.IDStarted, "coremetry-agent "+Version+" started.")
	err = sup.Run(ctx)
	logger.Printf("coremetry-agent stopped")
	events.Info("stopped", evlog.IDStopped, "coremetry-agent stopped.")
	return err
}

// opampStopWait — how long stopping waits for the goodbye to the server;
// well inside the service's own stop budget.
const opampStopWait = 6 * time.Second

// startOpAMP starts the optional management connection. Whatever goes wrong
// there is logged and the Collector runs as if it were not configured.
func startOpAMP(ctx context.Context, cfg *config.Config, sup *supervisor.Supervisor, logger *log.Logger) (*opampclient.Agent, func()) {
	if cfg.OpAMP == nil {
		return nil, func() {}
	}
	host := opampclient.Host{Name: cfg.HostName, OSType: runtime.GOOS, Arch: runtime.GOARCH, OSDescription: platform.OSDescription()}
	host.Machine, _ = os.Hostname()
	if host.Name == "" {
		host.Name = host.Machine
	}
	id, err := platform.HostID()
	if err != nil {
		logger.Printf("opamp: host.id unknown: %v", err)
	}
	host.ID = id
	oa, err := opampclient.New(opampclient.Options{
		Config: cfg.OpAMP, Environment: cfg.Environment, Version: Version, Host: host,
		StateDir: cfg.StateDir, ConfigFile: filepath.Join(cfg.StateDir, CollectorConfigName),
		State: sup.State, Log: logger,
	})
	if err != nil {
		logger.Printf("opamp: not started: %v", err)
		return nil, func() {}
	}
	octx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() { defer close(done); oa.Run(octx) }()
	return oa, func() {
		cancel()
		select {
		case <-done:
		case <-time.After(opampStopWait):
			logger.Printf("opamp: still disconnecting after %s; stopping anyway", opampStopWait)
		}
	}
}
