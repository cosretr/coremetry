//go:build !windows

package platform

import "runtime"

// HostID — Windows only (MachineGuid).
func HostID() (string, error) { return "", ErrUnsupported }

// OSDescription — the OS name; the detail exists only on Windows.
func OSDescription() string { return runtime.GOOS }
