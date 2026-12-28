//go:build !windows

package hardening

import "errors"

// Apply — Windows DACLs only.
func Apply(string, []ACE) error { return errors.New("hardening: ACLs are only applied on Windows") }

// Own — Windows owners only.
func Own(string) error { return errors.New("hardening: owners are only set on Windows") }

// ReadOwner — no SID outside Windows.
func ReadOwner(string) (string, error) { return "", nil }

// ReadDACL — no DACL outside Windows: nothing to report.
func ReadDACL(string) ([]Entry, error) { return nil, nil }

// AccountName — the SID itself.
func AccountName(s string) string { return s }

// OnlyAdmins — Windows permissions only.
func OnlyAdmins(string) error {
	return errors.New("hardening: permissions are only checked on Windows")
}
