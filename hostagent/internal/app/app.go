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

	"github.com/cilcenk/coremetry/hostagent/internal/collectorcfg"
	"github.com/cilcenk/coremetry/hostagent/internal/config"
	"github.com/cilcenk/coremetry/hostagent/internal/evlog"
	"github.com/cilcenk/coremetry/hostagent/internal/logrotate"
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
	if err := os.Rename(tmp, final); err != nil {
		return "", err
	}
	logger.Printf("collector config written sha256=%s path=%s", sum, final)
	return final, nil
}

// Run is the agent's main loop; returns when ctx ends (nil) or on a
// startup error.
func Run(ctx context.Context, cfg *config.Config, logger *log.Logger, events *evlog.Log) error {
	logger.Printf("coremetry-agent %s starting: gateway=%s protocol=%s environment=%s", Version,
		cfg.Gateway.Endpoint, cfg.Gateway.Protocol, cfg.Environment)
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
	sup := supervisor.New(supervisor.Spec{
		Path:   cfg.Collector.Path,
		Args:   []string{"--config=" + cfgPath},
		Env:    cfg.ChildEnv(),
		Output: out,
	}, logger, events)
	events.Info("started", evlog.IDStarted, "coremetry-agent "+Version+" started.")
	err = sup.Run(ctx)
	logger.Printf("coremetry-agent stopped")
	events.Info("stopped", evlog.IDStopped, "coremetry-agent stopped.")
	return err
}
