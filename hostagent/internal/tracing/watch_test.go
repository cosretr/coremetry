package tracing

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The third crash takes the pool back at once. With a round every five minutes
// IIS could close the pool first, and then it stays closed.
func TestCrashWakesTheRound(t *testing.T) {
	f := newIIS(t, "OrdersPool", "Payments Api")
	round(t, f.engine())
	f.forward(time.Minute)
	f.start("OrdersPool", true)
	say := make(chan Event)
	f.watch = func(ctx context.Context, seen func(Event)) error {
		for {
			select {
			case ev := <-say:
				seen(ev)
			case <-ctx.Done():
				return ctx.Err()
			}
		}
	}
	e := f.engine() // a round every five minutes: too late for this test
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { e.Run(ctx); close(done) }()
	defer func() { cancel(); <-done }()
	until := func(part string) {
		t.Helper()
		var s Summary
		for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
			if s, _ = e.Summary(); has(s.Text, part) {
				return
			}
		}
		t.Fatalf("no %q: %+v", part, s)
	}
	until("2 havuz")
	crashes(f, "OrdersPool", 3, time.Second)
	select {
	case say <- Event{ID: evDied, Pool: "OrdersPool"}:
	case <-time.After(5 * time.Second):
		t.Fatal("nobody listens for crashes")
	}
	until("1 geri-alındı")
	cancel()
	<-done
	if f.pool("OrdersPool").Env["COR_PROFILER"] != "" || f.pool("Payments Api").Env["COR_PROFILER"] == "" {
		t.Error("not exactly the crashing pool was taken back")
	}
	if len(f.asked) > 0 {
		t.Errorf("the agent restarted %q by itself", f.asked)
	}
}

// Only pools with our variables wake the agent, and one that cannot be taken
// back does not keep it busy.
func TestOnlyOurCrashesWakeTheRound(t *testing.T) {
	f := newIIS(t, "OrdersPool")
	e := f.engine()
	kicked := func() bool {
		select {
		case <-e.kick:
			return true
		default:
			return false
		}
	}
	try := func(when, pool string, want bool) {
		t.Helper()
		if e.crashed(Event{ID: evDied, Pool: pool}); kicked() != want {
			t.Errorf("%s: a crash of %q wakes the agent: %v", when, pool, !want)
		}
	}
	try("nothing written yet", "OrdersPool", false)
	round(t, e)
	try("written", "orderspool", true)
	try("written", "Payments Api", false)
	st, _, err := load(f.dir, "id-WEB01", "WEB01")
	if err != nil {
		t.Fatal(err)
	}
	st.Pools.at("OrdersPool").Halt = &Reason{"çöktü", "x"}
	if err := save(f.dir, st); err != nil {
		t.Fatal(err)
	}
	try("halted", "OrdersPool", false)
	if err := os.WriteFile(filepath.Join(f.dir, stateFile), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	try("books not readable", "Payments Api", true)
}

// Without the subscription the rounds go on, it is said once, and tried again.
func TestWatchFails(t *testing.T) {
	f := newIIS(t)
	tries := make(chan struct{})
	f.watch = func(ctx context.Context, _ func(Event)) error {
		select {
		case tries <- struct{}{}:
			return errBoom
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	e := f.engine()
	e.o.Every = time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { e.Run(ctx); close(done) }()
	for range 3 {
		select {
		case <-tries:
		case <-time.After(5 * time.Second):
			t.Fatal("not tried again")
		}
	}
	cancel()
	<-done
	if n := strings.Count(f.log.String(), "crashes are noticed only every"); n != 1 {
		t.Errorf("said %d times:\n%s", n, &f.log)
	}
}
