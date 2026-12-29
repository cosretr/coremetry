//go:build !windows

package svctrace

import (
	"context"
	"time"

	"github.com/cilcenk/coremetry/hostagent/internal/tracing"
)

// none is the System of every other operating system.
type none struct{}

// NewSystem — Windows services exist only on Windows.
func NewSystem() System { return none{} }

func (none) Locked(context.Context, string, func() error) error { return ErrUnsupported }
func (none) Facts() (Facts, error)                              { return Facts{}, ErrUnsupported }
func (none) Services(context.Context, []string, bool) ([]Service, error) {
	return nil, ErrUnsupported
}
func (none) Program(string, func(string) bool) (tracing.AppFiles, error) {
	return tracing.AppFiles{}, ErrUnsupported
}
func (none) Marked(string) ([]string, error)                    { return nil, ErrUnsupported }
func (none) WriteEnv(string, Value, Value) error                { return ErrUnsupported }
func (none) Events(context.Context, time.Time) ([]Event, error) { return nil, ErrUnsupported }
func (none) Watch(context.Context, func(Event)) error           { return ErrUnsupported }
func (none) Ended(uint32, time.Time) time.Time                  { return time.Time{} }
