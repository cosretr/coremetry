// Package opampclient connects the agent to Coremetry's OpAMP server
// (docs/agent/opamp-server-design.md S1–S6): who the agent is, whether its
// Collector runs and which Collector config is in effect. Report only — the
// server cannot change anything on the host through it.
//
// Two rules hold everywhere here. Telemetry does not depend on this
// connection: every failure is logged and retried, never returned. And the
// token is only ever put into the Authorization header.
package opampclient

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"log"
	"math/rand/v2"
	"net/http"
	"os"
	"regexp"
	"runtime/debug"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/google/uuid"
	"github.com/open-telemetry/opamp-go/client"
	"github.com/open-telemetry/opamp-go/client/types"
	"github.com/open-telemetry/opamp-go/protobufs"

	"github.com/cilcenk/coremetry/hostagent/internal/config"
	"github.com/cilcenk/coremetry/hostagent/internal/evlog"
	"github.com/cilcenk/coremetry/hostagent/internal/supervisor"
)

// Timing. Over WebSocket the server treats an agent as offline after
// 3 × Heartbeat; a polling agent only after up to ~6.5 min.
type Timing struct {
	Heartbeat time.Duration // WS heartbeat; full report over HTTP
	Tick      time.Duration // local health / config check
	WSGrace   time.Duration // no answer over WebSocket for this long → HTTP
	Silence   time.Duration // no answer on a connection that did answer → reconnect
	WSRetry   time.Duration // while on HTTP: how often WebSocket is tried again
	DialGap   time.Duration // minimum time between two WebSocket dials
	FirstWait time.Duration // wait for the Collector's first start before connecting
}

// DefaultTiming — listed within 60 s also when WebSocket is blocked
// (FirstWait + WSGrace < 60 s).
func DefaultTiming() Timing {
	return Timing{
		Heartbeat: 30 * time.Second, Tick: 5 * time.Second, WSGrace: 30 * time.Second, Silence: 100 * time.Second,
		WSRetry: time.Hour, DialGap: 5 * time.Second, FirstWait: 10 * time.Second,
	}
}

// Options configures an Agent.
type Options struct {
	Config      *config.OpAMP
	Environment string
	Version     string // agent version
	Host        Host
	StateDir    string
	// ConfigFile — the rendered Collector config (effective config). It may
	// not exist yet; changes are picked up.
	ConfigFile string
	State      func() supervisor.State
	Log        *log.Logger
	Timing     Timing
}

// Agent keeps one OpAMP connection.
type Agent struct {
	opt     Options
	ws, web string
	token   func() (string, error)
	log     *log.Logger
	lim     *evlog.Limiter // one line per kind of failure and hour
	started time.Time

	mu               sync.Mutex
	uid              uuid.UUID
	collectorVersion string
	cl               client.OpAMPClient // current session; nil between sessions
	wsWorked         bool
	uidOnWS          bool   // the server accepted this UID over WebSocket in this run
	uidClashes       int    // sessions in a row that were told "UID in use"
	connectedOver    string // transport of the last logged connection
}

// New checks what can be checked without the network. The token from an
// environment variable is taken out of the process environment, so the
// Collector does not inherit it.
func New(opt Options) (*Agent, error) {
	ws, web, err := opt.Config.URLs()
	if err != nil {
		return nil, fmt.Errorf("opamp.endpoint: %w", err)
	}
	if opt.Timing == (Timing{}) {
		opt.Timing = DefaultTiming()
	}
	if opt.Log == nil {
		opt.Log = log.New(io.Discard, "", 0)
	}
	a := &Agent{opt: opt, ws: ws, web: web, log: opt.Log, lim: evlog.NewLimiter(nil), started: time.Now()}
	if name := opt.Config.TokenEnv; name != "" {
		v := os.Getenv(name)
		_ = os.Unsetenv(name)
		a.token = func() (string, error) { return checkToken(v, "environment variable "+name) }
	} else {
		p := opt.Config.TokenFile
		a.token = func() (string, error) { return readToken(p) } // read again on every connect: rotation needs no restart
	}
	uid, err := loadUID(opt.StateDir, opt.Host)
	if uid == uuid.Nil {
		return nil, err
	}
	if err != nil {
		a.log.Printf("opamp: %v; this run uses a temporary id", err)
	}
	a.uid = uid
	return a, nil
}

func readToken(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", fmt.Errorf("token file: %w", err)
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, 4096))
	if err != nil {
		return "", fmt.Errorf("token file: %w", err)
	}
	return checkToken(string(b), "token file "+path)
}

// checkToken never quotes the value.
func checkToken(v, where string) (string, error) {
	v = strings.TrimSpace(strings.TrimPrefix(v, "\ufeff")) // Notepad / PowerShell BOM
	if v == "" {
		return "", fmt.Errorf("%s is empty", where)
	}
	if !strings.HasPrefix(v, "cma_") || strings.ContainsFunc(v, func(r rune) bool { return r <= ' ' || r > '~' }) {
		return "", fmt.Errorf("%s does not hold a single cma_ agent token (plain ASCII or UTF-8 text)", where)
	}
	return v, nil
}

// SetCollectorVersion updates coremetry.package.otelcol.version.
func (a *Agent) SetCollectorVersion(v string) {
	a.mu.Lock()
	a.collectorVersion = v
	cl := a.cl
	a.mu.Unlock()
	if cl != nil {
		_ = cl.SetAgentDescription(a.description())
	}
}

func (a *Agent) description() *protobufs.AgentDescription {
	a.mu.Lock()
	defer a.mu.Unlock()
	return describe(a.uid, a.opt.Version, a.opt.Environment, a.opt.Config.Fleet, a.collectorVersion, a.opt.Host)
}

// printf logs at most one line per key and hour.
func (a *Agent) printf(key, format string, args ...any) {
	if a.lim.Allow(key) {
		a.log.Printf("opamp: "+format, args...)
	}
}

// outcome — why a session ended.
type outcome int

const (
	ended   outcome = iota // ctx done
	silent                 // nothing answers over this transport
	retryWS                // HTTP works; give WebSocket another try
	failed                 // could not start (token, CA file)
	clash                  // the server says this UID is already connected
)

// next — SAF: the transport of the following session.
func next(mode, cur string, o outcome) string {
	switch {
	case mode != config.OpAMPAuto:
		return mode
	case o == silent && cur == config.OpAMPWS:
		return config.OpAMPHTTP
	case o == silent, o == retryWS:
		return config.OpAMPWS
	}
	return cur
}

// Run connects and keeps the connection until ctx ends.
func (a *Agent) Run(ctx context.Context) {
	defer func() {
		// Management must never take the Collector down with it.
		if r := recover(); r != nil {
			a.log.Printf("opamp: stopped after an internal error: %v\n%s", r, debug.Stack())
		}
	}()
	a.waitFirstState(ctx)
	tr := next(a.opt.Config.Transport, config.OpAMPWS, ended)
	o := ended
	for ctx.Err() == nil {
		o = a.session(ctx, tr, o == retryWS)
		was := tr
		tr = next(a.opt.Config.Transport, was, o)
		pause := jitter(a.opt.Timing.DialGap)
		switch {
		case o == failed:
			pause = a.opt.Timing.Heartbeat
		case o == clash:
			// Longer than the server's own limit (1 × Heartbeat) for calling
			// a silent connection half-open; then it gives the UID back.
			pause += a.opt.Timing.Heartbeat + a.opt.Timing.DialGap
		case o == silent && tr != was:
			a.printf("switch-"+was, "no answer from the server over %s; trying %s. Telemetry is not affected.", label(was), label(tr))
			pause = 0
		case o == silent:
			a.printf("silent-"+was, "no answer from the server over %s; reconnecting. Telemetry is not affected.", label(was))
		case o == retryWS:
			pause = 0
		}
		sleep(ctx, pause)
	}
}

func label(tr string) string {
	if tr == config.OpAMPWS {
		return "WebSocket"
	}
	return "HTTP polling"
}

// waitFirstState gives the Collector a moment to start, so the first report
// is not "starting".
func (a *Agent) waitFirstState(ctx context.Context) {
	deadline := time.Now().Add(a.opt.Timing.FirstWait)
	for time.Now().Before(deadline) && ctx.Err() == nil {
		if st := a.opt.State(); st.Starts > 0 || st.LastError != "" {
			return
		}
		sleep(ctx, 100*time.Millisecond)
	}
}

// session runs one client over one transport. probe: HTTP polling works and
// this is only a look whether WebSocket passes again.
func (a *Agent) session(ctx context.Context, tr string, probe bool) outcome {
	tm := a.opt.Timing
	if _, err := a.token(); err != nil {
		a.printf("token", "not connected: %v", err)
		return failed
	}
	tlsCfg, err := tlsConfig(a.opt.Config)
	if err != nil {
		a.printf("ca", "not connected: %v", err)
		return failed
	}

	var (
		mu      sync.Mutex
		last    time.Time // last message from the server
		started = time.Now()
		clashed = make(chan struct{})
		over    bool // clashed is closed
	)
	sctx, cancel := context.WithCancel(ctx)
	defer cancel()

	set := types.StartSettings{
		OpAMPServerURL:    a.web,
		HeaderFunc:        a.header(sctx, tr),
		TLSConfig:         tlsCfg,
		HeartbeatInterval: &tm.Heartbeat,
		MaxMessageSize:    4 << 20,
	}
	proxy, err := proxyFor(a.opt.Config.Proxy, a.web)
	if err != nil {
		a.printf("proxy", "not connected: the proxy setting is not a URL")
		return failed
	}
	// refresh: everything is reported again, changed or not. Over HTTP a
	// report is lost when its one POST is answered with 5xx (opamp-go does
	// not repeat it), and each poll may reach another server pod with an
	// older copy; over WebSocket it is a slow safety net.
	refresh := 10 * tm.Heartbeat
	var cl client.OpAMPClient
	if tr == config.OpAMPWS {
		set.OpAMPServerURL = a.ws
		set.DialContext = dialer(proxy, tlsCfg)
		cl = client.NewWebSocket(clientLog{a})
	} else {
		cl = client.NewHTTP(clientLog{a})
		if t, ok := http.DefaultTransport.(*http.Transport); ok {
			t = t.Clone()
			t.Proxy = http.ProxyURL(proxy) // nil = direct
			// HTTP/1.1 only: net/http would offer h2 to an https:// proxy
			// too and then send it an HTTP/1.1 CONNECT.
			t.ForceAttemptHTTP2, t.TLSClientConfig = false, tlsCfg.Clone()
			t.Protocols = new(http.Protocols)
			t.Protocols.SetHTTP1(true)
			set.Client = &http.Client{Transport: t, Timeout: 30 * time.Second}
		}
		refresh = tm.Heartbeat
		poll := 2 * tm.Heartbeat // the refresh is the poll; this only backs it up
		set.HeartbeatInterval = &poll
	}
	set.Callbacks = types.Callbacks{
		OnMessage: func(_ context.Context, m *types.MessageData) {
			mu.Lock()
			first, done := last.IsZero(), over
			last = time.Now()
			mu.Unlock()
			if done {
				return // the library already uses the UID we did not take
			}
			assigned := m.AgentIdentification != nil
			if a.keepUID(assigned) {
				mu.Lock()
				over = true
				mu.Unlock()
				close(clashed)
				a.printf("clash", "the server still counts an earlier connection of this host as open; connecting again shortly")
				return
			}
			if first {
				a.answered(tr)
			}
			if assigned {
				a.newUID(sctx, cl, m.AgentIdentification.GetNewInstanceUid())
			}
		},
		OnError: func(_ context.Context, e *protobufs.ServerErrorResponse) {
			a.printf("rejected", "the server rejected this agent: %.300q", e.GetErrorMessage())
		},
		OnConnectFailed: func(_ context.Context, err error) {
			a.printf("connect-"+tr, "cannot connect over %s: %s", label(tr), oneLine(err.Error()))
		},
		GetEffectiveConfig: func(context.Context) (*protobufs.EffectiveConfig, error) { return a.effectiveConfig(), nil },
		// A redirect would carry the token to an address nobody configured.
		CheckRedirect: func(req *http.Request, _ []*http.Request, _ []*http.Response) error {
			a.printf("redirect", "the server answered with a redirect, which is not followed; set opamp.endpoint to the final address")
			return errors.New("redirect not followed")
		},
	}

	a.mu.Lock()
	set.InstanceUid = types.InstanceUid(a.uid)
	a.mu.Unlock()
	caps := protobufs.AgentCapabilities_AgentCapabilities_ReportsStatus |
		protobufs.AgentCapabilities_AgentCapabilities_ReportsEffectiveConfig |
		protobufs.AgentCapabilities_AgentCapabilities_ReportsHealth |
		protobufs.AgentCapabilities_AgentCapabilities_ReportsHeartbeat
	sent := statusOf(a.opt.State(), time.Now())
	stamp := a.configStamp()
	if err := errors.Join(
		cl.SetAgentDescription(a.description()),
		cl.SetHealth(sent.health(a.started, time.Now())),
		cl.SetCapabilities(&caps),
	); err != nil {
		a.printf("start", "not connected: %v", err)
		return failed
	}
	if err := cl.Start(sctx, set); err != nil {
		a.printf("start", "not connected: %v", err)
		return failed
	}
	a.mu.Lock()
	a.cl = cl
	wsWorked := a.wsWorked
	a.mu.Unlock()
	// The Collector version may have arrived before cl was visible.
	_ = cl.SetAgentDescription(a.description())
	defer func() {
		a.mu.Lock()
		a.cl = nil
		a.mu.Unlock()
		cancel() // releases a dial that waits in header()
		stopCtx, stop := context.WithTimeout(context.WithoutCancel(ctx), 4*time.Second)
		defer stop()
		_ = cl.Stop(stopCtx) // says goodbye when connected: no 90 s "online" ghost
	}()

	grace, retry := tm.Silence, tm.WSRetry
	switch {
	case tr == config.OpAMPWS && a.opt.Config.Transport == config.OpAMPAuto && (probe || !wsWorked):
		grace = tm.WSGrace
	case wsWorked:
		// WebSocket is known to pass here: a restarting server is no reason
		// to leave it, and coming back should not take an hour.
		retry = min(retry, 10*tm.Heartbeat)
	}
	retry += jitter(retry / 5)

	refreshed := started
	tick := time.NewTicker(tm.Tick)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return ended
		case <-clashed:
			return clash
		case <-tick.C:
		}
		now := time.Now()
		mu.Lock()
		seen := last
		mu.Unlock()
		switch {
		case seen.IsZero() && now.Sub(started) > grace:
			if probe { // it passed once but no longer does: back to WSRetry
				a.mu.Lock()
				a.wsWorked = false
				a.mu.Unlock()
			}
			return silent
		case !seen.IsZero() && now.Sub(seen) > tm.Silence:
			return silent
		case tr == config.OpAMPHTTP && a.opt.Config.Transport == config.OpAMPAuto && !seen.IsZero() && now.Sub(started) > retry:
			return retryWS
		}
		if now.Sub(refreshed) >= refresh {
			refreshed, stamp = now, a.configStamp()
			sent = a.report(sctx, cl)
			continue
		}
		if st := statusOf(a.opt.State(), now); st != sent {
			if err := cl.SetHealth(st.health(a.started, now)); err == nil {
				sent = st
			}
		}
		if s := a.configStamp(); s != stamp {
			if err := cl.UpdateEffectiveConfig(sctx); err == nil {
				stamp = s
			}
		}
	}
}

// answered — the server replied over tr for the first time in this session.
func (a *Agent) answered(tr string) {
	a.mu.Lock()
	changed := a.connectedOver != tr
	a.connectedOver = tr
	if tr == config.OpAMPWS {
		a.wsWorked = true
		a.uidOnWS = true
	}
	uid := a.uid
	a.mu.Unlock()
	if changed {
		a.log.Printf("opamp: connected over %s instance_uid=%s", label(tr), uid)
	}
}

// keepUID — SAF except for the count: is a UID assignment (assigned) to be
// refused for now? When this run was already connected, the first one usually
// means our own previous connection, lost on this side only, which the server
// has not given up yet; taking the new UID would leave this host listed twice.
// Without such a connection (a clone starting up) the new UID is taken at
// once: the next connection may reach a server pod that knows no other.
func (a *Agent) keepUID(assigned bool) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if !assigned {
		a.uidClashes = 0
		return false
	}
	a.uidClashes++
	return a.uidOnWS && a.uidClashes == 1
}

// newUID — the server saw this UID on another live connection (cloned
// image) and assigned a new one. Kept for the next start.
func (a *Agent) newUID(ctx context.Context, cl client.OpAMPClient, b []byte) {
	u, err := uuid.FromBytes(b)
	if err != nil || u == uuid.Nil {
		return
	}
	a.mu.Lock()
	old := a.uid
	a.uid, a.uidClashes, a.uidOnWS = u, 0, false
	a.mu.Unlock()
	a.log.Printf("opamp: instance_uid %s is in use by another agent; the server assigned %s", old, u)
	if err := saveUID(a.opt.StateDir, u, a.opt.Host); err != nil {
		a.log.Printf("opamp: %v", err)
	}
	a.report(ctx, cl) // the server dropped what came under the old UID
}

// report queues the whole state: who, health, config.
func (a *Agent) report(ctx context.Context, cl client.OpAMPClient) status {
	now := time.Now()
	st := statusOf(a.opt.State(), now)
	_ = cl.SetAgentDescription(a.description())
	_ = cl.SetHealth(st.health(a.started, now))
	_ = cl.UpdateEffectiveConfig(ctx)
	return st
}

// header adds the token and keeps WebSocket dials DialGap apart: opamp-go
// redials at once after a connection that opened and closed again, which a
// load balancer that accepts the upgrade and drops it turns into a loop.
func (a *Agent) header(ctx context.Context, tr string) func(http.Header) http.Header {
	var lastDial time.Time
	return func(h http.Header) http.Header {
		if tr == config.OpAMPWS {
			if gap := a.opt.Timing.DialGap; !lastDial.IsZero() {
				sleep(ctx, time.Until(lastDial.Add(gap+jitter(gap))))
			}
			lastDial = time.Now()
		}
		tok, err := a.token()
		if err != nil {
			a.printf("token", "%v", err)
			return h
		}
		h.Set("Authorization", "Bearer "+tok)
		return h
	}
}

// Check reads what the connection needs from disk (token, CA file) without
// connecting; for "coremetry-agent check".
func Check(o *config.OpAMP) error {
	var err error
	if o.TokenEnv != "" {
		_, err = checkToken(os.Getenv(o.TokenEnv), "environment variable "+o.TokenEnv)
	} else {
		_, err = readToken(o.TokenFile)
	}
	_, cerr := tlsConfig(o)
	return errors.Join(err, cerr)
}

func tlsConfig(o *config.OpAMP) (*tls.Config, error) {
	if o.Insecure {
		return nil, nil // opamp-go turns any non-nil config into wss
	}
	c := &tls.Config{MinVersion: tls.VersionTLS12}
	if p := o.CAFile; p != "" {
		b, err := os.ReadFile(p)
		if err != nil {
			return nil, fmt.Errorf("ca_file: %w", err)
		}
		pool, err := x509.SystemCertPool()
		if err != nil {
			pool = x509.NewCertPool()
		}
		if !pool.AppendCertsFromPEM(b) {
			return nil, fmt.Errorf("ca_file %s: no PEM certificate in it", p)
		}
		c.RootCAs = pool
	}
	return c, nil
}

// effectiveConfig — the Collector YAML on disk (contract S4). It holds no
// secret: the token is not part of it.
func (a *Agent) effectiveConfig() *protobufs.EffectiveConfig {
	files := map[string]*protobufs.AgentConfigObject{}
	if b, err := os.ReadFile(a.opt.ConfigFile); err == nil {
		files["collector.yaml"] = &protobufs.AgentConfigObject{Body: b, ContentType: "text/yaml"}
	}
	return &protobufs.EffectiveConfig{ConfigMap: &protobufs.AgentConfigMap{ConfigMap: files}}
}

type fileStamp struct {
	mod  time.Time
	size int64
}

func (a *Agent) configStamp() fileStamp {
	fi, err := os.Stat(a.opt.ConfigFile)
	if err != nil {
		return fileStamp{}
	}
	return fileStamp{fi.ModTime(), fi.Size()}
}

// clientLog — opamp-go's own messages; rate limited like everything else.
type clientLog struct{ a *Agent }

func (clientLog) Debugf(context.Context, string, ...any) {}
func (l clientLog) Errorf(_ context.Context, format string, v ...any) {
	// OnConnectFailed already logged these two with the transport.
	if strings.HasPrefix(format, "Connection failed") || strings.HasPrefix(format, "Failed to do HTTP request") {
		return
	}
	msg := oneLine(fmt.Sprintf(format, v...))
	if strings.Contains(msg, context.Canceled.Error()) {
		return // the end of a session, not a failure
	}
	key := format
	// Refused polls and upgrades: a 502 must not hide a later 401.
	if format == "%v" || strings.HasPrefix(format, "Server responded with status") {
		key = longNumber.ReplaceAllString(msg, "#")
	}
	l.a.printf("lib-"+key, "%s", msg)
}

// longNumber — client ports and the like, which would make every line new.
var longNumber = regexp.MustCompile(`\d{4,}`)

// oneLine — text that may come from the peer (a close reason) must not be
// able to start a new log line.
func oneLine(s string) string {
	if len(s) > 500 {
		s = s[:500]
	}
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s)
}

func jitter(d time.Duration) time.Duration {
	if d <= 0 {
		return 0
	}
	return rand.N(d)
}

func sleep(ctx context.Context, d time.Duration) {
	if d <= 0 {
		return
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
	case <-t.C:
	}
}
