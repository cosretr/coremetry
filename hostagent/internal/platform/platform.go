// Package platform holds the small host probes the agent needs. Faz 1:
// IIS presence (decides whether the iis receiver is rendered).
package platform

import "github.com/cilcenk/coremetry/hostagent/internal/config"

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
