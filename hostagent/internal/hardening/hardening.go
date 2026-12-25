// Package hardening holds the agent's file-system trust rules (design doc
// "Sertleştirme"): which ACEs the install dir and the data dir get, which
// existing ACEs count as "writable by a non-admin principal", and the
// optional sha256 pin of the Collector binary. The rules are pure; reading
// and applying a Windows DACL lives in acl_windows.go.
package hardening

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"sort"
	"strings"
)

// Well-known SIDs (locale-independent; group NAMES are translated on a
// Turkish Windows, the SIDs are not).
const (
	SIDSystem             = "S-1-5-18"
	SIDAdministrators     = "S-1-5-32-544"
	SIDUsers              = "S-1-5-32-545"
	SIDAuthenticatedUsers = "S-1-5-11"
	SIDEveryone           = "S-1-1-0"
	// Service SIDs (NT SERVICE\*, TrustedInstaller included) — only
	// services an administrator registered can hold them.
	sidServicePrefix = "S-1-5-80-"
)

// File access masks (winnt.h).
const (
	RightFull        uint32 = 0x001F01FF // FILE_ALL_ACCESS
	RightReadExecute uint32 = 0x001200A9 // FILE_GENERIC_READ | FILE_GENERIC_EXECUTE

	fileReadData    uint32 = 0x00000001
	fileWriteData   uint32 = 0x00000002 // dir: FILE_ADD_FILE
	fileAppendData  uint32 = 0x00000004 // dir: FILE_ADD_SUBDIRECTORY
	fileDeleteChild uint32 = 0x00000040 // dir only (on a file this bit is FILE_EXECUTE)
	rightDelete     uint32 = 0x00010000
	rightWriteDAC   uint32 = 0x00040000
	rightWriteOwner uint32 = 0x00080000
	genericAll      uint32 = 0x10000000
	genericWrite    uint32 = 0x40000000
	genericRead     uint32 = 0x80000000
)

// ACE — one allow entry, inherited by sub-folders and files.
type ACE struct {
	SID  string
	Mask uint32
}

// InstallDirACEs — %ProgramFiles%\Coremetry\Agent: Administrators and
// SYSTEM full control, Users read + execute; nothing inherited.
func InstallDirACEs() []ACE {
	return []ACE{
		{SIDAdministrators, RightFull},
		{SIDSystem, RightFull},
		{SIDUsers, RightReadExecute},
	}
}

// DataDirACEs — %ProgramData%\Coremetry\Agent (config, logs, state):
// Administrators and SYSTEM full control, nobody else. Users get no read
// either: the config names the gateway, proxy and CA paths and the logs
// echo Collector errors; whoever reads them is an administrator anyway,
// and the few lifecycle entries in the Event Log stay world-readable. A
// non-LocalSystem service account gets Modify on top (account.go).
func DataDirACEs() []ACE {
	return []ACE{
		{SIDAdministrators, RightFull},
		{SIDSystem, RightFull},
	}
}

// Entry — one ACE as read back from a DACL.
type Entry struct {
	SID         string
	Mask        uint32
	Deny        bool
	InheritOnly bool // applies to children only, not to this object
}

// trusted — principals whose write access is expected.
func trusted(sid string) bool {
	return sid == SIDSystem || sid == SIDAdministrators || strings.HasPrefix(sid, sidServicePrefix)
}

// NonAdminWriters — SAF: the SIDs that an allow ACE gives write access
// (data, append, delete, change permissions or owner) to this object,
// other than SYSTEM, Administrators and service SIDs. Deny entries are not
// subtracted (warn-only: a false warning is cheaper than a missed one);
// inherit-only entries do not apply to the object itself.
func NonAdminWriters(entries []Entry, isDir bool) []string {
	mask := fileWriteData | fileAppendData | rightDelete | rightWriteDAC | rightWriteOwner | genericAll | genericWrite
	if isDir {
		mask |= fileDeleteChild
	}
	return nonAdminWith(entries, mask)
}

// NonAdminReaders — SAF: same rules, for the right to read a file's
// content. Only secrets (the OpAMP token file) are checked for it.
func NonAdminReaders(entries []Entry) []string {
	return nonAdminWith(entries, fileReadData|genericRead|genericAll)
}

// NonAdminControl — SAF: empty when only administrators can change an object; else
// the SIDs other than SYSTEM, Administrators and service
// SIDs that can change an object: who may write to it, and its owner, who can
// change the DACL whatever it says.
func NonAdminControl(owner string, entries []Entry, isDir bool) []string {
	out := NonAdminWriters(entries, isDir)
	if !trusted(owner) && !slices.Contains(out, owner) {
		out = append(out, owner)
	}
	return out
}

func nonAdminWith(entries []Entry, mask uint32) []string {
	seen := map[string]bool{}
	var out []string
	for _, e := range entries {
		if e.Deny || e.InheritOnly || e.Mask&mask == 0 || trusted(e.SID) || seen[e.SID] {
			continue
		}
		seen[e.SID] = true
		out = append(out, e.SID)
	}
	sort.Strings(out)
	return out
}

// Target — one path the agent trusts.
type Target struct {
	What   string
	Path   string
	Dir    bool
	Secret bool // reading it is already a finding (token file)
}

// Finding — a target writable by non-admin principals (a secret: readable).
type Finding struct {
	Target
	Writers []string // SIDs, or names when the reader resolved them
}

func (f Finding) String() string {
	if f.Secret {
		return fmt.Sprintf("%s %s is readable or writable by non-admin principals: %s", f.What, f.Path, strings.Join(f.Writers, ", "))
	}
	return fmt.Sprintf("%s %s is writable by non-admin principals: %s", f.What, f.Path, strings.Join(f.Writers, ", "))
}

// Audit reads each target's DACL through read and reports the writable
// ones. A target that cannot be read is skipped with its error (a missing
// optional path is not a finding).
func Audit(targets []Target, read func(path string) ([]Entry, error), name func(sid string) string) ([]Finding, []error) {
	var out []Finding
	var errs []error
	for _, t := range targets {
		entries, err := read(t.Path)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s %s: %w", t.What, t.Path, err))
			continue
		}
		w := NonAdminWriters(entries, t.Dir)
		if t.Secret {
			for _, r := range NonAdminReaders(entries) {
				if !slices.Contains(w, r) {
					w = append(w, r)
				}
			}
		}
		if len(w) == 0 {
			continue
		}
		if name != nil {
			for i, s := range w {
				w[i] = name(s)
			}
		}
		out = append(out, Finding{Target: t, Writers: w})
	}
	return out, errs
}

// ErrSHA256Mismatch — the Collector binary is not the pinned one.
var ErrSHA256Mismatch = errors.New("sha256 mismatch")

// FileSHA256 — lower-case hex digest of the file.
func FileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// VerifySHA256 checks path against want (hex, any case).
func VerifySHA256(path, want string) error {
	got, err := FileSHA256(path)
	if err != nil {
		return fmt.Errorf("collector sha256: %w", err)
	}
	if !strings.EqualFold(got, strings.TrimSpace(want)) {
		return fmt.Errorf("%w: %s is %s, collector.sha256 pins %s", ErrSHA256Mismatch, path, got, strings.ToLower(strings.TrimSpace(want)))
	}
	return nil
}
