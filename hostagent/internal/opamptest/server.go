// Package opamptest is an in-process OpAMP server for the contract tests:
// the real opamp-go server behind an HTTP listener, with the parts of
// Coremetry's behaviour the agent depends on (docs/agent/
// opamp-server-design.md): token check (K4), report-full-state for an
// unknown agent, duplicate UID (S1), config offers with the S4 hash. Only
// tests import it.
package opamptest

import (
	"context"
	"encoding/hex"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/open-telemetry/opamp-go/protobufs"
	"github.com/open-telemetry/opamp-go/server"
	"github.com/open-telemetry/opamp-go/server/types"

	"github.com/cilcenk/coremetry/hostagent/internal/intent"
)

// Path of the endpoint.
const Path = "/v1/opamp"

// Agent is what the server knows about one instance UID.
type Agent struct {
	Description  map[string]string // both attribute groups
	Capabilities uint64
	Health       *protobufs.ComponentHealth
	Effective    string
	EffectiveCT  string
	Status       *protobufs.RemoteConfigStatus
	Statuses     []string // every reported status in order
	Messages     int
	Connected    bool
	Transport    string
	Process      string // the S1 headers of the last message
	HostID       string
}

// Server holds the switches of a test.
type Server struct {
	mu        sync.Mutex
	token     string
	cutWS     bool
	down      bool
	garbage   bool
	reject    string
	dupUID    string
	agents    map[string]*Agent
	conns     map[types.Connection]string // open WebSockets → uid
	files     map[string]intent.File
	Refused   int // answers with 401
	Upgrades  int // WebSocket attempts
	Attempted []time.Time
	Dups      int

	handler http.Handler
	ConnCtx server.ConnContext
}

// New — the listener is up to the test (httptest, or http.Server on Windows).
func New(token string) *Server {
	s := &Server{token: token, agents: map[string]*Agent{}, conns: map[types.Connection]string{}}
	h, cc, err := server.New(nil).Attach(server.Settings{Callbacks: types.Callbacks{OnConnecting: s.onConnecting}})
	if err != nil {
		panic(err)
	}
	s.handler, s.ConnCtx = http.HandlerFunc(h), cc
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	ws := r.Header.Get("Upgrade") != ""
	s.mu.Lock()
	s.Attempted = append(s.Attempted, time.Now())
	if ws {
		s.Upgrades++
	}
	down, garbage, cut := s.down, s.garbage, s.cutWS && ws
	s.mu.Unlock()
	switch {
	case down:
		w.WriteHeader(http.StatusBadGateway)
	case cut: // a proxy that does not know the upgrade
		w.WriteHeader(http.StatusBadRequest)
	case garbage:
		_, _ = w.Write([]byte("<html>please log in</html>"))
	case r.URL.Path != Path:
		w.WriteHeader(http.StatusNotFound)
	default:
		s.handler.ServeHTTP(w, r)
	}
}

func (s *Server) set(f func()) { s.mu.Lock(); f(); s.mu.Unlock() }

// SetToken changes the accepted token and drops everything connected with
// the old one (revocation).
func (s *Server) SetToken(t string) { s.set(func() { s.token = t }); s.Drop() }

// CutWS answers WebSocket upgrades with 400.
func (s *Server) CutWS(on bool) { s.set(func() { s.cutWS = on }) }

// Down answers everything with 502.
func (s *Server) Down(on bool) { s.set(func() { s.down = on }) }

// Garbage answers everything with an HTML page.
func (s *Server) Garbage(on bool) { s.set(func() { s.garbage = on }) }

// Reject answers every message with an error response ("" = off).
func (s *Server) Reject(msg string) { s.set(func() { s.reject = msg }) }

// Duplicate treats uid as already connected elsewhere.
func (s *Server) Duplicate(uid string) { s.set(func() { s.dupUID = uid }) }

// Drop closes all WebSockets.
func (s *Server) Drop() {
	s.mu.Lock()
	var cs []types.Connection
	for c := range s.conns {
		cs = append(cs, c)
	}
	s.mu.Unlock()
	for _, c := range cs {
		_ = c.Disconnect()
	}
}

// Publish sets the desired config and pushes it to open WebSockets; HTTP
// agents get it with their next poll.
func (s *Server) Publish(layers map[string]string) string {
	files := map[string]intent.File{}
	for k, b := range layers {
		files[k] = intent.File{ContentType: intent.ContentType, Body: []byte(b)}
	}
	s.mu.Lock()
	s.files = files
	var cs []types.Connection
	for c := range s.conns {
		cs = append(cs, c)
	}
	s.mu.Unlock()
	for _, c := range cs {
		_ = c.Send(context.Background(), &protobufs.ServerToAgent{RemoteConfig: offer(files)})
	}
	return intent.Hash(files)
}

func offer(files map[string]intent.File) *protobufs.AgentRemoteConfig {
	m := map[string]*protobufs.AgentConfigObject{}
	for k, f := range files {
		m[k] = &protobufs.AgentConfigObject{Body: f.Body, ContentType: f.ContentType}
	}
	h, _ := hex.DecodeString(intent.Hash(files))
	return &protobufs.AgentRemoteConfig{Config: &protobufs.AgentConfigMap{ConfigMap: m}, ConfigHash: h}
}

// Get returns a copy of what is known about uid.
func (s *Server) Get(uid string) (Agent, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	a := s.agents[uid]
	if a == nil {
		return Agent{}, false
	}
	c := *a
	c.Statuses = append([]string(nil), a.Statuses...)
	return c, true
}

// UIDs lists every UID that sent a description.
func (s *Server) UIDs() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for u := range s.agents {
		out = append(out, u)
	}
	return out
}

// Counts — refused logins, WebSocket attempts, all requests, duplicates.
func (s *Server) Counts() (refused, upgrades, requests, dups int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.Refused, s.Upgrades, len(s.Attempted), s.Dups
}

func (s *Server) onConnecting(r *http.Request) types.ConnectionResponse {
	s.mu.Lock()
	defer s.mu.Unlock()
	if r.Header.Get("Authorization") != "Bearer "+s.token {
		s.Refused++
		return types.ConnectionResponse{HTTPStatusCode: http.StatusUnauthorized}
	}
	ws := !strings.HasPrefix(r.Header.Get("Content-Type"), "application/x-protobuf")
	return types.ConnectionResponse{Accept: true, ConnectionCallbacks: types.ConnectionCallbacks{
		OnConnected: func(_ context.Context, c types.Connection) {
			if ws {
				s.set(func() { s.conns[c] = "" })
			}
		},
		OnMessage: func(_ context.Context, c types.Connection, m *protobufs.AgentToServer) *protobufs.ServerToAgent {
			return s.onMessage(c, ws, m, r.Header)
		},
		OnConnectionClose: func(c types.Connection) {
			s.set(func() {
				if a := s.agents[s.conns[c]]; a != nil {
					a.Connected = false
				}
				delete(s.conns, c)
			})
		},
	}}
}

func (s *Server) onMessage(c types.Connection, ws bool, m *protobufs.AgentToServer, h http.Header) *protobufs.ServerToAgent {
	s.mu.Lock()
	defer s.mu.Unlock()
	resp := &protobufs.ServerToAgent{InstanceUid: m.GetInstanceUid()}
	u, err := uuid.FromBytes(m.GetInstanceUid())
	if err != nil || s.reject != "" {
		resp.ErrorResponse = &protobufs.ServerErrorResponse{ErrorMessage: "scope_mismatch: " + s.reject}
		return resp
	}
	uid := u.String()
	if uid == s.dupUID {
		s.Dups++
		n, _ := uuid.NewV7()
		resp.AgentIdentification = &protobufs.AgentIdentification{NewInstanceUid: n[:]}
		return resp
	}
	a := s.agents[uid]
	if (a == nil || !a.Connected) && m.GetAgentDescription() == nil {
		resp.Flags = uint64(protobufs.ServerToAgentFlags_ServerToAgentFlags_ReportFullState)
		return resp
	}
	if a == nil {
		a = &Agent{}
		s.agents[uid] = a
	}
	a.Connected, a.Transport = true, "http"
	if ws {
		a.Transport = "ws"
		s.conns[c] = uid
	}
	a.Process, a.HostID = h.Get("Coremetry-Agent-Process"), h.Get("Coremetry-Host-Id")
	a.Messages++
	if d := m.GetAgentDescription(); d != nil {
		a.Description = map[string]string{}
		for _, kv := range append(d.GetIdentifyingAttributes(), d.GetNonIdentifyingAttributes()...) {
			a.Description[kv.GetKey()] = kv.GetValue().GetStringValue()
		}
	}
	if m.GetCapabilities() != 0 {
		a.Capabilities = m.GetCapabilities()
	}
	if m.GetHealth() != nil {
		a.Health = m.GetHealth()
	}
	if f := m.GetEffectiveConfig().GetConfigMap().GetConfigMap()["collector.yaml"]; f != nil {
		a.Effective, a.EffectiveCT = string(f.GetBody()), f.GetContentType()
	}
	if st := m.GetRemoteConfigStatus(); st != nil {
		a.Status = st
		a.Statuses = append(a.Statuses, strings.TrimPrefix(st.GetStatus().String(), "RemoteConfigStatuses_"))
	}
	if len(s.files) > 0 && hex.EncodeToString(a.Status.GetLastRemoteConfigHash()) != intent.Hash(s.files) {
		resp.RemoteConfig = offer(s.files)
	}
	return resp
}
