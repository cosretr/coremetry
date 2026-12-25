package hardening

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestACESets(t *testing.T) {
	inst := InstallDirACEs()
	want := map[string]uint32{SIDAdministrators: RightFull, SIDSystem: RightFull, SIDUsers: RightReadExecute}
	if len(inst) != len(want) {
		t.Fatalf("install ACEs = %v", inst)
	}
	for _, a := range inst {
		if want[a.SID] != a.Mask {
			t.Errorf("install ACE %s mask %#x, want %#x", a.SID, a.Mask, want[a.SID])
		}
	}
	// Users read + execute must not include any write bit.
	if w := NonAdminWriters(toEntries(inst), true); len(w) != 0 {
		t.Errorf("install dir ACEs give non-admin write: %v", w)
	}
	data := DataDirACEs()
	for _, a := range data {
		if a.SID != SIDAdministrators && a.SID != SIDSystem {
			t.Errorf("data dir grants %s", a.SID)
		}
	}
	if w := NonAdminWriters(toEntries(data), true); len(w) != 0 {
		t.Errorf("data dir ACEs give non-admin write: %v", w)
	}
}

func toEntries(aces []ACE) []Entry {
	out := make([]Entry, len(aces))
	for i, a := range aces {
		out[i] = Entry{SID: a.SID, Mask: a.Mask}
	}
	return out
}

// A typical C:\ProgramData child before hardening, plus odd cases.
func TestNonAdminWriters(t *testing.T) {
	const someUser = "S-1-5-21-1-2-3-1001"
	entries := []Entry{
		{SID: SIDSystem, Mask: RightFull},
		{SID: SIDAdministrators, Mask: RightFull},
		{SID: "S-1-3-0", Mask: genericAll, InheritOnly: true},                                    // CREATOR OWNER
		{SID: SIDUsers, Mask: RightReadExecute},                                                  // read only
		{SID: SIDUsers, Mask: fileAppendData | fileWriteData | 0x10 | 0x100, InheritOnly: false}, // "create files / append"
		{SID: "S-1-5-80-956008885-3418522649-1831038044-1853292631-2271478464", Mask: RightFull}, // TrustedInstaller
		{SID: someUser, Mask: rightWriteDAC},
		{SID: SIDEveryone, Mask: RightFull, Deny: true},
	}
	got := NonAdminWriters(entries, true)
	if want := []string{someUser, SIDUsers}; !reflect.DeepEqual(got, want) {
		t.Fatalf("writers = %v, want %v", got, want)
	}
	// 0x40 is FILE_DELETE_CHILD on a dir but FILE_EXECUTE on a file.
	exec := []Entry{{SID: SIDAuthenticatedUsers, Mask: 0x40 | 0x20 | 0x1}}
	if w := NonAdminWriters(exec, false); len(w) != 0 {
		t.Errorf("execute on a file counted as write: %v", w)
	}
	if w := NonAdminWriters(exec, true); len(w) != 1 {
		t.Errorf("delete-child on a dir not counted: %v", w)
	}
	if w := NonAdminWriters([]Entry{{SID: SIDAuthenticatedUsers, Mask: genericWrite}}, false); len(w) != 1 {
		t.Errorf("generic write not counted: %v", w)
	}
}

// The owner can always change the DACL, so a tight DACL is not enough.
func TestNonAdminControl(t *testing.T) {
	const someUser = "S-1-5-21-1-2-3-1001"
	tight := toEntries(InstallDirACEs())
	for _, c := range []struct {
		owner string
		acl   []Entry
		want  []string
	}{
		{SIDAdministrators, tight, nil},
		{SIDSystem, tight, nil},
		{"S-1-5-80-956008885-3418522649-1831038044-1853292631-2271478464", tight, nil},
		{someUser, tight, []string{someUser}},
		{"", tight, []string{""}},
		{someUser, append([]Entry{{SID: someUser, Mask: RightFull}}, tight...), []string{someUser}},
		{SIDSystem, []Entry{{SID: SIDUsers, Mask: rightWriteDAC}}, []string{SIDUsers}},
	} {
		if got := NonAdminControl(c.owner, c.acl, true); !slices.Equal(got, c.want) {
			t.Errorf("owner %q: %q, want %q", c.owner, got, c.want)
		}
	}
}

func TestAudit(t *testing.T) {
	acls := map[string][]Entry{
		"/cfg":  {{SID: SIDAdministrators, Mask: RightFull}},
		"/data": {{SID: SIDUsers, Mask: fileWriteData}},
	}
	read := func(p string) ([]Entry, error) {
		e, ok := acls[p]
		if !ok {
			return nil, os.ErrNotExist
		}
		return e, nil
	}
	f, errs := Audit([]Target{
		{What: "config file", Path: "/cfg"},
		{What: "data dir", Path: "/data", Dir: true},
		{What: "collector", Path: "/missing"},
	}, read, func(s string) string { return "name(" + s + ")" })
	if len(f) != 1 || f[0].Path != "/data" || f[0].Writers[0] != "name("+SIDUsers+")" {
		t.Fatalf("findings = %+v", f)
	}
	if !strings.Contains(f[0].String(), "data dir /data is writable") {
		t.Errorf("message = %q", f[0].String())
	}
	if len(errs) != 1 || !errors.Is(errs[0], os.ErrNotExist) {
		t.Errorf("errs = %v", errs)
	}
}

func TestVerifySHA256(t *testing.T) {
	p := filepath.Join(t.TempDir(), "otelcol-contrib")
	body := []byte("fake collector binary")
	if err := os.WriteFile(p, body, 0o600); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(body)
	good := hex.EncodeToString(sum[:])
	if err := VerifySHA256(p, strings.ToUpper(good)); err != nil {
		t.Fatalf("matching digest rejected: %v", err)
	}
	err := VerifySHA256(p, strings.Repeat("0", 64))
	if !errors.Is(err, ErrSHA256Mismatch) || !strings.Contains(err.Error(), good) {
		t.Fatalf("mismatch err = %v", err)
	}
	if err := VerifySHA256(p+".missing", good); err == nil || errors.Is(err, ErrSHA256Mismatch) {
		t.Fatalf("missing file err = %v", err)
	}
}

// A secret (the OpAMP token file) is a finding as soon as others can read it.
func TestAuditSecret(t *testing.T) {
	read := func(string) ([]Entry, error) {
		return []Entry{{SID: SIDSystem, Mask: RightFull}, {SID: SIDUsers, Mask: RightReadExecute}}, nil
	}
	got, _ := Audit([]Target{{What: "opamp token file", Path: "/t", Secret: true}, {What: "config file", Path: "/c"}}, read, nil)
	if len(got) != 1 || !got[0].Secret || !reflect.DeepEqual(got[0].Writers, []string{SIDUsers}) || !strings.Contains(got[0].String(), "readable") {
		t.Fatalf("findings = %v", got)
	}
	locked := func(string) ([]Entry, error) { return toEntries(DataDirACEs()), nil }
	if got, _ := Audit([]Target{{What: "opamp token file", Path: "/t", Secret: true}}, locked, nil); len(got) != 0 {
		t.Fatalf("locked down file reported: %v", got)
	}
}
