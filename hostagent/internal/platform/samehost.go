package platform

import "strings"

// SameHost compares a stored host id or machine name with the current one.
// Unknown on either side is no evidence of a different machine.
func SameHost(stored, now string) bool {
	stored, now = strings.TrimSpace(stored), strings.TrimSpace(now)
	return stored == "" || now == "" || strings.EqualFold(stored, now)
}
