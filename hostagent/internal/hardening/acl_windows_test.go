//go:build windows

package hardening

import (
	"os/exec"
	"testing"

	"golang.org/x/sys/windows"
)

// A folder that somebody else made: Apply takes it from them.
func TestWindowsApplyTakesTheFolder(t *testing.T) {
	if !windows.GetCurrentProcessToken().IsElevated() {
		t.Skip("not an administrator")
	}
	dir := t.TempDir()
	if out, err := exec.Command("icacls.exe", dir, "/setowner", "*"+SIDUsers).CombinedOutput(); err != nil {
		t.Fatalf("icacls: %v: %s", err, out)
	}
	check := func(want bool) {
		t.Helper()
		owner, err := ReadOwner(dir)
		if err != nil {
			t.Fatal(err)
		}
		acl, err := ReadDACL(dir)
		if err != nil {
			t.Fatal(err)
		}
		if w := NonAdminControl(owner, acl, true); (len(w) == 0) != want {
			t.Fatalf("owner %s, others: %q", owner, w)
		}
	}
	check(false)
	if err := Apply(dir, InstallDirACEs()); err != nil {
		t.Fatal(err)
	}
	check(true)
}
