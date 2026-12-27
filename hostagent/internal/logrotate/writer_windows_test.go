package logrotate

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// Another program reads the log and does not let it be renamed, as a viewer
// that follows it does: every line is still written, no backup is lost over
// it, and the rotation is made up for once the program is gone.
func TestRotationWaitsForReader(t *testing.T) {
	p := filepath.Join(t.TempDir(), "agent.log")
	for i, s := range []string{"one", "two", "three"} {
		if err := os.WriteFile(BackupName(p, i+1), []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	const maxBytes = 1000
	w, err := Open(p, maxBytes, 3)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	now := time.Now()
	w.now = func() time.Time { return now }
	name, err := syscall.UTF16PtrFromString(p)
	if err != nil {
		t.Fatal(err)
	}
	reader, err := syscall.CreateFile(name, syscall.GENERIC_READ, syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE, nil, syscall.OPEN_EXISTING, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	line := strings.Repeat("x", 299) + "\n"
	for range 5 {
		if _, err := w.Write([]byte(line)); err != nil {
			t.Fatal(err)
		}
		now = now.Add(rotateRetry)
	}
	if b, _ := os.ReadFile(p); strings.Count(string(b), line) != 5 {
		t.Fatalf("lines are missing:\n%s", b)
	}
	backup := func(i int) string { b, _ := os.ReadFile(BackupName(p, i)); return string(b) }
	if backup(2) != "one" || backup(3) != "two" {
		t.Errorf("backups: %q %q", backup(2), backup(3))
	}
	if err := syscall.CloseHandle(reader); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write([]byte("fresh\n")); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(p); string(b) != "fresh\n" || strings.Count(backup(1), line) != 5 || backup(2) != "one" {
		t.Errorf("not rotated: %q, backup 2 %q", b, backup(2))
	}
}
