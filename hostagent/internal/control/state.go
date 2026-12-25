package control

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/cilcenk/coremetry/hostagent/internal/intent"
	"github.com/cilcenk/coremetry/hostagent/internal/platform"
)

// stateFile keeps the last good intent and the last status over restarts
// (state_dir: Administrators + SYSTEM only).
const stateFile = "remote.json"

type savedFile struct {
	ContentType string `json:"content_type"`
	Body        string `json:"body"`
}

type savedState struct {
	// HostID, Machine — where this was written. A server built from an image
	// of this one ignores it.
	HostID  string `json:"host_id,omitempty"`
	Machine string `json:"machine,omitempty"`
	// Good is the last intent that ran healthy; nil = local config only.
	Good map[string]savedFile `json:"good,omitempty"`
	// GoodHash guards Good against a damaged file.
	GoodHash string `json:"good_hash,omitempty"`
	// Waiting is a newer, valid intent this host cannot apply yet. Only what
	// it switches off counts already (Engine.OnIntent).
	Waiting map[string]savedFile `json:"waiting,omitempty"`
	// Status — the last final answer given to the server; for Describe only.
	StatusHash  string `json:"status_hash,omitempty"`
	StatusState State  `json:"status,omitempty"`
	StatusError string `json:"status_error,omitempty"`
}

const otherMachine = "it belongs to another machine (cloned image, or renamed server)"

func (s savedState) sameHost(id, machine string) bool {
	return platform.SameHost(s.HostID, id) && platform.SameHost(s.Machine, machine)
}

// loadState — a missing file is the empty state; a damaged one is an error
// and the caller goes on with the local configuration.
func loadState(dir string) (s savedState, good map[string]intent.File, err error) {
	b, err := os.ReadFile(filepath.Join(dir, stateFile))
	if errors.Is(err, os.ErrNotExist) {
		return s, nil, nil
	}
	if err != nil {
		return s, nil, err
	}
	if err := json.Unmarshal(b, &s); err != nil {
		return s, nil, fmt.Errorf("%s: %w", stateFile, err)
	}
	if good = unpacked(s.Good); good == nil {
		return s, nil, nil
	}
	if intent.Hash(good) != s.GoodHash {
		return s, nil, fmt.Errorf("%s: the stored intent does not match its hash", stateFile)
	}
	return s, good, nil
}

// unpacked — nil for none.
func unpacked(files map[string]savedFile) map[string]intent.File {
	if len(files) == 0 {
		return nil
	}
	out := make(map[string]intent.File, len(files))
	for k, f := range files {
		out[k] = intent.File{ContentType: f.ContentType, Body: []byte(f.Body)}
	}
	return out
}

func packed(files map[string]intent.File) map[string]savedFile {
	out := make(map[string]savedFile, len(files))
	for k, f := range files {
		out[k] = savedFile{ContentType: f.ContentType, Body: string(f.Body)}
	}
	return out
}

func saveState(dir, hostID, machine string, good, waiting map[string]intent.File, r Remote) error {
	s := savedState{HostID: hostID, Machine: machine, Waiting: packed(waiting)}
	if len(good) > 0 {
		s.GoodHash, s.Good = intent.Hash(good), packed(good)
	}
	if r.State == Applied || r.State == Failed {
		s.StatusHash, s.StatusState, s.StatusError = hex.EncodeToString(r.Hash), r.State, r.Error
	}
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	file := filepath.Join(dir, stateFile)
	if old, err := os.ReadFile(file); err == nil && bytes.Equal(old, b) {
		return nil
	}
	return WriteAtomic(file, b, 0o600)
}

// Describe — one line about the last settings from Coremetry, for
// "coremetry-agent check"; "" when there never were any.
func Describe(dir, hostID, machine string) string {
	s, good, err := loadState(dir)
	switch {
	case err != nil:
		return "unreadable: " + err.Error()
	case s.StatusHash == "" && good == nil:
		return ""
	case !s.sameHost(hostID, machine):
		return "ignored: " + otherMachine
	}
	out := string(s.StatusState) + " " + short(s.StatusHash)
	if s.StatusError != "" {
		out += ": " + s.StatusError
	}
	if in, err := intent.ParseMap(good); good != nil && err == nil && in.AgentOff() {
		out += "; the Collector is switched off from Coremetry (opamp.remote_config: off in agent.yaml ignores that)"
	}
	return out
}

// StoredIntent — what OnIntent was told last, read from disk for a command
// that runs next to the service: the last good intent, narrowed by one that
// waits. known is false when something of it cannot be read; no intent, or one
// of another machine, is the empty one.
func StoredIntent(dir, hostID, machine string) (in intent.Intent, known bool) {
	s, good, err := loadState(dir)
	if err != nil {
		return in, false
	}
	if !s.sameHost(hostID, machine) {
		return in, true
	}
	known = true
	if good != nil {
		if in, err = intent.ParseMap(good); err != nil {
			known = false
		}
	}
	if w := unpacked(s.Waiting); w != nil {
		next, err := intent.ParseMap(w)
		if err != nil {
			known = false
		}
		in = in.Narrowed(next)
	}
	return in, known
}

// WriteAtomic replaces path through a temp file in the same folder. The new
// content is on the disk before it gets the name: after a power loss path is
// the old file or the new one, never an empty one.
func WriteAtomic(path string, b []byte, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := writeSynced(tmp, b, mode); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := Replace(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func writeSynced(path string, b []byte, mode os.FileMode) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	return errors.Join(err, f.Sync(), f.Close())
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
