package control

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/cilcenk/coremetry/hostagent/internal/intent"
)

// stateFile keeps the last good intent and the last status over restarts
// (state_dir: Administrators + SYSTEM only).
const stateFile = "remote.json"

type savedFile struct {
	ContentType string `json:"content_type"`
	Body        string `json:"body"`
}

type savedState struct {
	// Good is the last intent that ran healthy; nil = local config only.
	Good map[string]savedFile `json:"good,omitempty"`
	// GoodHash guards Good against a damaged file.
	GoodHash string `json:"good_hash,omitempty"`
	// Status — the last final answer given to the server.
	StatusHash  string `json:"status_hash,omitempty"`
	StatusState State  `json:"status,omitempty"`
	StatusError string `json:"status_error,omitempty"`
}

// loadState — a missing file is the empty state; a damaged one is an error
// and the caller goes on with the local configuration.
func loadState(dir string) (map[string]intent.File, Remote, error) {
	b, err := os.ReadFile(filepath.Join(dir, stateFile))
	if errors.Is(err, os.ErrNotExist) {
		return nil, Remote{}, nil
	}
	if err != nil {
		return nil, Remote{}, err
	}
	var s savedState
	if err := json.Unmarshal(b, &s); err != nil {
		return nil, Remote{}, fmt.Errorf("%s: %w", stateFile, err)
	}
	var r Remote
	if h, err := hex.DecodeString(s.StatusHash); err == nil && len(h) > 0 && (s.StatusState == Applied || s.StatusState == Failed) {
		r = Remote{Hash: h, State: s.StatusState, Error: s.StatusError}
	}
	if len(s.Good) == 0 {
		return nil, r, nil
	}
	files := make(map[string]intent.File, len(s.Good))
	for k, f := range s.Good {
		files[k] = intent.File{ContentType: f.ContentType, Body: []byte(f.Body)}
	}
	if intent.Hash(files) != s.GoodHash {
		return nil, Remote{}, fmt.Errorf("%s: the stored intent does not match its hash", stateFile)
	}
	return files, r, nil
}

func saveState(dir string, good map[string]intent.File, r Remote) error {
	s := savedState{GoodHash: intent.Hash(good)}
	if len(good) > 0 {
		s.Good = make(map[string]savedFile, len(good))
		for k, f := range good {
			s.Good[k] = savedFile{ContentType: f.ContentType, Body: string(f.Body)}
		}
	}
	if r.State == Applied || r.State == Failed {
		s.StatusHash, s.StatusState, s.StatusError = hex.EncodeToString(r.Hash), r.State, r.Error
	}
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return WriteAtomic(filepath.Join(dir, stateFile), append(b, '\n'), 0o600)
}

// WriteAtomic replaces path through a temp file in the same folder.
func WriteAtomic(path string, b []byte, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, mode); err != nil {
		return err
	}
	if err := Replace(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// Replace — os.Rename that waits out a reader. On Windows a file that is open
// for reading (a virus scanner looks at it) cannot be replaced; failing at
// once would keep the Collector down.
func Replace(tmp, path string) error {
	var err error
	for range 20 {
		if err = os.Rename(tmp, path); err == nil || errors.Is(err, os.ErrNotExist) {
			return err
		}
		time.Sleep(100 * time.Millisecond)
	}
	return err
}
