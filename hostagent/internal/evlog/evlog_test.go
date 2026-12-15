package evlog

import (
	"testing"
	"time"
)

type fakeSink struct{ info, errs int }

func (f *fakeSink) Info(uint32, string) error    { f.info++; return nil }
func (f *fakeSink) Warning(uint32, string) error { f.errs++; return nil }
func (f *fakeSink) Error(uint32, string) error   { f.errs++; return nil }
func (f *fakeSink) Close() error                 { return nil }

func TestLimiter(t *testing.T) {
	t0 := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	now := t0
	l := NewLimiter(func() time.Time { return now })
	steps := []struct {
		at   time.Duration
		key  string
		want bool
	}{
		{0, "fatal", true},
		{time.Minute, "fatal", false},
		{time.Minute, "start", true}, // other key independent
		{59 * time.Minute, "fatal", false},
		{time.Hour, "fatal", true},
		{time.Hour + time.Second, "fatal", false},
	}
	for i, s := range steps {
		now = t0.Add(s.at)
		if got := l.Allow(s.key); got != s.want {
			t.Errorf("#%d %s at %v: %v, want %v", i, s.key, s.at, got, s.want)
		}
	}
}

// One hour of an unreachable gateway reporting an error every 10 s
// writes exactly one Event Log entry (Faz 1 acceptance: ≤ 1 per hour).
func TestLogOnePerHour(t *testing.T) {
	t0 := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	now := t0
	s := &fakeSink{}
	l := New(s, func() time.Time { return now })
	for i := 0; i < 360; i++ {
		now = t0.Add(time.Duration(i) * 10 * time.Second)
		l.Error("collector-crashloop", IDFatal, "x")
	}
	if s.errs != 1 {
		t.Fatalf("entries %d, want 1", s.errs)
	}
	var nilLog *Log
	nilLog.Error("k", IDFatal, "x") // must not panic
	New(nil, nil).Info("k", IDStarted, "x")
}

// EventCreate.exe, the registered message file, defines IDs 1..1000 only;
// outside that range the entry has no readable text (CI run after
// 409c41bc3: the sha256 mismatch error with id 1100 could not be matched
// by its message).
func TestIDsInEventCreateRange(t *testing.T) {
	seen := map[uint32]bool{}
	for _, id := range AllIDs {
		if id < 1 || id > 1000 {
			t.Errorf("event id %d outside 1..1000 (EventCreate message file)", id)
		}
		if seen[id] {
			t.Errorf("event id %d used twice", id)
		}
		seen[id] = true
	}
}
