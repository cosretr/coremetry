// Package logrotate is a size-based rotating file writer: <name>.log is
// the active file, <name>.1.log … <name>.N.log the backups (1 = newest).
// Disk use per stream is bounded by MaxBytes × (Backups + 1) plus one
// write; while the files cannot be renamed, by one MaxBytes more.
// Platform-neutral; Windows only adds the rules that a file must be closed
// before it is renamed, which rotate follows, and that it cannot be renamed
// while another program has it open (a log viewer, a virus scanner). That
// must not end the logging: the active file is then written on.
package logrotate

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// rotateRetry — how often a rotation that did not work is tried again.
const rotateRetry = time.Minute

// Writer is safe for concurrent use.
type Writer struct {
	mu       sync.Mutex
	path     string
	maxBytes int64
	backups  int
	f        *os.File // nil: closed, or it could not be opened again
	size     int64
	closed   bool
	retryAt  time.Time // of a rotation that did not work; zero = the last one did
	now      func() time.Time
}

// Open creates the directory if needed and appends to path.
func Open(path string, maxBytes int64, backups int) (*Writer, error) {
	if maxBytes <= 0 || backups < 0 {
		return nil, fmt.Errorf("logrotate: bad policy %d/%d", maxBytes, backups)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return nil, err
	}
	w := &Writer{path: path, maxBytes: maxBytes, backups: backups, now: time.Now}
	if err := w.open(); err != nil {
		return nil, err
	}
	return w, nil
}

func (w *Writer) open() error {
	f, err := os.OpenFile(w.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o640)
	if err != nil {
		return err
	}
	st, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return err
	}
	w.f, w.size = f, st.Size()
	return nil
}

// Write rotates first when p would push the active file past maxBytes
// (a single write larger than maxBytes still lands whole in a fresh file).
// An error is about this write only, the next one starts anew.
func (w *Writer) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return 0, os.ErrClosed
	}
	if w.f == nil {
		if err := w.open(); err != nil {
			return 0, err
		}
	}
	if w.size > 0 && w.size+int64(len(p)) > w.maxBytes && !w.now().Before(w.retryAt) {
		if err := w.rotate(); err != nil {
			return 0, err
		}
	}
	n, err := w.f.Write(p)
	w.size += int64(n)
	return n, err
}

// BackupName — SAF: the i-th backup path (i ≥ 1).
func BackupName(path string, i int) string {
	ext := filepath.Ext(path)
	return fmt.Sprintf("%s.%d%s", strings.TrimSuffix(path, ext), i, ext)
}

// rotate leaves an open file behind, a fresh one or the old one; an error
// means there is none.
func (w *Writer) rotate() error {
	err := w.f.Close()
	w.f = nil
	if err == nil {
		err = w.shift()
	}
	if err != nil && w.size >= 2*w.maxBytes {
		// Nobody lets go of it. Its content goes, the disk does not fill up.
		err = errors.Join(err, os.Truncate(w.path, 0))
	}
	if oerr := w.open(); oerr != nil {
		return errors.Join(err, oerr)
	}
	if err == nil {
		w.retryAt = time.Time{}
		return nil
	}
	if w.retryAt.IsZero() || w.size == 0 { // the first time and when it was emptied, not every minute
		n, _ := fmt.Fprintf(w.f, "%s logrotate: this file cannot be rotated; writing on in it, next try in %s; it is emptied at %d bytes: %v\n",
			w.now().UTC().Format("2006/01/02 15:04:05"), rotateRetry, 2*w.maxBytes, err)
		w.size += int64(n)
	}
	w.retryAt = w.now().Add(rotateRetry)
	return nil
}

// shift moves the closed active file to .1. The backups move up only as far as
// the first free number: an attempt that stops half-way leaves one, so the
// attempts after it do not push out one more backup each.
func (w *Writer) shift() error {
	if w.backups == 0 {
		return ignoreMissing(os.Remove(w.path))
	}
	free := 1
	for ; free < w.backups; free++ {
		if _, err := os.Lstat(BackupName(w.path, free)); errors.Is(err, os.ErrNotExist) {
			break
		}
	}
	if err := ignoreMissing(os.Remove(BackupName(w.path, free))); err != nil {
		return err
	}
	for i := free - 1; i >= 1; i-- {
		if err := os.Rename(BackupName(w.path, i), BackupName(w.path, i+1)); err != nil {
			return err
		}
	}
	return ignoreMissing(os.Rename(w.path, BackupName(w.path, 1)))
}

func ignoreMissing(err error) error {
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

// Close closes the active file.
func (w *Writer) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.closed = true
	if w.f == nil {
		return nil
	}
	err := w.f.Close()
	w.f = nil
	return err
}
