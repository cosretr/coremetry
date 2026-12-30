package netconn

import (
	"cmp"
	"slices"
	"time"
)

// The limits of one server.
const (
	maxOut = 150
	maxIn  = 50
	// Peers with a series of their own, per process and port; the rest is "other".
	maxPeers   = 50
	maxClients = 20
)

// seatFor — a series keeps its place until its target was not seen for this
// long: else the series would come and go as the counts move.
const seatFor = time.Hour

type seat struct {
	seen, sent time.Time
	max        int64 // since it was sent
	pending    bool  // seen since it was sent
}

func (s *seat) see(n int64, now time.Time) {
	s.seen, s.max, s.pending = now, max(s.max, n), true
}

// book has the targets that are sent, at most maxOut + maxIn of them.
type book map[Target]*seat

// left — how many targets are neither sent nor part of an "other". idle are
// ports without a client: they say nothing about a client that is missing.
type left struct{ out, in, idle int }

// note takes one reading. A target without a place gets a free one, the
// largest first; else it goes into the "other" of its port, once its port has
// all the peers it may have or there is such a row already. The row of a port
// without a client is there only while nobody else needs the place, and goes
// at once when its port gets a client.
func (b book) note(cur map[Target]int64, now time.Time) (l left) {
	busy := map[Target]bool{} // ports with a client now or in what is sent next
	for t := range cur {
		if t.In && !t.empty() {
			busy[t.group()] = true
		}
	}
	for t, s := range b {
		if t.In && !t.empty() && now.Sub(s.seen) < repeatEvery {
			busy[t.group()] = true
		}
	}
	type found struct {
		Target
		n int64
	}
	fresh := make([]found, 0, len(cur))
	for t, n := range cur {
		if t.In && t.empty() && busy[t] {
			continue
		}
		if s := b[t]; s != nil {
			s.see(n, now)
		} else {
			fresh = append(fresh, found{t, n})
		}
	}
	used, peers := left{}, map[Target]int{}
	var idle []Target // ports without a client
	for t, s := range b {
		if now.Sub(s.seen) >= seatFor || t.In && t.empty() && busy[t] {
			delete(b, t)
			continue
		}
		*used.of(t)++
		switch {
		case t.empty():
			idle = append(idle, t)
		case !t.Other:
			peers[t.group()]++
		}
	}
	// The first to give its place away: not seen for the longest time.
	slices.SortFunc(idle, func(x, y Target) int { return cmp.Or(b[x].seen.Compare(b[y].seen), y.compare(x)) })
	take := func(t Target) *seat {
		most := maxOut
		if t.In {
			most = maxIn
		}
		if *used.of(t) >= most {
			if !t.In || t.empty() || len(idle) == 0 {
				return nil
			}
			if b[idle[0]].seen.Equal(now) {
				l.idle++
			}
			delete(b, idle[0])
			idle = idle[1:]
			*used.of(t)--
		}
		*used.of(t)++
		b[t] = &seat{}
		return b[t]
	}
	slices.SortFunc(fresh, func(x, y found) int { return cmp.Or(cmp.Compare(y.n, x.n), x.compare(y.Target)) })
	rest := map[Target]int64{}
	for _, f := range fresh {
		g, most := f.group(), maxPeers
		if f.In {
			most = maxClients
		}
		full := !f.empty() && peers[g] >= most
		if !full {
			if s := take(f.Target); s != nil {
				s.see(f.n, now)
				if !f.empty() {
					peers[g]++
				}
				continue
			}
		}
		o := f.other()
		if !f.empty() && (b[o] != nil || full && take(o) != nil) {
			rest[o] += f.n
			continue
		}
		if f.empty() {
			l.idle++
			continue
		}
		*l.of(f.Target)++
	}
	for o, n := range rest {
		b[o].see(n, now)
	}
	return l
}

func (l *left) of(t Target) *int {
	if t.In {
		return &l.in
	}
	return &l.out
}

// due — what goes out now: a target that was never sent at once, any other
// when it was sent long enough ago. One that was not seen since is not sent.
// early = half an interval: rather that early than one interval late.
func (b book) due(now time.Time, early time.Duration) (out []Target) {
	for t, s := range b {
		if s.pending && (s.sent.IsZero() || now.Sub(s.sent)+early >= repeatEvery) {
			out = append(out, t)
		}
	}
	slices.SortFunc(out, Target.compare)
	return out
}

// done — these went out; until then the largest count is kept.
func (b book) done(sent []Target, now time.Time) {
	for _, t := range sent {
		s := b[t]
		s.sent, s.max, s.pending = now, 0, false
	}
}
