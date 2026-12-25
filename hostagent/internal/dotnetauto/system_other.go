//go:build !windows

package dotnetauto

import (
	"context"
	"errors"
)

func windowsSystem() system {
	no := errors.New("the .NET Framework instrumentation is only for Windows")
	return system{
		trusted:  func(string) error { return no },
		protect:  func(string) error { return no },
		own:      func(string) error { return no },
		register: func(context.Context, string, []string) error { return no },
	}
}
