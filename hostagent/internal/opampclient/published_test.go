package opampclient

// What the first published client (v0.10.2698) did stays true: hosts that run
// it are upgraded without a change to their agent.yaml. Its tests, against the
// same opamp-go server a real Coremetry uses; behaviour of the managed agent
// is in client_test.go.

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
	"github.com/cilcenk/coremetry/hostagent/internal/control"
	"github.com/cilcenk/coremetry/hostagent/internal/intent"
)

const testToken = "cma_00000000000000000000000000000000000000000000000000000000000000aa"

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
	c     *Client
	agent *fakeAgent
	log   *syncBuf
	dir   string
	mu    sync.Mutex
	id    Identity
	stop  func()
}

func (x *fixture) identity() Identity { x.mu.Lock(); defer x.mu.Unlock(); return x.id }

func (x *fixture) collector(c control.Component) {
	x.agent.update(func(r *control.Report) {
		r.Health = control.Health{Component: c, Components: map[string]control.Component{control.ComponentCollector: c}}
	})
}

func fastTiming() Timing {
	return Timing{Heartbeat: 40 * time.Millisecond, RetryMin: 10 * time.Millisecond, RetryMax: 40 * time.Millisecond,
		RefusedMax: 80 * time.Millisecond, Stable: 300 * time.Millisecond, Grace: 150 * time.Millisecond,
		WSSoon: time.Hour, WSRetry: time.Hour, ClashWait: 60 * time.Millisecond}
}

func testHost() Identity {
	return Identity{Version: "v1.2.3", Environment: "prep", Fleet: "web", HostName: "app-host-01", Machine: "APP-HOST-01",
		HostID: "00000000-1111-2222-3333-444444444444", OSType: "windows",
		OSDescription: "Windows Server 2022 Standard 21H2 (build 20348.2340)", Arch: "amd64"}
}

func start(t *testing.T, url string, tm Timing, edit func(*config.OpAMP), prep ...func(*fakeAgent)) *fixture {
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
	x := &fixture{log: &syncBuf{}, dir: dir, agent: newFakeAgent(), id: testHost()}
	for _, f := range prep {
		f(x.agent)
	}
	x.c = New(Options{Config: c, StateDir: filepath.Join(dir, "state"), Agent: x.agent, Identity: x.identity,
		Log: log.New(x.log, "", 0), Timing: tm})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); x.c.Run(ctx) }()
	var once sync.Once
	x.stop = func() {
		once.Do(func() {
			cancel()
			select {
			case <-done:
			case <-time.After(10 * time.Second):
				t.Error("Run did not return after cancel")
			}
			if strings.Contains(x.log.String(), testToken) {
				t.Error("the token is in the log")
			}
		})
	}
	t.Cleanup(x.stop)
	return x
}

func (x *fixture) stored(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(x.dir, "state", "opamp-instance-uid"))
	if err != nil {
		t.Fatal(err)
	}
	return strings.SplitN(string(b), "\n", 2)[0]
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
				attr(d.GetIdentifyingAttributes(), "service.instance.id") != ""
		}) && f.find(func(r received) bool { return r.msg.GetHealth().GetHealthy() }) &&
			f.find(func(r received) bool {
				return string(r.msg.GetEffectiveConfig().GetConfigMap().GetConfigMap()["collector.yaml"].GetBody()) == "receivers: {}\n"
			})
	})

	// The Collector dies and is restarted: unhealthy with the reason.
	x.collector(control.Component{Status: "restarting", LastError: "exit status 3"})
	waitFor(t, "unhealthy report", x.log, func() bool {
		return f.find(func(r received) bool {
			c := r.msg.GetHealth().GetComponentHealthMap()["otelcol"]
			return c != nil && !c.Healthy && c.LastError == "exit status 3" && !r.msg.GetHealth().GetHealthy()
		})
	})

	// A new rendered config and the Collector version reach the server.
	x.mu.Lock()
	x.id.CollectorVersion = "0.167.0"
	x.mu.Unlock()
	x.agent.update(func(r *control.Report) { r.Effective = []byte("receivers: {otlp: {}}\n") })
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
		"refused":        func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "no upgrade", http.StatusBadRequest) },
		"never answered": func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() },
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
				return strings.Contains(s, "WebSocket does not get through") && strings.Contains(s, "over HTTP polling") &&
					(name != "accepted but swallowed" && name != "never answered" || strings.Contains(s, "no answer from the server"))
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
	tm.WSSoon = 200 * time.Millisecond
	x := start(t, f.url, tm, nil)
	waitFor(t, "HTTP polling", x.log, func() bool { return f.find(func(r received) bool { return !r.ws }) })
	mu.Lock()
	open = true
	mu.Unlock()
	waitFor(t, "back on WebSocket", x.log, func() bool { return f.find(func(r received) bool { return r.ws }) })
}

func TestInstanceUIDPersists(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state")
	h := testHost()
	// The published file: three lines, read as 2698 wrote it.
	const published = "01990000-0000-7000-8000-000000000001\n00000000-1111-2222-3333-444444444444\nAPP-HOST-01\n"
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "opamp-instance-uid")
	if err := os.WriteFile(file, []byte(published), 0o600); err != nil {
		t.Fatal(err)
	}
	if u, err := loadUID(dir, h); err != nil || u.String() != "01990000-0000-7000-8000-000000000001" {
		t.Fatalf("published file: %v %v", u, err)
	}
	if err := saveUID(dir, uuid.MustParse("01990000-0000-7000-8000-000000000001"), h); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(file); string(b) != published {
		t.Fatalf("format changed: %q", b)
	}
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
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
	for _, same := range []Identity{{}, {HostID: h.HostID}, {HostID: strings.ToUpper(h.HostID), Machine: strings.ToUpper(h.Machine)}} {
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
			waitFor(t, "token message", x.log, func() bool {
				return strings.Contains(x.log.String(), "no connection to Coremetry since") && strings.Contains(x.log.String(), "token file ")
			})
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
	waitFor(t, "HTTP attempt", x.log, func() bool { return strings.Contains(x.log.String(), "polling over HTTP") })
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
	x.collector(control.Component{Status: "not started", LastError: "sha256 mismatch"})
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
func TestProxyConnect(t *testing.T) {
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
		tm.Grace = time.Minute
		x := start(t, "http://127.0.0.1:1", tm, func(c *config.OpAMP) { c.Proxy, c.Transport = p, config.OpAMPWS })
		<-reached
		t0 := time.Now()
		x.stop()
		if d := time.Since(t0); d > 2*time.Second {
			t.Errorf("stop took %s", d)
		}
	})
}

func TestClean(t *testing.T) {
	if got := clean("closed: x\n2026/12/25 00:00:00 forged\r\tline"); strings.ContainsAny(got, "\n\r\t") {
		t.Errorf("%q", got)
	}
}

// Our own half-open connection: the server refuses the UID once and gives it
// back later. The host keeps its identity.
func TestOwnHalfOpenConnectionKeepsUID(t *testing.T) {
	f := startServer(t, nil)
	other := uuid.Must(uuid.NewV7())
	seen, foreign, back, own := 0, 0, false, ""
	f.answer = func(_ bool, m *protobufs.AgentToServer) *protobufs.ServerToAgent {
		r := &protobufs.ServerToAgent{InstanceUid: m.InstanceUid}
		if bytes.Equal(m.InstanceUid, other[:]) && m.AgentDescription != nil {
			foreign++
		}
		if own == "" {
			own = uuid.UUID(m.InstanceUid).String()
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
	waitFor(t, "the clash", x.log, func() bool { return strings.Contains(x.log.String(), "earlier connection of this host") })
	waitFor(t, "back with its own uid", x.log, func() bool { f.mu.Lock(); defer f.mu.Unlock(); return back })
	x.stop()
	if u := x.stored(t); u != own {
		t.Errorf("stored uid %v, want %v", u, own)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if foreign > 0 {
		t.Errorf("described itself %d times under the uid it did not take", foreign)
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
		if n++; n <= 8 {
			http.Error(w, "x", http.StatusBadGateway)
		} else {
			http.Error(w, "x", http.StatusUnauthorized)
		}
	})
	tm := fastTiming()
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

// ─── settings from Coremetry (contract S4) ───

func offerConfig(m *protobufs.AgentToServer) *protobufs.ServerToAgent {
	return &protobufs.ServerToAgent{InstanceUid: m.InstanceUid, RemoteConfig: &protobufs.AgentRemoteConfig{
		ConfigHash: []byte{0xab, 0xcd},
		Config: &protobufs.AgentConfigMap{ConfigMap: map[string]*protobufs.AgentConfigObject{
			"10-base-windows.yaml": {Body: []byte("agent: off"), ContentType: intent.ContentType},
		}},
	}}
}

func says(st protobufs.RemoteConfigStatuses, msg string) func(received) bool {
	return func(r received) bool {
		s := r.msg.GetRemoteConfigStatus()
		return s != nil && s.Status == st && s.ErrorMessage == msg && string(s.LastRemoteConfigHash) == "\xab\xcd"
	}
}

func (f *fakeServer) count(match func(received) bool) (n int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, r := range f.got {
		if match(r) {
			n++
		}
	}
	return n
}

// The server offers the same settings again because it missed the answer:
// the answer goes out once more, over both transports.
func TestAnswerIsRepeated(t *testing.T) {
	for _, tr := range []string{config.OpAMPWS, config.OpAMPHTTP} {
		t.Run(tr, func(t *testing.T) {
			f := startServer(t, nil)
			ask := true
			f.answer = func(_ bool, m *protobufs.AgentToServer) *protobufs.ServerToAgent {
				if !ask {
					return &protobufs.ServerToAgent{InstanceUid: m.InstanceUid}
				}
				ask = false
				return offerConfig(m)
			}
			tm := fastTiming()
			tm.Heartbeat = time.Second // slower than the check below: not the periodic report
			x := start(t, f.url, tm, func(c *config.OpAMP) { c.Transport = tr })
			failed := says(protobufs.RemoteConfigStatuses_RemoteConfigStatuses_FAILED, "exit status 1")
			waitFor(t, "applied", x.log, func() bool { return f.find(says(protobufs.RemoteConfigStatuses_RemoteConfigStatuses_APPLIED, "")) })
			x.agent.update(func(r *control.Report) { r.Remote.State, r.Remote.Error = control.Failed, "exit status 1" })
			waitFor(t, "failed", x.log, func() bool { return f.find(failed) })
			n := f.count(failed)
			x.agent.update(func(r *control.Report) { r.Remote.Asked++ })
			t0 := time.Now()
			waitFor(t, "the answer again", x.log, func() bool { return f.count(failed) > n })
			if d := time.Since(t0); tr == config.OpAMPWS && d > 5*time.Second {
				t.Errorf("only after %s", d)
			}
		})
	}
}

// Over HTTP the one POST with the outcome may get a 502.
func TestRemoteStatusSurvivesALostPoll(t *testing.T) {
	f := startServer(t, nil)
	f.answer = func(_ bool, m *protobufs.AgentToServer) *protobufs.ServerToAgent { return offerConfig(m) }
	x := start(t, f.url, fastTiming(), func(c *config.OpAMP) { c.Transport = config.OpAMPHTTP })
	waitFor(t, "offer", x.log, func() bool { x.agent.mu.Lock(); defer x.agent.mu.Unlock(); return len(x.agent.offers) > 0 })
	f.mu.Lock()
	f.answer = nil // not asked again
	lost := 0
	f.http = func(w http.ResponseWriter) bool {
		if lost++; lost > 3 {
			return false
		}
		w.WriteHeader(http.StatusBadGateway)
		return true
	}
	f.mu.Unlock()
	x.agent.update(func(r *control.Report) { r.Remote.State, r.Remote.Error = control.Failed, "late" })
	waitFor(t, "failed", x.log, func() bool { return f.find(says(protobufs.RemoteConfigStatuses_RemoteConfigStatuses_FAILED, "late")) })
}

// After a restart the first message already says what is in effect.
func TestRemoteStatusOnConnect(t *testing.T) {
	f := startServer(t, nil)
	x := start(t, f.url, fastTiming(), nil, func(a *fakeAgent) { a.rep.Remote = control.Remote{Hash: []byte{0xab, 0xcd}, State: control.Applied} })
	waitFor(t, "a message", x.log, func() bool { return f.find(func(received) bool { return true }) })
	f.mu.Lock()
	defer f.mu.Unlock()
	if !says(protobufs.RemoteConfigStatuses_RemoteConfigStatuses_APPLIED, "")(f.got[0]) {
		t.Errorf("first message: %v", f.got[0].msg.GetRemoteConfigStatus())
	}
}

// opamp.remote_config: off — not announced as a capability, and an offer that
// comes anyway goes nowhere.
func TestReportOnly(t *testing.T) {
	f := startServer(t, nil)
	f.answer = func(_ bool, m *protobufs.AgentToServer) *protobufs.ServerToAgent { return offerConfig(m) }
	x := start(t, f.url, fastTiming(), func(c *config.OpAMP) { c.RemoteConfig = config.RemoteOff })
	waitFor(t, "a few messages", x.log, func() bool { return f.count(func(received) bool { return true }) > 5 })
	if f.find(func(r received) bool {
		return r.msg.Capabilities&uint64(remoteCaps) != 0 || len(r.msg.RemoteConfigStatus.GetLastRemoteConfigHash()) > 0
	}) {
		t.Error("remote config announced")
	}
	x.agent.mu.Lock()
	defer x.agent.mu.Unlock()
	if len(x.agent.offers) != 0 {
		t.Error("the offer got through")
	}
}
