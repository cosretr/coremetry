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

// Spec describes the child process.
type Spec struct {
	Path   string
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

	mu    sync.Mutex
	state State
}

// State is a snapshot of the child for status reporting (OpAMP health).
type State struct {
	Running   bool
	Refused   bool // Verify rejected the binary; nothing is running
	StartedAt time.Time
	Starts    int64
	LastError string // why the last run ended or the start failed; "" = never
}

// State returns the current snapshot.
func (s *Supervisor) State() State {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state
}

func (s *Supervisor) setState(f func(*State)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f(&s.state)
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
			return nil
		}
		ran := s.now().Sub(t0)
		d := s.Backoff.Next(ran)
		var refused refusedError
		if errors.As(err, &refused) {
			s.refused(refused.err, d)
		} else {
			s.setState(func(st *State) { st.Running, st.Refused, st.LastError = false, false, err.Error() })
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
	s.setState(func(st *State) { st.Running, st.Refused, st.LastError = false, true, err.Error() })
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

func (s *Supervisor) runOnce(ctx context.Context) error {
	if s.Spec.Verify != nil {
		if err := s.Spec.Verify(); err != nil {
			return refusedError{err}
		}
	}
	cmd := exec.Command(s.Spec.Path, s.Spec.Args...)
	cmd.Env = append(os.Environ(), s.Spec.Env...)
	cmd.Stdout, cmd.Stderr = s.Spec.Output, s.Spec.Output
	prepare(cmd)
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start: %w", err)
	}
	n := s.starts.Add(1)
	s.setState(func(st *State) { st.Running, st.Refused, st.StartedAt, st.Starts = true, false, s.now(), n })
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
		s.setState(func(st *State) { st.Running = false })
		return ctx.Err()
	}
}

// Validate runs "<collector> validate --config=<file>" (bounded).
func Validate(ctx context.Context, collector, cfgPath string) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	var out bytes.Buffer
	cmd := exec.CommandContext(ctx, collector, "validate", "--config="+cfgPath)
	cmd.Stdout, cmd.Stderr = &out, &out
	prepare(cmd)
	if err := cmd.Run(); err != nil {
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
func Version(ctx context.Context, collector string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	var out bytes.Buffer
	cmd := exec.CommandContext(ctx, collector, "--version")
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
