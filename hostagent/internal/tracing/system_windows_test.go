//go:build windows

package tracing

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/sys/windows"

	"github.com/cilcenk/coremetry/hostagent/internal/hardening"
)

// These run on any Windows, with or without IIS, and change nothing on it.

func TestWindowsReads(t *testing.T) {
	s := NewSystem().(*server)
	f, err := s.Facts()
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("facts %+v", f)
	if f.Host == "" {
		t.Error("no host name")
	}
	ws, err := s.Workers()
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%d worker processes", len(ws))
	if f.Admin {
		if _, err := s.Events(context.Background(), time.Now().Add(-time.Hour)); err != nil {
			t.Fatalf("event log: %v", err)
		}
	}
}

func TestWindowsOwnProcess(t *testing.T) {
	h, err := openProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, windows.GetCurrentProcessId())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = windows.CloseHandle(h) }()
	if line, err := commandLine(h); err != nil || !strings.Contains(line, "test") {
		t.Errorf("command line %q %v", line, err)
	}
	exe, err := imagePath(h)
	if err != nil || !strings.EqualFold(filepath.Ext(exe), ".exe") {
		t.Errorf("image %q %v", exe, err)
	}
	mods, err := modules(windows.GetCurrentProcessId())
	if err != nil || !loaded(mods, "kernel32.dll") || !loaded(mods, filepath.Base(exe)) {
		t.Errorf("modules %q %v", mods, err)
	}
	if _, ok, err := NewSystem().(*server).worker(windows.GetCurrentProcessId()); ok || err != nil {
		t.Errorf("this is no worker process: %v %v", ok, err)
	}
}

// ReplaceFileW: new content, old permissions, nothing left beside it.
func TestWindowsReplaceKeepsPermissions(t *testing.T) {
	if ok, err := isAdmin(); err != nil || !ok {
		t.Skipf("not an administrator (%v)", err)
	}
	dir := t.TempDir()
	file := filepath.Join(dir, "applicationHost.config")
	if err := os.WriteFile(file, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := hardening.Apply(file, []hardening.ACE{{SID: hardening.SIDEveryone, Mask: hardening.RightFull}, {SID: hardening.SIDUsers, Mask: hardening.RightReadExecute}}); err != nil {
		t.Fatal(err)
	}
	before, err := hardening.ReadDACL(file)
	if err != nil {
		t.Fatal(err)
	}
	if err := swap(winFiles{}, file, []byte("old"), []byte("new"), nil); err != nil {
		t.Fatal(err)
	}
	after, err := hardening.ReadDACL(file)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(file)
	es, _ := os.ReadDir(dir)
	if string(b) != "new" || len(es) != 1 || len(after) != len(before) {
		t.Fatalf("%q, %d files, permissions %+v → %+v", b, len(es), before, after)
	}
	for i := range before {
		if before[i] != after[i] {
			t.Errorf("permission %d: %+v → %+v", i, before[i], after[i])
		}
	}
	if err := swap(winFiles{}, file, []byte("old"), []byte("newer"), nil); err != ErrChanged {
		t.Errorf("err = %v", err)
	}
}

func TestWindowsLock(t *testing.T) {
	if ok, err := isAdmin(); err != nil || !ok {
		t.Skipf("not an administrator (%v)", err)
	}
	sys32 := t.TempDir()
	system := func() *server { return &server{sys32: sys32} }
	ran := false
	if err := system().Locked(context.Background(), func() error { ran = true; return nil }); err != nil || !ran {
		t.Fatalf("without IIS: ran %v, %v", ran, err)
	}
	if err := os.MkdirAll(system().config(""), 0o755); err != nil {
		t.Fatal(err)
	}
	var in atomic.Int32
	done := make(chan error, 4)
	for range 4 {
		s := system() // as if in another process: only the file is shared
		go func() {
			done <- s.Locked(context.Background(), func() error {
				if in.Add(1) != 1 {
					t.Error("two at once")
				}
				time.Sleep(50 * time.Millisecond)
				in.Add(-1)
				return nil
			})
		}()
	}
	for range 4 {
		if err := <-done; err != nil {
			t.Error(err)
		}
	}
	held, free := make(chan struct{}), make(chan struct{})
	go func() {
		done <- system().Locked(context.Background(), func() error { close(held); <-free; return nil })
	}()
	<-held
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := system().Locked(ctx, func() error { return nil }); err == nil {
		t.Error("got a lock that is taken")
	}
	if acl, err := hardening.ReadDACL(system().config(lockFile)); err != nil || len(acl) == 0 || len(hardening.NonAdminReaders(acl)) > 0 {
		t.Errorf("others can open the lock: %+v %v", acl, err)
	}
	close(free)
	if err := <-done; err != nil {
		t.Error(err)
	}
	if es, err := os.ReadDir(system().config("")); err != nil || len(es) > 0 {
		t.Errorf("left behind: %v %v", es, err)
	}
}
