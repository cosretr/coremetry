// Package opampclient connects the agent to Coremetry's OpAMP endpoint
// (docs/agent/opamp-server-design.md, "Ortak sözleşme" S1–S5): it reports
// identity, health and the effective Collector config, and hands remote
// config over to the control engine. It never touches the Collector: with
// Coremetry unreachable, refusing the token or answering nonsense the agent
// keeps running and only this connection backs off.
package opampclient

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"math/rand/v2"
	"net"
	"net/http"
	"reflect"
	"regexp"
	"runtime/debug"
	"strings"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/open-telemetry/opamp-go/client"
	"github.com/open-telemetry/opamp-go/client/types"
	"github.com/open-telemetry/opamp-go/protobufs"

	"github.com/cilcenk/coremetry/hostagent/internal/collectorcfg"
	"github.com/cilcenk/coremetry/hostagent/internal/config"
	"github.com/cilcenk/coremetry/hostagent/internal/control"
	"github.com/cilcenk/coremetry/hostagent/internal/evlog"
	"github.com/cilcenk/coremetry/hostagent/internal/intent"
)

// Capabilities — exactly the required set of S3 "Yönetilen (Coremetry
// ajanı)". Restart command, packages and connection settings stay off. With
// opamp.remote_config: off the two remoteCaps are not announced.
const Capabilities = protobufs.AgentCapabilities_AgentCapabilities_ReportsStatus |
	protobufs.AgentCapabilities_AgentCapabilities_ReportsEffectiveConfig |
	protobufs.AgentCapabilities_AgentCapabilities_ReportsHealth |
	protobufs.AgentCapabilities_AgentCapabilities_ReportsHeartbeat |
	protobufs.AgentCapabilities_AgentCapabilities_AcceptsRemoteConfig |
	protobufs.AgentCapabilities_AgentCapabilities_ReportsRemoteConfig

const remoteCaps = protobufs.AgentCapabilities_AgentCapabilities_AcceptsRemoteConfig |
	protobufs.AgentCapabilities_AgentCapabilities_ReportsRemoteConfig

// EffectiveConfigKey — name of the one file in the EffectiveConfig map.
const EffectiveConfigKey = "collector.yaml"

// Agent is the control engine as the connection sees it.
type Agent interface {
	Report() control.Report
	Changed() <-chan struct{}
	Offer(files map[string]intent.File, hash []byte)
}

// Options of the connection.
type Options struct {
	Config   *config.OpAMP
	StateDir string
	Agent    Agent
	// Identity is asked for at every session and every minute; it may
	// change when the Collector binary is replaced.
	Identity func() Identity
	// Token returns the agent token; nil = TokenSource(Config).
	Token  func() (string, error)
	Log    *log.Logger
	Events *evlog.Log
	Timing Timing
}

// Client keeps one connection.
type Client struct {
	o    Options
	t    Timing
	link *link
	uid  uuid.UUID
	proc string // S1: this process, for Coremetry to tell a reconnect from a clone
	// onWS — Coremetry accepted this uid over WebSocket in this run; clashes —
	// how often in a row it then called the uid taken (keepUID).
	onWS    atomic.Bool
	clashes int
	// wsWait — auto: how long the next HTTP polling lasts before the next
	// look at WebSocket. Short after an outage, doubled by every failed look.
	wsWait time.Duration
}

// Headers of S1, on the WebSocket upgrade and on every HTTP request: the
// first message of a reconnect carries no description, the headers are there
// before Coremetry decides who owns the instance uid.
const (
	headerProcess = "Coremetry-Agent-Process"
	headerHostID  = "Coremetry-Host-Id"
)

// headerValue — v when it is fit for a header, else "": an odd host id must
// not stop the connection.
func headerValue(v string) string {
	if len(v) > 128 || strings.ContainsFunc(v, func(r rune) bool { return r <= ' ' || r > '~' }) {
		return ""
	}
	return v
}

func (c *Client) identityHeaders(h http.Header) {
	h.Set(headerProcess, c.proc)
	if id := headerValue(c.o.Identity().HostID); id != "" {
		h.Set(headerHostID, id)
	}
}

// fallbackAfter failures in a row, auto gives up on a transport.
const fallbackAfter = 3

// logEvery — a lasting failure is repeated in agent.log this often.
const logEvery = 15 * time.Minute

// New prepares the client; no connection yet.
func New(o Options) *Client {
	if o.Log == nil {
		o.Log = log.New(io.Discard, "", 0)
	}
	if o.Token == nil {
		o.Token = TokenSource(o.Config)
	}
	t := o.Timing.defaults()
	return &Client{o: o, t: t, link: newLink(t, time.Now), proc: uuid.NewString(), wsWait: t.WSSoon}
}

// Run keeps the connection until ctx ends. It has no error to return:
// whatever happens here must not stop the agent.
func (c *Client) Run(ctx context.Context) {
	for ctx.Err() == nil {
		c.guarded(ctx)
		sleep(ctx, c.t.RefusedMax) // only after an internal error
	}
}

// guarded — management must never take the Collector down with it.
func (c *Client) guarded(ctx context.Context) {
	defer func() {
		if r := recover(); r != nil {
			c.o.Log.Printf("opamp: internal error, trying again in %s: %v\n%s", c.t.RefusedMax, r, debug.Stack())
		}
	}()
	c.run(ctx)
}

func sleep(ctx context.Context, d time.Duration) {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
	case <-t.C:
	}
}

func (c *Client) run(ctx context.Context) {
	uid, err := loadUID(c.o.StateDir, c.o.Identity())
	if err != nil {
		c.o.Log.Printf("opamp: instance uid not stored: %v", err)
	}
	c.uid = uid
	n := &notices{log: c.o.Log, events: c.o.Events, alertAfter: c.t.AlertAfter, since: time.Now()}
	ws := c.o.Config.Transport != config.OpAMPHTTP
	auto := c.o.Config.Transport == config.OpAMPAuto
	wsWorked := true // the first WebSocket try gets all its attempts
	for ctx.Err() == nil {
		limit := 0 // sessions of a fixed transport never give up
		if auto {
			limit = fallbackAfter
			if ws && !wsWorked {
				limit = 1 // a new look at WebSocket from working HTTP polling
			}
		}
		why, ok := c.session(ctx, ws, limit, n)
		if why == endClash {
			sleep(ctx, c.t.ClashWait+rand.N(c.t.ClashWait/8+1))
			continue
		}
		if !auto || ctx.Err() != nil {
			continue
		}
		switch why {
		case endGiveUp:
			if ws {
				wsWorked = false
				c.o.Log.Printf("opamp: WebSocket does not get through (%s); polling over HTTP every %s, next WebSocket try in %s",
					c.link.state().lastErr, c.t.Heartbeat, c.wsWait)
			} else {
				wsWorked = true // nothing works: both ways start from scratch
				c.wsWait = c.t.WSSoon
			}
			ws = !ws
		case endRetryWS:
			ws = true
		default:
			if ws && ok {
				wsWorked = true
			}
		}
	}
}

type endReason int

const (
	endOther   endReason = iota // stop, new identity, silence
	endGiveUp                   // the transport failed too often
	endRetryWS                  // HTTP polling had its time
	endClash                    // Coremetry calls our uid taken; asked again after a pause
)

// keepUID: is a new uid from Coremetry to be refused for now? When this run
// was already connected over WebSocket, the first one usually means our own
// previous connection, lost on this side only, which the server has not given
// up yet (a server before the headers of S1 cannot tell); taking the new uid
// would list this host twice. Without such a connection (a clone starting up)
// it is taken at once.
func (c *Client) keepUID() bool {
	c.clashes++
	if c.onWS.Load() && c.clashes == 1 {
		return true
	}
	c.onWS.Store(false)
	c.clashes = 0
	return false
}

// opampClient — both transports of opamp-go.
type opampClient = client.OpAMPClient

// session runs one opamp-go client until something calls for a new one.
// ok = Coremetry had accepted the connection at some point.
func (c *Client) session(ctx context.Context, ws bool, giveUpAfter int, n *notices) (why endReason, ok bool) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	renamed := make(chan uuid.UUID, 1)
	cl, sent, err := c.start(ctx, ws, renamed)
	if err != nil {
		// Unreadable CA file and the like: same pace as a failed connection.
		if c.link.before(ctx, false) {
			c.link.failed(err.Error(), 0, 0)
		}
		n.see(false, ws, c.link.state())
		return endOther, false
	}
	count := true
	defer func() {
		cancel() // ends a waiting before() first
		sctx, done := context.WithTimeout(context.Background(), 5*time.Second)
		defer done()
		if err := cl.Stop(sctx); err != nil {
			c.o.Log.Printf("opamp: stop: %v", err)
		}
		c.link.recycle(count)
	}()

	tick := time.NewTicker(min(time.Second, c.t.Heartbeat))
	defer tick.Stop()
	identity := time.NewTicker(time.Minute)
	defer identity.Stop()
	// Everything is reported again, changed or not: over HTTP each poll may
	// reach another server pod with an older copy; over WebSocket it is a slow
	// safety net.
	every := 10 * c.t.Heartbeat
	if !ws {
		every = c.t.Heartbeat
	}
	refresh := time.NewTicker(every)
	defer refresh.Stop()
	var retryWS *time.Timer
	var retryC <-chan time.Time
	var retryAt time.Time
	look := func(d time.Duration) { // at WebSocket, d from now
		retryAt = time.Now().Add(d)
		retryWS.Reset(d)
		c.wsWait = min(2*d, c.t.WSRetry)
	}
	if !ws && c.o.Config.Transport == config.OpAMPAuto {
		retryWS = time.NewTimer(c.wsWait)
		defer retryWS.Stop()
		retryC = retryWS.C
		look(c.wsWait)
	}
	recoveries := c.link.state().recoveries
	for {
		select {
		case <-ctx.Done():
			return endOther, ok
		case u := <-renamed:
			if c.keepUID() {
				c.o.Log.Printf("opamp: Coremetry still counts an earlier connection of this host as open; connecting again in about %s", c.t.ClashWait)
				count = false
				return endClash, ok
			}
			c.o.Log.Printf("opamp: Coremetry assigned a new instance uid %s (another agent uses %s)", u, c.uid)
			c.uid = u
			if err := saveUID(c.o.StateDir, u, c.o.Identity()); err != nil {
				c.o.Log.Printf("opamp: instance uid not stored: %v", err)
			}
			return endOther, ok
		case <-c.o.Agent.Changed():
			c.push(ctx, cl, sent)
		case <-identity.C:
			c.push(ctx, cl, sent)
		case <-refresh.C:
			c.resend(ctx, cl, sent)
		case <-retryC:
			count = false
			return endRetryWS, ok
		case <-tick.C:
			st := c.link.state()
			ok = ok || st.ok
			if ws && st.stable {
				c.wsWait, c.clashes = c.t.WSSoon, 0
			}
			if st.recoveries != recoveries {
				// Polling failed and works again: the server was away, so the
				// earlier failures say nothing about WebSocket.
				recoveries = st.recoveries
				if retryWS != nil && time.Until(retryAt) > c.t.WSSoon {
					look(c.t.WSSoon)
				}
			}
			n.see(st.ok, ws, st)
			if giveUpAfter > 0 && !st.refused && st.sessFails >= giveUpAfter {
				count = false
				return endGiveUp, ok
			}
			if ws && st.mute > c.t.Grace {
				c.link.hung()
				n.see(false, ws, c.link.state())
				count = false
				if giveUpAfter > 0 {
					return endGiveUp, ok
				}
				return endOther, ok
			}
			if ws && st.idle > 2*c.t.RefusedMax {
				return endOther, ok // the server asked for an absurd Retry-After
			}
			// The server answers every message, heartbeats included: this
			// long without one means the connection is dead on the way.
			if ws && st.silent > 3*c.t.Heartbeat {
				c.o.Log.Printf("opamp: nothing heard for %s, connecting again", st.silent.Round(time.Second))
				return endOther, ok
			}
		}
	}
}

// lastSent — what the server knows; only differences are sent.
type lastSent struct {
	id        Identity
	health    control.Health
	remote    control.Remote
	effective string
}

func (c *Client) start(ctx context.Context, ws bool, renamed chan<- uuid.UUID) (opampClient, *lastSent, error) {
	oc := c.o.Config
	wsURL, webURL, err := oc.URLs()
	if err != nil {
		return nil, nil, fmt.Errorf("opamp.endpoint: %w", err)
	}
	if _, err := c.o.Token(); err != nil {
		return nil, nil, err // nothing to say without one
	}
	tc, err := tlsConfig(oc)
	if err != nil {
		return nil, nil, err
	}
	proxy, err := proxyFor(oc, webURL)
	if err != nil {
		return nil, nil, fmt.Errorf("opamp.proxy: %w", err)
	}
	lg := &quietLogger{}
	beat := c.t.Heartbeat
	if !ws {
		beat *= 2 // the refresh in session is the poll; this only backs it up
	}
	set := types.StartSettings{
		OpAMPServerURL:    wsURL,
		InstanceUid:       types.InstanceUid(c.uid),
		MaxMessageSize:    maxMessage,
		HeartbeatInterval: &beat,
		// The pace is link's; opamp-go's own backoff would come on top.
		BackoffPolicy: func() types.BackoffPolicy { return noDelay{} },
	}
	var cl opampClient
	if ws {
		cl = client.NewWebSocket(lg)
		var noToken atomic.Pointer[error] // of the dial that is about to start
		dial := dialer(proxy, tc)
		set.TLSConfig = tc
		set.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
			if err := noToken.Load(); err != nil {
				return nil, *err
			}
			return dial(ctx, network, addr)
		}
		// Called right before every dial (also after a lost connection).
		set.HeaderFunc = func(h http.Header) http.Header {
			lg.reset()
			noToken.Store(nil)
			c.identityHeaders(h)
			if !c.link.before(ctx, false) {
				return h
			}
			tok, err := c.o.Token()
			if err != nil {
				noToken.Store(&err)
				return h
			}
			h.Set("Authorization", "Bearer "+tok)
			return h
		}
	} else {
		cl = client.NewHTTP(lg)
		set.OpAMPServerURL = webURL
		set.Client = newHTTPClient(c.link, c.o.Token, c.identityHeaders, tc, proxy)
	}
	var over atomic.Bool
	set.Callbacks = types.Callbacks{
		OnConnect: func(context.Context) {
			if ws {
				c.link.connected()
			}
		},
		OnConnectFailed: func(_ context.Context, err error) {
			if ws {
				msg, code := lg.explain(err)
				c.link.failed(msg, code, 0) // opamp-go itself waits for Retry-After here
			}
		},
		OnError: func(_ context.Context, e *protobufs.ServerErrorResponse) {
			if ws { // pollTransport reads it from the body
				c.link.rejected(refusal(e))
			}
		},
		CheckRedirect: func(*http.Request, []*http.Request, []*http.Response) error {
			c.link.redirected()
			return errRedirect
		},
		GetEffectiveConfig: func(context.Context) (*protobufs.EffectiveConfig, error) {
			return effectiveConfig(c.o.Agent.Report().Effective), nil
		},
		OnMessage: func(_ context.Context, m *types.MessageData) {
			if over.Load() {
				return // opamp-go already uses the new uid, this session does not
			}
			if c.onMessage(m, renamed) {
				over.Store(true)
			} else if ws && c.link.state().ok {
				c.onWS.Store(true)
			}
		},
	}
	r, id := c.o.Agent.Report(), c.o.Identity()
	caps := Capabilities
	if oc.RemoteAllowed() {
		set.RemoteConfigStatus = remoteStatus(r.Remote)
	} else {
		caps &^= remoteCaps
	}
	for _, err := range []error{
		cl.SetAgentDescription(describe(c.uid, id)),
		cl.SetHealth(healthMessage(r.Health)),
		cl.SetCapabilities(&caps),
		cl.Start(ctx, set),
	} {
		if err != nil {
			return nil, nil, err
		}
	}
	return cl, &lastSent{id: id, health: r.Health, remote: r.Remote, effective: string(r.Effective)}, nil
}

// onMessage returns true when Coremetry assigned a new uid; the rest of that
// message is about somebody else and is dropped.
func (c *Client) onMessage(m *types.MessageData, renamed chan<- uuid.UUID) bool {
	c.link.received()
	if id := m.AgentIdentification; id != nil {
		if u, err := uuid.FromBytes(id.GetNewInstanceUid()); err == nil && u != uuid.Nil {
			select {
			case renamed <- u:
			default:
			}
			return true
		}
	}
	if rc := m.RemoteConfig; rc != nil && c.o.Config.RemoteAllowed() {
		files := map[string]intent.File{}
		for k, f := range rc.GetConfig().GetConfigMap() {
			files[k] = intent.File{ContentType: f.GetContentType(), Body: f.GetBody()}
		}
		c.o.Agent.Offer(files, rc.GetConfigHash())
	}
	return false
}

// push sends what changed since the last time.
func (c *Client) push(ctx context.Context, cl opampClient, sent *lastSent) {
	r, id := c.o.Agent.Report(), c.o.Identity()
	fail := func(what string, err error) {
		if err != nil {
			c.o.Log.Printf("opamp: %s not reported: %v", what, err)
		}
	}
	if id != sent.id {
		sent.id = id
		fail("description", cl.SetAgentDescription(describe(c.uid, id)))
	}
	if e := string(r.Effective); e != sent.effective {
		sent.effective = e
		fail("effective config", cl.UpdateEffectiveConfig(ctx))
	}
	if !reflect.DeepEqual(r.Remote, sent.remote) {
		repeated := r.Remote.Asked != sent.remote.Asked
		sent.remote = r.Remote
		switch {
		case len(r.Remote.Hash) == 0:
		case repeated: // Coremetry offers what was answered already
			fail("config status", repeatStatus(cl, r.Remote))
		default:
			fail("config status", cl.SetRemoteConfigStatus(remoteStatus(r.Remote)))
		}
	}
	if !reflect.DeepEqual(r.Health, sent.health) {
		sent.health = r.Health
		fail("health", cl.SetHealth(healthMessage(r.Health)))
	}
}

// resend reports everything again, changed or not.
func (c *Client) resend(ctx context.Context, cl opampClient, sent *lastSent) {
	r, id := c.o.Agent.Report(), c.o.Identity()
	*sent = lastSent{id: id, health: r.Health, remote: r.Remote, effective: string(r.Effective)}
	err := errors.Join(cl.SetAgentDescription(describe(c.uid, id)), cl.SetHealth(healthMessage(r.Health)),
		cl.UpdateEffectiveConfig(ctx), repeatStatus(cl, r.Remote))
	if err != nil {
		c.o.Log.Printf("opamp: not reported: %v", err)
	}
}

// repeatStatus sends the config status also when it is the last one sent:
// opamp-go drops an unchanged one, so a changed one goes first.
func repeatStatus(cl opampClient, r control.Remote) error {
	if len(r.Hash) == 0 {
		return nil
	}
	pad := remoteStatus(r)
	pad.ErrorMessage += " "
	return errors.Join(cl.SetRemoteConfigStatus(pad), cl.SetRemoteConfigStatus(remoteStatus(r)))
}

func effectiveConfig(yaml []byte) *protobufs.EffectiveConfig {
	if len(yaml) == 0 {
		return nil
	}
	return &protobufs.EffectiveConfig{ConfigMap: &protobufs.AgentConfigMap{ConfigMap: map[string]*protobufs.AgentConfigObject{
		EffectiveConfigKey: {Body: yaml, ContentType: "text/yaml"},
	}}}
}

func remoteStatus(r control.Remote) *protobufs.RemoteConfigStatus {
	st := map[control.State]protobufs.RemoteConfigStatuses{
		control.Applying: protobufs.RemoteConfigStatuses_RemoteConfigStatuses_APPLYING,
		control.Applied:  protobufs.RemoteConfigStatuses_RemoteConfigStatuses_APPLIED,
		control.Failed:   protobufs.RemoteConfigStatuses_RemoteConfigStatuses_FAILED,
	}[r.State] // Unset is the zero value UNSET
	return &protobufs.RemoteConfigStatus{LastRemoteConfigHash: r.Hash, Status: st, ErrorMessage: r.Error}
}

func healthMessage(h control.Health) *protobufs.ComponentHealth {
	now := uint64(time.Now().UnixNano())
	conv := func(c control.Component) *protobufs.ComponentHealth {
		m := &protobufs.ComponentHealth{Healthy: c.Healthy, Status: c.Status, LastError: c.LastError, StatusTimeUnixNano: now}
		if !c.Start.IsZero() {
			m.StartTimeUnixNano = uint64(c.Start.UnixNano())
		}
		return m
	}
	root := conv(h.Component)
	if len(h.Components) > 0 {
		root.ComponentHealthMap = map[string]*protobufs.ComponentHealth{}
		for k, v := range h.Components {
			root.ComponentHealthMap[k] = conv(v)
		}
	}
	return root
}

func refusal(e *protobufs.ServerErrorResponse) string {
	return "Coremetry refuses this agent: " + clean(e.GetErrorMessage())
}

// noDelay — see StartSettings.BackoffPolicy above.
type noDelay struct{}

func (noDelay) NextBackOff() time.Duration { return 0 }

// clean — text from the server or the network, fit for one log line.
func clean(s string) string {
	s = strings.Join(strings.Fields(collectorcfg.RedactText(s)), " ")
	if len(s) > 300 {
		s = strings.ToValidUTF8(s[:300], "") + "…"
	}
	return s
}

// quietLogger takes opamp-go's log. The library logs every failed attempt;
// the agent writes its own few lines (notices) and only keeps the detail
// the callbacks do not carry: the HTTP status of a refused upgrade.
type quietLogger struct {
	code atomic.Int64
	text atomic.Pointer[string]
}

var _ types.Logger = (*quietLogger)(nil)

func (q *quietLogger) Debugf(context.Context, string, ...any) {}

func (q *quietLogger) Errorf(_ context.Context, format string, v ...any) {
	// "Server responded with status=%v" with resp.Status ("401 Unauthorized").
	if !strings.Contains(format, "status=") || len(v) == 0 {
		return
	}
	s := fmt.Sprint(v[0])
	var code int64
	if _, err := fmt.Sscanf(s, "%d", &code); err == nil {
		q.code.Store(code)
		if q.text.Load() == nil { // an unreadable token says more than the 401 it causes
			q.note("server answered " + s)
		}
	}
}

func (q *quietLogger) note(s string) { q.text.Store(&s) }
func (q *quietLogger) reset()        { q.code.Store(0); q.text.Store(nil) }

// explain adds the kept detail to a connection error.
func (q *quietLogger) explain(err error) (string, int) {
	msg := clean(err.Error())
	if t := q.text.Load(); t != nil {
		msg = clean(*t) + " (" + msg + ")"
	}
	return msg, int(q.code.Load())
}

// notices writes the few lines about the connection: one when it comes up,
// one when it goes away or the reason changes, a reminder every logEvery,
// and one Event Log warning (rate limited to one an hour) after alertAfter.
type notices struct {
	log        *log.Logger
	events     *evlog.Log
	alertAfter time.Duration
	up         bool
	since      time.Time            // start of the current outage
	good       int                  // checks in a row with a connection
	logged     map[string]time.Time // reason → last line about it
	lastLog    time.Time
}

// longNumber — client ports and the like, which would make every line new.
var longNumber = regexp.MustCompile(`\d{4,}`)

func (n *notices) see(ok, ws bool, st linkState) {
	if ok {
		// Two checks in a row: an error response may follow the message.
		if n.good++; n.good >= 2 && !n.up {
			n.up, n.logged = true, nil
			n.log.Printf("opamp: connected to Coremetry over %s", map[bool]string{true: "WebSocket", false: "HTTP polling"}[ws])
		}
		return
	}
	now := time.Now()
	n.good = 0
	if n.up {
		n.up, n.since = false, now
	}
	reason := st.lastErr
	if reason == "" {
		return // still connecting for the first time
	}
	// Every reason has its line (a 502 must not hide a later 401), but a text
	// that is new each time does not fill the log.
	key := longNumber.ReplaceAllString(reason, "#")
	if last, ok := n.logged[key]; now.Sub(last) >= logEvery && (ok || len(n.logged) < 5 || now.Sub(n.lastLog) >= time.Minute) {
		n.log.Printf("opamp: no connection to Coremetry since %s: %s. The Collector is not affected.", n.since.UTC().Format(time.RFC3339), reason)
		if n.logged == nil || len(n.logged) > 50 {
			n.logged = map[string]time.Time{}
		}
		n.logged[key], n.lastLog = now, now
	}
	if now.Sub(n.since) >= n.alertAfter {
		n.events.Warning("opamp", evlog.IDOpAMP, "coremetry-agent has no connection to Coremetry (opamp.endpoint) since "+
			n.since.UTC().Format(time.RFC3339)+": "+reason+". Telemetry is not affected; remote settings do not arrive. Repeated at most once an hour.")
	}
}
