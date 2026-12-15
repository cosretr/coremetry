//go:build !windows

package hardening

import "errors"

// Apply — Windows DACLs only.
func Apply(string, []ACE) error { return errors.New("hardening: ACLs are only applied on Windows") }

// ReadDACL — no DACL outside Windows: nothing to report.
func ReadDACL(string) ([]Entry, error) { return nil, nil }

// AccountName — the SID itself.
func AccountName(s string) string { return s }
