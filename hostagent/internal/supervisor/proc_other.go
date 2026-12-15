//go:build !windows

package supervisor

import (
	"log"
	"os/exec"
	"syscall"
	"time"
)

func prepare(cmd *exec.Cmd) {}

func attach(cmd *exec.Cmd, _ *log.Logger) func() { return func() {} }

// stop: SIGTERM, then SIGKILL after grace.
func stop(cmd *exec.Cmd, done <-chan error, grace time.Duration) {
	_ = cmd.Process.Signal(syscall.SIGTERM)
	select {
	case <-done:
	case <-time.After(grace):
		_ = cmd.Process.Kill()
		<-done
	}
}
