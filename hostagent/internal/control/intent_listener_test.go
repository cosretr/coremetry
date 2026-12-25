package control

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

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
	if err := saveState(dir, h.hostID, h.machine, offered, Remote{}); err != nil {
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
