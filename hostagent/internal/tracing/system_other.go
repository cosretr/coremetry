//go:build !windows

package tracing

import (
	"context"
	"time"
)

// noIIS is the System of every other operating system.
type noIIS struct{}

// NewSystem — IIS exists only on Windows.
func NewSystem() System { return noIIS{} }

func (noIIS) Locked(context.Context, func() error) error               { return ErrUnsupported }
func (noIIS) Facts() (Facts, error)                                    { return Facts{}, ErrUnsupported }
func (noIIS) ReadConfig() ([]byte, error)                              { return nil, ErrUnsupported }
func (noIIS) ReplaceConfig(_, _ []byte, _ func([]byte) []byte) error   { return ErrUnsupported }
func (noIIS) CheckConfig(context.Context) error                        { return ErrUnsupported }
func (noIIS) Workers() ([]Worker, error)                               { return nil, ErrUnsupported }
func (noIIS) Events(context.Context, time.Time) ([]Event, error)       { return nil, ErrUnsupported }
func (noIIS) WatchCrashes(context.Context, func(Event)) error          { return ErrUnsupported }
func (noIIS) OwnTracing(string) (bool, error)                          { return false, ErrUnsupported }
func (noIIS) PoolStates(context.Context) (map[string]PoolState, error) { return nil, ErrUnsupported }
func (noIIS) RecyclePool(context.Context, string) error                { return ErrUnsupported }
