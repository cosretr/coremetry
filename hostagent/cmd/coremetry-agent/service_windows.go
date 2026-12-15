//go:build windows

package main

import (
	"context"
	"fmt"
	"io"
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
	"github.com/cilcenk/coremetry/hostagent/internal/hardening"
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
	app.AuditPermissions(h.cfgPath, cfg, logger, h.events)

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

// installService copies the running exe to Program Files, registers that
// copy as the service (auto start, SCM restart on failure), locks down the
// install and data dirs and registers the Event Log source. Admin only.
func installService(cfgPath, account string) error {
	src, err := os.Executable()
	if err != nil {
		return err
	}
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer func() { _ = m.Disconnect() }()
	// An existing service is never overwritten (its exe may be running):
	// uninstall first.
	if s, err := m.OpenService(ServiceName); err == nil {
		s.Close()
		return fmt.Errorf("service %s already exists", ServiceName)
	}
	exe := installedExePath(programFilesDir())
	if err := placeBinary(src, exe); err != nil {
		return fmt.Errorf("install binary: %w", err)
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
	// default; a custom log_dir elsewhere is the installer's job). Its DACL
	// is replaced (Administrators + SYSTEM only, protected) BEFORE the
	// account grant, which then adds Modify for a virtual account.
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
	if err := hardening.Apply(baseDir, hardening.DataDirACEs()); err != nil {
		_ = s.Delete()
		return fmt.Errorf("data dir acl: %w", err)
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

// placeBinary creates the install dir with its protected DACL
// (Administrators / SYSTEM full, Users read + execute) and copies src
// there (via a temp file + rename, so a half-written exe is never the
// service binary). Installing from the target itself skips the copy.
func placeBinary(src, dst string) error {
	dir := filepath.Dir(dst)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if err := hardening.Apply(dir, hardening.InstallDirACEs()); err != nil {
		return err
	}
	if samePath(src, dst) {
		return nil
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := dst + ".new"
	out, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, dst); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// uninstallService stops the service first (its Collector exits with it),
// then deletes it. Without the stop the SCM only marks it for deletion and
// the agent keeps running until the next reboot. Operator requirement
// (2026-12-15): the agent can always be switched off or removed. Faz 3
// adds "revert every injection" in front of this.
func uninstallService() error {
	m, s, err := openAgentService()
	if err != nil {
		return err
	}
	defer func() { s.Close(); _ = m.Disconnect() }()
	if err := stopAndWait(s); err != nil {
		return err
	}
	if err := s.Delete(); err != nil {
		return err
	}
	_ = evlog.Remove()
	return nil
}

// disableService — local kill switch that needs no Coremetry: stop the
// agent (and its Collector) and keep it from starting again, including
// after a reboot or an SCM recovery restart. enable undoes it.
func disableService() error {
	m, s, err := openAgentService()
	if err != nil {
		return err
	}
	defer func() { s.Close(); _ = m.Disconnect() }()
	c, err := s.Config()
	if err != nil {
		return err
	}
	c.StartType = mgr.StartDisabled
	c.DelayedAutoStart = false
	if err := s.UpdateConfig(c); err != nil {
		return fmt.Errorf("set start type disabled: %w", err)
	}
	return stopAndWait(s)
}

// enableService restores automatic (delayed) start and starts the agent.
func enableService() error {
	m, s, err := openAgentService()
	if err != nil {
		return err
	}
	defer func() { s.Close(); _ = m.Disconnect() }()
	c, err := s.Config()
	if err != nil {
		return err
	}
	c.StartType = mgr.StartAutomatic
	c.DelayedAutoStart = true
	if err := s.UpdateConfig(c); err != nil {
		return fmt.Errorf("set start type automatic: %w", err)
	}
	if st, err := s.Query(); err == nil && st.State == svc.Running {
		return nil
	}
	return s.Start()
}

func openAgentService() (*mgr.Mgr, *mgr.Service, error) {
	m, err := mgr.Connect()
	if err != nil {
		return nil, nil, err
	}
	s, err := m.OpenService(ServiceName)
	if err != nil {
		_ = m.Disconnect()
		return nil, nil, fmt.Errorf("service %s: %w", ServiceName, err)
	}
	return m, s, nil
}

// stopAndWait sends Stop unless already stopped and waits for Stopped a
// little longer than the service's own Collector stop budget.
func stopAndWait(s *mgr.Service) error {
	st, err := s.Query()
	if err != nil {
		return err
	}
	if st.State == svc.Stopped {
		return nil
	}
	if st.State != svc.StopPending {
		if _, err := s.Control(svc.Stop); err != nil {
			return fmt.Errorf("stop: %w", err)
		}
	}
	deadline := time.Now().Add(stopWait + 10*time.Second)
	for time.Now().Before(deadline) {
		if st, err := s.Query(); err == nil && st.State == svc.Stopped {
			return nil
		}
		time.Sleep(300 * time.Millisecond)
	}
	return fmt.Errorf("service %s did not stop within %s", ServiceName, stopWait+10*time.Second)
}
