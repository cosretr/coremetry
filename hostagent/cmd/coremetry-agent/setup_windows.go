//go:build windows

package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"

	"github.com/cilcenk/coremetry/hostagent/internal/config"
	"github.com/cilcenk/coremetry/hostagent/internal/hardening"
	"github.com/cilcenk/coremetry/hostagent/internal/setup"
)

// setupHost is the Windows side of "install" from a package.
type setupHost struct {
	account, dir, logDir string
	placed               string // the executable Install put there, "" = it was there before
}

func newSetupHost(account, dir, logDir string) setup.Host {
	return &setupHost{account: account, dir: dir, logDir: logDir}
}

func (h *setupHost) Admin() bool { return windows.GetCurrentProcessToken().IsElevated() }

func (h *setupHost) Name() string { n, _ := os.Hostname(); return n }

func (h *setupHost) InstallDir() (string, error) {
	lay, err := chooseLayout(LayoutInput{Fixed: fixedDrive, ProgramFiles: programFilesDir(), DataDir: config.DefaultBaseDir(),
		DirFlag: h.dir, LogDirFlag: h.logDir})
	return lay.InstallDir, err
}

func (h *setupHost) Protect(dir string) error { return hardening.Apply(dir, hardening.DataDirACEs()) }

func (h *setupHost) Installed() (*setup.Installed, error) {
	m, s, err := openAgentService()
	if errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer func() { s.Close(); _ = m.Disconnect() }()
	c, err := s.Config()
	if err != nil {
		return nil, err
	}
	args, err := windows.DecomposeCommandLine(c.BinaryPathName)
	if err != nil || len(args) == 0 {
		return nil, fmt.Errorf("servis komutu anlaşılamadı: %s", c.BinaryPathName)
	}
	in := &setup.Installed{Exe: args[0], Config: configFromArgs(args[1:]), Disabled: c.StartType == mgr.StartDisabled}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if out, err := exec.CommandContext(ctx, in.Exe, "version").Output(); err == nil {
		in.Version = strings.TrimSpace(string(out))
	}
	return in, nil
}

func (h *setupHost) Install(cfgPath string) (string, error) {
	lay, err := serviceLayout(cfgPath, h.dir, h.logDir)
	if err != nil {
		return "", err
	}
	exe := installedExePath(lay.InstallDir)
	if _, err := os.Stat(exe); os.IsNotExist(err) {
		h.placed = exe
	}
	if err := installService(cfgPath, h.account, lay); err != nil {
		if _, s, oerr := openAgentService(); oerr == nil { // created, a later step failed
			_ = s.Delete()
			s.Close()
		}
		h.removePlaced()
		return "", err
	}
	return lay.InstallDir, nil
}

func (h *setupHost) Remove() error {
	// No pool has been chosen by now: that comes after the service runs.
	_, err := uninstallService(func() error { return nil })
	if err == nil {
		h.removePlaced()
	}
	return err
}

func (h *setupHost) removePlaced() {
	if h.placed != "" {
		_ = retryBusy(func() error { return os.Remove(h.placed) })
		_ = os.Remove(filepath.Dir(h.placed)) // only when empty
	}
}

func (h *setupHost) with(f func(*mgr.Service) error) error {
	m, s, err := openAgentService()
	if err != nil {
		return err
	}
	defer func() { s.Close(); _ = m.Disconnect() }()
	return f(s)
}

func (h *setupHost) Start() error {
	return h.with(func(s *mgr.Service) error {
		// An upgrade keeps the service an older version registered, and that
		// one does not come back after an error. No reason to fail over.
		_ = setRecovery(s)
		if err := s.Start(); err != nil && !errors.Is(err, windows.ERROR_SERVICE_ALREADY_RUNNING) {
			return err
		}
		return nil
	})
}

func (h *setupHost) Stop() error { return h.with(stopAndWait) }

func (h *setupHost) Running() bool {
	return h.with(func(s *mgr.Service) error {
		if st, err := s.Query(); err != nil || st.State != svc.Running {
			return errors.New("not running")
		}
		return nil
	}) == nil
}

// Swap keeps the old executable next to the new one until the new one runs.
// The rename also works while a virus scanner still reads the old file.
func (h *setupHost) Swap(src, exe string) (func() error, func(), error) {
	old := exe + ".old"
	_ = os.Remove(old)
	if err := retryBusy(func() error { return os.Rename(exe, old) }); err != nil {
		return nil, nil, err
	}
	undo := func() error {
		_ = retryBusy(func() error { return os.Remove(exe) })
		return retryBusy(func() error { return os.Rename(old, exe) })
	}
	if err := placeBinary(src, exe); err != nil {
		return nil, nil, errors.Join(err, undo())
	}
	return undo, func() { _ = retryBusy(func() error { return os.Remove(old) }) }, nil
}

// retryBusy — a process that just ended, or a scanner, holds the file for a
// moment.
func retryBusy(f func() error) error {
	var err error
	for range 20 {
		if err = f(); err == nil || os.IsNotExist(err) {
			return err
		}
		time.Sleep(250 * time.Millisecond)
	}
	return err
}
