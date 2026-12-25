package control

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/hostagent/internal/intent"
)

func TestOnIntentHearsTheConfirmedOne(t *testing.T) {
	dir := t.TempDir()
	h := newHost()
	h.hostID, h.machine = "id-1", "web-01"
	var heard []string
	start := func(off bool) *Engine {
		o := h.options(dir)
		o.RemoteOff = off
		o.OnIntent = func(in intent.Intent, known bool) {
			heard = append(heard, fmt.Sprint(in.Instrumentation, " ", known))
		}
		o.Extra = func() map[string]Component { return map[string]Component{"extra": {Healthy: true, Status: "x"}} }
		e := New(o)
		e.boot(context.Background())
		return e
	}
	want := func(s string) {
		t.Helper()
		if got := strings.Join(heard, ","); got != s {
			t.Fatalf("heard %q, want %q", got, s)
		}
		heard = nil
	}
	e := start(false)
	want(" true") // none stored
	offer(e, "instrumentation: off\n")
	want("off true")
	e.step(context.Background())
	offer(e, "nonsense: 1\n") // rejected: the one before stays
	want("")
	if e.Report().Health.Components["extra"].Status != "x" {
		t.Error("extra component missing")
	}
	h.running = nil

	// The Collector cannot use the stored one: what it switches off stays off.
	offered := layer("instrumentation: off\n" + channels(""))
	if err := saveState(dir, h.hostID, h.machine, offered, nil, Remote{}); err != nil {
		t.Fatal(err)
	}
	start(false)
	want("off true")
	h.running = nil
	if in, known := StoredIntent(dir, "id-1", "web-01"); !known || in.Instrumentation != intent.Off {
		t.Errorf("stored: %+v %v", in, known)
	}
	if in, known := StoredIntent(dir, "id-2", "web-02"); !known || in.Instrumentation != "" {
		t.Errorf("of another machine: %+v %v", in, known)
	}
	start(true) // opamp.remote_config: off
	want(" true")
	h.running = nil

	if err := os.WriteFile(filepath.Join(dir, stateFile), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, known := StoredIntent(dir, "id-1", "web-01"); known {
		t.Error("a damaged file is not \"no intent\"")
	}
	e = start(false)
	want(" false")
	offer(e, "instrumentation: auto\n")
	want("auto true")
}

// Taking the IIS pools back needs no Collector: what a valid intent switches
// off counts at once, also when this host cannot apply it, and also after a
// restart. What it switches on waits.
func TestSwitchingOffDoesNotWaitForTheCollector(t *testing.T) {
	for name, broken := range map[string]func(h *fakeHost){
		"refused": func(h *fakeHost) { h.verifyErr = errors.New("sha256 mismatch") },
		"no room": func(h *fakeHost) { h.installErr = errors.New("disk full") },
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			h := newHost()
			h.hostID, h.machine = "id-1", "web-01"
			var in intent.Intent
			known := false
			start := func() *Engine {
				h.running = nil // it went with the agent before
				o := h.options(dir)
				o.OnIntent = func(i intent.Intent, k bool) { in, known = i, k }
				e := New(o)
				e.boot(context.Background())
				return e
			}
			check := func(when, off, name string) {
				t.Helper()
				stored, storedKnown := StoredIntent(dir, "id-1", "web-01")
				for from, i := range map[string]intent.Intent{"told": in, "stored": stored} {
					got := ""
					for _, p := range []string{"A", "B", "C"} {
						if i.PoolOff(p) {
							got += p
						}
					}
					if got != off || i.PoolServiceName("C") != name {
						t.Fatalf("%s, %s: off %q, C is called %q", when, from, got, i.PoolServiceName("C"))
					}
				}
				if !known || !storedKnown {
					t.Fatalf("%s: not known", when)
				}
			}
			e := start()
			offer(e, "exclude: ['iis:A']\nservice_names: {'iis:C': one}\n")
			check("before", "A", "one")

			broken(h)
			e = start()
			check("restarted", "A", "one")
			hash := offer(e, "exclude: ['iis:B']\nservice_names: {'iis:C': two}\n"+channels("Setup"))
			wantStatus(t, e, Failed, hash, hostFaultText)
			check("one more", "AB", "one")
			hash = offer(e, "instrumentation: off\n"+channels("Setup"))
			wantStatus(t, e, Failed, hash, hostFaultText)
			check("off", "ABC", "one")
			offer(e, "nonsense: 1\n")
			check("invalid", "ABC", "one")
			e = start()
			check("off, restarted", "ABC", "one")
			h.verifyErr, h.installErr = nil, nil // Coremetry is out of reach: the stored one runs again
			h.forward(e, 10*time.Minute)
			if h.running == nil {
				t.Fatal("no Collector")
			}
			check("off, the host is in order", "ABC", "one")
			broken(h)
			hash = offer(e, "instrumentation: auto\n"+channels("Setup"))
			wantStatus(t, e, Failed, hash, hostFaultText)
			check("on again", "A", "one")

			h.verifyErr, h.installErr = nil, nil
			h.forward(e, 10*time.Minute)
			wantStatus(t, e, Applied, hash, "")
			check("applied", "", "")
		})
	}
}
