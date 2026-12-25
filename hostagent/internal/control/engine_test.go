package control

import (
	"context"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/hostagent/internal/intent"
	"github.com/cilcenk/coremetry/hostagent/internal/supervisor"
)

// fakeHost stands in for the Collector, the disk and the clock. The rendered
// "config" is the list of event log channels; a channel named "crash" makes
// the Collector exit again and again, "dies-late" stops it for good near the
// end of the window, "invalid" fails validation.
type fakeHost struct {
	mu        sync.Mutex
	now       time.Time
	onDisk    string
	starts    []string
	running   *fakeCollector
	verifyErr error
	invalid   string
}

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
	case strings.Contains(c.cfg, "crash"):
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
	return Options{
		StateDir: dir,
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
				return errors.New("collector validate: exit status 1: bad receiver")
			}
			h.onDisk = string(b)
			return nil
		},
		Current: func() ([]byte, bool) {
			h.mu.Lock()
			defer h.mu.Unlock()
			return []byte(h.onDisk), h.onDisk != ""
		},
		Restore: func(b []byte) error { h.mu.Lock(); defer h.mu.Unlock(); h.onDisk = string(b); return nil },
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
	hash := offer(e, "instrumentation: auto\nexclude: ['svc:Legacy*']\n")
	wantStatus(t, e, Applied, hash, "")
	if len(h.starts) != 1 {
		t.Fatalf("starts %q", h.starts)
	}
	c := e.Report().Health.Components[ComponentIntent]
	if !c.Healthy || !strings.Contains(c.Status, "not active in this version: instrumentation, exclude") {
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
	offer(e, channels("Setup"))
	h.forward(e, 3*time.Minute)
	bad := offer(e, channels("crash"))
	h.forward(e, 5*time.Second)
	wantStatus(t, e, Failed, bad, "rolled back")
	e.stop()

	// Offline restart: the last good intent runs, the failure is still known.
	e = boot(t, h, dir)
	if !strings.Contains(h.running.cfg, "Setup") {
		t.Fatalf("running %q", h.running.cfg)
	}
	wantStatus(t, e, Failed, bad, "rolled back")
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
