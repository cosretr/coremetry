package opampclient

import (
	"context"
	"math/rand/v2"
	"net/http"
	"sync"
	"time"
)

// Timing of the connection; tests shorten it.
type Timing struct {
	Heartbeat  time.Duration // S3: 30 s; also the HTTP polling interval
	RetryMin   time.Duration // first delay after a loss
	RetryMax   time.Duration // cap while Coremetry is unreachable
	RefusedMax time.Duration // cap while it refuses the token or the identity
	Grace      time.Duration // no answer to a dial, or on a new WebSocket, for this long = it does not get through
	ClashWait  time.Duration // pause before asking again whether the instance uid is really taken
	Stable     time.Duration // a connection this old clears the failure count
	WSSoon     time.Duration // auto: first look at WebSocket from HTTP polling, and after polling recovers
	WSRetry    time.Duration // auto: the wait doubles up to this while WebSocket keeps failing
	AlertAfter time.Duration // Event Log warning after this long without a connection
}

func (t Timing) defaults() Timing {
	def := func(d *time.Duration, v time.Duration) {
		if *d <= 0 {
			*d = v
		}
	}
	def(&t.Heartbeat, 30*time.Second)
	def(&t.RetryMin, 2*time.Second)
	def(&t.RetryMax, time.Minute)
	def(&t.RefusedMax, 5*time.Minute)
	def(&t.Grace, 30*time.Second)
	// Longer than the server's own limit (1 × heartbeat) for calling a silent
	// connection half-open; then it gives the uid back.
	def(&t.ClashWait, t.Heartbeat+10*time.Second)
	def(&t.Stable, time.Minute)
	def(&t.WSRetry, 30*time.Minute)
	def(&t.WSSoon, time.Minute)
	t.WSSoon = min(t.WSSoon, t.WSRetry)
	def(&t.AlertAfter, 10*time.Minute)
	return t
}

// backoff — delay before the next attempt after n failures in a row,
// spread over the upper half so a fleet does not come back in one wave.
// rnd is in [0,1).
func (t Timing) backoff(n int, refused bool, rnd float64) time.Duration {
	if n <= 0 {
		return 0
	}
	limit := t.RetryMax
	if refused {
		limit = t.RefusedMax
	}
	d := t.RetryMin
	for i := 1; i < n && d < limit; i++ {
		d *= 2
	}
	d = min(d, limit)
	return d/2 + time.Duration(rnd*float64(d/2))
}

// link counts how the connection goes. opamp-go reports no disconnect and
// reconnects at once after a loss, so the pace is kept here: every
// WebSocket dial and every HTTP request passes through before().
type link struct {
	t   Timing
	now func() time.Time
	rnd func() float64

	mu          sync.Mutex
	fails       int  // in a row, over both transports: sets the delay
	sessFails   int  // of the current transport: triggers the fallback
	lost        bool // a good connection was lost: a short, spread delay
	dialing     bool
	up          bool // WebSocket established / last HTTP request answered
	heard       bool // a message arrived since then
	refused     bool // Coremetry answered, and said no
	unexplained bool // the last failure came without an HTTP status
	upAt        time.Time
	lastRx      time.Time
	lastTry     time.Time
	retryAfter  time.Duration
	lastErr     string
	pollFailed  bool // the last HTTP request of this session failed
	recoveries  int  // failed HTTP requests followed by a good one
}

func newLink(t Timing, now func() time.Time) *link {
	return &link{t: t, now: now, rnd: rand.Float64, lastTry: now()}
}

// before waits for the time of the next attempt. False = ctx ended.
// polling: the HTTP client asks again on a connection that works.
func (l *link) before(ctx context.Context, polling bool) bool {
	l.mu.Lock()
	if l.up && !polling {
		l.lostLocked()
	}
	d := max(l.t.backoff(l.fails, l.refused, l.rnd()), l.retryAfter)
	if l.lost {
		d = max(d, l.t.backoff(1, false, l.rnd()))
	}
	l.retryAfter, l.lost = 0, false
	l.mu.Unlock()
	if d > 0 {
		timer := time.NewTimer(d)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return false
		case <-timer.C:
		}
	}
	l.mu.Lock()
	l.dialing, l.lastTry = true, l.now()
	l.mu.Unlock()
	return ctx.Err() == nil
}

// lostLocked — the WebSocket is gone. A connection that was good for a
// while starts the count anew, a short one is one more failure (a proxy
// that accepts the upgrade and cuts it, a refusing server).
func (l *link) lostLocked() {
	if l.heard && !l.refused && l.now().Sub(l.upAt) >= l.t.Stable {
		l.fails, l.sessFails, l.lost = 0, 0, true
	} else {
		l.fails++
		if !l.refused {
			l.sessFails++
		}
	}
	if !l.refused {
		l.lastErr = "connection lost"
	}
	l.up, l.heard = false, false
}

// connected — the WebSocket handshake succeeded.
func (l *link) connected() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.dialing, l.up, l.heard, l.refused = false, true, false, false
	l.upAt = l.now()
}

// failed — an attempt failed; code is the HTTP status, 0 = not known.
// opamp-go reports a refused upgrade twice: first without the status, then
// (not for a redirect, see redirected) again after it logged the status. The
// first call counts, the second one only adds what the status means.
func (l *link) failed(err string, code int, retryAfter time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.dialing {
		l.dialing, l.up, l.heard, l.refused = false, false, false, false
		l.fails++
		l.sessFails++
		l.unexplained, l.pollFailed = true, true
		l.lastErr, l.retryAfter = err, min(retryAfter, l.t.RefusedMax)
	}
	if code == 0 || !l.unexplained {
		return
	}
	l.unexplained, l.lastErr = false, err
	switch code {
	case http.StatusUnauthorized:
		// Coremetry refuses the token: another transport gets the same answer.
		l.refused = true
		l.sessFails--
	case http.StatusTooManyRequests, http.StatusServiceUnavailable:
		l.sessFails-- // busy; says nothing about the way
	}
}

// redirected names the reason of the upgrade that just failed.
func (l *link) redirected() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.lastErr = errRedirect.Error()
}

// polled — an HTTP request got a proper OpAMP answer; refusal is the error
// response in it ("" = accepted). A refusal slows the polling down.
func (l *link) polled(refusal string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.dialing, l.up, l.heard, l.lastRx = false, true, true, l.now()
	l.sessFails = 0
	l.refused = refusal != ""
	if l.refused {
		l.lastErr = refusal
		l.fails++
	} else {
		l.fails = 0
		if l.pollFailed {
			l.recoveries++
		}
		l.pollFailed = false
	}
}

// received — a message arrived over the WebSocket.
func (l *link) received() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.heard, l.lastRx = true, l.now()
}

// rejected — an error response over the WebSocket: connected, but not
// accepted (token scope, description).
func (l *link) rejected(err string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.refused, l.lastErr = true, err
}

// hung — an attempt that got no answer at all: a dial somebody swallowed, or a
// WebSocket that was accepted on the way and leads nowhere. No callback ever
// comes for it.
func (l *link) hung() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.fails++
	l.sessFails++
	l.up, l.dialing, l.heard, l.refused = false, false, false, false
	l.lastErr = "no answer from the server"
}

// recycle — the session ends on our side (new identity, silence, other
// transport). Counting it keeps a server that renames us for ever slow.
func (l *link) recycle(count bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.up && count {
		l.lostLocked()
	}
	l.up, l.dialing, l.heard, l.sessFails, l.pollFailed = false, false, false, 0, false
}

type linkState struct {
	ok         bool // connected and accepted
	stable     bool // ok for Timing.Stable (WebSocket)
	recoveries int
	sessFails  int
	refused    bool
	silent     time.Duration // since the last message of the open connection
	idle       time.Duration // without a connection: since the last attempt
	mute       time.Duration // since the dial, or the upgrade, that nothing answered yet
	lastErr    string
}

func (l *link) state() linkState {
	l.mu.Lock()
	defer l.mu.Unlock()
	s := linkState{ok: l.up && l.heard && !l.refused, recoveries: l.recoveries, sessFails: l.sessFails, refused: l.refused, lastErr: l.lastErr}
	s.stable = s.ok && l.now().Sub(l.upAt) >= l.t.Stable
	if l.up && l.heard {
		s.silent = l.now().Sub(l.lastRx)
	}
	if !l.up {
		s.idle = l.now().Sub(l.lastTry)
	}
	switch {
	case l.dialing:
		s.mute = l.now().Sub(l.lastTry)
	case l.up && !l.heard && !l.refused:
		s.mute = l.now().Sub(l.upAt)
	}
	return s
}
