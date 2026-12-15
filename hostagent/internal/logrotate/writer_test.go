package logrotate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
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
