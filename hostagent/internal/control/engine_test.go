package control

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/hostagent/internal/evlog"
	"github.com/cilcenk/coremetry/hostagent/internal/intent"
	"github.com/cilcenk/coremetry/hostagent/internal/supervisor"
)

// fakeHost stands in for the Collector, the disk and the clock. The rendered
// "config" is the list of event log channels; a channel named "crash" makes
// the Collector exit again and again, "dies-late" stops it for good near the
// end of the window, "invalid" fails validation.
type fakeHost struct {
	mu                     sync.Mutex
	now                    time.Time
	onDisk                 string
	starts                 []string
	running                *fakeCollector
	verifyErr              error
	invalid                string // the Collector refuses files with this text
	installErr, restoreErr error  // of the host
	broken                 bool   // no config runs
	refuse                 bool   // the binary is refused at every start
	hostID, machine        string
	sink                   *memSink
}

type memSink struct{ got []string }

func (s *memSink) add(id uint32, m string) error {
	s.got = append(s.got, fmt.Sprint(id, " ", m))
	return nil
}
func (s *memSink) Info(id uint32, m string) error    { return s.add(id, m) }
func (s *memSink) Warning(id uint32, m string) error { return s.add(id, m) }
func (s *memSink) Error(id uint32, m string) error   { return s.add(id, m) }
func (s *memSink) Close() error                      { return nil }

type fakeCollector struct {
	h       *fakeHost
	cfg     string
	started time.Time
	stopped bool
}

func (c *fakeCollector) Status() supervisor.Status {
	c.h.mu.Lock()
	defer c.h.mu.Unlock()
	up := c.h.now.Sub(c.started)
	switch {
	case c.h.refuse:
		return supervisor.Status{Refused: true, Exits: 1, LastErr: "sha256 mismatch"}
	case c.h.broken, strings.Contains(c.cfg, "crash"):
		return supervisor.Status{Exits: 1 + int(up/time.Second), LastErr: "exit status 1"}
	case strings.Contains(c.cfg, "dies-late") && up > 100*time.Second:
		return supervisor.Status{Exits: 1, LastErr: "exit status 7"}
	}
	return supervisor.Status{Running: true, Since: c.started}
}
func (c *fakeCollector) Stop() {
	c.h.mu.Lock()
	defer c.h.mu.Unlock()
	c.stopped = true
	if c.h.running == c {
		c.h.running = nil
	}
}
func (c *fakeCollector) Tail() string { return "Error: bad thing with cma_abcdef" }

func (h *fakeHost) options(dir string) Options {
	if h.sink == nil {
		h.sink = &memSink{}
	}
	return Options{
		StateDir: dir, HostID: h.hostID, Machine: h.machine, Events: evlog.New(h.sink, nil),
		Render: func(in intent.Intent) ([]byte, error) {
			if in.Receivers.EventLogSet && len(in.Receivers.EventLog) == 0 {
				return nil, errors.New("nothing left")
			}
			return []byte("channels: '" + strings.Join(in.Receivers.EventLog, " ") + "'\ninterval: '" + in.CollectionInterval + "'\n"), nil
		},
		Verify: func() error { h.mu.Lock(); defer h.mu.Unlock(); return h.verifyErr },
		Install: func(_ context.Context, b []byte) error {
			h.mu.Lock()
			defer h.mu.Unlock()
			if strings.Contains(string(b), "invalid") || (h.invalid != "" && strings.Contains(string(b), h.invalid)) {
				return Rejected(errors.New("collector validate: exit status 1: bad receiver"))
			}
			if h.installErr != nil {
				return h.installErr
			}
			h.onDisk = string(b)
			return nil
		},
		Current: func() ([]byte, bool) {
			h.mu.Lock()
			defer h.mu.Unlock()
			return []byte(h.onDisk), h.onDisk != ""
		},
		Restore: func(b []byte) error {
			h.mu.Lock()
			defer h.mu.Unlock()
			if h.restoreErr == nil {
				h.onDisk = string(b)
			}
			return h.restoreErr
		},
		Start: func() Collector {
			h.mu.Lock()
			defer h.mu.Unlock()
			if h.running != nil {
				panic("two Collectors at once")
			}
			c := &fakeCollector{h: h, cfg: h.onDisk, started: h.now}
			h.running = c
			h.starts = append(h.starts, h.onDisk)
			return c
		},
		Now: func() time.Time { h.mu.Lock(); defer h.mu.Unlock(); return h.now },
	}
}

func (h *fakeHost) forward(e *Engine, d time.Duration) {
	for ; d > 0; d -= time.Second {
		h.mu.Lock()
		h.now = h.now.Add(time.Second)
		h.mu.Unlock()
		e.step(context.Background())
	}
}

func newHost() *fakeHost { return &fakeHost{now: time.Unix(1_800_000_000, 0)} }

func boot(t *testing.T, h *fakeHost, dir string) *Engine {
	t.Helper()
	e := New(h.options(dir))
	e.boot(context.Background())
	return e
}

func layer(body string) map[string]intent.File {
	return map[string]intent.File{"10-base-a.yaml": {ContentType: intent.ContentType, Body: []byte(body)}}
}

// offer hands a config over the way the client does and lets the engine act.
func offer(e *Engine, body string) []byte {
	files := layer(body)
	hash, _ := hex.DecodeString(intent.Hash(files))
	e.Offer(files, hash)
	e.takeOffer(context.Background())
	return hash
}

func wantStatus(t *testing.T, e *Engine, st State, hash []byte, msg string) {
	t.Helper()
	got := e.Report().Remote
	if got.State != st || string(got.Hash) != string(hash) || !strings.Contains(got.Error, msg) {
		t.Fatalf("remote status = %s %x %q, want %s %x …%q…", got.State, got.Hash, got.Error, st, hash, msg)
	}
}

func channels(names string) string { return "receivers:\n  windowseventlog: [" + names + "]\n" }

func TestApplyThenConfirm(t *testing.T) {
	h := newHost()
	e := boot(t, h, t.TempDir())
	wantStatus(t, e, Unset, nil, "")
	hash := offer(e, channels("Setup"))
	wantStatus(t, e, Applying, hash, "")
	if len(h.starts) != 2 || !strings.Contains(string(e.Report().Effective), "Setup") {
		t.Fatalf("starts %q effective %q", h.starts, e.Report().Effective)
	}
	h.forward(e, 119*time.Second)
	wantStatus(t, e, Applying, hash, "")
	h.forward(e, 2*time.Second)
	wantStatus(t, e, Applied, hash, "")
	// The server repeats the offer: nothing restarts.
	offer(e, channels("Setup"))
	if len(h.starts) != 2 {
		t.Fatalf("restarted on a repeated offer: %q", h.starts)
	}
}

func TestSameRenderingDoesNotRestart(t *testing.T) {
	h := newHost()
	e := boot(t, h, t.TempDir())
	hash := offer(e, "instrumentation: auto\nexclude: ['proc:0a1b', 'svc:Legacy*', 'iis:Old']\n")
	wantStatus(t, e, Applied, hash, "")
	if len(h.starts) != 1 {
		t.Fatalf("starts %q", h.starts)
	}
	c := e.Report().Health.Components[ComponentIntent]
	if !c.Healthy || !strings.Contains(c.Status, "not active in this version: exclude (proc:)") {
		t.Fatalf("intent component %+v", c)
	}
}

func TestBadIntentsLeaveTheCollectorAlone(t *testing.T) {
	h := newHost()
	e := boot(t, h, t.TempDir())
	for _, c := range []struct{ body, want string }{
		{"exporters: {}\n", "unknown key"},
		{"agent: true\n", "want text"},
		{channels(""), "nothing left"},
		{channels("invalid"), "bad receiver"},
	} {
		hash := offer(e, c.body)
		wantStatus(t, e, Failed, hash, c.want)
	}
	// A body that does not match the announced hash.
	e.Offer(layer("agent: off\n"), []byte("12345678901234567890123456789012"))
	e.takeOffer(context.Background())
	wantStatus(t, e, Failed, []byte("12345678901234567890123456789012"), "config_hash")
	if len(h.starts) != 1 || h.running == nil || !e.Report().Health.Healthy {
		t.Fatalf("starts %q running %v", h.starts, h.running)
	}
}

func TestRollback(t *testing.T) {
	for name, wantErr := range map[string]string{"crash": "exit status 1", "dies-late": "exit status 7"} {
		t.Run(name, func(t *testing.T) {
			h := newHost()
			e := boot(t, h, t.TempDir())
			offer(e, channels("Setup"))
			h.forward(e, 3*time.Minute)
			good := h.onDisk
			bad := offer(e, channels(name))
			h.forward(e, 121*time.Second)
			wantStatus(t, e, Failed, bad, "rolled back")
			wantStatus(t, e, Failed, bad, wantErr)
			if msg := e.Report().Remote.Error; !strings.Contains(msg, "bad thing") || strings.Contains(msg, "cma_") {
				t.Fatalf("reason %q", msg)
			}
			if h.onDisk != good || string(e.Report().Effective) != good || h.running == nil || h.running.cfg != good {
				t.Fatalf("on disk %q running %+v, want %q", h.onDisk, h.running, good)
			}
			// The server's reconcile loop offers the same thing again: no
			// second restart round.
			n := len(h.starts)
			offer(e, channels(name))
			h.forward(e, 10*time.Second)
			wantStatus(t, e, Failed, bad, wantErr)
			if len(h.starts) != n {
				t.Fatal("a failed intent was tried again")
			}
		})
	}
}

func TestRestartWithStoredIntent(t *testing.T) {
	h, dir := newHost(), t.TempDir()
	e := boot(t, h, dir)
	good := offer(e, channels("Setup"))
	h.forward(e, 3*time.Minute)
	bad := offer(e, channels("crash"))
	h.forward(e, 5*time.Second)
	wantStatus(t, e, Failed, bad, "rolled back")
	e.stop()

	// Offline restart: the last good intent runs and is reported. Coremetry
	// sees that it is not the wanted one and offers the other again.
	e = boot(t, h, dir)
	if !strings.Contains(h.running.cfg, "Setup") {
		t.Fatalf("running %q", h.running.cfg)
	}
	wantStatus(t, e, Applied, good, "")
	if d := Describe(dir, "", ""); !strings.Contains(d, "failed "+short(hex.EncodeToString(bad))) || !strings.Contains(d, "rolled back") {
		t.Fatalf("check says %q", d)
	}
	// The cause may be gone after a service restart (another Collector
	// binary): the same intent gets one more try, then the answer stands.
	n := len(h.starts)
	offer(e, channels("crash"))
	h.forward(e, 5*time.Second)
	offer(e, channels("crash"))
	h.forward(e, 5*time.Second)
	wantStatus(t, e, Failed, bad, "rolled back")
	if len(h.starts) != n+2 {
		t.Fatalf("%d starts for one more try, want 2", len(h.starts)-n)
	}

	// The agent dies during the two minutes: the unproven intent is not used.
	offer(e, channels("Other"))
	e.stop()
	e = boot(t, h, dir)
	if !strings.Contains(h.running.cfg, "Setup") {
		t.Fatalf("running %q after a stop in the trial window", h.running.cfg)
	}
	e.stop()

	// A damaged state file must not keep the Collector from running.
	if err := os.WriteFile(filepath.Join(dir, stateFile), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	e = boot(t, h, dir)
	if h.running == nil || strings.Contains(h.running.cfg, "Setup") {
		t.Fatalf("running %+v", h.running)
	}
	wantStatus(t, e, Unset, nil, "")
}

func TestAgentOffAndOn(t *testing.T) {
	h, dir := newHost(), t.TempDir()
	e := boot(t, h, dir)
	hash := offer(e, "agent: off\n")
	wantStatus(t, e, Applied, hash, "")
	he := e.Report().Health
	if h.running != nil || !he.Healthy || he.Components[ComponentCollector].Status != "disabled" {
		t.Fatalf("running %v health %+v", h.running, he)
	}
	h.forward(e, time.Minute)
	e.stop()
	e = boot(t, h, dir) // stays off over a restart
	h.forward(e, time.Minute)
	if h.running != nil {
		t.Fatal("started although agent: off is stored")
	}
	// Switching on with a config that crashes goes back to off.
	bad := offer(e, "agent: on\n"+channels("crash"))
	h.forward(e, 10*time.Second)
	wantStatus(t, e, Failed, bad, "rolled back")
	if h.running != nil {
		t.Fatal("running after a rollback to off")
	}
	on := offer(e, "agent: on\n")
	h.forward(e, 3*time.Minute)
	wantStatus(t, e, Applied, on, "")
	if h.running == nil {
		t.Fatal("not running after agent: on")
	}
}

// off is the kill switch: it works even when nothing else does.
func TestAgentOffWhileCollectorRefused(t *testing.T) {
	h := newHost()
	h.verifyErr = errors.New("sha256 mismatch")
	e := boot(t, h, t.TempDir())
	if he := e.Report().Health; he.Healthy || !strings.Contains(he.LastError, "sha256 mismatch") {
		t.Fatalf("health %+v", he)
	}
	hash := offer(e, channels("Setup"))
	wantStatus(t, e, Failed, hash, "sha256 mismatch")
	hash = offer(e, "agent: off\n")
	wantStatus(t, e, Applied, hash, "")
	if !e.Report().Health.Healthy {
		t.Fatal("off is the wanted state")
	}
}

func TestBootRetriesUntilTheCollectorIsAccepted(t *testing.T) {
	h := newHost()
	h.verifyErr = errors.New("sha256 mismatch")
	e := boot(t, h, t.TempDir())
	h.forward(e, 10*time.Second)
	h.mu.Lock()
	h.verifyErr = nil
	h.mu.Unlock()
	h.forward(e, time.Minute)
	if h.running == nil || !e.Report().Health.Healthy {
		t.Fatalf("not started after the binary was fixed: %+v", e.Report().Health)
	}
}

// A newer intent replaces one that is still on trial; the way back is the
// last confirmed one, not the one in between.
func TestNewerIntentDuringTrial(t *testing.T) {
	h := newHost()
	e := boot(t, h, t.TempDir())
	base := h.onDisk
	offer(e, channels("One"))
	h.forward(e, 30*time.Second)
	bad := offer(e, channels("crash"))
	h.forward(e, 10*time.Second)
	wantStatus(t, e, Failed, bad, "rolled back")
	if h.onDisk != base {
		t.Fatalf("rolled back to %q, want %q", h.onDisk, base)
	}
	// An invalid newer one does not disturb the trial, but it is the one
	// the status is about.
	offer(e, channels("Two"))
	invalid := offer(e, "x: 1\n")
	h.forward(e, 3*time.Minute)
	wantStatus(t, e, Failed, invalid, "unknown key")
	if !strings.Contains(h.running.cfg, "Two") {
		t.Fatalf("running %q", h.running.cfg)
	}
}

// At boot a config the Collector refuses leaves the previous file in use,
// as without remote management.
func TestBootKeepsPreviousFile(t *testing.T) {
	h := newHost()
	h.onDisk, h.invalid = "channels: old\n", "channels: ''"
	e := boot(t, h, t.TempDir())
	if h.running == nil || h.running.cfg != h.onDisk || string(e.Report().Effective) != h.onDisk {
		t.Fatalf("running %+v", h.running)
	}
}

type stillCollector struct{ st supervisor.Status }

func (c stillCollector) Status() supervisor.Status { return c.st }
func (stillCollector) Stop()                       {}
func (stillCollector) Tail() string                { return "" }

// What the first published client (v0.10.2698) reported about the Collector:
// component "otelcol", unhealthy with the reason until a restarted Collector
// has run for a while.
func TestHealthOfCollector(t *testing.T) {
	h := newHost()
	ago := func(d time.Duration) time.Time { return h.now.Add(-d) }
	for _, c := range []struct {
		name    string
		st      supervisor.Status
		healthy bool
		text    string
		err     string
	}{
		{"before the first start", supervisor.Status{}, false, "restarting", ""},
		{"first run", supervisor.Status{Running: true, Since: ago(0)}, true, "running", ""},
		{"first run after a refusal", supervisor.Status{Running: true, Since: ago(0), Exits: 1, LastErr: "sha256 mismatch"}, false, "restarting", "sha256 mismatch"},
		{"just restarted", supervisor.Status{Running: true, Since: ago(time.Second), Exits: 1, LastErr: "exit status 3"}, false, "restarting", "exit status 3"},
		{"settled", supervisor.Status{Running: true, Since: ago(30 * time.Second), Exits: 1, LastErr: "exit status 3"}, true, "running", ""},
		{"down", supervisor.Status{Exits: 2, LastErr: "exit status 3"}, false, "restarting", "exit status 3"},
		{"refused", supervisor.Status{Refused: true, Exits: 1, LastErr: "sha256 mismatch"}, false, "not started", "sha256 mismatch"},
		{"long error, character on the cut", supervisor.Status{LastErr: "x" + strings.Repeat("ş", 400)}, false, "restarting", "x" + strings.Repeat("ş", 249) + "…"},
	} {
		e := New(h.options(t.TempDir()))
		e.col = stillCollector{c.st}
		he := e.health()
		got := he.Components["otelcol"]
		if got.Healthy != c.healthy || got.Status != c.text || got.LastError != c.err || he.Healthy != c.healthy || he.LastError != c.err {
			t.Errorf("%s: %+v", c.name, he)
		}
	}
}

const hostFaultText = "not the fault of the settings"

// The same offer again: the answer got lost; it is only sent once more.
func TestRepeatedOfferIsAnsweredAgain(t *testing.T) {
	h := newHost()
	e := boot(t, h, t.TempDir())
	bad := offer(e, "x: 1\n")
	n := e.Report().Remote.Asked
	offer(e, "x: 1\n")
	wantStatus(t, e, Failed, bad, "unknown key")
	if e.Report().Remote.Asked != n+1 {
		t.Fatalf("asked %d → %d", n, e.Report().Remote.Asked)
	}
}

// A failure of the host (locked file, full disk, time limit, refused binary)
// is no verdict: the settings are tried again until they are in effect.
func TestHostFailureIsRetried(t *testing.T) {
	for name, c := range map[string]struct {
		broken, fixed func(*fakeHost)
		want          string
	}{
		"file":                     {func(h *fakeHost) { h.installErr = errors.New("access denied") }, func(h *fakeHost) { h.installErr = nil }, "access denied"},
		"binary before the change": {func(h *fakeHost) { h.verifyErr = errors.New("sha256 mismatch") }, func(h *fakeHost) { h.verifyErr = nil }, "sha256 mismatch"},
	} {
		t.Run(name, func(t *testing.T) {
			h := newHost()
			e := boot(t, h, t.TempDir())
			c.broken(h)
			hash := offer(e, channels("Setup"))
			wantStatus(t, e, Failed, hash, c.want)
			wantStatus(t, e, Failed, hash, hostFaultText)
			h.forward(e, 11*time.Minute) // still broken: the answer does not flicker
			wantStatus(t, e, Failed, hash, c.want)
			if h.running == nil || len(h.starts) != 1 {
				t.Fatalf("starts %q", h.starts)
			}
			c.fixed(h)
			h.forward(e, 8*time.Minute)
			wantStatus(t, e, Applied, hash, "")
			if !strings.Contains(h.running.cfg, "Setup") {
				t.Fatalf("running %q", h.running.cfg)
			}
		})
	}
}

// The new Collector does not come up for a reason of the host: failing
// before, switched off before, or the binary is refused.
func TestBrokenHostIsNoVerdict(t *testing.T) {
	for name, prep := range map[string]func(*fakeHost, *Engine){
		"failing before":      func(h *fakeHost, _ *Engine) { h.broken = true },
		"switched off before": func(h *fakeHost, e *Engine) { offer(e, "agent: off\n"); h.broken = true },
		"refused":             func(h *fakeHost, _ *Engine) { h.refuse = true },
	} {
		t.Run(name, func(t *testing.T) {
			h := newHost()
			e := boot(t, h, t.TempDir())
			prep(h, e)
			hash := offer(e, "agent: on\n"+channels("Setup"))
			h.forward(e, 10*time.Second)
			wantStatus(t, e, Failed, hash, hostFaultText)
			h.broken, h.refuse = false, false
			h.forward(e, 8*time.Minute)
			wantStatus(t, e, Applied, hash, "")
			if h.running == nil || !strings.Contains(h.running.cfg, "Setup") {
				t.Fatalf("running %+v", h.running)
			}
		})
	}
}

// The Collector binary is refused from the start: settings wait and are
// applied as soon as it is accepted, not five minutes later.
func TestSettingsWaitForTheBinary(t *testing.T) {
	h := newHost()
	h.verifyErr = errors.New("sha256 mismatch")
	e := boot(t, h, t.TempDir())
	hash := offer(e, channels("Setup"))
	wantStatus(t, e, Failed, hash, "sha256 mismatch")
	h.verifyErr = nil
	h.forward(e, 3*time.Minute)
	wantStatus(t, e, Applied, hash, "")
}

// The good file cannot be put back at first: tried until it works. The bad
// one keeps running and is never taken for a proven one.
func TestRestoreIsRetried(t *testing.T) {
	h := newHost()
	e := boot(t, h, t.TempDir())
	good := h.onDisk
	h.restoreErr = errors.New("file in use")
	bad := offer(e, channels("crash"))
	h.forward(e, 5*time.Second)
	wantStatus(t, e, Failed, bad, "could not be put back yet")
	again := offer(e, "agent: on\n"+channels("crash")) // renders to the same bad file
	wantStatus(t, e, Applying, again, "")
	h.forward(e, 5*time.Second)
	wantStatus(t, e, Failed, again, "could not be put back yet")
	h.restoreErr = nil
	h.forward(e, 15*time.Second)
	if h.onDisk != good || h.running == nil || h.running.cfg != good || string(e.Report().Effective) != good {
		t.Fatalf("on disk %q running %+v", h.onDisk, h.running)
	}
}

// Settings that let the Collector run for a while each time are not good.
func TestDiesOnceLateInTheWindow(t *testing.T) {
	h := newHost()
	e := boot(t, h, t.TempDir())
	hash := offer(e, channels("Setup"))
	h.forward(e, 80*time.Second)
	h.running.started = h.now // it died and came back: 41 s up at the end
	h.forward(e, 41*time.Second)
	wantStatus(t, e, Failed, hash, "rolled back")
}

// Stopping the agent during a trial leaves the proven file behind.
func TestStopDuringTrial(t *testing.T) {
	h := newHost()
	e := New(h.options(t.TempDir()))
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); e.Run(ctx) }()
	files := layer(channels("Setup"))
	e.Offer(files, hashOf(files))
	deadline := time.Now().Add(10 * time.Second)
	for e.Report().Remote.State != Applying && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	for on := false; !on && time.Now().Before(deadline); time.Sleep(time.Millisecond) {
		h.mu.Lock()
		on = len(h.starts) == 2
		h.mu.Unlock()
	}
	cancel()
	<-done
	if h.running != nil || strings.Contains(h.onDisk, "Setup") || h.onDisk == "" {
		t.Fatalf("left behind %q", h.onDisk)
	}
}

// A server built from an image of this one does not take its settings over;
// a value that cannot be read is no evidence of another machine.
func TestCloneStartsWithoutStoredSettings(t *testing.T) {
	h, dir := newHost(), t.TempDir()
	h.hostID, h.machine = "guid-1", "APP-HOST-01"
	e := boot(t, h, dir)
	off := offer(e, "agent: off\n")
	for _, same := range [][2]string{{"", "app-host-01"}, {"GUID-1", "APP-HOST-01"}} {
		h.hostID, h.machine = same[0], same[1]
		e = boot(t, h, dir)
		wantStatus(t, e, Applied, off, "")
		if h.running != nil {
			t.Fatalf("%q: switched on", same)
		}
	}
	for _, other := range [][2]string{{"guid-2", "APP-HOST-01"}, {"guid-1", "APP-HOST-02"}} {
		h.hostID, h.machine = other[0], other[1]
		e = boot(t, h, dir)
		wantStatus(t, e, Unset, nil, "")
		if h.running == nil {
			t.Fatalf("%q: took the other machine's settings over", other)
		}
		if d := Describe(dir, other[0], other[1]); !strings.Contains(d, "another machine") {
			t.Fatalf("check says %q", d)
		}
		e.stop()
	}
}

// Stored settings that no longer fit are reported and not used; the next
// start tries them again.
func TestBootWithoutFittingSettings(t *testing.T) {
	h, dir := newHost(), t.TempDir()
	e := boot(t, h, dir)
	hash := offer(e, channels("Setup"))
	h.forward(e, 3*time.Minute)
	e.stop()

	h.invalid = "Setup"
	h.onDisk = "" // agent.yaml changed: the file has to be written anew
	e = boot(t, h, dir)
	wantStatus(t, e, Failed, hash, "do not work with this host's agent.yaml")
	if h.running == nil || strings.Contains(h.running.cfg, "Setup") {
		t.Fatalf("running %+v", h.running)
	}
	if d := Describe(dir, "", ""); !strings.Contains(d, "failed "+short(hex.EncodeToString(hash))) {
		t.Fatalf("check says %q", d)
	}
	e.stop()

	// Now a reason of the host: the file in use runs, the settings follow.
	// Something else that is refused meanwhile does not make them forgotten.
	h.invalid, h.installErr = "", errors.New("file in use")
	e = boot(t, h, dir)
	wantStatus(t, e, Failed, hash, hostFaultText)
	if h.running == nil || strings.Contains(h.running.cfg, "Setup") {
		t.Fatalf("running %+v", h.running)
	}
	other := offer(e, "x: 1\n")
	h.installErr = nil
	h.forward(e, 8*time.Minute)
	wantStatus(t, e, Failed, other, "unknown key")
	if !strings.Contains(h.running.cfg, "Setup") {
		t.Fatalf("running %q", h.running.cfg)
	}
	e.stop()
	e = boot(t, h, dir)
	wantStatus(t, e, Applied, hash, "")
}

// opamp.remote_config: off — stored settings are neither used nor touched,
// offers are dropped.
func TestRemoteOff(t *testing.T) {
	h, dir := newHost(), t.TempDir()
	e := boot(t, h, dir)
	offer(e, "agent: off\n")
	was, err := os.ReadFile(filepath.Join(dir, stateFile))
	if err != nil {
		t.Fatal(err)
	}
	o := h.options(dir)
	o.RemoteOff = true
	e = New(o)
	e.boot(context.Background())
	offer(e, channels("Setup"))
	h.forward(e, time.Minute)
	wantStatus(t, e, Unset, nil, "")
	if h.running == nil || strings.Contains(h.running.cfg, "Setup") {
		t.Fatalf("running %+v", h.running)
	}
	if now, _ := os.ReadFile(filepath.Join(dir, stateFile)); string(now) != string(was) {
		t.Fatalf("state file changed: %s", now)
	}
}

// The Event Log ends with the state the host is in: off → on → off is three
// entries although the first and the last are the same settings.
func TestEventForEveryTurn(t *testing.T) {
	h := newHost()
	e := boot(t, h, t.TempDir())
	offer(e, "agent: off\n")
	offer(e, "agent: on\n")
	h.forward(e, 3*time.Minute)
	offer(e, "agent: off\n")
	offer(e, "x: 1\n")
	got := h.sink.got
	for i, want := range []string{"102 Coremetry switched the Collector off", "102 Settings from Coremetry applied",
		"102 Coremetry switched the Collector off", "121 Settings from Coremetry were not applied: "} {
		if len(got) != 4 || !strings.HasPrefix(got[i], want) {
			t.Fatalf("%d: %q", i, got)
		}
	}
}

// A bug in one path must not take the off switch down.
func TestPanicIsAnAnswer(t *testing.T) {
	h := newHost()
	o := h.options(t.TempDir())
	render := o.Render
	o.Render = func(in intent.Intent) ([]byte, error) {
		if in.CollectionInterval == "13s" {
			panic("boom")
		}
		return render(in)
	}
	e := New(o)
	e.boot(context.Background())
	hash := offer(e, "collection_interval: 13s\n")
	wantStatus(t, e, Failed, hash, "internal error")
	off := offer(e, "agent: off\n")
	wantStatus(t, e, Applied, off, "")
}

// A receiver that does not run makes the agent unhealthy, not the Collector:
// nothing is restarted or rolled back over it. That no data arrives at all is
// the worse news.
func TestReceiversInHealth(t *testing.T) {
	h := newHost()
	o := h.options(t.TempDir())
	down := Component{Status: ReceiversDown + "otlp", LastError: "otlp: port is taken"}
	runs, delivers := false, true
	o.Receivers = func() (Component, bool) { return down, !runs }
	o.Delivery = func(time.Time) (Component, bool) {
		if delivers {
			return Component{Healthy: true, Status: DeliveryOK}, true
		}
		return Component{Status: DeliveryFailing, LastError: "refused"}, true
	}
	e := New(o)
	e.boot(context.Background())
	hash := offer(e, channels("Setup"))
	h.forward(e, 3*time.Minute)
	wantStatus(t, e, Applied, hash, "")
	he := e.health()
	if he.Healthy || he.Status != "receivers not running: otlp" || he.LastError != down.LastError || he.Components[ComponentReceivers] != down ||
		!he.Components[ComponentCollector].Healthy {
		t.Errorf("one receiver down: %+v", he)
	}
	delivers = false
	if he = e.health(); he.LastError != DeliveryPrefix+"refused" || he.Components[ComponentReceivers] != down {
		t.Errorf("nothing delivered: %+v", he)
	}
	runs, delivers = true, true
	if he = e.health(); !he.Healthy || len(he.Components) != 2 {
		t.Errorf("all is well: %+v", he)
	}
}
