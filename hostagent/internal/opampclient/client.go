// Package opampclient connects the agent to Coremetry's OpAMP endpoint
// (docs/agent/opamp-server-design.md, "Ortak sözleşme" S1–S5): it reports
// identity, health and the effective Collector config, and hands remote
// config over to the control engine. It never touches the Collector: with
// Coremetry unreachable, refusing the token or answering nonsense the agent
// keeps running and only this connection backs off.
package opampclient

import (
	"context"
	"fmt"
	"io"
	"log"
	"maps"
	"net/http"
	"reflect"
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
// ajanı)". Restart command, packages and connection settings stay off.
const Capabilities = protobufs.AgentCapabilities_AgentCapabilities_ReportsStatus |
	protobufs.AgentCapabilities_AgentCapabilities_ReportsEffectiveConfig |
	protobufs.AgentCapabilities_AgentCapabilities_ReportsHealth |
	protobufs.AgentCapabilities_AgentCapabilities_ReportsHeartbeat |
	protobufs.AgentCapabilities_AgentCapabilities_AcceptsRemoteConfig |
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
	Log      *log.Logger
	Events   *evlog.Log
	Timing   Timing
}

// Client keeps one connection.
type Client struct {
	o    Options
	t    Timing
	link *link
	uid  uuid.UUID
	proc string // S1: this process, for Coremetry to tell a reconnect from a clone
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
	t := o.Timing.defaults()
	return &Client{o: o, t: t, link: newLink(t, time.Now), proc: uuid.NewString(), wsWait: t.WSSoon}
}

// Run keeps the connection until ctx ends. It has no error to return:
// whatever happens here must not stop the agent.
func (c *Client) Run(ctx context.Context) {
	uid, err := loadUID(c.o.StateDir)
	if err != nil {
		c.o.Log.Printf("opamp: instance uid not stored: %v", err)
	}
	c.uid = uid
	n := &notices{log: c.o.Log, events: c.o.Events, alertAfter: c.t.AlertAfter, since: time.Now()}
	ws := c.o.Config.Transport != config.TransportHTTP
	auto := c.o.Config.Transport == config.TransportAuto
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
)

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
	var retryWS *time.Timer
	var retryC <-chan time.Time
	var retryAt time.Time
	look := func(d time.Duration) { // at WebSocket, d from now
		retryAt = time.Now().Add(d)
		retryWS.Reset(d)
		c.wsWait = min(2*d, c.t.WSRetry)
	}
	if !ws && c.o.Config.Transport == config.TransportAuto {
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
			c.o.Log.Printf("opamp: Coremetry assigned a new instance uid %s (another agent uses %s)", u, c.uid)
			c.uid = u
			if err := saveUID(c.o.StateDir, u); err != nil {
				c.o.Log.Printf("opamp: instance uid not stored: %v", err)
			}
			return endOther, ok
		case <-c.o.Agent.Changed():
			c.push(ctx, cl, sent)
		case <-identity.C:
			c.push(ctx, cl, sent)
		case <-retryC:
			count = false
			return endRetryWS, ok
		case <-tick.C:
			st := c.link.state()
			ok = ok || st.ok
			if ws && st.stable {
				c.wsWait = c.t.WSSoon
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
	tc, err := tlsConfig(oc)
	if err != nil {
		return nil, nil, err
	}
	proxy, err := proxyFor(oc)
	if err != nil {
		return nil, nil, fmt.Errorf("opamp.proxy: %w", err)
	}
	lg := &quietLogger{}
	set := types.StartSettings{
		OpAMPServerURL:    oc.Endpoint,
		InstanceUid:       types.InstanceUid(c.uid),
		MaxMessageSize:    maxMessage,
		HeartbeatInterval: &c.t.Heartbeat,
		// The pace is link's; opamp-go's own backoff would come on top.
		BackoffPolicy: func() types.BackoffPolicy { return noDelay{} },
	}
	var cl opampClient
	if ws {
		cl = client.NewWebSocket(lg)
		set.TLSConfig, set.ProxyURL = tc, proxy
		// Called right before every dial (also after a lost connection).
		set.HeaderFunc = func(h http.Header) http.Header {
			lg.reset()
			c.identityHeaders(h)
			if !c.link.before(ctx, false) {
				return h
			}
			tok, err := oc.ReadToken()
			if err != nil {
				lg.note(err.Error())
				return h // no header: the server refuses, the next try reads again
			}
			h.Set("Authorization", "Bearer "+tok)
			return h
		}
	} else {
		cl = client.NewHTTP(lg)
		set.OpAMPServerURL = httpURL(oc.Endpoint)
		if set.Client, err = newHTTPClient(c.link, oc.ReadToken, c.identityHeaders, tc, proxy); err != nil {
			return nil, nil, err
		}
	}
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
		CheckRedirect: func(*http.Request, []*http.Request, []*http.Response) error { return errRedirect },
		GetEffectiveConfig: func(context.Context) (*protobufs.EffectiveConfig, error) {
			return effectiveConfig(c.o.Agent.Report().Effective), nil
		},
		OnMessage: func(_ context.Context, m *types.MessageData) { c.onMessage(m, renamed) },
	}
	r, id := c.o.Agent.Report(), c.o.Identity()
	set.RemoteConfigStatus = remoteStatus(r.Remote)
	caps := Capabilities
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

func (c *Client) onMessage(m *types.MessageData, renamed chan<- uuid.UUID) {
	c.link.received()
	if id := m.AgentIdentification; id != nil {
		if u, err := uuid.FromBytes(id.GetNewInstanceUid()); err == nil && u != uuid.Nil {
			select {
			case renamed <- u:
			default:
			}
		}
	}
	if rc := m.RemoteConfig; rc != nil {
		files := map[string]intent.File{}
		for k, f := range rc.GetConfig().GetConfigMap() {
			files[k] = intent.File{ContentType: f.GetContentType(), Body: f.GetBody()}
		}
		c.o.Agent.Offer(files, rc.GetConfigHash())
	}
}

// push sends what changed since the last time.
func (c *Client) push(ctx context.Context, cl opampClient, sent *lastSent) {
	r, id := c.o.Agent.Report(), c.o.Identity()
	fail := func(what string, err error) {
		if err != nil {
			c.o.Log.Printf("opamp: %s not reported: %v", what, err)
		}
	}
	if !sameIdentity(id, sent.id) {
		sent.id = id
		fail("description", cl.SetAgentDescription(describe(c.uid, id)))
	}
	if e := string(r.Effective); e != sent.effective {
		sent.effective = e
		fail("effective config", cl.UpdateEffectiveConfig(ctx))
	}
	if !reflect.DeepEqual(r.Remote, sent.remote) {
		sent.remote = r.Remote
		if len(r.Remote.Hash) > 0 {
			fail("config status", cl.SetRemoteConfigStatus(remoteStatus(r.Remote)))
		}
	}
	if !reflect.DeepEqual(r.Health, sent.health) {
		sent.health = r.Health
		fail("health", cl.SetHealth(healthMessage(r.Health)))
	}
}

func sameIdentity(a, b Identity) bool {
	pa, pb := a.Packages, b.Packages
	a.Packages, b.Packages = nil, nil
	return reflect.DeepEqual(a, b) && maps.Equal(pa, pb)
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
	since      time.Time // start of the current outage
	good       int       // checks in a row with a connection
	lastReason string
	lastLog    time.Time
}

func (n *notices) see(ok, ws bool, st linkState) {
	if ok {
		// Two checks in a row: an error response may follow the message.
		if n.good++; n.good >= 2 && !n.up {
			n.up, n.lastReason = true, ""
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
	if reason != n.lastReason && (n.lastReason == "" || now.Sub(n.lastLog) >= time.Minute) || now.Sub(n.lastLog) >= logEvery {
		n.log.Printf("opamp: no connection to Coremetry since %s: %s. The Collector is not affected.", n.since.UTC().Format(time.RFC3339), reason)
		n.lastReason, n.lastLog = reason, now
	}
	if now.Sub(n.since) >= n.alertAfter {
		n.events.Warning("opamp", evlog.IDOpAMP, "coremetry-agent has no connection to Coremetry (opamp.endpoint) since "+
			n.since.UTC().Format(time.RFC3339)+": "+reason+". Telemetry is not affected; remote settings do not arrive. Repeated at most once an hour.")
	}
}
