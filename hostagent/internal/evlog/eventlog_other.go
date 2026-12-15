//go:build !windows

package evlog

// OpenSink — no Event Log outside Windows.
func OpenSink() (Sink, error) { return nil, nil }

// Install — no-op outside Windows.
func Install() error { return nil }

// Remove — no-op outside Windows.
func Remove() error { return nil }
