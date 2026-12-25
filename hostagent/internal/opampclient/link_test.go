package opampclient

import (
	"context"
	"testing"
	"time"
)

func TestBackoff(t *testing.T) {
	tm := Timing{}.defaults()
	for _, c := range []struct {
		n        int
		refused  bool
		lo, hi   time.Duration
		scenario string
	}{
		{0, false, 0, 0, "first attempt"},
		{1, false, time.Second, 2 * time.Second, "first retry"},
		{3, false, 4 * time.Second, 8 * time.Second, "doubling"},
		{50, false, 30 * time.Second, time.Minute, "cap"},
		{50, true, 150 * time.Second, 5 * time.Minute, "refused token: slower cap"},
	} {
		if lo := tm.backoff(c.n, c.refused, 0); lo != c.lo {
			t.Errorf("%s: low end %s, want %s", c.scenario, lo, c.lo)
		}
		if hi := tm.backoff(c.n, c.refused, 0.999999); hi > c.hi || hi < c.hi*9/10 {
			t.Errorf("%s: high end %s, want ≈ %s", c.scenario, hi, c.hi)
		}
	}
}

func TestLinkCounting(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	tm := Timing{RetryMin: 1, RetryMax: 2, RefusedMax: 2}.defaults()
	l := newLink(tm, func() time.Time { return now })
	ctx := context.Background()
	dial := func() { l.before(ctx, false) }

	// One failure, reported twice by opamp-go.
	dial()
	l.failed("x", 0, 0)
	l.failed("x", 0, 0)
	if l.fails != 1 || l.sessFails != 1 {
		t.Fatalf("double report: %d %d", l.fails, l.sessFails)
	}
	// Refused token and busy server do not speak against WebSocket.
	dial()
	l.failed("bad handshake", 0, 0)
	l.failed("401", 401, 0)
	if !l.state().refused || l.sessFails != 1 || l.fails != 2 {
		t.Fatalf("401: %+v", l.state())
	}
	dial()
	l.failed("503", 503, time.Hour)
	if l.sessFails != 1 || l.retryAfter != tm.RefusedMax {
		t.Fatalf("503: %d %s", l.sessFails, l.retryAfter)
	}
	// A short-lived connection is a failure …
	dial()
	l.connected()
	l.received()
	if !l.state().ok {
		t.Fatal("not ok after a message")
	}
	now = now.Add(5 * time.Second)
	dial()
	if l.sessFails != 2 || l.state().ok {
		t.Fatalf("short connection: %+v", l.state())
	}
	// … a long one clears the count.
	l.connected()
	l.received()
	now = now.Add(2 * time.Minute)
	if s := l.state().silent; s != 2*time.Minute {
		t.Fatalf("silent %s", s)
	}
	dial()
	if l.fails != 0 || l.sessFails != 0 {
		t.Fatalf("long connection: %d %d", l.fails, l.sessFails)
	}
	// An error response is not a connection, however long it lasts.
	l.connected()
	l.received()
	l.rejected("scope_mismatch")
	now = now.Add(2 * time.Minute)
	if l.state().ok {
		t.Fatal("rejected counts as connected")
	}
	dial()
	if l.fails != 1 {
		t.Fatalf("rejected connection: fails %d", l.fails)
	}
	if l.sessFails != 0 {
		t.Fatal("a refusal speaks against the transport")
	}
	// Stopping ends the wait.
	l.fails, l.t.RetryMin, l.t.RetryMax = 9, time.Hour, time.Hour
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	if l.before(cctx, false) {
		t.Fatal("before went on after the stop")
	}
}
