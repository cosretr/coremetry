// Package logrotate is a size-based rotating file writer: <name>.log is
// the active file, <name>.1.log … <name>.N.log the backups (1 = newest).
// Disk use per stream is bounded by MaxBytes × (Backups + 1) plus one
// write. Platform-neutral; Windows only adds the rule that a file must
// be closed before it is renamed, which Rotate already follows.
package logrotate

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// Writer is safe for concurrent use.
type Writer struct {
	mu       sync.Mutex
	path     string
	maxBytes int64
	backups  int
	f        *os.File
	size     int64
}

// Open creates the directory if needed and appends to path.
func Open(path string, maxBytes int64, backups int) (*Writer, error) {
	if maxBytes <= 0 || backups < 0 {
		return nil, fmt.Errorf("logrotate: bad policy %d/%d", maxBytes, backups)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return nil, err
	}
	w := &Writer{path: path, maxBytes: maxBytes, backups: backups}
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
func (w *Writer) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.f == nil {
		return 0, os.ErrClosed
	}
	if w.size > 0 && w.size+int64(len(p)) > w.maxBytes {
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

func (w *Writer) rotate() error {
	if err := w.f.Close(); err != nil {
		return err
	}
	w.f = nil
	if w.backups == 0 {
		if err := os.Remove(w.path); err != nil && !os.IsNotExist(err) {
			return err
		}
	} else {
		_ = os.Remove(BackupName(w.path, w.backups))
		for i := w.backups - 1; i >= 1; i-- {
			if err := os.Rename(BackupName(w.path, i), BackupName(w.path, i+1)); err != nil && !os.IsNotExist(err) {
				return err
			}
		}
		if err := os.Rename(w.path, BackupName(w.path, 1)); err != nil {
			return err
		}
	}
	return w.open()
}

// Close closes the active file.
func (w *Writer) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.f == nil {
		return nil
	}
	err := w.f.Close()
	w.f = nil
	return err
}
