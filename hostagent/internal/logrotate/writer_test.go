package logrotate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestBackupName(t *testing.T) {
	for in, want := range map[string]string{
		"/x/agent.log": "/x/agent.3.log",
		"/x/agent":     "/x/agent.3",
	} {
		if got := BackupName(in, 3); got != want {
			t.Errorf("%s → %s, want %s", in, got, want)
		}
	}
}

func TestRotationBoundsDisk(t *testing.T) {
	cases := []struct {
		name            string
		maxBytes        int64
		backups, writes int
		wantFiles       int
	}{
		{"keeps N backups", 100, 3, 50, 4},
		{"no backups", 100, 0, 50, 1},
		{"under limit", 1000, 3, 5, 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			p := filepath.Join(dir, "agent.log")
			w, err := Open(p, c.maxBytes, c.backups)
			if err != nil {
				t.Fatal(err)
			}
			line := []byte(strings.Repeat("x", 39) + "\n") // 40 B
			for i := 0; i < c.writes; i++ {
				if _, err := w.Write(line); err != nil {
					t.Fatal(err)
				}
			}
			if err := w.Close(); err != nil {
				t.Fatal(err)
			}
			ents, _ := os.ReadDir(dir)
			if len(ents) != c.wantFiles {
				t.Fatalf("files %d, want %d", len(ents), c.wantFiles)
			}
			var total int64
			for _, e := range ents {
				st, _ := os.Stat(filepath.Join(dir, e.Name()))
				if st.Size() > c.maxBytes {
					t.Errorf("%s is %d B > %d", e.Name(), st.Size(), c.maxBytes)
				}
				total += st.Size()
			}
			if total > c.maxBytes*int64(c.backups+1) {
				t.Errorf("total %d B over budget", total)
			}
		})
	}
}

func TestReopenAppends(t *testing.T) {
	p := filepath.Join(t.TempDir(), "agent.log")
	for i := 0; i < 2; i++ {
		w, err := Open(p, 1<<20, 1)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte("line\n"))
		_ = w.Close()
	}
	b, _ := os.ReadFile(p)
	if string(b) != "line\nline\n" {
		t.Fatalf("%q", b)
	}
}

func TestBadPolicy(t *testing.T) {
	if _, err := Open(filepath.Join(t.TempDir(), "a.log"), 0, 1); err == nil {
		t.Fatal("want error")
	}
}

// A rotation that does not work ended the logging until the next start of the
// service. The folder in the backup's place stands for a file Windows does not
// let go of (writer_windows_test.go has the real thing).
func TestWritesOnWhenRotationFails(t *testing.T) {
	p := filepath.Join(t.TempDir(), "agent.log")
	blocked := BackupName(p, 1)
	if err := os.MkdirAll(filepath.Join(blocked, "x"), 0o750); err != nil {
		t.Fatal(err)
	}
	const maxBytes = 1000
	w, err := Open(p, maxBytes, 1)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	now := time.Date(2026, 12, 27, 20, 0, 0, 0, time.UTC)
	w.now = func() time.Time { return now }
	write := func(s string) {
		t.Helper()
		if n, err := w.Write([]byte(s + "\n")); err != nil || n != len(s)+1 {
			t.Fatalf("%d %v", n, err)
		}
	}
	content := func() string { b, _ := os.ReadFile(p); return string(b) }

	write(strings.Repeat("a", maxBytes-10))
	write("after the limit")
	write("and one more")
	if c := content(); !strings.HasSuffix(c, "after the limit\nand one more\n") || strings.Count(c, "logrotate: this file cannot be rotated") != 1 {
		t.Fatalf("%q", c)
	}
	// The disk stays bounded also when it never works again.
	for range 100 {
		now = now.Add(rotateRetry)
		write(strings.Repeat("b", 99))
		if st, err := os.Stat(p); err != nil || st.Size() > 2*maxBytes+500 {
			t.Fatalf("%v, %d bytes", err, st.Size())
		}
	}
	// It does again: not before the next try is due.
	now = now.Add(rotateRetry)
	write(strings.Repeat("c", maxBytes))
	if err := os.RemoveAll(blocked); err != nil {
		t.Fatal(err)
	}
	write("not yet")
	if _, err := os.Stat(blocked); err == nil {
		t.Fatal("tried again at once")
	}
	now = now.Add(rotateRetry)
	write("fresh")
	if c := content(); c != "fresh\n" {
		t.Fatalf("%q", c)
	}
	if b, _ := os.ReadFile(blocked); !strings.Contains(string(b), "not yet") {
		t.Fatal("the backup is not the old file")
	}
}

// The file cannot even be opened again: that write is lost, not the next one.
func TestOpensAgainLater(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "logs")
	p := filepath.Join(dir, "agent.log")
	w, err := Open(p, 100, 1)
	if err != nil {
		t.Fatal(err)
	}
	line := []byte(strings.Repeat("x", 79) + "\n")
	if _, err := w.Write(line); err != nil {
		t.Fatal(err)
	}
	_ = w.f.Close() // Windows removes no open file
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write(line); err == nil {
		t.Fatal("written into a folder that is gone")
	}
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write(line); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write(line); err == nil {
		t.Fatal("written after Close")
	}
}
