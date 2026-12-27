//go:build !windows

package winsvc

import (
	"errors"
	"time"
)

func bootTime() time.Time { return time.Time{} }

// Reader exists on Windows only.
type Reader struct{}

// Open fails: there is no service control manager.
func Open() (*Reader, error) { return nil, errors.New("winsvc: only on Windows") }

// Read is never reached.
func (*Reader) Read() ([]Service, error) { return nil, errors.New("winsvc: only on Windows") }

// Close does nothing.
func (*Reader) Close() error { return nil }
