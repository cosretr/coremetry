package tracing

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// fileOps is the file system next to applicationHost.config.
type fileOps interface {
	Read(path string) ([]byte, error)
	Create(path string, b []byte) error // on disk when it returns
	// Replace puts with in the place of target, which keeps its permissions
	// and goes to backup (ReplaceFileW). errBusy = nothing was moved.
	Replace(target, with, backup string) error
	Pause() // before the next try
	Move(from, to string) error
	Remove(path string)
}

// errBusy — somebody has the file open: IIS itself, a virus scanner, or
// another program that is just writing it.
var errBusy = errors.New("the file is in use")

// busyTries — with Pause in between, about two seconds.
const busyTries = 20

// The two files that stand next to target for a moment.
func beside(target string) (fresh, was string) {
	return target + ".coremetry-new", target + ".coremetry-old"
}

// readHealed reads target. ReplaceFileW can fail after it has moved target
// away; should the agent have died right then, the file is put back first.
func readHealed(ops fileOps, target string) ([]byte, error) {
	b, err := ops.Read(target)
	if !errors.Is(err, os.ErrNotExist) {
		return b, err
	}
	_, was := beside(target)
	if _, werr := ops.Read(was); werr != nil {
		return nil, err
	}
	if err := ops.Move(was, target); err != nil {
		return nil, fmt.Errorf("%s is missing; its copy %s could not be moved back: %w", target, was, err)
	}
	return ops.Read(target)
}

// swap puts next in the place of old. ErrChanged = target is not old any
// more, and what somebody else wrote is there. If next was there for a moment,
// mend (may be nil) can change their version before it is put back.
func swap(ops fileOps, target string, old, next []byte, mend func(theirs []byte) []byte) error {
	now, err := readHealed(ops, target)
	if err != nil {
		return err
	}
	if !bytes.Equal(now, old) {
		return ErrChanged
	}
	fresh, was := beside(target)
	ops.Remove(fresh)
	ops.Remove(was)
	defer ops.Remove(fresh)
	if err := ops.Create(fresh, next); err != nil {
		return err
	}
	if err := replace(ops, target, old, fresh, was); err != nil {
		return err
	}
	theirs, err := ops.Read(was)
	for try := 1; errors.Is(err, errBusy) && try < busyTries; try++ {
		ops.Pause()
		theirs, err = ops.Read(was)
	}
	if err != nil { // it may be somebody's change: it stays where it is
		return fmt.Errorf("%s is replaced, but %s cannot be read: %w", target, was, err)
	}
	if bytes.Equal(theirs, old) {
		ops.Remove(was)
		return nil
	}
	// Somebody wrote between our look and the replacement: what was moved
	// away is theirs, and it goes back.
	back := theirs
	if mend != nil {
		back = mend(theirs)
	}
	ours := target + ".coremetry-ours"
	ops.Remove(ours)
	if err = ops.Create(fresh, back); err == nil {
		err = replace(ops, target, next, fresh, ours)
	}
	if err != nil && !errors.Is(err, ErrChanged) { // ErrChanged: something newer still is there, it stays
		return fmt.Errorf("a change by somebody else is now in %s and could not be put back: %w", was, err)
	}
	ops.Remove(ours)
	ops.Remove(was)
	return ErrChanged
}

// replace puts the file with in the place of target as long as target has the
// content have. Every try looks again, at the last moment: whoever keeps the
// file busy may be writing it.
func replace(ops fileOps, target string, have []byte, with, backup string) error {
	for try := 1; ; try++ {
		now, err := ops.Read(target)
		if err == nil {
			if !bytes.Equal(now, have) {
				return ErrChanged
			}
			if err = ops.Replace(target, with, backup); err == nil {
				return nil
			}
		}
		if errors.Is(err, errBusy) && try < busyTries {
			ops.Pause()
			continue
		}
		if _, rerr := ops.Read(target); errors.Is(rerr, os.ErrNotExist) {
			if merr := ops.Move(backup, target); merr != nil {
				return errors.Join(err, merr, ops.Create(target, have))
			}
		}
		return err
	}
}

// osFiles is fileOps without Replace, which exists only on Windows.
type osFiles struct{}

func (osFiles) Read(path string) ([]byte, error) { return os.ReadFile(path) }
func (osFiles) Move(from, to string) error       { return os.Rename(from, to) }
func (osFiles) Remove(path string)               { _ = os.Remove(path) }
func (osFiles) Pause()                           { time.Sleep(100 * time.Millisecond) }

func (osFiles) Create(path string, b []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
		_ = os.Remove(path)
	}
	return err
}

// bringsOwn — is an automatic instrumentation in the application's bin
// folder? A local folder that does not exist has none; a share that does not
// answer is an error.
func bringsOwn(dir string) (bool, error) {
	es, err := os.ReadDir(filepath.Join(dir, "bin"))
	if errors.Is(err, os.ErrNotExist) && !strings.HasPrefix(dir, `\\`) {
		return false, nil
	}
	if errors.Is(err, os.ErrNotExist) {
		if _, rerr := os.ReadDir(dir); rerr == nil {
			return false, nil // the share answers, there is no bin
		}
	}
	if err != nil {
		return false, err
	}
	for _, e := range es {
		if strings.HasPrefix(strings.ToLower(e.Name()), "opentelemetry.autoinstrumentation") {
			return true, nil
		}
	}
	return false, nil
}
