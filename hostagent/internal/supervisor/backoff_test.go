package supervisor

import (
	"testing"
	"time"
)

func TestBackoff(t *testing.T) {
	s := time.Second
	b := DefaultBackoff()
	steps := []struct {
		ran, want time.Duration
	}{
		{0, 1 * s}, // first crash at start
		{2 * s, 2 * s},
		{2 * s, 4 * s},
		{2 * s, 8 * s},
		{2 * s, 16 * s},
		{2 * s, 30 * s}, // capped
		{2 * s, 30 * s},
		{10 * time.Minute, 1 * s}, // healthy run resets
		{2 * s, 2 * s},
	}
	for i, st := range steps {
		if got := b.Next(st.ran); got != st.want {
			t.Errorf("#%d ran=%v: %v, want %v", i, st.ran, got, st.want)
		}
	}
}

func TestBackoffNeverOverMax(t *testing.T) {
	b := &Backoff{Initial: 40 * time.Second, Max: 30 * time.Second, ResetAfter: time.Minute}
	for i := 0; i < 5; i++ {
		if d := b.Next(0); d > b.Max {
			t.Fatalf("%v > max", d)
		}
	}
}
