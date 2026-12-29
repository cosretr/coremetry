package app

import (
	"context"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/hostagent/internal/config"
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
	// The central Collector takes no logs: said once, in a plain sentence.
	note(begun, `},"no_logs":"unknown service","x":{`)
	wait("does not take logs, so the Windows events are not sent; everything else is: unknown service")
	time.Sleep(100 * time.Millisecond)
	note(begun, "")
	wait("takes the Windows events now")
	if s := out.String(); strings.Count(s, "\n") != 4 {
		t.Errorf("log:\n%s", s)
	}
}

// The one place on the server that says whether the Windows events are sent.
func TestDescribeEvents(t *testing.T) {
	cfg := testCfg(t, true)
	cfg.Receivers.Logs, cfg.Receivers.Events = config.LogsOff, config.EventsOn
	if s := DescribeEvents(cfg); s != "" {
		t.Errorf("collector.path: %q", s)
	}
	cfg.Collector.Path = ""
	if s := DescribeEvents(cfg); s != "açık." {
		t.Errorf("before the first start: %q", s)
	}
	if err := os.MkdirAll(cfg.StateDir, 0o750); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ rendered, note, want string }{
		{"    windowseventlog/coremetry_events:\n", ``, "açık."},
		{"    windowseventlog/coremetry_events:\n", `,"no_logs":"unknown service"`, "gönderilemiyor, merkezi Collector log kabul etmiyor. Diğer veriler bundan etkilenmez. Cevap: unknown service"},
		{"    windowseventlog/coremetry_events:\n", `,"receivers":{"windowseventlog/coremetry_events":"denied"}`, "okunamıyor, ajan yeniden dener. Diğer veriler gidiyor. Neden: denied"},
		{"    windowseventlog/system:\n", ``, "olay günlükleri bütün olarak gönderiliyor, ayrıca seçilmiyor."},
		{"    hostmetrics:\n", ``, "kapalı."}, // switched off in Coremetry
	} {
		for p, b := range map[string]string{filepath.Join(cfg.StateDir, CollectorConfigName): c.rendered,
			delivery.Path(cfg.StateDir): `{"started":"2026-12-29T10:00:00Z"` + c.note + `}`} {
			if err := os.WriteFile(p, []byte(b), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		if s := DescribeEvents(cfg); s != c.want {
			t.Errorf("%s%s: %q, want %q", c.rendered, c.note, s, c.want)
		}
	}
}
