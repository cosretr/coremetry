//go:build !windows

package etwprof

import "context"

// Check — there is no ETW here.
func Check() error { return ErrUnsupported }

// Run — there is no ETW here.
func Run(context.Context, Request) (*Result, error) { return nil, ErrUnsupported }

// Sweep — nothing can be left here.
func Sweep(bool) Swept { return Swept{} }
