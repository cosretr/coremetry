//go:build windows

package hardening

import (
	"fmt"
	"os"
	"runtime"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Apply gives path to Administrators and replaces its DACL with aces
// (inherited by sub-folders and files), protected: nothing is inherited from
// the parent any more. SetNamedSecurityInfo propagates the new inheritable
// entries to existing children; their owners stay.
func Apply(path string, aces []ACE) error {
	// The DACL first, it may be what allows the change of owner. An owner can
	// always write a DACL, so what counts is the one written after that.
	if err := setDACL(path, aces); err != nil {
		return err
	}
	if err := Own(path); err != nil {
		return err
	}
	return setDACL(path, aces)
}

// Own makes Administrators the owner of path.
func Own(path string) error {
	sid, err := windows.StringToSid(SIDAdministrators)
	if err != nil {
		return err
	}
	if err := windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION, sid, nil, nil, nil); err != nil {
		return fmt.Errorf("set owner of %s: %w", path, err)
	}
	return nil
}

// ReadOwner returns the SID of path's owner.
func ReadOwner(path string) (string, error) {
	sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION)
	if err != nil {
		return "", err
	}
	defer runtime.KeepAlive(sd)
	sid, _, err := sd.Owner()
	if err != nil {
		return "", err
	}
	if sid == nil {
		return "", nil // nobody; NonAdminControl does not trust that
	}
	return sid.String(), nil
}

func setDACL(path string, aces []ACE) error {
	ea := make([]windows.EXPLICIT_ACCESS, 0, len(aces))
	for _, a := range aces {
		sid, err := windows.StringToSid(a.SID)
		if err != nil {
			return fmt.Errorf("sid %s: %w", a.SID, err)
		}
		ea = append(ea, windows.EXPLICIT_ACCESS{
			AccessPermissions: windows.ACCESS_MASK(a.Mask),
			AccessMode:        windows.GRANT_ACCESS,
			Inheritance:       windows.SUB_CONTAINERS_AND_OBJECTS_INHERIT,
			Trustee: windows.TRUSTEE{
				TrusteeForm:  windows.TRUSTEE_IS_SID,
				TrusteeType:  windows.TRUSTEE_IS_UNKNOWN,
				TrusteeValue: windows.TrusteeValueFromSID(sid),
			},
		})
	}
	acl, err := windows.ACLFromEntries(ea, nil)
	if err != nil {
		return fmt.Errorf("build acl: %w", err)
	}
	if err := windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, acl, nil); err != nil {
		return fmt.Errorf("set acl on %s: %w", path, err)
	}
	return nil
}

// ReadDACL returns path's DACL entries. A NULL DACL (everyone full
// control) comes back as one Everyone / generic-all entry.
func ReadDACL(path string) ([]Entry, error) {
	sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return nil, err
	}
	defer runtime.KeepAlive(sd)
	dacl, _, err := sd.DACL()
	if err != nil {
		return nil, err
	}
	if dacl == nil {
		return []Entry{{SID: SIDEveryone, Mask: genericAll}}, nil
	}
	var out []Entry
	for i := uint32(0); i < uint32(dacl.AceCount); i++ {
		var ace *windows.ACCESS_ALLOWED_ACE
		if err := windows.GetAce(dacl, i, &ace); err != nil {
			return nil, err
		}
		var deny bool
		switch ace.Header.AceType {
		case windows.ACCESS_ALLOWED_ACE_TYPE:
		case windows.ACCESS_DENIED_ACE_TYPE:
			deny = true
		default: // object / callback ACEs do not occur on NTFS files
			continue
		}
		sid := (*windows.SID)(unsafe.Pointer(&ace.SidStart))
		out = append(out, Entry{
			SID:         sid.String(),
			Mask:        uint32(ace.Mask),
			Deny:        deny,
			InheritOnly: ace.Header.AceFlags&windows.INHERIT_ONLY_ACE != 0,
		})
	}
	return out, nil
}

// AccountName resolves a SID to DOMAIN\name for messages (the SID itself
// when it cannot be resolved).
func AccountName(s string) string {
	sid, err := windows.StringToSid(s)
	if err != nil {
		return s
	}
	acc, dom, _, err := sid.LookupAccount("")
	if err != nil {
		return s
	}
	if dom == "" {
		return acc
	}
	return dom + `\` + acc
}

// OnlyAdmins fails when somebody other than an administrator could change path,
// a file or a folder.
func OnlyAdmins(path string) error {
	st, err := os.Lstat(path)
	if err != nil {
		return err
	}
	owner, err := ReadOwner(path)
	if err != nil {
		return fmt.Errorf("owner of %s: %w", path, err)
	}
	entries, err := ReadDACL(path)
	if err != nil {
		return fmt.Errorf("permissions of %s: %w", path, err)
	}
	if w := NonAdminControl(owner, entries, st.IsDir()); len(w) > 0 {
		for i := range w {
			w[i] = AccountName(w[i])
		}
		return fmt.Errorf("%s can be changed by %s; only administrators may (install sets that up)", path, strings.Join(w, ", "))
	}
	return nil
}
