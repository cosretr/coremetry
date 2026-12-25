//go:build !windows

package platform

import (
	"os"
	"runtime"
	"strings"
)

// HostID — /etc/machine-id where there is one (development only).
func HostID() string {
	b, err := os.ReadFile("/etc/machine-id")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

// OSDescription — development only.
func OSDescription() string { return runtime.GOOS + " (development)" }
