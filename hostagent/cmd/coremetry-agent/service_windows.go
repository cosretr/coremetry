//go:build windows

package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"

	"github.com/cilcenk/coremetry/hostagent/internal/app"
	"github.com/cilcenk/coremetry/hostagent/internal/config"
	"github.com/cilcenk/coremetry/hostagent/internal/evlog"
)

func isService() bool {
	ok, err := svc.IsWindowsService()
	return err == nil && ok
}

// runService hands control to the SCM.
func runService(cfgPath string) {
	sink, _ := evlog.OpenSink()
	events := evlog.New(sink, nil)
	defer events.Close()
	if err := svc.Run(ServiceName, &handler{cfgPath: cfgPath, events: events}); err != nil {
		events.Error("svc-run", evlog.IDFatal, "coremetry-agent service dispatcher failed: "+err.Error())
	}
}

type handler struct {
	cfgPath string
	events  *evlog.Log
}

// stopWait — how long Stop waits for the Collector before reporting stopped.
const stopWait = 20 * time.Second

func (h *handler) Execute(_ []string, req <-chan svc.ChangeRequest, st chan<- svc.Status) (bool, uint32) {
	st <- svc.Status{State: svc.StartPending}
	cfg, err := config.Load(h.cfgPath)
	if err != nil {
		h.events.Error("config", evlog.IDFatal, "coremetry-agent config invalid ("+h.cfgPath+"): "+err.Error())
		// fall back to the default log dir so the error is also on disk
		if logger, c, lerr := app.OpenLogger(filepath.Join(config.DefaultBaseDir(), "logs"), nil); lerr == nil {
			logger.Printf("fatal: config %s: %v", h.cfgPath, err)
			_ = c.Close()
		}
		return true, 1
	}
	logger, closer, err := app.OpenLogger(cfg.LogDir, nil)
	if err != nil {
		h.events.Error("log", evlog.IDFatal, "coremetry-agent cannot open its log: "+err.Error())
		return true, 2
	}
	defer closer.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- app.Run(ctx, cfg, logger, h.events) }()
	st <- svc.Status{State: svc.Running, Accepts: svc.AcceptStop | svc.AcceptShutdown}

	for {
		select {
		case c := <-req:
			switch c.Cmd {
			case svc.Interrogate:
				st <- c.CurrentStatus
			case svc.Stop, svc.Shutdown:
				st <- svc.Status{State: svc.StopPending, WaitHint: uint32(stopWait / time.Millisecond)}
				cancel()
				select {
				case <-done:
				case <-time.After(stopWait):
					logger.Printf("stop: collector did not exit within %s", stopWait)
				}
				return false, 0
			}
		case err := <-done:
			if err != nil {
				logger.Printf("fatal: %v", err)
				return true, 3
			}
			return false, 0
		}
	}
}

// installService registers the service (auto start, SCM restart on
// failure) and the Event Log source. Admin only.
func installService(cfgPath, account string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer func() { _ = m.Disconnect() }()
	if s, err := m.OpenService(ServiceName); err == nil {
		s.Close()
		return fmt.Errorf("service %s already exists", ServiceName)
	}
	c := mgr.Config{
		DisplayName:      "Coremetry Agent",
		Description:      "Supervises the OpenTelemetry Collector that sends this host's metrics and event logs to the organisation gateway.",
		StartType:        mgr.StartAutomatic,
		DelayedAutoStart: true,
	}
	if !isLocalSystem(account) {
		c.ServiceStartName = account // virtual account: no password
	}
	// The virtual account exists only once the service does, so the
	// service is created first and the grants (account.go) follow; a failed
	// grant deletes the service again so install is all-or-nothing. The
	// data dir is the config file's folder (logs/state live under it by
	// default; a custom log_dir elsewhere is the installer's job).
	s, err := m.CreateService(ServiceName, exe, c, "run", "-config", cfgPath)
	if err != nil {
		return err
	}
	defer s.Close()
	baseDir := filepath.Dir(cfgPath)
	if err := os.MkdirAll(baseDir, 0o755); err != nil {
		_ = s.Delete()
		return err
	}
	for _, g := range grantSteps(account, baseDir) {
		if out, gerr := exec.Command(g.name, g.args...).CombinedOutput(); gerr != nil {
			_ = s.Delete()
			return fmt.Errorf("grant %s for %s: %v: %s", g.what, account, gerr, strings.TrimSpace(string(out)))
		}
	}
	if err := s.SetRecoveryActions([]mgr.RecoveryAction{
		{Type: mgr.ServiceRestart, Delay: 10 * time.Second},
		{Type: mgr.ServiceRestart, Delay: 30 * time.Second},
		{Type: mgr.ServiceRestart, Delay: 60 * time.Second},
	}, 24*60*60); err != nil {
		return fmt.Errorf("recovery actions: %w", err)
	}
	if err := evlog.Install(); err != nil {
		return fmt.Errorf("event log source: %w (service created)", err)
	}
	return nil
}

func uninstallService() error {
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer func() { _ = m.Disconnect() }()
	s, err := m.OpenService(ServiceName)
	if err != nil {
		return err
	}
	defer s.Close()
	if err := s.Delete(); err != nil {
		return err
	}
	_ = evlog.Remove()
	return nil
}
