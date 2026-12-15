package supervisor

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"
)

// TestHelperProcess is the fake Collector: the test binary re-executed.
func TestHelperProcess(t *testing.T) {
	switch os.Getenv("HOSTAGENT_HELPER") {
	case "":
		return
	case "exit":
		fmt.Fprintln(os.Stderr, "fake collector: exiting")
		os.Exit(3)
	case "sleep":
		fmt.Fprintln(os.Stdout, "fake collector: running proxy="+os.Getenv("HTTPS_PROXY"))
		time.Sleep(time.Minute)
		os.Exit(0)
	}
}

type syncBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuf) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}
func (s *syncBuf) String() string { s.mu.Lock(); defer s.mu.Unlock(); return s.b.String() }

func helper(mode string, out *syncBuf) Spec {
	return Spec{
		Path:   os.Args[0],
		Args:   []string{"-test.run=^TestHelperProcess$"},
		Env:    []string{"HOSTAGENT_HELPER=" + mode, "HTTPS_PROXY=http://proxy.example.internal:8080"},
		Output: out,
	}
}

func TestRestartsCrashingChild(t *testing.T) {
	out := &syncBuf{}
	s := New(helper("exit", out), nil, nil)
	s.Backoff = &Backoff{Initial: 10 * time.Millisecond, Max: 20 * time.Millisecond, ResetAfter: time.Hour}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- s.Run(ctx) }()
	deadline := time.Now().Add(20 * time.Second)
	for s.Starts() < 3 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if s.Starts() < 3 {
		t.Fatalf("starts %d, want ≥ 3", s.Starts())
	}
	if !bytes.Contains([]byte(out.String()), []byte("fake collector: exiting")) {
		t.Fatalf("child stderr not captured: %q", out.String())
	}
}

func TestStopsChildOnCancel(t *testing.T) {
	out := &syncBuf{}
	s := New(helper("sleep", out), nil, nil)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- s.Run(ctx) }()
	deadline := time.Now().Add(20 * time.Second)
	for !bytes.Contains([]byte(out.String()), []byte("running")) && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if !bytes.Contains([]byte(out.String()), []byte("proxy=http://proxy.example.internal:8080")) {
		t.Fatalf("child env not passed: %q", out.String())
	}
	t0 := time.Now()
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(StopGrace + 5*time.Second):
		t.Fatal("Run did not return after cancel")
	}
	if time.Since(t0) > StopGrace {
		t.Fatalf("stop took %v", time.Since(t0))
	}
	if s.Starts() != 1 {
		t.Fatalf("starts %d, want 1", s.Starts())
	}
}

func TestValidate(t *testing.T) {
	if err := Validate(context.Background(), "/nonexistent/otelcol-contrib", "/x.yaml"); err == nil {
		t.Fatal("want error for missing binary")
	}
}
