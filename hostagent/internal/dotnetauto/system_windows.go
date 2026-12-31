//go:build windows

package dotnetauto

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/windows"

	"github.com/cilcenk/coremetry/hostagent/internal/hardening"
	"github.com/cilcenk/coremetry/hostagent/internal/netasm"
	"github.com/cilcenk/coremetry/hostagent/internal/tracing"
)

func windowsSystem() system {
	return system{trusted: hardening.OnlyAdmins, protect: protect, own: hardening.Own, cached: cached,
		lock: func(ctx context.Context, dir string) (func(), error) {
			return tracing.TakeLock(ctx, filepath.Join(dir, lockFile))
		},
		register: func(ctx context.Context, home string, dlls []string) error {
			return cacheScript(ctx, registerScript, home, dlls)
		},
		unregister: func(ctx context.Context, home string, dlls []string) error {
			return cacheScript(ctx, unregisterScript, home, dlls)
		},
		windir: windows.GetWindowsDirectory, admin: tracing.IsAdmin, fileVersion: tracing.FileVersion,
		processes: netProcesses, references: references}
}

// lockFile lies in the install folder, which only administrators can write.
const lockFile = "dotnet.lock"

func protect(dir string) error { return hardening.Apply(dir, hardening.InstallDirACEs()) }

// registerLimit — about 60 to 160 assemblies; the first start of PowerShell
// on a busy server takes a while.
const registerLimit = 5 * time.Minute

// cached — the folder of the .NET Framework 4 cache for assemblies that run
// as 32 and as 64 bit, which all of ours are.
func cached(n netasm.Name) (string, error) {
	dir, err := windows.GetWindowsDirectory()
	return filepath.Join(dir, `Microsoft.NET\assembly\GAC_MSIL`, n.Name, fmt.Sprintf("v4.0_%s__%s", n.Version, n.Token), n.Name+".dll"), err
}

// cacheScript runs Windows PowerShell (.NET Framework; PowerShell 7 has no
// System.EnterpriseServices). The script is passed as plain text: no file, so
// no execution policy, and an administrator can read it in the process list.
func cacheScript(ctx context.Context, script, home string, dlls []string) error {
	// In the protected folder: whoever can write the list decides what goes
	// into the cache.
	list := filepath.Join(home, gacList)
	if err := os.Remove(list); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := writeSynced(list, strings.NewReader(strings.Join(dlls, "\r\n"))); err != nil {
		return err
	}
	defer func() { _ = os.Remove(list) }()
	_, err := powershell(ctx, registerLimit, script, listVar+"="+list)
	return err
}

// powershell runs the script without a window and returns what it prints.
func powershell(ctx context.Context, limit time.Duration, script string, env ...string) (string, error) {
	sys, err := windows.GetSystemDirectory()
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	cmd := exec.CommandContext(ctx, filepath.Join(sys, `WindowsPowerShell\v1.0\powershell.exe`),
		"-NoLogo", "-NoProfile", "-NonInteractive", "-Command", script)
	cmd.Env = childEnv(os.Environ(), env...)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		said := strings.Join(strings.Fields(strings.ToValidUTF8(out.String(), "?")), " ")
		if len(said) > 500 {
			said = strings.ToValidUTF8(said[:500], "") + "…"
		}
		return "", fmt.Errorf("%w: %s", err, said)
	}
	return out.String(), nil
}
