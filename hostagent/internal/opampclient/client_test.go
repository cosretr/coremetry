package opampclient

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/pem"
	"io"
	"log"
	"net/http"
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
	"github.com/cilcenk/coremetry/hostagent/internal/evlog"
	"github.com/cilcenk/coremetry/hostagent/internal/intent"
	"github.com/cilcenk/coremetry/hostagent/internal/opamptest"
)

const envCT = "text/yaml"

var fast = Timing{
	Heartbeat: 50 * time.Millisecond, RetryMin: 10 * time.Millisecond, RetryMax: 40 * time.Millisecond,
	RefusedMax: 80 * time.Millisecond, Stable: 300 * time.Millisecond, WSRetry: time.Hour, AlertAfter: 100 * time.Millisecond,
}

type syncBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuf) Write(p []byte) (int, error) { s.mu.Lock(); defer s.mu.Unlock(); return s.b.Write(p) }
func (s *syncBuf) String() string              { s.mu.Lock(); defer s.mu.Unlock(); return s.b.String() }

type fakeAgent struct {
	mu      sync.Mutex
	rep     control.Report
	offers  []map[string]intent.File
	hashes  []string
	changed chan struct{}
}

func newFakeAgent() *fakeAgent {
	return &fakeAgent{changed: make(chan struct{}, 1), rep: control.Report{
		Effective: []byte("receivers: {}\n"),
		Health: control.Health{Component: control.Component{Healthy: true, Status: "running", Start: time.Now()},
			Components: map[string]control.Component{control.ComponentCollector: {Healthy: true, Status: "running"}}},
	}}
}
func (f *fakeAgent) Report() control.Report   { f.mu.Lock(); defer f.mu.Unlock(); return f.rep }
func (f *fakeAgent) Changed() <-chan struct{} { return f.changed }
func (f *fakeAgent) Offer(m map[string]intent.File, h []byte) {
	f.mu.Lock()
	f.offers, f.hashes = append(f.offers, m), append(f.hashes, hex.EncodeToString(h))
	f.mu.Unlock()
	f.update(func(r *control.Report) { r.Remote = control.Remote{Hash: h, State: control.Applied} })
}
func (f *fakeAgent) update(g func(*control.Report)) {
	f.mu.Lock()
	g(&f.rep)
	f.mu.Unlock()
	select {
	case f.changed <- struct{}{}:
	default:
	}
}

type countSink struct {
	mu   sync.Mutex
	warn []string
}

func (s *countSink) Info(uint32, string) error { return nil }
func (s *countSink) Warning(id uint32, m string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.warn = append(s.warn, m)
	return nil
}
func (s *countSink) Error(uint32, string) error { return nil }
func (s *countSink) Close() error               { return nil }

type rig struct {
	srv   *opamptest.Server
	http  *httptest.Server
	agent *fakeAgent
	cfg   *config.OpAMP
	dir   string
	log   *syncBuf
	sink  *countSink
	token string
}

var testID = Identity{Version: "1.2.3", Environment: "prep", Fleet: "web", HostName: "app-host-01", Machine: "APP-HOST-01",
	HostID: "guid-1", OSType: "windows", OSDescription: "Test OS", Arch: "amd64", CollectorVersion: "0.167.0"}

func newToken() string { return "cma_" + strings.ReplaceAll(uuid.NewString(), "-", "") }

// newRig — a TLS server with its own CA file, like the bank's edge.
func newRig(t *testing.T) *rig {
	t.Helper()
	r := &rig{token: newToken(), agent: newFakeAgent(), dir: t.TempDir(), log: &syncBuf{}, sink: &countSink{}}
	r.srv = opamptest.New(r.token)
	r.http = httptest.NewUnstartedServer(r.srv)
	r.http.Config.ConnContext = r.srv.ConnCtx
	r.http.Config.ErrorLog = log.New(io.Discard, "", 0)
	r.http.StartTLS()
	t.Cleanup(r.http.Close)
	ca := filepath.Join(r.dir, "ca.pem")
	b := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: r.http.Certificate().Raw})
	if err := os.WriteFile(ca, b, 0o600); err != nil {
		t.Fatal(err)
	}
	r.cfg = &config.OpAMP{Endpoint: r.http.URL,
		TokenFile: filepath.Join(r.dir, "token"), CAFile: ca, Transport: config.OpAMPAuto}
	r.writeToken(t, r.token)
	return r
}

func (r *rig) writeToken(t *testing.T, tok string) {
	t.Helper()
	if err := os.WriteFile(r.cfg.TokenFile, []byte(tok+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func (r *rig) run(t *testing.T, tm Timing) (stop func()) {
	t.Helper()
	c := New(Options{Config: r.cfg, StateDir: r.dir, Agent: r.agent, Timing: tm,
		Identity: func() Identity {
			return testID
		},
		Log: log.New(r.log, "", 0), Events: evlog.New(r.sink, nil)})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); c.Run(ctx) }()
	var once sync.Once
	stop = func() {
		once.Do(func() {
			cancel()
			select {
			case <-done:
			case <-time.After(10 * time.Second):
				t.Error("the client did not stop")
			}
			if strings.Contains(r.log.String(), "cma_") {
				t.Errorf("the log contains a token:\n%s", r.log)
			}
		})
	}
	t.Cleanup(stop)
	return stop
}

func (r *rig) uid(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(r.dir, uidFile))
	if err != nil {
		t.Fatal(err)
	}
	return strings.SplitN(string(b), "\n", 2)[0]
}

func eventually(t *testing.T, what string, f func() bool) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for !f() {
		if time.Now().After(deadline) {
			t.Fatalf("not within 15 s: %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// only returns the single agent the server knows, nil when there is none.
func (r *rig) only() *opamptest.Agent {
	u := r.srv.UIDs()
	if len(u) != 1 {
		return nil
	}
	a, _ := r.srv.Get(u[0])
	return &a
}

func TestContractReport(t *testing.T) {
	for _, tr := range []string{config.OpAMPAuto, config.OpAMPHTTP} {
		t.Run(tr, func(t *testing.T) {
			r := newRig(t)
			r.cfg.Transport = tr
			r.run(t, fast)
			eventually(t, "agent with health and config", func() bool {
				a := r.only()
				return a != nil && a.Health != nil && a.Effective != ""
			})
			a := r.only()
			uid := r.uid(t)
			if u, err := uuid.Parse(uid); err != nil || u.Version() != 7 || r.srv.UIDs()[0] != uid {
				t.Fatalf("uid %q (%v), server %v", uid, err, r.srv.UIDs())
			}
			want := map[string]string{
				"service.name": "coremetry-windows-agent", "service.version": "1.2.3", "service.instance.id": uid,
				"host.name": "app-host-01", "host.id": "guid-1", "os.description": "Test OS",
				"deployment.environment.name": "prep", "coremetry.agent.kind": "windows-agent", "coremetry.fleet": "web",
				"coremetry.package.coremetry-windows-agent.version": "1.2.3", "coremetry.package.otelcol.version": "0.167.0",
			}
			for k, v := range want {
				if a.Description[k] != v {
					t.Errorf("%s = %q, want %q", k, a.Description[k], v)
				}
			}
			if a.Description["os.type"] == "" || a.Description["host.arch"] == "" {
				t.Errorf("description %v", a.Description)
			}
			// S3: ReportsStatus 1, AcceptsRemoteConfig 2, ReportsEffectiveConfig 4,
			// ReportsHealth 0x800, ReportsRemoteConfig 0x1000, ReportsHeartbeat 0x2000.
			if a.Capabilities != 0x1|0x2|0x4|0x800|0x1000|0x2000 {
				t.Errorf("capabilities %#x", a.Capabilities)
			}
			if a.EffectiveCT != envCT || !a.Health.GetHealthy() || a.Health.GetComponentHealthMap()[control.ComponentCollector].GetStatus() != "running" {
				t.Errorf("effective %q health %v", a.EffectiveCT, a.Health)
			}
			if wantTr := map[string]string{config.OpAMPAuto: "ws", config.OpAMPHTTP: "http"}[tr]; a.Transport != wantTr {
				t.Errorf("transport %s, want %s", a.Transport, wantTr)
			}
			// Heartbeats keep coming, changes arrive without a reconnect.
			n := a.Messages
			r.agent.update(func(rep *control.Report) {
				rep.Effective, rep.Health.Healthy, rep.Health.LastError = []byte("receivers: {a: }\n"), false, "boom"
			})
			eventually(t, "change", func() bool {
				a := r.only()
				return a.Messages > n+3 && a.Health.GetLastError() == "boom" && strings.Contains(a.Effective, "a:")
			})
			hash := r.srv.Publish(map[string]string{"10-base-a.yaml": "agent: on\n"})
			eventually(t, "remote config and its status", func() bool {
				a := r.only()
				return hex.EncodeToString(a.Status.GetLastRemoteConfigHash()) == hash
			})
			if f := r.agent.offers[0]["10-base-a.yaml"]; r.agent.hashes[0] != hash || string(f.Body) != "agent: on\n" || f.ContentType != intent.ContentType {
				t.Errorf("offer %v %v", r.agent.offers, r.agent.hashes)
			}
		})
	}
}

func TestLostConnection(t *testing.T) {
	r := newRig(t)
	r.run(t, fast)
	eventually(t, "connected", func() bool { a := r.only(); return a != nil && a.Connected })
	r.srv.Drop()
	eventually(t, "gone", func() bool { return !r.only().Connected })
	eventually(t, "back", func() bool { return r.only().Connected })
	r.srv.Down(true)
	r.srv.Drop()
	time.Sleep(300 * time.Millisecond)
	r.srv.Down(false)
	eventually(t, "back after an outage", func() bool { return r.only().Connected })
	if len(r.srv.UIDs()) != 1 {
		t.Fatalf("uids %v", r.srv.UIDs())
	}
}

// Revocation: no hammering, no fallback to HTTP, one Event Log line; a new
// token in the file works without a restart.
func TestRevokedToken(t *testing.T) {
	r := newRig(t)
	r.run(t, fast)
	eventually(t, "connected", func() bool { a := r.only(); return a != nil && a.Connected })
	next := newToken()
	r.srv.SetToken(next)
	eventually(t, "refused", func() bool { n, _, _, _ := r.srv.Counts(); return n > 0 })
	_, _, before, _ := r.srv.Counts()
	time.Sleep(500 * time.Millisecond)
	refused, upgrades, after, _ := r.srv.Counts()
	if after-before > 25 { // RefusedMax 80 ms, half of it at least: ≤ 13 plus the ramp
		t.Errorf("%d attempts in 500 ms", after-before)
	}
	if upgrades != after {
		t.Errorf("fell back to HTTP on a refused token (%d of %d requests were upgrades)", upgrades, after)
	}
	if !strings.Contains(r.log.String(), "401") || strings.Count(r.log.String(), "\n") > 6 {
		t.Errorf("log after %d refusals:\n%s", refused, r.log)
	}
	r.writeToken(t, next)
	eventually(t, "connected with the new token", func() bool { return r.only().Connected })
	r.sink.mu.Lock()
	defer r.sink.mu.Unlock()
	if len(r.sink.warn) != 1 {
		t.Errorf("event log lines: %q", r.sink.warn)
	}
}

func TestDuplicateUID(t *testing.T) {
	r := newRig(t)
	old, err := loadUID(r.dir, testID)
	if err != nil {
		t.Fatal(err)
	}
	r.srv.Duplicate(old.String())
	stop := r.run(t, fast)
	// The ending session may still send under the new uid with the old
	// description; the one after it (uid stored) describes itself with it.
	eventually(t, "registered under the new uid", func() bool {
		a, uids := r.only(), r.srv.UIDs()
		return a != nil && a.Connected && a.Health != nil && a.Description["service.instance.id"] == uids[0]
	})
	uid := r.uid(t)
	if uid == old.String() || r.srv.UIDs()[0] != uid || r.only().Description["service.instance.id"] != uid {
		t.Fatalf("uid file %s, server %v, description %v", uid, r.srv.UIDs(), r.only().Description)
	}
	stop()
	r.run(t, fast)
	eventually(t, "same uid after a restart", func() bool { return r.only().Connected })
	if len(r.srv.UIDs()) != 1 {
		t.Fatalf("uids %v", r.srv.UIDs())
	}
}

func TestFallbackToHTTP(t *testing.T) {
	r := newRig(t)
	r.srv.CutWS(true)
	tm := fast
	tm.WSRetry = 400 * time.Millisecond
	r.run(t, tm)
	eventually(t, "polling", func() bool { a := r.only(); return a != nil && a.Transport == "http" && a.Health != nil })
	eventually(t, "a new WebSocket try from polling, back to polling", func() bool {
		_, up, _, _ := r.srv.Counts()
		return up > fallbackAfter && r.only().Transport == "http"
	})
	r.srv.CutWS(false)
	eventually(t, "WebSocket again", func() bool { return r.only().Transport == "ws" })
	if !strings.Contains(r.log.String(), "WebSocket does not get through") {
		t.Errorf("log:\n%s", r.log)
	}
}

// ws and http are fixed: no fallback.
func TestFixedTransport(t *testing.T) {
	r := newRig(t)
	r.cfg.Transport = config.OpAMPWS
	r.srv.CutWS(true)
	r.run(t, fast)
	eventually(t, "several attempts", func() bool { _, _, n, _ := r.srv.Counts(); return n > 8 })
	if _, up, n, _ := r.srv.Counts(); up < n-1 {
		t.Fatalf("%d of %d requests were upgrades", up, n)
	}
}

// HTML pages, error responses, redirects, a dead address: the client stays
// alive, slow and quiet, and recovers.
func TestNonsense(t *testing.T) {
	r := newRig(t)
	r.srv.Garbage(true)
	r.run(t, fast)
	time.Sleep(400 * time.Millisecond)
	r.srv.Garbage(false)
	r.srv.Reject("other environment")
	eventually(t, "refusal in the log", func() bool { return strings.Contains(r.log.String(), "no connection to Coremetry") })
	time.Sleep(200 * time.Millisecond)
	if len(r.srv.UIDs()) != 0 {
		t.Fatal("registered while rejected")
	}
	r.srv.Reject("")
	eventually(t, "recovered", func() bool { a := r.only(); return a != nil && a.Connected })
	if n := strings.Count(r.log.String(), "\n"); n > 12 {
		t.Errorf("%d log lines:\n%s", n, r.log)
	}
}

// A redirect must not carry the token to another address.
func TestRedirectNotFollowed(t *testing.T) {
	leaked := make(chan string, 10)
	other := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, q *http.Request) { leaked <- q.Header.Get("Authorization") }))
	defer other.Close()
	redir := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		http.Redirect(w, q, other.URL+"/v1/opamp", http.StatusTemporaryRedirect)
	}))
	defer redir.Close()
	for _, tr := range []string{config.OpAMPWS, config.OpAMPHTTP} {
		r := newRig(t)
		r.cfg.Endpoint, r.cfg.CAFile, r.cfg.Insecure, r.cfg.Transport = redir.URL, "", true, tr
		stop := r.run(t, fast)
		time.Sleep(200 * time.Millisecond)
		stop()
	}
	if len(leaked) > 0 {
		t.Fatal("followed the redirect")
	}
}

// Which way out: opamp.proxy, else the machine's environment; none and
// no_proxy go direct.
func TestProxyFor(t *testing.T) {
	t.Setenv("HTTPS_PROXY", "http://env.example.internal:3128")
	t.Setenv("NO_PROXY", ".direct.example.internal")
	const own = "http://own.example.internal:8080"
	for _, c := range []struct{ proxy, noProxy, host, want string }{
		{"", "", "coremetry.example.internal", "http://env.example.internal:3128"},
		{"", "", "coremetry.direct.example.internal", ""},
		{"", ".example.internal", "coremetry.example.internal", ""},
		{"none", "", "coremetry.example.internal", ""},
		{own, "", "coremetry.example.internal", own},
		{own, "", "coremetry.direct.example.internal", own}, // NO_PROXY belongs to HTTPS_PROXY
		{own, "", "127.0.0.1", own},
		{own, "coremetry.example.internal", "coremetry.example.internal", ""},
		{own, "other.example.internal", "coremetry.example.internal", own},
	} {
		u, err := proxyFor(&config.OpAMP{Proxy: c.proxy, NoProxy: c.noProxy}, "https://"+c.host+"/v1/opamp")
		got := ""
		if u != nil {
			got = u.String()
		}
		if err != nil || got != c.want {
			t.Errorf("%+v → %q %v", c, got, err)
		}
	}
}

func TestStopWhileUnreachable(t *testing.T) {
	r := newRig(t)
	r.http.Close()
	tm := fast
	tm.RetryMin, tm.RetryMax, tm.RefusedMax = time.Hour, time.Hour, time.Hour
	stop := r.run(t, tm)
	time.Sleep(200 * time.Millisecond)
	start := time.Now()
	stop()
	if d := time.Since(start); d > 2*time.Second {
		t.Fatalf("stop took %s", d)
	}
}

// S1: the process id and host.id travel as headers on both transports, and
// survive a reconnect; a new process has another id.
func TestIdentityHeaders(t *testing.T) {
	doc, err := os.ReadFile("../../../docs/agent/opamp-server-design.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range []string{headerProcess, headerHostID} {
		if !strings.Contains(string(doc), "`"+h+"`") {
			t.Errorf("%s is not in the contract", h)
		}
	}
	for _, tr := range []string{config.OpAMPWS, config.OpAMPHTTP} {
		r := newRig(t)
		r.cfg.Transport = tr
		stop := r.run(t, fast)
		eventually(t, "connected", func() bool { a := r.only(); return a != nil && a.Connected })
		first := r.only()
		if first.Process == "" || first.HostID != "guid-1" {
			t.Fatalf("%s: process %q host %q", tr, first.Process, first.HostID)
		}
		if tr == config.OpAMPWS {
			r.srv.Drop()
			eventually(t, "gone", func() bool { return !r.only().Connected })
			eventually(t, "back", func() bool { return r.only().Connected })
			if p := r.only().Process; p != first.Process {
				t.Fatalf("process id changed on reconnect: %q → %q", first.Process, p)
			}
		}
		stop()
		r.run(t, fast)
		eventually(t, "another process", func() bool { p := r.only().Process; return p != "" && p != first.Process })
	}
}

func TestHeaderValue(t *testing.T) {
	for in, want := range map[string]string{"4c4c4544-0042": "4c4c4544-0042", "a\nb": "", strings.Repeat("x", 129): "", "ı": ""} {
		if got := headerValue(in); got != want {
			t.Errorf("%q → %q", in, got)
		}
	}
}

// A short outage must not leave the agent on polling until WSRetry (here an
// hour): one early look at WebSocket after the server is back.
func TestWebSocketSoonAfterOutage(t *testing.T) {
	r := newRig(t)
	tm := fast
	tm.WSSoon = 150 * time.Millisecond
	r.run(t, tm)
	eventually(t, "connected", func() bool { a := r.only(); return a != nil && a.Connected && a.Transport == "ws" })
	r.srv.Down(true)
	r.srv.Drop()
	eventually(t, "gave up on WebSocket", func() bool { return strings.Contains(r.log.String(), "WebSocket does not get through") })
	r.srv.Down(false) // back as the first poll goes out
	eventually(t, "WebSocket again", func() bool { a := r.only(); return a.Connected && a.Transport == "ws" })
}

// Polling that fails for a moment and comes back brings the early look
// forward again, even when WSRetry had grown to its full length.
func TestWebSocketSoonAfterPollingRecovers(t *testing.T) {
	r := newRig(t)
	r.srv.CutWS(true)
	tm := fast
	tm.WSSoon, tm.WSRetry = 100*time.Millisecond, time.Hour
	r.run(t, tm)
	eventually(t, "polling after several looks", func() bool { _, up, _, _ := r.srv.Counts(); return up >= fallbackAfter+3 })
	time.Sleep(200 * time.Millisecond)
	r.srv.Down(true)
	time.Sleep(60 * time.Millisecond)
	r.srv.CutWS(false)
	r.srv.Down(false)
	eventually(t, "WebSocket again", func() bool { a := r.only(); return a.Transport == "ws" })
}

// Where WebSocket is really blocked the looks become rare: no flapping.
func TestBlockedWebSocketDoesNotFlap(t *testing.T) {
	r := newRig(t)
	r.srv.CutWS(true)
	tm := fast
	tm.WSSoon, tm.WSRetry = 50*time.Millisecond, time.Hour
	r.run(t, tm)
	eventually(t, "polling", func() bool { a := r.only(); return a != nil && a.Transport == "http" })
	time.Sleep(2 * time.Second)
	// 50, 100, 200, 400, 800 ms …: at most 6 looks in 2 s (some 25 without
	// doubling), and the one before.
	if n := strings.Count(r.log.String(), "WebSocket does not get through"); n < 3 || n > 7 {
		t.Fatalf("gave up on WebSocket %d times:\n%s", n, r.log)
	}
}
