//go:build !windows

package dotnetauto

import (
	"context"
	"errors"

	"github.com/cilcenk/coremetry/hostagent/internal/netasm"
)

func windowsSystem() system {
	no := errors.New("the .NET Framework instrumentation is only for Windows")
	return system{
		trusted:    func(string) error { return no },
		protect:    func(string) error { return no },
		own:        func(string) error { return no },
		register:   func(context.Context, string, []string) error { return no },
		unregister: func(context.Context, string, []string) error { return no },
		lock:       func(context.Context, string) (func(), error) { return nil, no },
		cached:     func(netasm.Name) (string, error) { return "", no },
	}
}
