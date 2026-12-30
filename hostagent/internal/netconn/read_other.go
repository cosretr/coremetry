//go:build !windows

package netconn

import "errors"

// Reader exists on Windows only.
type Reader struct{}

// Open fails: there is no table to read.
func Open() (*Reader, error) { return nil, errors.New("netconn: only on Windows") }

// Read is never reached.
func (*Reader) Read() (Reading, error) { return Reading{}, errors.New("netconn: only on Windows") }

// Close does nothing.
func (*Reader) Close() error { return nil }
