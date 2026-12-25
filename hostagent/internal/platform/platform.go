// Package platform holds the small host probes the agent needs: IIS
// presence (decides whether the iis receiver is rendered), host.id and
// os.description (OpAMP identity).
package platform

import (
	"fmt"

	"github.com/cilcenk/coremetry/hostagent/internal/config"
)

// ResolveIIS — SAF: config mode + probe result → render the iis receiver?
// "auto" follows the probe; a probe error counts as "not installed".
func ResolveIIS(mode string, installed bool, probeErr error) bool {
	switch mode {
	case config.IISOn:
		return true
	case config.IISOff:
		return false
	default:
		return probeErr == nil && installed
	}
}

// FormatWindows — SAF: os.description from the CurrentVersion registry values.
func FormatWindows(product, display, build string, ubr uint64, hasUBR bool) string {
	out := product
	if out == "" {
		out = "Windows"
	}
	if display != "" {
		out += " " + display
	}
	if build != "" {
		if hasUBR {
			build = fmt.Sprintf("%s.%d", build, ubr)
		}
		out += " (build " + build + ")"
	}
	return out
}
