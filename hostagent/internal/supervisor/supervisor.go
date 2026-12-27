// Package supervisor runs the Collector as a child process of the agent
// (design doc K2): start, restart with backoff when it exits, stop when
// the service stops. Platform specifics (process group / job object and
// how a child is stopped) live in proc_windows.go / proc_other.go.
package supervisor

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"regexp"
	"sync"
	"sync/atomic"
	"time"

	"github.com/cilcenk/coremetry/hostagent/internal/evlog"
)

// StopGrace — how long a stopping Collector gets before it is killed
// (POSIX only; on Windows the child is terminated, see proc_windows.go).
const StopGrace = 10 * time.Second

// Binary is the Collector's command: an executable and the arguments that
// come before the Collector's own (the built-in one is a subcommand).
type Binary struct {
	Path   string
	Prefix []string
}

func (b Binary) args(own ...string) []string { return append(append([]string{}, b.Prefix...), own...) }

// Spec describes the child process.
type Spec struct {
	Binary Binary
	Args   []string
	Env    []string  // added to the agent's own environment
	Output io.Writer // stdout + stderr of the child (rotating otelcol.log)
	// Verify, when set, runs before every start (collector.sha256); an
	// error keeps the child from starting and is retried with backoff.
	Verify func() error
}

// refusedError — Verify rejected the binary; nothing was started.
type refusedError struct{ err error }

func (e refusedError) Error() string { return "refused: " + e.err.Error() }
func (e refusedError) Unwrap() error { return e.err }

// Supervisor keeps one child running until Run's context ends.
type Supervisor struct {
	Spec    Spec
	Log     *log.Logger
	Events  *evlog.Log
	Backoff *Backoff
	starts  atomic.Int64
	now     func() time.Time

	mu sync.Mutex
	st Status
}

// Status is a snapshot of the child for the health report.
type Status struct {
	Running bool
	Since   time.Time // start of the running child
	Exits   int       // unexpected exits and refused starts so far
	LastErr string    // of the last exit or refusal
	Refused bool      // the last failure was Verify, nothing was started
}

// Status — safe from any goroutine.
func (s *Supervisor) Status() Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.st
}

func (s *Supervisor) setStatus(f func(*Status)) {
	s.mu.Lock()
	f(&s.st)
	s.mu.Unlock()
}

// New — logger and events may be nil.
func New(spec Spec, logger *log.Logger, events *evlog.Log) *Supervisor {
	if logger == nil {
		logger = log.New(io.Discard, "", 0)
	}
	return &Supervisor{Spec: spec, Log: logger, Events: events, Backoff: DefaultBackoff(), now: time.Now}
}

// Starts — how many times the child was started (tests, status).
func (s *Supervisor) Starts() int64 { return s.starts.Load() }

// Run blocks until ctx is done, then stops the child and returns nil.
func (s *Supervisor) Run(ctx context.Context) error {
	for {
		t0 := s.now()
		err := s.runOnce(ctx)
		if ctx.Err() != nil {
			s.setStatus(func(st *Status) { st.Running = false })
			return nil
		}
		ran := s.now().Sub(t0)
		d := s.Backoff.Next(ran)
		var refused refusedError
		if errors.As(err, &refused) {
			s.refused(refused.err, d)
		} else {
			s.setStatus(func(st *Status) {
				st.Running, st.Refused, st.LastErr = false, false, err.Error()
				st.Exits++
			})
			s.Log.Printf("collector exited after %s: %v; restarting in %s", ran.Round(time.Second), err, d)
			s.Events.Error("collector-exit", evlog.IDFatal,
				fmt.Sprintf("Collector exited (%v); the agent restarts it with backoff. Details: agent.log / otelcol.log. Further repeats are suppressed for an hour.", err))
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(d):
		}
	}
}

func (s *Supervisor) refused(err error, retry time.Duration) {
	s.setStatus(func(st *Status) {
		st.Running, st.Refused, st.LastErr = false, true, err.Error()
		st.Exits++
	})
	s.Log.Printf("collector start refused: %v; retrying in %s", err, retry)
	s.Events.Error("collector-refused", evlog.IDFatal,
		fmt.Sprintf("coremetry-agent refused to start the Collector: %v. Check collector.path / collector.sha256 in agent.yaml. Further repeats are suppressed for an hour.", err))
}

// WaitVerified blocks until Verify passes (true) or ctx ends (false). Run
// calls it implicitly before every start; app.Run calls it first because
// "<collector> validate" executes the binary too.
func (s *Supervisor) WaitVerified(ctx context.Context) bool {
	if s.Spec.Verify == nil {
		return true
	}
	for {
		err := s.Spec.Verify()
		if err == nil {
			return true
		}
		d := s.Backoff.Next(0)
		s.refused(err, d)
		select {
		case <-ctx.Done():
			return false
		case <-time.After(d):
		}
	}
}

// lossy drops what cannot be written. An error would end the copying of the
// child's output for as long as it runs, and close the pipe it writes to.
type lossy struct{ w io.Writer }

func (l lossy) Write(p []byte) (int, error) {
	_, _ = l.w.Write(p)
	return len(p), nil
}

func (s *Supervisor) runOnce(ctx context.Context) error {
	if s.Spec.Verify != nil {
		if err := s.Spec.Verify(); err != nil {
			return refusedError{err}
		}
	}
	cmd := exec.Command(s.Spec.Binary.Path, s.Spec.Binary.args(s.Spec.Args...)...)
	cmd.Env = append(os.Environ(), s.Spec.Env...)
	if s.Spec.Output != nil {
		out := lossy{s.Spec.Output}
		cmd.Stdout, cmd.Stderr = out, out
	}
	prepare(cmd)
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start: %w", err)
	}
	s.starts.Add(1)
	s.setStatus(func(st *Status) { st.Running, st.Refused, st.Since = true, false, s.now() })
	release := attach(cmd, s.Log)
	defer release()
	s.Log.Printf("collector started pid=%d", cmd.Process.Pid)

	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		if err == nil {
			err = errors.New("exit status 0")
		}
		return err
	case <-ctx.Done():
		s.Log.Printf("stopping collector pid=%d", cmd.Process.Pid)
		stop(cmd, done, StopGrace)
		s.setStatus(func(st *Status) { st.Running = false })
		return ctx.Err()
	}
}

// Validate runs "<collector> validate --config=<file>" (bounded).
func Validate(ctx context.Context, collector Binary, cfgPath string) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	var out bytes.Buffer
	cmd := exec.CommandContext(ctx, collector.Path, collector.args("validate", "--config="+cfgPath)...)
	cmd.Stdout, cmd.Stderr = &out, &out
	prepare(cmd)
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil { // killed by the time limit: no verdict on the config
			return fmt.Errorf("collector validate: %w", ctx.Err())
		}
		msg := out.String()
		if len(msg) > 2000 {
			msg = msg[:2000]
		}
		return fmt.Errorf("collector validate: %w: %s", err, msg)
	}
	return nil
}

var versionRE = regexp.MustCompile(`version v?([0-9]+\.[0-9]+\.[0-9]+[0-9A-Za-z.+-]*)`)

// Version runs "<collector> --version" (bounded) and returns the SemVer
// without a leading v. Call it only after Verify passed.
func Version(ctx context.Context, collector Binary) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	var out bytes.Buffer
	cmd := exec.CommandContext(ctx, collector.Path, collector.args("--version")...)
	cmd.Stdout, cmd.Stderr = &out, &out
	prepare(cmd)
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("collector --version: %w", err)
	}
	m := versionRE.FindSubmatch(out.Bytes())
	if m == nil {
		return "", errors.New("collector --version: no version in the output")
	}
	return string(m[1]), nil
}
