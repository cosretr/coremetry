// Package app wires the agent: config → Collector config → supervised
// Collector. Shared by the console and the Windows service entry points.
package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/cilcenk/coremetry/hostagent/internal/collectorcfg"
	"github.com/cilcenk/coremetry/hostagent/internal/config"
	"github.com/cilcenk/coremetry/hostagent/internal/control"
	"github.com/cilcenk/coremetry/hostagent/internal/embedcol"
	"github.com/cilcenk/coremetry/hostagent/internal/evlog"
	"github.com/cilcenk/coremetry/hostagent/internal/hardening"
	"github.com/cilcenk/coremetry/hostagent/internal/logrotate"
	"github.com/cilcenk/coremetry/hostagent/internal/platform"
	"github.com/cilcenk/coremetry/hostagent/internal/supervisor"
	"github.com/cilcenk/coremetry/hostagent/internal/svctrace"
	"github.com/cilcenk/coremetry/hostagent/internal/tracing"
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
	return collectorcfg.Render(collectorcfg.Input{Cfg: cfg, IIS: resolveIIS(cfg, logger), Host: collectorHost(cfg, logger)})
}

// collectorHost — host.name / host.id / os.type for the built-in Collector:
// the same values resourcedetection reports, so a server that moves to the
// built-in one stays the same host in Coremetry.
func collectorHost(cfg *config.Config, logger *log.Logger) collectorcfg.Host {
	h := collectorcfg.Host{OSType: runtime.GOOS}
	var err error
	if h.Name, err = os.Hostname(); err != nil && logger != nil {
		logger.Printf("host.name unknown: %v", err)
	}
	if !cfg.Collector.Embedded() { // the rest comes from its own resourcedetection
		return collectorcfg.Host{Name: h.Name}
	}
	if h.ID, err = platform.HostID(); err != nil && logger != nil {
		logger.Printf("host.id unknown: %v", err)
	}
	return h
}

// CollectorBinary — collector.path, or this executable's collector command.
func CollectorBinary(cfg *config.Config) supervisor.Binary {
	if !cfg.Collector.Embedded() {
		return supervisor.Binary{Path: cfg.Collector.Path}
	}
	exe, err := os.Executable()
	if err != nil {
		exe = os.Args[0]
	}
	return supervisor.Binary{Path: exe, Prefix: []string{embedcol.Subcommand}}
}

func resolveIIS(cfg *config.Config, logger *log.Logger) bool {
	installed, perr := platform.IISInstalled()
	iis := platform.ResolveIIS(cfg.Receivers.IIS, installed, perr)
	if logger != nil {
		logger.Printf("iis receiver: mode=%s installed=%v probe_err=%v → %v", cfg.Receivers.IIS, installed, perr, iis)
	}
	return iis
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
	if err := installCollectorConfig(ctx, cfg, final, b, logger); err != nil {
		if _, serr := os.Stat(final); serr == nil && errors.As(err, new(rejectedConfig)) {
			logger.Printf("new collector config rejected, keeping previous: %v", err)
			return final, nil
		}
		return "", err
	}
	logger.Printf("collector config written sha256=%s path=%s", sum, final)
	return final, nil
}

// rejectedConfig — "<collector> validate" did not pass (or did not run).
type rejectedConfig struct{ err error }

func (e rejectedConfig) Error() string { return e.err.Error() }
func (e rejectedConfig) Unwrap() error { return e.err }

// installCollectorConfig validates b (unless disabled) and swaps it in; on
// an error the file in use is untouched.
func installCollectorConfig(ctx context.Context, cfg *config.Config, file string, b []byte, logger *log.Logger) error {
	old, oldErr := os.ReadFile(file)
	if oldErr == nil && string(old) == string(b) {
		return nil
	}
	tmp := file + ".new"
	if err := os.WriteFile(tmp, b, 0o640); err != nil {
		return err
	}
	if !cfg.Collector.SkipValidate {
		if err := supervisor.Validate(ctx, CollectorBinary(cfg), tmp); err != nil {
			_ = os.Remove(tmp)
			return rejectedConfig{err}
		}
	}
	if oldErr == nil || errors.Is(oldErr, os.ErrNotExist) { // else unknown: keep them
		dropPositions(filepath.Join(cfg.StateDir, collectorcfg.PositionsDir), collectorcfg.StalePositions(old, b), logger)
	}
	if err := control.Replace(tmp, file); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// dropPositions — these event log channels start at now. No Collector has the
// files open: the one in use, if any, does not keep these positions. An error
// is no reason to go without a Collector.
func dropPositions(dir string, receivers []string, logger *log.Logger) {
	for _, id := range receivers {
		file := filepath.Join(dir, collectorcfg.PositionsFile(id))
		if _, err := os.Lstat(file); errors.Is(err, os.ErrNotExist) {
			continue
		}
		// Renamed first: that waits out a virus scanner.
		err := control.Replace(file, file+".old")
		if err == nil {
			_ = os.Remove(file + ".old")
			logger.Printf("event log position of %s is not from the last run of this server's Collector: it starts at now", id)
		} else {
			logger.Printf("warning: old event log position of %s not removed, events may be sent twice: %v", id, err)
		}
	}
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
// the organisation layout), the Collector binary (the agent itself when it is
// built in) and the folder it sits in.
func PermissionTargets(cfgPath string, cfg *config.Config) []hardening.Target {
	bin := CollectorBinary(cfg).Path
	out := []hardening.Target{
		{What: "config file", Path: cfgPath},
		{What: "data dir", Path: filepath.Dir(cfgPath), Dir: true},
		{What: "log dir", Path: cfg.LogDir, Dir: true},
		{What: "state dir", Path: cfg.StateDir, Dir: true},
		{What: "collector", Path: bin},
		{What: "collector dir", Path: filepath.Dir(bin), Dir: true},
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
	if cfg.OpAMP != nil {
		return runManaged(ctx, cfg, logger, events, tuning{})
	}
	_, stopTracing := startTracing(ctx, tracing.NewSystem(), svctrace.NewSystem(), cfg, false, logger, events)
	defer stopTracing()
	sup := supervisor.New(supervisor.Spec{
		Binary: CollectorBinary(cfg),
		Env:    cfg.ChildEnv(),
		Verify: CollectorVerifier(cfg),
	}, logger, events)
	// "<collector> validate" executes the binary too: verify it first.
	if !sup.WaitVerified(ctx) {
		logger.Printf("coremetry-agent stopped")
		return nil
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
	go watchReceivers(ctx, cfg, logger, events, receiversTick)
	err = sup.Run(ctx)
	logger.Printf("coremetry-agent stopped")
	events.Info("stopped", evlog.IDStopped, "coremetry-agent stopped.")
	return err
}
