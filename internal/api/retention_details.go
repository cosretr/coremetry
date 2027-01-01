package api

import (
	"strings"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// retentionDetails builds the audit-log detail string for a retention change —
// only the fields the operator actually set (empty fields preserve the prior
// value, so they're not part of this mutation).
func retentionDetails(sp chstore.RetentionSpec) string {
	var parts []string
	if sp.Spans != "" {
		parts = append(parts, "spans="+sp.Spans)
	}
	if sp.Logs != "" {
		parts = append(parts, "logs="+sp.Logs)
	}
	if sp.Metrics != "" {
		parts = append(parts, "metrics="+sp.Metrics)
	}
	if sp.Profiles != "" {
		parts = append(parts, "profiles="+sp.Profiles)
	}
	if sp.ServerLogs != "" {
		parts = append(parts, "serverLogs="+sp.ServerLogs)
	}
	if sp.K8sEvents != "" {
		parts = append(parts, "k8sEvents="+sp.K8sEvents)
	}
	return strings.Join(parts, " ")
}
