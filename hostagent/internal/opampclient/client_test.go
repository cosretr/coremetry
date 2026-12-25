package opampclient

import (
	"bufio"
	"bytes"
	"context"
	"encoding/pem"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	"github.com/open-telemetry/opamp-go/protobufs"
	"github.com/open-telemetry/opamp-go/server"
	stypes "github.com/open-telemetry/opamp-go/server/types"

	"github.com/cilcenk/coremetry/hostagent/internal/config"
	"github.com/cilcenk/coremetry/hostagent/internal/supervisor"
)

const testToken = "cma_00000000000000000000000000000000000000000000000000000000000000aa"

type syncBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuf) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}
func (s *syncBuf) String() string { s.mu.Lock(); defer s.mu.Unlock(); return s.b.String() }

type received struct {
	ws  bool
	msg *protobufs.AgentToServer
}

// fakeServer — the real opamp-go server with the answers Coremetry gives.
type fakeServer struct {
	mu     sync.Mutex
	got    []received
	dials  int                                                                // WebSocket upgrades seen in front of the server
	answer func(ws bool, m *protobufs.AgentToServer) *protobufs.ServerToAgent // nil = empty answer
	gate   func() bool                                                        // false = refuse the upgrade
	http   func(http.ResponseWriter) bool                                     // answers a poll itself when true
	url    string
}

// blockWS replaces the WebSocket upgrade (a load balancer in the way).
func startServer(t *testing.T, blockWS http.HandlerFunc) *fakeServer {
	t.Helper()
	f := &fakeServer{}
	h, connCtx, err := server.New(nil).Attach(server.Settings{Callbacks: stypes.Callbacks{
		OnConnecting: func(r *http.Request) stypes.ConnectionResponse {
			if r.Header.Get("Authorization") != "Bearer "+testToken {
				return stypes.ConnectionResponse{HTTPStatusCode: http.StatusUnauthorized}
			}
			ws := r.Header.Get("Upgrade") != ""
			return stypes.ConnectionResponse{Accept: true, ConnectionCallbacks: stypes.ConnectionCallbacks{
				OnMessage: func(_ context.Context, _ stypes.Connection, m *protobufs.AgentToServer) *protobufs.ServerToAgent {
					f.mu.Lock()
					defer f.mu.Unlock()
					f.got = append(f.got, received{ws, m})
					if f.answer != nil {
						return f.answer(ws, m)
					}
					return &protobufs.ServerToAgent{InstanceUid: m.InstanceUid}
				},
			}}
		},
	}})
	if err != nil {
		t.Fatal(err)
	}
	hs := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != config.OpAMPPath {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("Upgrade") != "" {
			f.mu.Lock()
			f.dials++
			gate := f.gate
			f.mu.Unlock()
			if gate != nil && !gate() {
				http.Error(w, "no upgrade", http.StatusBadGateway)
				return
			}
			if blockWS != nil {
				blockWS(w, r)
				return
			}
		}
		f.mu.Lock()
		own := f.http
		f.mu.Unlock()
		if own != nil && r.Header.Get("Upgrade") == "" && own(w) {
			return
		}
		h(w, r)
	}))
	hs.Config.ConnContext = connCtx
	hs.Start()
	t.Cleanup(func() { hs.CloseClientConnections(); hs.Close() })
	f.url = hs.URL
	return f
}

func (f *fakeServer) find(match func(received) bool) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, r := range f.got {
		if match(r) {
			return true
		}
	}
	return false
}

func waitFor(t *testing.T, what string, log *syncBuf, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timeout: %s\nlog:\n%s", what, log.String())
		}
		time.Sleep(5 * time.Millisecond)
	}
}

type fixture struct {
	a       *Agent
	log     *syncBuf
	dir     string
	cfgFile string
	mu      sync.Mutex
	st      supervisor.State
	stop    func()
}

func (x *fixture) set(st supervisor.State) { x.mu.Lock(); x.st = st; x.mu.Unlock() }

func fastTiming() Timing {
	return Timing{Heartbeat: 40 * time.Millisecond, Tick: 10 * time.Millisecond, WSGrace: 150 * time.Millisecond,
		Silence: 600 * time.Millisecond, WSRetry: time.Hour, DialGap: 20 * time.Millisecond, FirstWait: 50 * time.Millisecond}
}

func testHost() Host {
	return Host{Name: "app-host-01", Machine: "APP-HOST-01", ID: "00000000-1111-2222-3333-444444444444", OSType: "windows",
		OSDescription: "Windows Server 2022 Standard 21H2 (build 20348.2340)", Arch: "amd64"}
}

func start(t *testing.T, url string, tm Timing, edit func(*config.OpAMP)) *fixture {
	t.Helper()
	dir := t.TempDir()
	tok := filepath.Join(dir, "opamp-token")
	if err := os.WriteFile(tok, []byte("\ufeff"+testToken+"\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	c := &config.OpAMP{Endpoint: url, Transport: config.OpAMPAuto, TokenFile: tok, Fleet: "web", Insecure: true}
	if edit != nil {
		edit(c)
	}
	x := &fixture{log: &syncBuf{}, dir: dir, cfgFile: filepath.Join(dir, "collector.yaml")}
	x.set(supervisor.State{Running: true, Starts: 1, StartedAt: time.Now()})
	if err := os.WriteFile(x.cfgFile, []byte("receivers: {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	a, err := New(Options{Config: c, Environment: "prep", Version: "v1.2.3", Host: testHost(), StateDir: filepath.Join(dir, "state"),
		ConfigFile: x.cfgFile, State: func() supervisor.State { x.mu.Lock(); defer x.mu.Unlock(); return x.st },
		Log: log.New(x.log, "", 0), Timing: tm})
	if err != nil {
		t.Fatal(err)
	}
	x.a = a
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); a.Run(ctx) }()
	var once sync.Once
	x.stop = func() {
		once.Do(func() {
			cancel()
			select {
			case <-done:
			case <-time.After(10 * time.Second):
				t.Error("Run did not return after cancel")
			}
		})
	}
	t.Cleanup(x.stop)
	return x
}

func attr(kvs []*protobufs.KeyValue, k string) string {
	for _, x := range kvs {
		if x.Key == k {
			return x.Value.GetStringValue()
		}
	}
	return ""
}

func TestReportsOverWebSocket(t *testing.T) {
	f := startServer(t, nil)
	x := start(t, f.url, fastTiming(), nil)
	waitFor(t, "description, health and config over WebSocket", x.log, func() bool {
		return f.find(func(r received) bool {
			d := r.msg.GetAgentDescription()
			return r.ws && attr(d.GetNonIdentifyingAttributes(), "host.name") == "app-host-01" &&
				attr(d.GetIdentifyingAttributes(), "service.instance.id") == x.a.uid.String()
		}) && f.find(func(r received) bool { return r.msg.GetHealth().GetHealthy() }) &&
			f.find(func(r received) bool {
				return string(r.msg.GetEffectiveConfig().GetConfigMap().GetConfigMap()["collector.yaml"].GetBody()) == "receivers: {}\n"
			})
	})

	// The Collector dies and is restarted: unhealthy with the reason.
	x.set(supervisor.State{Running: true, Starts: 2, StartedAt: time.Now(), LastError: "exit status 3"})
	waitFor(t, "unhealthy report", x.log, func() bool {
		return f.find(func(r received) bool {
			c := r.msg.GetHealth().GetComponentHealthMap()["otelcol"]
			return c != nil && !c.Healthy && c.LastError == "exit status 3" && !r.msg.GetHealth().GetHealthy()
		})
	})

	// A new rendered config and the Collector version reach the server.
	if err := os.WriteFile(x.cfgFile, []byte("receivers: {otlp: {}}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	x.a.SetCollectorVersion("0.167.0")
	waitFor(t, "changed config and collector version", x.log, func() bool {
		return f.find(func(r received) bool {
			return strings.Contains(string(r.msg.GetEffectiveConfig().GetConfigMap().GetConfigMap()["collector.yaml"].GetBody()), "otlp")
		}) && f.find(func(r received) bool {
			return attr(r.msg.GetAgentDescription().GetNonIdentifyingAttributes(), "coremetry.package.otelcol.version") == "0.167.0"
		})
	})

	// Stopping says goodbye.
	x.stop()
	waitFor(t, "disconnect message", x.log, func() bool {
		return f.find(func(r received) bool { return r.msg.GetAgentDisconnect() != nil })
	})
	if f.find(func(r received) bool { return !r.ws }) {
		t.Error("HTTP polling used although WebSocket works")
	}
	if strings.Contains(x.log.String(), testToken) {
		t.Error("the token is in the log")
	}
}

// The path to Coremetry lets HTTPS through but not WebSocket: the agent is
// listed anyway, without any setting.
func TestFallsBackToHTTPWhenWebSocketIsBlocked(t *testing.T) {
	up := websocket.Upgrader{}
	for name, block := range map[string]http.HandlerFunc{
		"refused": func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "no upgrade", http.StatusBadRequest) },
		"accepted then closed": func(w http.ResponseWriter, r *http.Request) {
			if c, err := up.Upgrade(w, r, nil); err == nil {
				_ = c.Close()
			}
		},
		"accepted but swallowed": func(w http.ResponseWriter, r *http.Request) {
			c, err := up.Upgrade(w, r, nil)
			if err != nil {
				return
			}
			defer c.Close()
			for {
				if _, _, err := c.ReadMessage(); err != nil {
					return
				}
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := startServer(t, block)
			x := start(t, f.url, fastTiming(), nil)
			waitFor(t, "description over HTTP polling", x.log, func() bool {
				return f.find(func(r received) bool {
					return !r.ws && attr(r.msg.GetAgentDescription().GetNonIdentifyingAttributes(), "host.name") == "app-host-01" &&
						r.msg.GetHealth().GetHealthy()
				})
			})
			waitFor(t, "log lines", x.log, func() bool {
				s := x.log.String()
				return strings.Contains(s, "no answer from the server over WebSocket") && strings.Contains(s, "connected over HTTP polling")
			})
			f.mu.Lock()
			dials := f.dials
			f.mu.Unlock()
			if dials > 12 { // 150 ms grace at ≥ 20 ms apart
				t.Errorf("%d WebSocket dials before giving up: redial loop", dials)
			}
		})
	}
}

// WebSocket starts to pass later: the agent goes back to it.
func TestRetriesWebSocket(t *testing.T) {
	var mu sync.Mutex
	open := false
	f := startServer(t, nil)
	f.gate = func() bool { mu.Lock(); defer mu.Unlock(); return open }
	tm := fastTiming()
	tm.WSRetry = 200 * time.Millisecond
	x := start(t, f.url, tm, nil)
	waitFor(t, "HTTP polling", x.log, func() bool { return f.find(func(r received) bool { return !r.ws }) })
	mu.Lock()
	open = true
	mu.Unlock()
	waitFor(t, "back on WebSocket", x.log, func() bool { return f.find(func(r received) bool { return r.ws }) })
}

func TestNext(t *testing.T) {
	ws, web, auto := config.OpAMPWS, config.OpAMPHTTP, config.OpAMPAuto
	for _, c := range []struct {
		mode, cur string
		o         outcome
		want      string
	}{
		{auto, ws, ended, ws}, {auto, ws, silent, web}, {auto, web, silent, ws}, {auto, web, retryWS, ws},
		{auto, ws, failed, ws}, {auto, web, failed, web},
		{auto, ws, clash, ws}, {ws, ws, clash, ws},
		{ws, ws, silent, ws}, {web, ws, ended, web}, {web, web, silent, web},
	} {
		if got := next(c.mode, c.cur, c.o); got != c.want {
			t.Errorf("next(%s, %s, %d) = %s, want %s", c.mode, c.cur, c.o, got, c.want)
		}
	}
}

func TestStatusOf(t *testing.T) {
	now := time.Unix(1_000_000, 0)
	ago := func(d time.Duration) time.Time { return now.Add(-d) }
	for _, c := range []struct {
		name    string
		st      supervisor.State
		healthy bool
		text    string
		err     string
	}{
		{"before the first start", supervisor.State{}, false, "starting", ""},
		{"first run", supervisor.State{Running: true, Starts: 1, StartedAt: ago(0)}, true, "running", ""},
		{"first run after a refusal", supervisor.State{Running: true, Starts: 1, StartedAt: ago(0), LastError: "sha256 mismatch"}, false, "restarted", "sha256 mismatch"},
		{"just restarted", supervisor.State{Running: true, Starts: 2, StartedAt: ago(time.Second), LastError: "exit status 3"}, false, "restarted", "exit status 3"},
		{"settled", supervisor.State{Running: true, Starts: 2, StartedAt: ago(settle), LastError: "exit status 3"}, true, "running", ""},
		{"down", supervisor.State{Starts: 2, LastError: "exit status 3"}, false, "restarting", "exit status 3"},
		{"refused", supervisor.State{Refused: true, LastError: "sha256 mismatch"}, false, "start refused", "sha256 mismatch"},
		{"long error", supervisor.State{LastError: strings.Repeat("x", 2000)}, false, "restarting", strings.Repeat("x", maxErrLen)},
		{"long error, character on the cut", supervisor.State{LastError: "x" + strings.Repeat("ş", 400)}, false, "restarting", "x" + strings.Repeat("ş", 249)},
	} {
		got := statusOf(c.st, now)
		if got.healthy != c.healthy || got.text != c.text || got.lastError != c.err {
			t.Errorf("%s: %+v", c.name, got)
		}
	}
}

func TestInstanceUIDPersists(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state")
	h := testHost()
	a, err := loadUID(dir, h)
	if err != nil || a.Version() != 7 {
		t.Fatalf("first: %v %v", a, err)
	}
	if b, err := loadUID(dir, h); err != nil || b != a {
		t.Fatalf("second: %v %v, want %v", b, err, a)
	}
	if err := os.WriteFile(filepath.Join(dir, uidFile), []byte("junk"), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := loadUID(dir, h)
	if err != nil || c == a || c == uuid.Nil {
		t.Fatalf("after damage: %v %v", c, err)
	}
	if d, _ := loadUID(dir, h); d != c {
		t.Fatal("replacement not stored")
	}

	// Values the probe could not read this time, or different case, are the
	// same machine. A clone (other name or MachineGuid) is not.
	for _, same := range []Host{{}, {ID: h.ID}, {ID: strings.ToUpper(h.ID), Machine: strings.ToUpper(h.Machine)}} {
		if u, _ := loadUID(dir, same); u != c {
			t.Errorf("%+v changed the uid", same)
		}
	}
	clone := h
	clone.Machine = "app-host-02"
	n, err := loadUID(dir, clone)
	if err != nil || n == c {
		t.Fatalf("a clone kept the uid (%v)", err)
	}
	if again, _ := loadUID(dir, clone); again != n {
		t.Fatal("the clone's uid is not stable")
	}
}

// A cloned image: the server hands out a new UID; it is used and stored.
// The same UID on another live connection (a clone starts): the new UID is
// taken on the first connection, with the whole state.
func TestServerAssignsNewUID(t *testing.T) {
	f := startServer(t, nil)
	fresh := uuid.Must(uuid.NewV7())
	f.answer = func(_ bool, m *protobufs.AgentToServer) *protobufs.ServerToAgent {
		r := &protobufs.ServerToAgent{InstanceUid: m.InstanceUid}
		if !bytes.Equal(m.InstanceUid, fresh[:]) {
			r.AgentIdentification = &protobufs.AgentIdentification{NewInstanceUid: fresh[:]}
		}
		return r
	}
	x := start(t, f.url, fastTiming(), nil)
	t.Cleanup(func() {
		if strings.Contains(x.log.String(), "earlier connection of this host") {
			t.Error("a clone refused the new uid")
		}
	})
	waitFor(t, "description with the new uid", x.log, func() bool {
		return f.find(func(r received) bool {
			return bytes.Equal(r.msg.InstanceUid, fresh[:]) &&
				attr(r.msg.GetAgentDescription().GetIdentifyingAttributes(), "service.instance.id") == fresh.String()
		}) && f.find(func(r received) bool {
			return bytes.Equal(r.msg.InstanceUid, fresh[:]) && r.msg.GetHealth().GetHealthy()
		}) &&
			f.find(func(r received) bool {
				return bytes.Equal(r.msg.InstanceUid, fresh[:]) && len(r.msg.GetEffectiveConfig().GetConfigMap().GetConfigMap()) == 1
			})
	})
	if u, err := loadUID(filepath.Join(x.dir, "state"), testHost()); err != nil || u != fresh {
		t.Fatalf("stored uid %v (%v), want %v", u, err, fresh)
	}
}

// Wrong or missing token: no connection, a readable line, no token in the log.
func TestTokenProblems(t *testing.T) {
	f := startServer(t, nil)
	for name, body := range map[string]string{
		"empty": "", "wrong kind": "cmk_secretvalue", "two lines": testToken + "\nsecretvalue", "utf-16": "\xff\xfec\x00m\x00a\x00_\x00",
	} {
		t.Run(name, func(t *testing.T) {
			x := start(t, f.url, fastTiming(), func(c *config.OpAMP) {
				if err := os.WriteFile(c.TokenFile, []byte(body), 0o600); err != nil {
					t.Fatal(err)
				}
			})
			waitFor(t, "token message", x.log, func() bool { return strings.Contains(x.log.String(), "not connected: token file") })
			if s := x.log.String(); strings.Contains(s, "secretvalue") || strings.Contains(s, testToken) {
				t.Errorf("token leaked: %s", s)
			}
		})
	}
	if f.find(func(received) bool { return true }) {
		t.Error("a message got through")
	}
}

func TestTokenFromEnvironmentIsNotInherited(t *testing.T) {
	t.Setenv("CMA_TEST_TOKEN", testToken)
	f := startServer(t, nil)
	x := start(t, f.url, fastTiming(), func(c *config.OpAMP) { c.TokenFile, c.TokenEnv = "", "CMA_TEST_TOKEN" })
	if _, ok := os.LookupEnv("CMA_TEST_TOKEN"); ok {
		t.Error("the Collector would inherit the token")
	}
	waitFor(t, "any message", x.log, func() bool { return f.find(func(received) bool { return true }) })
}

// Neither transport follows a redirect: the token stays with the configured address.
func TestRedirectIsNotFollowed(t *testing.T) {
	var mu sync.Mutex
	hits := 0
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { mu.Lock(); hits++; mu.Unlock() }))
	defer other.Close()
	front := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL+r.URL.Path, http.StatusTemporaryRedirect)
	}))
	defer front.Close()
	pinned := start(t, front.URL, fastTiming(), func(c *config.OpAMP) { c.Transport = config.OpAMPWS })
	waitFor(t, "a reason over WebSocket", pinned.log, func() bool { return strings.Contains(pinned.log.String(), "answered with a redirect") })
	x := start(t, front.URL, fastTiming(), nil)
	waitFor(t, "HTTP attempt", x.log, func() bool { return strings.Contains(x.log.String(), "over HTTP polling: ") })
	mu.Lock()
	defer mu.Unlock()
	if hits != 0 {
		t.Errorf("redirect followed %d times", hits)
	}
}

func TestCheck(t *testing.T) {
	dir := t.TempDir()
	tok := filepath.Join(dir, "tok")
	c := &config.OpAMP{TokenFile: tok}
	if err := Check(c); err == nil {
		t.Error("missing token file accepted")
	}
	if err := os.WriteFile(tok, []byte(testToken), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Check(c); err != nil {
		t.Error(err)
	}
	c.CAFile = tok // not a certificate
	if err := Check(c); err == nil || !strings.Contains(err.Error(), "no PEM certificate") || strings.Contains(err.Error(), testToken) {
		t.Errorf("ca: %v", err)
	}
	t.Setenv("CMA_TEST_TOKEN", testToken)
	if err := Check(&config.OpAMP{TokenEnv: "CMA_TEST_TOKEN"}); err != nil {
		t.Error(err)
	}
}

// One 502 from the load balancer must not lose a report for good.
func TestReportSurvivesFailedPoll(t *testing.T) {
	f := startServer(t, nil)
	var mu sync.Mutex
	down := false
	f.mu.Lock()
	f.http = func(w http.ResponseWriter) bool {
		mu.Lock()
		defer mu.Unlock()
		if down {
			http.Error(w, "bad gateway", http.StatusBadGateway)
		}
		return down
	}
	f.mu.Unlock()
	x := start(t, f.url, fastTiming(), func(c *config.OpAMP) { c.Transport = config.OpAMPHTTP })
	waitFor(t, "first report", x.log, func() bool { return f.find(func(r received) bool { return r.msg.GetHealth().GetHealthy() }) })
	mu.Lock()
	down = true
	mu.Unlock()
	x.set(supervisor.State{Refused: true, Starts: 1, LastError: "sha256 mismatch"})
	time.Sleep(100 * time.Millisecond)
	mu.Lock()
	down = false
	mu.Unlock()
	waitFor(t, "the refused start", x.log, func() bool {
		return f.find(func(r received) bool { return strings.Contains(r.msg.GetHealth().GetLastError(), "sha256 mismatch") })
	})
}

// A proxy in the way: its CONNECT is used, and an odd answer (no reason
// phrase) is an error in the log, not a crash.
func TestProxy(t *testing.T) {
	proxy := func(t *testing.T, handle func(c net.Conn, target string)) string {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = ln.Close() })
		go func() {
			for {
				c, err := ln.Accept()
				if err != nil {
					return
				}
				go func() {
					defer c.Close()
					req, err := http.ReadRequest(bufio.NewReader(c))
					if err != nil {
						return
					}
					handle(c, req.Host)
				}()
			}
		}()
		return "http://" + ln.Addr().String()
	}
	t.Run("passes", func(t *testing.T) {
		f := startServer(t, nil)
		p := proxy(t, func(c net.Conn, target string) {
			up, err := net.Dial("tcp", target)
			if err != nil {
				return
			}
			defer up.Close()
			_, _ = io.WriteString(c, "HTTP/1.1 200 OK\r\n\r\n")
			go func() { _, _ = io.Copy(up, c); _ = up.Close() }()
			_, _ = io.Copy(c, up)
		})
		x := start(t, f.url, fastTiming(), func(c *config.OpAMP) { c.Proxy, c.Transport = p, config.OpAMPWS })
		waitFor(t, "WebSocket through the proxy", x.log, func() bool { return f.find(func(r received) bool { return r.ws }) })
	})
	t.Run("no reason phrase", func(t *testing.T) {
		p := proxy(t, func(c net.Conn, _ string) { _, _ = io.WriteString(c, "HTTP/1.1 403\r\nContent-Length: 0\r\n\r\n") })
		x := start(t, "http://127.0.0.1:1", fastTiming(), func(c *config.OpAMP) { c.Proxy, c.Transport = p, config.OpAMPWS })
		waitFor(t, "proxy refusal", x.log, func() bool { return strings.Contains(x.log.String(), "answered 403") })
	})
	t.Run("silent", func(t *testing.T) { // stopping does not wait for it
		reached := make(chan struct{}, 100)
		p := proxy(t, func(net.Conn, string) { reached <- struct{}{}; time.Sleep(20 * time.Second) })
		tm := fastTiming()
		tm.Silence = time.Minute
		x := start(t, "http://127.0.0.1:1", tm, func(c *config.OpAMP) { c.Proxy, c.Transport = p, config.OpAMPWS })
		<-reached
		t0 := time.Now()
		x.stop()
		if d := time.Since(t0); d > 2*time.Second {
			t.Errorf("stop took %s", d)
		}
	})
}

func TestOneLine(t *testing.T) {
	if got := oneLine("closed: x\n2026/12/25 00:00:00 forged\r\tline"); strings.ContainsAny(got, "\n\r\t") {
		t.Errorf("%q", got)
	}
}

// Our own half-open connection: the server refuses the UID once and gives it
// back later. The host keeps its identity.
func TestOwnHalfOpenConnectionKeepsUID(t *testing.T) {
	f := startServer(t, nil)
	other := uuid.Must(uuid.NewV7())
	seen, foreign, back := 0, 0, false
	f.answer = func(_ bool, m *protobufs.AgentToServer) *protobufs.ServerToAgent {
		r := &protobufs.ServerToAgent{InstanceUid: m.InstanceUid}
		if bytes.Equal(m.InstanceUid, other[:]) && m.AgentDescription != nil {
			foreign++
		}
		if seen++; seen > 3 && m.AgentDescription != nil && !bytes.Equal(m.InstanceUid, other[:]) {
			back = true
		}
		if seen == 3 { // connected before, then "in use"
			r.AgentIdentification = &protobufs.AgentIdentification{NewInstanceUid: other[:]}
		}
		return r
	}
	x := start(t, f.url, fastTiming(), nil)
	x.a.mu.Lock()
	own := x.a.uid
	x.a.mu.Unlock()
	waitFor(t, "the clash", x.log, func() bool { return strings.Contains(x.log.String(), "earlier connection of this host") })
	waitFor(t, "back with its own uid", x.log, func() bool { f.mu.Lock(); defer f.mu.Unlock(); return back })
	if u, err := loadUID(filepath.Join(x.dir, "state"), testHost()); err != nil || u != own {
		t.Errorf("stored uid %v (%v), want %v", u, err, own)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if foreign > 0 {
		t.Errorf("described itself %d times under the uid it did not take", foreign)
	}
}

// WebSocket worked, then stops passing for good: after one failed look the
// agent stays on polling for WSRetry instead of going silent every few minutes.
func TestLostWebSocketIsNotProbedOften(t *testing.T) {
	var mu sync.Mutex
	open := true
	f := startServer(t, nil)
	f.gate = func() bool { mu.Lock(); defer mu.Unlock(); return open }
	tm := fastTiming()
	x := start(t, f.url, tm, nil)
	waitFor(t, "WebSocket", x.log, func() bool { return f.find(func(r received) bool { return r.ws }) })
	mu.Lock()
	open = false
	mu.Unlock()
	// A probe that gets no answer ends after WSGrace, not after Silence, and
	// forgets that WebSocket worked.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	x.stop()
	t0 := time.Now()
	if o := x.a.session(ctx, config.OpAMPWS, true); o != silent {
		t.Fatalf("outcome %d", o)
	}
	if d := time.Since(t0); d >= tm.Silence {
		t.Errorf("the probe took %s; no polls run meanwhile", d)
	}
	x.a.mu.Lock()
	defer x.a.mu.Unlock()
	if x.a.wsWorked {
		t.Error("the next look would come after 10 heartbeats again")
	}
}

// Polls refused with different statuses each get their line.
func TestRefusedPollsAreNamed(t *testing.T) {
	f := startServer(t, nil)
	var mu sync.Mutex
	n := 0
	f.mu.Lock()
	f.http = func(w http.ResponseWriter) bool {
		mu.Lock()
		defer mu.Unlock()
		if n++; n <= 3 {
			http.Error(w, "x", http.StatusBadGateway)
		} else {
			http.Error(w, "x", http.StatusUnauthorized)
		}
		return true
	}
	f.mu.Unlock()
	x := start(t, f.url, fastTiming(), func(c *config.OpAMP) { c.Transport = config.OpAMPHTTP })
	waitFor(t, "both statuses", x.log, func() bool {
		return strings.Contains(x.log.String(), "502") && strings.Contains(x.log.String(), "401")
	})
	x.stop()
	if s := x.log.String(); strings.Count(s, "401") > 1 || strings.Contains(s, "canceled") {
		t.Errorf("log:\n%s", s)
	}
}

func TestRefusedUpgradesAreNamed(t *testing.T) {
	var mu sync.Mutex
	n := 0
	f := startServer(t, func(w http.ResponseWriter, _ *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if n++; n <= 2 {
			http.Error(w, "x", http.StatusBadGateway)
		} else {
			http.Error(w, "x", http.StatusUnauthorized)
		}
	})
	tm := fastTiming()
	tm.Silence = 100 * time.Millisecond // a new session instead of the library's backoff
	x := start(t, f.url, tm, func(c *config.OpAMP) { c.Transport = config.OpAMPWS })
	waitFor(t, "both statuses", x.log, func() bool {
		return strings.Contains(x.log.String(), "502") && strings.Contains(x.log.String(), "401")
	})
}

// An https:// proxy that also speaks HTTP/2 works over both transports.
func TestTLSProxyWithHTTP2(t *testing.T) {
	f := startServer(t, nil)
	target, _ := url.Parse(f.url)
	front := httptest.NewTLSServer(httputil.NewSingleHostReverseProxy(target))
	t.Cleanup(front.Close)
	proxy := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodConnect || r.ProtoMajor != 1 {
			http.Error(w, "CONNECT only", http.StatusBadRequest)
			return
		}
		up, err := net.Dial("tcp", r.Host)
		if err != nil {
			http.Error(w, "x", http.StatusBadGateway)
			return
		}
		defer up.Close()
		c, _, err := http.NewResponseController(w).Hijack()
		if err != nil {
			return
		}
		defer c.Close()
		_, _ = io.WriteString(c, "HTTP/1.1 200 OK\r\n\r\n")
		go func() { _, _ = io.Copy(up, c); _ = up.Close() }()
		_, _ = io.Copy(c, up)
	}))
	proxy.EnableHTTP2 = true
	proxy.StartTLS()
	t.Cleanup(func() { proxy.CloseClientConnections(); proxy.Close() })
	ca := filepath.Join(t.TempDir(), "ca.pem")
	if err := os.WriteFile(ca, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: front.Certificate().Raw}), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, tr := range []string{config.OpAMPWS, config.OpAMPHTTP} {
		t.Run(tr, func(t *testing.T) {
			x := start(t, front.URL, fastTiming(), func(c *config.OpAMP) {
				c.Insecure, c.CAFile, c.Proxy, c.Transport = false, ca, proxy.URL, tr
			})
			waitFor(t, "a report", x.log, func() bool {
				return f.find(func(r received) bool { return r.ws == (tr == config.OpAMPWS) })
			})
		})
	}
}
