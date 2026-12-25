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
)

func windowsSystem() system {
	return system{trusted: trusted, protect: protect, own: hardening.Own, register: register}
}

func trusted(path string) error {
	st, err := os.Lstat(path)
	if err != nil {
		return err
	}
	owner, err := hardening.ReadOwner(path)
	if err != nil {
		return fmt.Errorf("owner of %s: %w", path, err)
	}
	entries, err := hardening.ReadDACL(path)
	if err != nil {
		return fmt.Errorf("permissions of %s: %w", path, err)
	}
	if w := hardening.NonAdminControl(owner, entries, st.IsDir()); len(w) > 0 {
		for i := range w {
			w[i] = hardening.AccountName(w[i])
		}
		return fmt.Errorf("%s can be changed by %s; only administrators may (install sets that up)", path, strings.Join(w, ", "))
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
	list := filepath.Join(home, gacList)
	if err := os.Remove(list); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := writeSynced(list, strings.NewReader(strings.Join(dlls, "\r\n"))); err != nil {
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
	cmd.Env = childEnv(os.Environ(), listVar+"="+list)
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
