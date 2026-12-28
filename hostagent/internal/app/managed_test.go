package app

import (
	"bytes"
	"context"
	"encoding/hex"
	"fmt"
	"io"
	"log"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/cilcenk/coremetry/hostagent/internal/config"
	"github.com/cilcenk/coremetry/hostagent/internal/control"
	"github.com/cilcenk/coremetry/hostagent/internal/opampclient"
	"github.com/cilcenk/coremetry/hostagent/internal/opamptest"
	"github.com/cilcenk/coremetry/hostagent/internal/tracing"
)

// TestMain doubles as the fake Collector: "<test binary> validate|--config=|
// --version" with APP_FAKE_COLLECTOR set. A channel named "refused" fails
// validation, one named "crash" starts and exits.
func TestMain(m *testing.M) {
	if os.Getenv("APP_FAKE_COLLECTOR") == "" || len(os.Args) < 2 {
		os.Exit(m.Run())
	}
	if os.Args[1] == "--version" {
		fmt.Println("otelcol-contrib version 0.167.0")
		os.Exit(0)
	}
	b, err := os.ReadFile(strings.TrimPrefix(os.Args[len(os.Args)-1], "--config="))
	if err != nil {
		fmt.Println(err)
		os.Exit(9)
	}
	validate := os.Args[1] == "validate"
	switch {
	case validate && strings.Contains(string(b), "channel: refused"):
		fmt.Println("Error: receivers::windowseventlog/refused: invalid")
		os.Exit(1)
	case validate:
		os.Exit(0)
	case strings.Contains(string(b), "channel: crash"):
		fmt.Println("Error: cannot open channel crash")
		os.Exit(1)
	}
	if os.Getenv("CMA_TEST_TOKEN") != "" {
		fmt.Println("the Collector inherited the agent token")
		os.Exit(1)
	}
	time.Sleep(10 * time.Minute)
	os.Exit(0)
}

type syncBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuf) Write(p []byte) (int, error) { s.mu.Lock(); defer s.mu.Unlock(); return s.b.Write(p) }
func (s *syncBuf) String() string              { s.mu.Lock(); defer s.mu.Unlock(); return s.b.String() }

type e2e struct {
	iis tracing.System
	srv *opamptest.Server
	cfg *config.Config
	log *syncBuf
	// token — the agent takes it out of the environment, so every run gets it anew.
	token string
}

func newE2E(t *testing.T) *e2e {
	t.Helper()
	t.Setenv("APP_FAKE_COLLECTOR", "1")
	token := "cma_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	t.Setenv("CMA_TEST_TOKEN", token)
	x := &e2e{srv: opamptest.New(token), log: &syncBuf{}, token: token}
	hs := httptest.NewUnstartedServer(x.srv)
	hs.Config.ConnContext = x.srv.ConnCtx
	hs.Start()
	t.Cleanup(hs.Close)
	x.cfg = testCfg(t, false)
	x.cfg.Collector.Path = os.Args[0]
	x.cfg.OpAMP = &config.OpAMP{Endpoint: hs.URL,
		TokenEnv: "CMA_TEST_TOKEN", Fleet: "web", Transport: config.OpAMPAuto, Insecure: true}
	return x
}

func (x *e2e) run(t *testing.T) (stop func()) {
	t.Helper()
	t.Setenv("CMA_TEST_TOKEN", x.token)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	tu := tuning{iis: x.iis, window: 6 * time.Second, settle: 200 * time.Millisecond, tick: 20 * time.Millisecond,
		conn: opampclient.Timing{Heartbeat: 100 * time.Millisecond, RetryMin: 10 * time.Millisecond, RetryMax: 50 * time.Millisecond, RefusedMax: 50 * time.Millisecond}}
	go func() { done <- runManaged(ctx, x.cfg, log.New(x.log, "", 0), nil, tu) }()
	var once sync.Once
	stop = func() {
		once.Do(func() {
			cancel()
			select {
			case err := <-done:
				if err != nil {
					t.Errorf("run: %v", err)
				}
			case <-time.After(30 * time.Second):
				t.Error("did not stop")
			}
		})
	}
	t.Cleanup(stop)
	return stop
}

func (x *e2e) agent() opamptest.Agent {
	u := x.srv.UIDs()
	if len(u) != 1 {
		return opamptest.Agent{}
	}
	a, _ := x.srv.Get(u[0])
	return a
}

func (x *e2e) wait(t *testing.T, what string, f func(opamptest.Agent) bool) opamptest.Agent {
	t.Helper()
	deadline := time.Now().Add(40 * time.Second)
	for {
		a := x.agent()
		if f(a) {
			return a
		}
		if time.Now().After(deadline) {
			t.Fatalf("not within 40 s: %s\nagent: %+v\nlog:\n%s", what, a, x.log)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func collectorState(a opamptest.Agent) string {
	return a.Health.GetComponentHealthMap()[control.ComponentCollector].GetStatus()
}

func isStatus(a opamptest.Agent, hash, state string) bool {
	return len(a.Statuses) > 0 && hex.EncodeToString(a.Status.GetLastRemoteConfigHash()) == hash && a.Statuses[len(a.Statuses)-1] == state
}

func TestManagedEndToEnd(t *testing.T) {
	x := newE2E(t)
	stop := x.run(t)

	a := x.wait(t, "running and reported", func(a opamptest.Agent) bool { return collectorState(a) == "running" && a.Effective != "" })
	if a.Description["coremetry.package.otelcol.version"] != "0.167.0" || a.Description["deployment.environment.name"] != "prep" {
		t.Fatalf("description %v", a.Description)
	}
	disk := func() string {
		b, _ := os.ReadFile(filepath.Join(x.cfg.StateDir, CollectorConfigName))
		return string(b)
	}
	if a.Effective != disk() {
		t.Fatal("effective config is not the rendered file")
	}

	// A valid intent: APPLYING, new effective config, then APPLIED.
	good := x.srv.Publish(map[string]string{
		"10-base-a.yaml":   "collection_interval: 30s\nreceivers:\n  windowseventlog: [Setup]\n",
		"40-fleet-w.yaml":  "receivers:\n  windowsperfcounters: off\nexclude: ['proc:0a1b']\n",
		"80-host-uid.yaml": "collection_interval: 15s\n",
	})
	a = x.wait(t, "applied", func(a opamptest.Agent) bool { return isStatus(a, good, "APPLIED") })
	if !strings.Contains(strings.Join(a.Statuses, " "), "APPLYING APPLIED") {
		t.Errorf("statuses %q", a.Statuses)
	}
	goodYAML := disk()
	if a.Effective != goodYAML || !strings.Contains(goodYAML, "channel: Setup") || !strings.Contains(goodYAML, "collection_interval: 15s") ||
		strings.Contains(goodYAML, "windowsperfcounters") || !strings.Contains(goodYAML, x.cfg.Gateway.Endpoint) {
		t.Fatalf("effective\n%s", a.Effective)
	}
	if s := a.Health.GetComponentHealthMap()[control.ComponentIntent].GetStatus(); !strings.Contains(s, "exclude") {
		t.Errorf("intent component %q", s)
	}

	// Refused by our allow-list, then by the Collector: nothing changes.
	for body, want := range map[string]string{
		"agent: on\nexporters: {}\n":                 "exporters",
		"receivers:\n  windowseventlog: [refused]\n": "invalid",
	} {
		h := x.srv.Publish(map[string]string{"10-base-a.yaml": body})
		a = x.wait(t, "failed: "+want, func(a opamptest.Agent) bool { return isStatus(a, h, "FAILED") })
		if !strings.Contains(a.Status.GetErrorMessage(), want) || disk() != goodYAML || collectorState(a) != "running" {
			t.Fatalf("%s: %q, collector %s", want, a.Status.GetErrorMessage(), collectorState(a))
		}
	}

	// Passes validation, crashes at run time: back to the last good one.
	bad := x.srv.Publish(map[string]string{"10-base-a.yaml": "receivers:\n  windowseventlog: [crash]\n"})
	a = x.wait(t, "rolled back", func(a opamptest.Agent) bool { return isStatus(a, bad, "FAILED") })
	if m := a.Status.GetErrorMessage(); !strings.Contains(m, "rolled back") || !strings.Contains(m, "cannot open channel crash") {
		t.Errorf("reason %q", m)
	}
	x.wait(t, "good config effective again", func(a opamptest.Agent) bool { return a.Effective == goodYAML && collectorState(a) == "running" })

	// Restart without Coremetry: the stored intent runs.
	stop()
	x.srv.Down(true)
	if err := os.Remove(filepath.Join(x.cfg.StateDir, CollectorConfigName)); err != nil {
		t.Fatal(err)
	}
	stop = x.run(t)
	x.wait(t, "offline start", func(opamptest.Agent) bool { return disk() == goodYAML })
	x.srv.Down(false)
	x.wait(t, "connected again, still the same answer", func(a opamptest.Agent) bool { return a.Connected && isStatus(a, bad, "FAILED") })

	// Kill switch, over a restart too, and back.
	off := x.srv.Publish(map[string]string{"80-host-uid.yaml": "agent: off\n"})
	x.wait(t, "off", func(a opamptest.Agent) bool {
		return isStatus(a, off, "APPLIED") && collectorState(a) == "disabled" && a.Health.GetHealthy()
	})
	stop()
	x.run(t)
	x.wait(t, "still off", func(a opamptest.Agent) bool { return a.Connected && collectorState(a) == "disabled" })
	on := x.srv.Publish(map[string]string{"00-base-default.yaml": "agent: on\ninstrumentation: auto\n"})
	x.wait(t, "on again", func(a opamptest.Agent) bool { return isStatus(a, on, "APPLIED") && collectorState(a) == "running" })
	if len(x.srv.UIDs()) != 1 {
		t.Errorf("uids %v", x.srv.UIDs())
	}
	if l := x.log.String(); strings.Contains(l, x.token) {
		t.Error("token in the log")
	}
}

// Refused token and unreachable server: the Collector is started once and
// stays up.
func TestManagedWithoutCoremetry(t *testing.T) {
	for name, prep := range map[string]func(*e2e){
		"refused token": func(x *e2e) { x.srv.SetToken("cma_other") },
		"down":          func(x *e2e) { x.srv.Down(true) },
		"garbage":       func(x *e2e) { x.srv.Garbage(true) },
		"no token":      func(x *e2e) { x.token = "" },
	} {
		t.Run(name, func(t *testing.T) {
			x := newE2E(t)
			prep(x)
			stop := x.run(t)
			time.Sleep(1500 * time.Millisecond)
			stop()
			if l := x.log.String(); strings.Count(l, "collector started") != 1 || strings.Contains(l, "collector exited") {
				t.Fatalf("log:\n%s", l)
			}
		})
	}
}

// Without the opamp block nothing of the managed path runs: no UID, no
// connection, a stored intent is not read.
func TestUnmanagedUnchanged(t *testing.T) {
	x := newE2E(t)
	x.cfg.OpAMP = nil
	if err := os.MkdirAll(x.cfg.StateDir, 0o750); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- Run(ctx, x.cfg, log.New(x.log, "", 0), nil) }()
	x.wait(t, "started", func(opamptest.Agent) bool { return strings.Contains(x.log.String(), "collector started") })
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	es, _ := os.ReadDir(x.cfg.StateDir)
	if len(es) != 1 || es[0].Name() != CollectorConfigName {
		t.Fatalf("state dir: %v", es)
	}
	if _, _, n, _ := x.srv.Counts(); n != 0 || strings.Contains(x.log.String(), "opamp: ") {
		t.Fatalf("%d requests, log:\n%s", n, x.log)
	}
}

// opamp.remote_config: off — the server's switch-off, stored before, is not
// used any more; the check command says so.
func TestManagedRemoteConfigOff(t *testing.T) {
	x := newE2E(t)
	stop := x.run(t)
	off := x.srv.Publish(map[string]string{"80-host-uid.yaml": "agent: off\n"})
	x.wait(t, "off", func(a opamptest.Agent) bool { return isStatus(a, off, "APPLIED") && collectorState(a) == "disabled" })
	stop()
	if d := DescribeRemote(x.cfg); !strings.Contains(d, "applied "+off[:12]) {
		t.Fatalf("check says %q", d)
	}
	x.cfg.OpAMP.RemoteConfig = config.RemoteOff
	if d := DescribeRemote(x.cfg); !strings.HasPrefix(d, "ignored (opamp.remote_config: off)") {
		t.Fatalf("check says %q", d)
	}
	x.run(t)
	x.wait(t, "running", func(a opamptest.Agent) bool { return a.Connected && collectorState(a) == "running" })
	h := x.srv.Publish(map[string]string{"80-host-uid.yaml": "agent: off\ninstrumentation: off\n"})
	time.Sleep(500 * time.Millisecond)
	if a := x.agent(); collectorState(a) != "running" || hex.EncodeToString(a.Status.GetLastRemoteConfigHash()) == h {
		t.Fatalf("collector %s, statuses %q", collectorState(a), a.Statuses)
	}
}

// Whose fault a failed install is: the Collector's "no" is the settings',
// a validation that did not run or did not end is the host's.
func TestInstallRemoteBlame(t *testing.T) {
	t.Setenv("APP_FAKE_COLLECTOR", "1")
	cfg := testCfg(t, false)
	if err := os.MkdirAll(cfg.StateDir, 0o750); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(cfg.StateDir, CollectorConfigName)
	timedOut, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancel()
	for name, c := range map[string]struct {
		ctx      context.Context
		path     string
		body     string
		rejected bool
	}{
		"refused by the Collector": {context.Background(), os.Args[0], "channel: refused\n", true},
		"no binary":                {context.Background(), filepath.Join(cfg.StateDir, "missing"), "a: 1\n", false},
		"time limit":               {timedOut, os.Args[0], "a: 1\n", false},
	} {
		cfg.Collector.Path = c.path
		err := installRemote(c.ctx, cfg, file, []byte(c.body), log.New(io.Discard, "", 0))
		if err == nil || control.IsRejected(err) != c.rejected {
			t.Errorf("%s: %v", name, err)
		}
	}
	cfg.Collector.Path = os.Args[0]
	if err := installRemote(context.Background(), cfg, file, []byte("a: 1\n"), log.New(io.Discard, "", 0)); err != nil {
		t.Error(err)
	}
}
