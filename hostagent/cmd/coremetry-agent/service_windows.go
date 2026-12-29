//go:build windows

package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"

	"github.com/cilcenk/coremetry/hostagent/internal/app"
	"github.com/cilcenk/coremetry/hostagent/internal/config"
	"github.com/cilcenk/coremetry/hostagent/internal/dotnetauto"
	"github.com/cilcenk/coremetry/hostagent/internal/evlog"
	"github.com/cilcenk/coremetry/hostagent/internal/hardening"
	"github.com/cilcenk/coremetry/hostagent/internal/javaauto"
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
	sweepAtStart(logger)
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

// fixedDrive — is <letter>: a fixed local disk? CD-ROM, removable and
// network drives are never install or log targets.
func fixedDrive(letter byte) bool {
	root, err := windows.UTF16PtrFromString(string(rune(letter)) + `:\`)
	if err != nil {
		return false
	}
	return windows.GetDriveType(root) == windows.DRIVE_FIXED
}

// installService copies the running exe to the install dir (D:\Coremetry\
// Agent or Program Files, see install_paths.go), registers that copy as the
// service (auto start, SCM restart on failure), locks down the install,
// data, log and state dirs and registers the Event Log source. Admin only.
func installService(cfgPath, account string, lay Layout) error {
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
	if lay.WriteLogDir {
		if err := writeLogDir(cfgPath, lay.LogDir); err != nil {
			return fmt.Errorf("write log_dir into %s: %w", cfgPath, err)
		}
	}
	cfg, err := config.Load(cfgPath)
	if err != nil {
		return err
	}
	exe := installedExePath(lay.InstallDir)
	if err := placeBinary(src, exe); err != nil {
		return fmt.Errorf("install binary: %w", err)
	}
	c := mgr.Config{
		DisplayName:      "Coremetry Agent",
		Description:      "Collects this host's metrics and event logs and sends them to the organisation's central OpenTelemetry Collector.",
		StartType:        mgr.StartAutomatic,
		DelayedAutoStart: true,
	}
	if !isLocalSystem(account) {
		c.ServiceStartName = account // virtual account: no password
	}
	// The virtual account exists only once the service does, so the
	// service is created first and the grants (account.go) follow; a failed
	// grant deletes the service again so install is all-or-nothing. The
	// data dir is the config file's folder; the log dir (E:\Logs\… by
	// default) and the state dir get the same DACL when they live elsewhere.
	// Each DACL is replaced (Administrators + SYSTEM only, protected) BEFORE
	// the account grant, which then adds Modify for a virtual account.
	s, err := m.CreateService(ServiceName, exe, c, "run", "-config", cfgPath)
	if err != nil {
		return err
	}
	defer s.Close()
	dirs := hardenDirs(filepath.Dir(cfgPath), cfg.LogDir, cfg.StateDir)
	for _, d := range dirs {
		if err := os.MkdirAll(d, 0o755); err != nil {
			_ = s.Delete()
			return err
		}
		if err := hardening.Apply(d, hardening.DataDirACEs()); err != nil {
			_ = s.Delete()
			return fmt.Errorf("acl on %s: %w", d, err)
		}
	}
	for _, g := range grantSteps(account, dirs...) {
		if out, gerr := exec.Command(g.name, g.args...).CombinedOutput(); gerr != nil {
			_ = s.Delete()
			return fmt.Errorf("grant %s for %s: %v: %s", g.what, account, gerr, strings.TrimSpace(string(out)))
		}
	}
	if err := setRecovery(s); err != nil {
		return fmt.Errorf("recovery actions: %w", err)
	}
	if err := evlog.Install(); err != nil {
		return fmt.Errorf("event log source: %w (service created)", err)
	}
	return nil
}

// setRecovery has the SCM start the agent again when it ends without being
// told to: after a crash, and after Execute gave an error (a log folder on a
// disk that comes late, an unreadable config). Without the flag Windows counts
// only the crash and the service stays down. A stop, a shutdown and "disable"
// end without an error. The last delay repeats: an error that stays costs one
// attempt every five minutes. The count starts over after a day without one.
func setRecovery(s *mgr.Service) error {
	var acts []mgr.RecoveryAction
	for _, d := range recoveryDelays {
		acts = append(acts, mgr.RecoveryAction{Type: mgr.ServiceRestart, Delay: d})
	}
	return errors.Join(s.SetRecoveryActions(acts, 24*60*60), s.SetRecoveryActionsOnNonCrashFailures(true))
}

var recoveryDelays = []time.Duration{10 * time.Second, 30 * time.Second, time.Minute, 5 * time.Minute}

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
	// A file that is there already would keep its owner.
	if err := os.Remove(tmp); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	out, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o755)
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
// runs takeBack, which undoes what the agent wrote into IIS, and then deletes
// the service. Without the stop the SCM only marks it for deletion and the
// agent keeps running until the next reboot; it would also write the IIS
// pools again. Operator requirement (2026-12-15): the agent can always be
// switched off or removed, so only takeBack's own error stops the removal.
func uninstallService(takeBack func() error) ([]string, error) {
	m, s, err := openAgentService()
	if err != nil {
		return nil, err
	}
	defer func() { s.Close(); _ = m.Disconnect() }()
	kept := leftDirs(s)
	if err := stopAndWait(s); err != nil {
		return nil, err
	}
	if err := takeBack(); err != nil {
		return nil, err
	}
	if err := s.Delete(); err != nil {
		return nil, err
	}
	_ = evlog.Remove()
	return kept, nil
}

// leftDirs — the folders uninstall leaves in place (operator 2026-12-16:
// logs may be kept), read from the service's command line and its config.
// Best effort: an unreadable config only drops the lines it would give.
func leftDirs(s *mgr.Service) []string {
	sc, err := s.Config()
	if err != nil {
		return nil
	}
	args, err := windows.DecomposeCommandLine(sc.BinaryPathName)
	if err != nil || len(args) == 0 {
		return nil
	}
	out := []string{"install dir: " + filepath.Dir(args[0])}
	if pkg := dotnetauto.New(filepath.Dir(args[0])).Root(); isDir(pkg) {
		// A running application may still have it loaded.
		out = append(out, ".NET instrumentation: "+pkg+" (delete it only after the pools and services traced with it have restarted; if a pool was ever traced, its assemblies are also in the global assembly cache)")
	}
	if pkg := javaauto.New(filepath.Dir(args[0])).Root(); isDir(pkg) {
		// A Java that started with it still reads from it.
		out = append(out, "Java instrumentation: "+pkg+" (delete it only after the services traced with it have restarted)")
	}
	cfgPath := configFromArgs(args[1:])
	out = append(out, "data dir: "+filepath.Dir(cfgPath))
	if cfg, err := config.Load(cfgPath); err == nil {
		out = append(out, "log dir: "+cfg.LogDir, "state dir: "+cfg.StateDir)
	}
	return out
}

func isDir(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}

// installedAgent reads the registered service with the least rights; nil = it
// is not installed.
func installedAgent() (*agentInfo, error) {
	scm, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT)
	if err != nil {
		return nil, err
	}
	defer func() { _ = windows.CloseServiceHandle(scm) }()
	name, err := windows.UTF16PtrFromString(ServiceName)
	if err != nil {
		return nil, err
	}
	h, err := windows.OpenService(scm, name, windows.SERVICE_QUERY_CONFIG|windows.SERVICE_QUERY_STATUS)
	if errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("service %s: %w", ServiceName, err)
	}
	s := &mgr.Service{Name: ServiceName, Handle: h}
	defer s.Close()
	c, err := s.Config()
	if err != nil {
		return nil, err
	}
	args, err := windows.DecomposeCommandLine(c.BinaryPathName)
	if err != nil || len(args) == 0 {
		return nil, fmt.Errorf("service %s: command line %q: %w", ServiceName, c.BinaryPathName, err)
	}
	st, err := s.Query()
	if err != nil {
		return nil, err
	}
	return &agentInfo{Exe: args[0], Config: configFromArgs(args[1:]), Disabled: c.StartType == mgr.StartDisabled, Running: st.State == svc.Running}, nil
}

// disableService — local kill switch that needs no Coremetry: stop the
// agent (and its Collector) and keep it from starting again, including
// after a reboot or an SCM recovery restart; then takeBack undoes what the
// agent wrote into IIS. enable undoes it.
func disableService(takeBack func() error) error {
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
	if err := stopAndWait(s); err != nil {
		return err
	}
	return takeBack()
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
	if err := setRecovery(s); err != nil {
		return fmt.Errorf("recovery actions: %w", err)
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
		if errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
			err = fmt.Errorf("%w: %w", errNoService, err)
		}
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
