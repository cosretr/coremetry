package app

import (
	"context"
	"log"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/hostagent/internal/delivery"
)

// A receiver that does not run is in agent.log once, and once more when it
// runs; the note an earlier Collector left behind is not.
func TestWatchReceivers(t *testing.T) {
	cfg := testCfg(t, true)
	cfg.Collector.Path = "" // the built-in one
	if err := os.MkdirAll(cfg.StateDir, 0o750); err != nil {
		t.Fatal(err)
	}
	note := func(started time.Time, receivers string) {
		t.Helper()
		b := `{"started":"` + started.Format(time.RFC3339Nano) + `","receivers":{` + receivers + `}}`
		if err := os.WriteFile(delivery.Path(cfg.StateDir), []byte(b), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	out := &syncBuf{}
	note(time.Now().Add(-time.Hour), `"iis":"old"`)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		watchReceivers(ctx, cfg, log.New(out, "", 0), nil, 10*time.Millisecond)
	}()
	defer func() { cancel(); <-done }()
	wait := func(want string) {
		t.Helper()
		for end := time.Now().Add(20 * time.Second); !strings.Contains(out.String(), want); time.Sleep(5 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatalf("no %q in\n%s", want, out.String())
			}
		}
	}
	time.Sleep(100 * time.Millisecond)
	begun := time.Now()
	note(begun, `"otlp":"port is taken"`)
	wait("receiver otlp does not run")
	time.Sleep(100 * time.Millisecond)
	note(begun, "")
	wait("receiver otlp runs again")
	if s := out.String(); strings.Contains(s, "iis") || strings.Count(s, "\n") != 2 {
		t.Errorf("log:\n%s", s)
	}
}
