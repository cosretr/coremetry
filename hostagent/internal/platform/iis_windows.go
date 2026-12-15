//go:build windows

package platform

import (
	"errors"

	"golang.org/x/sys/windows"
)

// ErrUnsupported — kept for a uniform API (never returned on Windows).
var ErrUnsupported = errors.New("platform: not supported on this OS")

// IISInstalled reports whether the W3SVC service is registered. Uses
// connect / query-status rights only, so it works unprivileged.
func IISInstalled() (bool, error) {
	scm, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT)
	if err != nil {
		return false, err
	}
	defer func() { _ = windows.CloseServiceHandle(scm) }()
	name, err := windows.UTF16PtrFromString("W3SVC")
	if err != nil {
		return false, err
	}
	h, err := windows.OpenService(scm, name, windows.SERVICE_QUERY_STATUS)
	if err != nil {
		if errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
			return false, nil
		}
		return false, err
	}
	_ = windows.CloseServiceHandle(h)
	return true, nil
}
