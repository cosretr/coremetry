package tracing

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
)

// crashing lets the watcher and the event log see n crashes, now the last.
func crashing(f *fakeIIS, e *Engine, pool string, n int) {
	for i := range n {
		f.forward(3 * time.Second)
		pid := f.start(pool, true).PID
		ev := Event{Time: f.now, ID: evFatal, Pool: pool, PID: pid}
		f.events = append(f.events, ev, Event{Time: f.now, ID: evAppError, PID: pid, What: "ntdll.dll"})
		e.crashed(ev)
		_ = i
	}
}

// traced is a server on which both pools run with the variables.
func traced(t *testing.T) (*fakeIIS, *Engine) {
	t.Helper()
	f := newIIS(t, "OrdersPool", "Payments Api")
	f.start("OrdersPool", true)
	f.start("Payments Api", true)
	e := f.engine()
	round(t, e)
	f.forward(time.Minute)
	f.start("Payments Api", true)
	f.start("OrdersPool", true)
	round(t, e)
	return f, e
}

func (f *fakeIIS) has(pool string) bool { return f.pool(pool).Env["COR_PROFILER"] != "" }

func (e *Engine) asked() bool { return !e.urgent.IsZero() }

// The third crash is answered without a look at the processes, the event log
// or IIS's own check: those come after the variables are gone.
func TestRescueWritesFirst(t *testing.T) {
	f, e := traced(t)
	crashing(f, e, "OrdersPool", 2)
	if e.asked() {
		t.Fatal("two crashes are not enough")
	}
	crashing(f, e, "OrdersPool", 1)
	if !e.asked() {
		t.Fatal("the third crash is")
	}
	f.calls = nil
	if err := e.rescue(context.Background(), f.now); err != nil {
		t.Fatal(err)
	}
	if want := []string{"replace", "check", "events"}; !slices.Equal(f.calls, want) {
		t.Errorf("steps %q, want %q", f.calls, want)
	}
	if f.has("OrdersPool") || !f.has("Payments Api") || !f.pool("OrdersPool").KeepOnChange {
		t.Fatalf("not exactly the crashing pool was taken back, or without the recycle setting\n%s", f.file)
	}
	if f.slept > 2*settle { // the two rounds of traced
		t.Errorf("slept %s", f.slept)
	}
	st, _, err := load(f.dir, "id-WEB01", "WEB01")
	if err != nil {
		t.Fatal(err)
	}
	if r := st.Pools.at("OrdersPool"); r.Halt == nil || !has(r.Halt.Text, "3 kez", "ntdll.dll") || r.written() || st.Unread.IsZero() || st.Next != nil {
		t.Errorf("books: %+v, unread %s", r, st.Unread)
	}
	if len(f.sink.got) != 1 || !has(f.sink.got[0], "122 ", "OrdersPool", "ntdll.dll") {
		t.Errorf("event log %q", f.sink.got)
	}
	if !has(f.log.String(), "OrdersPool: variables taken out 0s after the last crash (noticed 0s, lock 0s") {
		t.Error(f.log.String())
	}
	// The round after it confirms the write, and says no more.
	r := round(t, e)
	want(t, r, "OrdersPool", TakenBack, "çöktü")
	if r.Unread || len(f.sink.got) != 1 {
		t.Errorf("unread %v, event log %q", r.Unread, f.sink.got)
	}
	// The end is the usual one.
	f.choose()
	for range 2 {
		f.forward(time.Hour)
		f.start("OrdersPool", true)
		f.start("Payments Api", true)
		f.forward(time.Hour)
		round(t, e)
	}
	f.untouched(t)
}

// Whatever a round is busy with, the third crash ends it.
func TestRescueDoesNotWaitForARound(t *testing.T) {
	for step, begin := range map[string]func(f *fakeIIS){
		"events":  func(*fakeIIS) {},
		"check":   func(f *fakeIIS) { f.name("Payments Api", "renamed") },
		"wait":    func(f *fakeIIS) { f.name("Payments Api", "renamed") }, // for IIS to read it
		"package": func(f *fakeIIS) { f.choose("OrdersPool", "Payments Api", "DefaultAppPool") },
	} {
		t.Run(step, func(t *testing.T) {
			f, e := traced(t)
			crashing(f, e, "OrdersPool", 2)
			begin(f)
			in := make(chan struct{})
			first := true
			f.busy = func(ctx context.Context, s string) error {
				if s != step || !first {
					return nil
				}
				first = false
				close(in)
				<-ctx.Done() // minutes, if nobody ends it
				return ctx.Err()
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			over := make(chan error, 1)
			go func() { over <- e.turn(ctx) }()
			select {
			case <-in:
			case <-time.After(5 * time.Second):
				t.Fatal("the round never came to that step")
			}
			crashing(f, e, "OrdersPool", 1)
			select {
			case <-over:
			case <-time.After(5 * time.Second):
				t.Fatal("the round goes on")
			}
			if !f.has("OrdersPool") || !e.asked() || len(e.kick) != 1 {
				t.Fatal("the round was to leave it to the rescue")
			}
			if has(f.log.String(), "canceled") {
				t.Errorf("a round that was ended is no trouble:\n%s", &f.log)
			}
			f.calls = nil
			if err := e.turn(ctx); err != nil {
				t.Fatal(err)
			}
			if f.has("OrdersPool") || f.calls[0] != "replace" {
				t.Fatalf("not taken back first: %q\n%s", f.calls, f.file)
			}
			// And what the round was about is done as well.
			switch step {
			case "check", "wait":
				if f.pool("Payments Api").Env[varService] != "renamed" {
					t.Error("the other pool did not get its name")
				}
			case "package":
				if !f.has("DefaultAppPool") {
					t.Error("the new pool did not get its variables")
				}
			}
			if s, _ := e.Summary(); !has(s.Text, "1 geri-alındı") || s.Error == "" || has(s.Error, "doğrulanamadı") {
				t.Errorf("%+v", s)
			}
		})
	}
}

// From the watcher to the file, with Run.
func TestRunRescues(t *testing.T) {
	f, _ := traced(t)
	say, idle := make(chan Event), make(chan struct{}, 100)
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
	block := make(chan struct{}, 1)
	f.busy = func(ctx context.Context, s string) error {
		if s != "events" {
			return nil
		}
		select {
		case <-block:
			idle <- struct{}{}
			<-ctx.Done()
			return ctx.Err()
		default:
			return nil
		}
	}
	var evs []Event
	for i := range 3 {
		evs = append(evs, Event{Time: f.now.Add(time.Duration(i+1) * time.Second), ID: evDied, Pool: "OrdersPool", PID: uint32(7000 + i)})
	}
	f.forward(time.Minute)
	block <- struct{}{} // the first round hangs in the event log
	e := f.engine()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { e.Run(ctx); close(done) }()
	defer func() { cancel(); <-done }()
	select {
	case <-idle:
	case <-time.After(5 * time.Second):
		t.Fatal("no round")
	}
	for _, ev := range evs {
		say <- ev
	}
	for end := time.Now().Add(5 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		if s, _ := e.Summary(); has(s.Text, "1 geri-alındı") {
			break
		} else if time.Now().After(end) {
			t.Fatalf("%+v", s)
		}
	}
	cancel()
	<-done
	if f.has("OrdersPool") || !f.has("Payments Api") {
		t.Error("not exactly the crashing pool was taken back")
	}
	if len(f.asked) > 0 {
		t.Errorf("the agent restarted %q by itself", f.asked)
	}
}

// What a round does not count, a rescue does not either.
func TestNoRescue(t *testing.T) {
	for name, c := range map[string]func(f *fakeIIS, e *Engine){
		"slow crashes": func(f *fakeIIS, e *Engine) {
			for range 6 {
				crashing(f, e, "OrdersPool", 1)
				f.forward(6 * time.Minute)
			}
		},
		"another pool": func(f *fakeIIS, e *Engine) { crashing(f, e, "DefaultAppPool", 5) },
		"some of each": func(f *fakeIIS, e *Engine) { crashing(f, e, "OrdersPool", 2); crashing(f, e, "Payments Api", 2) },
		"one, told twice": func(f *fakeIIS, e *Engine) {
			for range 2 {
				e.crashed(Event{Time: f.now, ID: evFatal, Pool: "OrdersPool", PID: 1})
				e.crashed(Event{Time: f.now, ID: evDied, Pool: "OrdersPool", PID: 1})
			}
		},
		"closed by IIS": func(f *fakeIIS, e *Engine) { e.crashed(Event{Time: f.now, ID: evDisabled, Pool: "OrdersPool"}) },
	} {
		f, e := traced(t)
		if c(f, e); e.asked() {
			t.Errorf("%s: asks for a rescue", name)
		}
		if n := len(e.recent); name == "slow crashes" && n > 2 {
			t.Errorf("remembers %d crashes", n)
		}
	}
	// Crashes from before the write do not count.
	f, e := traced(t)
	crashing(f, e, "OrdersPool", 2)
	f.name("OrdersPool", "renamed")
	f.forward(time.Second)
	round(t, e)
	if crashing(f, e, "OrdersPool", 1); e.asked() {
		t.Error("counts crashes from before the write")
	}
}

// The operator was at the pool in the meantime: that stands.
func TestRescueLeavesTheOperatorsChange(t *testing.T) {
	const mine = `<add name="NewPool" />`
	add := func(s string) string {
		return strings.Replace(s, `<add name="CorePool"`, mine+`<add name="CorePool"`, 1)
	}
	for name, change := range map[string]func(f *fakeIIS){
		"before": func(f *fakeIIS) { f.file = []byte(add(string(f.file))) },
		"while it reads": func(f *fakeIIS) {
			f.onWrite = func() error { f.onWrite = nil; f.file = []byte(add(string(f.file))); return nil }
		},
		"in the last moment": func(f *fakeIIS) { f.theirs = add },
	} {
		f, e := traced(t)
		crashing(f, e, "OrdersPool", 3)
		change(f)
		if err := e.rescue(context.Background(), f.now); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		if !has(string(f.file), mine) || f.has("OrdersPool") || !f.has("Payments Api") {
			t.Errorf("%s:\n%s", name, f.file)
		}
	}
	// Another variable of theirs in the same pool stays; ours go.
	f, e := traced(t)
	crashing(f, e, "OrdersPool", 3)
	f.file = []byte(strings.Replace(string(f.file), `<environmentVariables>`, `<environmentVariables><add name="THEIRS" value="1" />`, 1))
	if f.pool("OrdersPool").Env["THEIRS"] == "" {
		t.Fatal("the test changes another pool")
	}
	if err := e.rescue(context.Background(), f.now); err != nil {
		t.Fatal(err)
	}
	if x := f.pool("OrdersPool"); x.Env["THEIRS"] != "1" || x.Env["COR_PROFILER"] != "" {
		t.Errorf("%+v", x)
	}
	// Taken out by command, in another process: nothing is left to do.
	f, e = traced(t)
	crashing(f, e, "OrdersPool", 3)
	f.choose("Payments Api")
	round(t, f.engine())
	n := f.replaced
	if err := e.rescue(context.Background(), f.now); err != nil || f.replaced != n || len(f.sink.got) > 0 {
		t.Errorf("%v, %d writes, %q", err, f.replaced-n, f.sink.got)
	}
}

// What a rescue cannot do it leaves as it was, asks for once, and the round
// does it.
func TestRescueFails(t *testing.T) {
	bg := context.Background()
	t.Run("shared configuration", func(t *testing.T) {
		f, e := traced(t)
		crashing(f, e, "OrdersPool", 3)
		f.facts.SharedConfig = true
		n := f.replaced
		if err := e.rescue(bg, f.now); err == nil || f.replaced != n {
			t.Errorf("%v, %d writes", err, f.replaced-n)
		}
	})
	t.Run("agent.yaml", func(t *testing.T) {
		f, e := traced(t)
		crashing(f, e, "OrdersPool", 3)
		f.loadErr = errBoom
		if err := e.rescue(bg, f.now); !errors.Is(err, errBoom) || !f.has("OrdersPool") {
			t.Error(err)
		}
	})
	t.Run("the file is busy", func(t *testing.T) {
		f, e := traced(t)
		crashing(f, e, "OrdersPool", 3)
		f.onWrite = func() error { f.onWrite = nil; return errBusy }
		if err := e.turn(bg); err != nil || f.has("OrdersPool") {
			t.Fatalf("%v\n%s", err, f.file)
		}
		if !has(f.log.String(), "could not be taken back at once", "by a round") {
			t.Error(f.log.String())
		}
	})
	t.Run("the agent dies after the write", func(t *testing.T) {
		f, e := traced(t)
		crashing(f, e, "OrdersPool", 3)
		f.afterErr = errBoom
		if err := e.rescue(bg, f.now); !errors.Is(err, errBoom) {
			t.Fatal(err)
		}
		f.afterErr = nil
		want(t, round(t, f.engine()), "OrdersPool", TakenBack, "çöktü")
		if f.has("OrdersPool") || !f.pool("OrdersPool").KeepOnChange {
			t.Errorf("%s", f.file)
		}
	})
	t.Run("a defect", func(t *testing.T) {
		f, e := traced(t)
		crashing(f, e, "OrdersPool", 3)
		f.onWrite = func() error { f.onWrite = nil; panic("defect") }
		if err := e.turn(bg); err != nil || f.has("OrdersPool") {
			t.Fatalf("%v\n%s", err, f.file)
		}
	})
	t.Run("asked for once", func(t *testing.T) {
		f, e := traced(t)
		crashing(f, e, "OrdersPool", 3)
		e.urgent = time.Time{}
		<-e.kick
		if crashing(f, e, "OrdersPool", 1); e.asked() || len(e.kick) != 1 {
			t.Error("the fourth crash is for a round")
		}
	})
	// The pool forbids changes without a restart: only a round looks whether it
	// has a process. The other one that crashes does not wait for it.
	t.Run("strict pool", func(t *testing.T) {
		f, e := traced(t)
		f.refuseKeep(t, "OrdersPool")
		crashing(f, e, "OrdersPool", 3)
		crashing(f, e, "Payments Api", 3)
		if err := e.rescue(bg, f.now); !errors.Is(err, errRound) {
			t.Fatal(err)
		}
		if !f.has("OrdersPool") || f.has("Payments Api") || len(f.sink.got) != 1 {
			t.Fatalf("%q\n%s", f.sink.got, f.file)
		}
		if p, _ := round(t, e).Pool("OrdersPool"); p.State != Failed || p.Reason.Code != "koruma-reddi" || len(f.sink.got) != 2 {
			t.Errorf("%+v, %q", p, f.sink.got)
		}
	})
}

// IIS's check comes after the write. When it fails the old file is back; only
// when IIS can read that one is it the change that was refused.
func TestRescueIsRefused(t *testing.T) {
	for _, broken := range []bool{false, true} {
		f, e := traced(t)
		crashing(f, e, "OrdersPool", 3)
		n := f.checks
		f.checkErr = func(c int) error {
			if broken || c <= n+3 {
				return errBoom
			}
			return nil
		}
		if err := e.rescue(context.Background(), f.now); !errors.Is(err, errBoom) || !f.has("OrdersPool") {
			t.Fatalf("broken %v: %v", broken, err)
		}
		f.checkErr = nil
		if quiet := f.now.Before(e.quiet); quiet == broken {
			t.Errorf("broken %v: no write for an hour: %v", broken, quiet)
		}
		if !broken {
			f.forward(2 * time.Hour)
		}
		if round(t, e); f.has("OrdersPool") {
			t.Errorf("broken %v: the round did not take it back", broken)
		}
		if len(f.sink.got) != 1 || !has(f.sink.got[0], "OrdersPool", "3 kez") {
			t.Errorf("broken %v: event log %q", broken, f.sink.got)
		}
	}
}

// Two pools got their variables in one write that is not confirmed yet, and
// both crash. Taking one back says nothing about the crashes of the other.
func TestRescueKeepsTheOtherPoolsCrashes(t *testing.T) {
	bg := context.Background()
	unconfirmed := func(t *testing.T) (*fakeIIS, *Engine) {
		f := newIIS(t, "OrdersPool", "Payments Api")
		f.start("OrdersPool", true)
		f.start("Payments Api", true)
		e := f.engine()
		ctx, cancel := context.WithCancel(bg)
		f.onWrite = func() error { cancel(); return nil } // ends the wait for IIS
		if _, err := e.Reconcile(ctx); err != nil {
			t.Fatal(err)
		}
		f.onWrite = nil
		if st, _, err := load(f.dir, "id-WEB01", "WEB01"); err != nil || st.Unread.IsZero() || !f.has("OrdersPool") || !f.has("Payments Api") {
			t.Fatalf("not the state this is about: %+v %v", st, err)
		}
		return f, e
	}
	first := func(t *testing.T, f *fakeIIS, e *Engine) {
		crashing(f, e, "Payments Api", 2)
		crashing(f, e, "OrdersPool", 3)
		f.forward(time.Second)
		if err := e.rescue(bg, f.now); err != nil || f.has("OrdersPool") || !f.has("Payments Api") {
			t.Fatalf("%v\n%s", err, f.file)
		}
		e.urgent = time.Time{}
	}
	t.Run("the next rescue", func(t *testing.T) {
		f, e := unconfirmed(t)
		first(t, f, e)
		if crashing(f, e, "Payments Api", 1); !e.asked() {
			t.Fatal("the third crash asks for no rescue")
		}
		if err := e.rescue(bg, f.now); err != nil || f.has("Payments Api") {
			t.Fatalf("%v\n%s", err, f.file)
		}
		st, _, err := load(f.dir, "id-WEB01", "WEB01")
		if r := st.Pools.at("Payments Api"); err != nil || r.Halt == nil || !has(r.Halt.Text, "3 kez", "ntdll.dll") {
			t.Errorf("books: %+v %v", r, err)
		}
	})
	t.Run("a round", func(t *testing.T) { // of an agent that remembers nothing
		f, e := unconfirmed(t)
		first(t, f, e)
		crashing(f, e, "Payments Api", 1)
		want(t, round(t, f.engine()), "Payments Api", TakenBack, "çöktü")
	})
	t.Run("a rescue that IIS refuses", func(t *testing.T) {
		f, e := unconfirmed(t)
		crashing(f, e, "Payments Api", 2)
		crashing(f, e, "OrdersPool", 3)
		f.forward(time.Second)
		f.checkErr = func(int) error { return errBoom }
		if err := e.rescue(bg, f.now); !errors.Is(err, errBoom) {
			t.Fatal(err)
		}
		f.checkErr, e.urgent = nil, time.Time{}
		if crashing(f, e, "Payments Api", 1); !e.asked() {
			t.Error("the third crash asks for no rescue")
		}
	})
	// The recycle setting still waits for a process from after the last write:
	// until that one is confirmed, IIS may not have read the first either.
	t.Run("the recycle setting", func(t *testing.T) {
		f, e := unconfirmed(t)
		f.forward(time.Second)
		f.start("Payments Api", true)
		crashing(f, e, "OrdersPool", 3)
		f.forward(time.Second)
		if err := e.rescue(bg, f.now); err != nil {
			t.Fatal(err)
		}
		f.forward(time.Hour)
		if round(t, e); !f.pool("Payments Api").KeepOnChange {
			t.Fatal("gone although the process is older than the write")
		}
		f.start("Payments Api", true)
		f.forward(time.Hour)
		if round(t, e); f.pool("Payments Api").KeepOnChange {
			t.Error("stays although a new process has the variables")
		}
	})
	// Windows says that IIS missed the write: what crashed before the next
	// one had no variables.
	t.Run("a write IIS missed", func(t *testing.T) {
		f := newIIS(t, "OrdersPool")
		f.start("OrdersPool", true)
		e := f.engine()
		f.miss = 1
		ctx, cancel := context.WithCancel(bg)
		f.onWrite = func() error { cancel(); return nil }
		if _, err := e.Reconcile(ctx); err != nil {
			t.Fatal(err)
		}
		f.onWrite = nil
		crashing(f, e, "OrdersPool", 2)
		f.forward(time.Minute)
		round(t, e)
		if crashing(f, e, "OrdersPool", 1); e.asked() {
			t.Error("counts crashes from before IIS read the variables")
		}
	})
}
