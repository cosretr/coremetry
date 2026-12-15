// Package evlog writes the few Windows Event Log entries the agent is
// allowed to produce (design doc K9): service start / stop and fatal
// errors, each message key at most once per Window. Everything else goes
// to the agent's own rotating log file. The limiter is platform-neutral;
// the sink is the Windows Application log (eventlog_windows.go) or a
// no-op elsewhere.
package evlog

import (
	"sync"
	"time"
)

// Window — minimum gap between two entries with the same key.
const Window = time.Hour

// Source — Event Log source name registered at install time.
const Source = "coremetry-agent"

// Sink is the raw Event Log.
type Sink interface {
	Info(id uint32, msg string) error
	Warning(id uint32, msg string) error
	Error(id uint32, msg string) error
	Close() error
}

// Event IDs (stable; operators may filter on them).
const (
	IDStarted uint32 = 1000
	IDStopped uint32 = 1001
	IDFatal   uint32 = 1100
	IDWarning uint32 = 1200 // hardening: a trusted path is writable by non-admins
)

// Limiter suppresses repeats of the same key within Window.
type Limiter struct {
	mu   sync.Mutex
	last map[string]time.Time
	now  func() time.Time
}

// NewLimiter — now may be nil (time.Now).
func NewLimiter(now func() time.Time) *Limiter {
	if now == nil {
		now = time.Now
	}
	return &Limiter{last: map[string]time.Time{}, now: now}
}

// Allow reports whether key may be written now, and records it if so.
func (l *Limiter) Allow(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	t := l.now()
	if prev, ok := l.last[key]; ok && t.Sub(prev) < Window {
		return false
	}
	l.last[key] = t
	return true
}

// Log is the rate-limited front of a Sink.
type Log struct {
	sink Sink
	lim  *Limiter
}

// New wraps sink (nil sink = no-op).
func New(sink Sink, now func() time.Time) *Log { return &Log{sink: sink, lim: NewLimiter(now)} }

// Info writes an informational entry if key is not rate limited.
func (l *Log) Info(key string, id uint32, msg string) {
	if l == nil || l.sink == nil || !l.lim.Allow(key) {
		return
	}
	_ = l.sink.Info(id, msg)
}

// Warning writes a warning entry if key is not rate limited.
func (l *Log) Warning(key string, id uint32, msg string) {
	if l == nil || l.sink == nil || !l.lim.Allow(key) {
		return
	}
	_ = l.sink.Warning(id, msg)
}

// Error writes an error entry if key is not rate limited.
func (l *Log) Error(key string, id uint32, msg string) {
	if l == nil || l.sink == nil || !l.lim.Allow(key) {
		return
	}
	_ = l.sink.Error(id, msg)
}

// Close closes the sink.
func (l *Log) Close() {
	if l != nil && l.sink != nil {
		_ = l.sink.Close()
	}
}
