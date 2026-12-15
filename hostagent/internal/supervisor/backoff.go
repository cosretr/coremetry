package supervisor

import "time"

// Backoff is the Collector restart policy: exponential from Initial,
// capped at Max; a run that lasted ResetAfter or longer counts as healthy
// and restarts the sequence (so a single kill of a long-running Collector
// is restarted after Initial, and a crash loop settles at Max — both
// inside the Faz 1 "back within 30 s" acceptance).
type Backoff struct {
	Initial    time.Duration
	Max        time.Duration
	ResetAfter time.Duration
	next       time.Duration
}

// DefaultBackoff — 1 s → 30 s, reset after 5 min of healthy running.
func DefaultBackoff() *Backoff {
	return &Backoff{Initial: time.Second, Max: 30 * time.Second, ResetAfter: 5 * time.Minute}
}

// Next — SAF (state only): the delay before the next start, given how
// long the previous run lasted.
func (b *Backoff) Next(ranFor time.Duration) time.Duration {
	if b.next == 0 || ranFor >= b.ResetAfter {
		b.next = b.Initial
	}
	d := b.next
	b.next *= 2
	if b.next > b.Max {
		b.next = b.Max
	}
	if d > b.Max {
		d = b.Max
	}
	return d
}
