//go:build windows

package dotnetauto

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/windows"

	"github.com/cilcenk/coremetry/hostagent/internal/hardening"
)

func windowsSystem() system {
	return system{trusted: trusted, protect: protect, register: register}
}

func trusted(dir string) error {
	entries, err := hardening.ReadDACL(dir)
	if err != nil {
		return fmt.Errorf("permissions of %s: %w", dir, err)
	}
	if w := hardening.NonAdminWriters(entries, true); len(w) > 0 {
		for i := range w {
			w[i] = hardening.AccountName(w[i])
		}
		return fmt.Errorf("%s can be changed by %s; only administrators may (install sets that up)", dir, strings.Join(w, ", "))
	}
	return nil
}

func protect(dir string) error { return hardening.Apply(dir, hardening.InstallDirACEs()) }

// registerLimit — about 60 to 160 assemblies; the first start of PowerShell
// on a busy server takes a while.
const registerLimit = 5 * time.Minute

// register runs Windows PowerShell (.NET Framework; PowerShell 7 has no
// System.EnterpriseServices). The script is passed as plain text: no file, so
// no execution policy, and an administrator can read it in the process list.
func register(ctx context.Context, home string, dlls []string) error {
	// In the protected folder: whoever can write the list decides what goes
	// into the cache.
	list := filepath.Join(home, ".coremetry-gac.txt")
	if err := os.WriteFile(list, []byte(strings.Join(dlls, "\r\n")), 0o600); err != nil {
		return err
	}
	defer func() { _ = os.Remove(list) }()
	sys, err := windows.GetSystemDirectory()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, registerLimit)
	defer cancel()
	cmd := exec.CommandContext(ctx, filepath.Join(sys, `WindowsPowerShell\v1.0\powershell.exe`),
		"-NoLogo", "-NoProfile", "-NonInteractive", "-Command", registerScript)
	cmd.Env = append(os.Environ(), listVar+"="+list)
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
		return fmt.Errorf("%w: %s", err, said)
	}
	return nil
}
