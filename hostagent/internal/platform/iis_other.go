//go:build !windows

package platform

import "errors"

// ErrUnsupported — the probe exists only on Windows.
var ErrUnsupported = errors.New("platform: not supported on this OS")

// IISInstalled — always unsupported outside Windows.
func IISInstalled() (bool, error) { return false, ErrUnsupported }
