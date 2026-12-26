package opampsrv

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/open-telemetry/opamp-go/client"
	ctypes "github.com/open-telemetry/opamp-go/client/types"
	"github.com/open-telemetry/opamp-go/protobufs"

	"github.com/cilcenk/coremetry/internal/cache/cachetest"
	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/opamp"
)

// ─── sahteler ───

type fakeStore struct {
	fakeConfig
	mu      sync.Mutex
	ready   bool
	tokens  []chstore.OpampToken
	rows    map[string]chstore.OpampAgentRow
	events  []chstore.OpampAgentEvent
	blobs   []chstore.OpampConfigBlob
	pods    []string
	offline []offlineCall
	forgets int
	profs   []*chstore.Profile
}

type offlineCall struct {
	pods       []string
	httpBefore time.Time
	reason     string
}

func (f *fakeStore) InsertProfile(_ context.Context, p *chstore.Profile) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.profs = append(f.profs, p)
	return nil
}

func newFakeStore() *fakeStore {
	return &fakeStore{ready: true, rows: map[string]chstore.OpampAgentRow{}}
}

func (f *fakeStore) OpampTablesReady(context.Context) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.ready, nil
}
func (f *fakeStore) ActiveOpampTokens(context.Context) ([]chstore.OpampToken, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]chstore.OpampToken(nil), f.tokens...), nil
}
func (f *fakeStore) LoadOpampAgent(_ context.Context, uid string) (chstore.OpampAgentRow, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	r, ok := f.rows[uid]
	return r, ok, nil
}
func (f *fakeStore) LoadOpampAgents(_ context.Context, uids []string) (map[string]chstore.OpampAgentRow, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := map[string]chstore.OpampAgentRow{}
	for _, u := range uids {
		if r, ok := f.rows[u]; ok {
			out[u] = r
		}
	}
	return out, nil
}
func (f *fakeStore) InsertOpampAgents(_ context.Context, rows []chstore.OpampAgentRow) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, r := range rows {
		if old, ok := f.rows[r.InstanceUID]; !ok || r.Version >= old.Version {
			f.rows[r.InstanceUID] = r
		}
	}
	return nil
}
func (f *fakeStore) InsertOpampEvents(_ context.Context, evs []chstore.OpampAgentEvent) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.events = append(f.events, evs...)
	return nil
}
func (f *fakeStore) InsertOpampBlobs(_ context.Context, b []chstore.OpampConfigBlob) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.blobs = append(f.blobs, b...)
	return nil
}
func (f *fakeStore) OpampConnectedPods(context.Context) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.pods...), nil
}
func (f *fakeStore) OpampMarkOffline(_ context.Context, pods []string, httpBefore time.Time, reason string) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.offline = append(f.offline, offlineCall{pods, httpBefore, reason})
	n := 0
	for uid, r := range f.rows {
		hit := false
		for _, p := range pods {
			if r.Connected && r.Transport == "ws" && r.Pod == p {
				hit = true
			}
		}
		if !httpBefore.IsZero() && r.Connected && r.Transport == "http" && r.LastSeen.Before(httpBefore) {
			hit = true
		}
		if hit {
			r.Connected = false
			r.Version++
			f.rows[uid] = r
			n++
		}
	}
	return n, nil
}

func (f *fakeStore) OpampMarkForgotten(_ context.Context, before time.Time) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.forgets++
	n := 0
	for uid, r := range f.rows {
		if !r.Connected && !r.Forgotten && r.LastSeen.Before(before) {
			r.Forgotten = true
			r.Version++
			f.rows[uid] = r
			n++
		}
	}
	return n, nil
}

func (f *fakeStore) row(uid string) (chstore.OpampAgentRow, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	r, ok := f.rows[uid]
	return r, ok
}

func (f *fakeStore) eventKinds(uid string) []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, e := range f.events {
		if e.InstanceUID == uid {
			out = append(out, e.Kind)
		}
	}
	return out
}

// pubsubMem — cachetest.Mem + süreç içi pub/sub.
type pubsubMem struct {
	*cachetest.Mem
	mu   sync.Mutex
	subs map[string][]chan []byte
}

func newPubsubMem() *pubsubMem {
	return &pubsubMem{Mem: cachetest.NewMem(), subs: map[string][]chan []byte{}}
}

func (p *pubsubMem) Publish(_ context.Context, ch string, msg []byte) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, c := range p.subs[ch] {
		select {
		case c <- msg:
		default:
		}
	}
	return nil
}

func (p *pubsubMem) Subscribe(ctx context.Context, ch string) (<-chan []byte, error) {
	c := make(chan []byte, 16)
	p.mu.Lock()
	p.subs[ch] = append(p.subs[ch], c)
	p.mu.Unlock()
	go func() {
		<-ctx.Done()
		p.mu.Lock()
		defer p.mu.Unlock()
		subs := p.subs[ch]
		for i, x := range subs {
			if x == c {
				p.subs[ch] = append(subs[:i], subs[i+1:]...)
			}
		}
		close(c)
	}()
	return c, nil
}

type staticLeader bool

func (l staticLeader) IsLeader() bool { return bool(l) }

const (
	testToken = "cma_00000000000000000000000000000000000000000000000000000000000000aa"
	testEnv   = "test-env"
)

type harness struct {
	t     *testing.T
	store *fakeStore
	cache *pubsubMem
	srv   *Server
	hs    *httptest.Server
	ctx   context.Context
}

func newHarness(t *testing.T, opt Options) *harness {
	t.Helper()
	st := newFakeStore()
	st.tokens = []chstore.OpampToken{{ID: "tok1", Name: "test", TokenHash: opamp.HashAgentToken(testToken), ScopeEnv: testEnv}}
	c := newPubsubMem()
	if opt.PodID == "" {
		opt.PodID = "pod-a"
	}
	opt.DB = "testdb"
	if opt.FlushEvery == 0 {
		opt.FlushEvery = 20 * time.Millisecond
	}
	if opt.ConfigSpread == 0 {
		opt.ConfigSpread = -1 // yayılmayı rollout_test.go sınar
	}
	ctx, cancel := context.WithCancel(context.Background())
	s := New(st, c, staticLeader(true), opt)
	s.Start(ctx)
	hs := httptest.NewUnstartedServer(s.Handler())
	hs.Config.ConnContext = s.connCtx
	hs.Start()
	t.Cleanup(func() {
		hs.CloseClientConnections()
		hs.Close()
		cancel()
	})
	h := &harness{t: t, store: st, cache: c, srv: s, hs: hs, ctx: ctx}
	h.waitFor("token yükü", func() bool { return s.tokensLoaded.Load() })
	return h
}

func (h *harness) waitFor(what string, cond func() bool) time.Duration {
	h.t.Helper()
	start := time.Now()
	for time.Since(start) < 5*time.Second {
		if cond() {
			return time.Since(start)
		}
		time.Sleep(5 * time.Millisecond)
	}
	h.t.Fatalf("zaman aşımı: %s", what)
	return 0
}

func kv(k, v string) *protobufs.KeyValue {
	return &protobufs.KeyValue{Key: k, Value: &protobufs.AnyValue{Value: &protobufs.AnyValue_StringValue{StringValue: v}}}
}

func agentDescription(uid uuid.UUID, env string) *protobufs.AgentDescription {
	return &protobufs.AgentDescription{
		IdentifyingAttributes: []*protobufs.KeyValue{
			kv("service.name", "otelcol-contrib"), kv("service.version", "0.0.1"), kv("service.instance.id", uid.String()),
		},
		NonIdentifyingAttributes: []*protobufs.KeyValue{
			kv("os.type", "linux"), kv("host.arch", "arm64"), kv("host.name", "host-a"), kv("os.description", "test"),
			kv("deployment.environment.name", env), kv("coremetry.agent.kind", "collector"), kv("host.id", "hid-1"),
		},
	}
}

type agentOpts struct {
	http   bool
	token  string
	env    string
	uid    uuid.UUID
	onErr  func(*protobufs.ServerErrorResponse)
	newUID chan []byte
}

func (h *harness) startAgent(o agentOpts) (client.OpAMPClient, uuid.UUID) {
	h.t.Helper()
	if o.token == "" {
		o.token = testToken
	}
	if o.env == "" {
		o.env = testEnv
	}
	if o.uid == uuid.Nil {
		o.uid, _ = uuid.NewV7()
	}
	var c client.OpAMPClient
	url := strings.Replace(h.hs.URL, "http://", "ws://", 1) + Path
	if o.http {
		c = client.NewHTTP(nil)
		url = h.hs.URL + Path
	} else {
		c = client.NewWebSocket(nil)
	}
	if err := c.SetAgentDescription(agentDescription(o.uid, o.env)); err != nil {
		h.t.Fatal(err)
	}
	if err := c.SetHealth(&protobufs.ComponentHealth{Healthy: true}); err != nil {
		h.t.Fatal(err)
	}
	hb := 30 * time.Second
	poll := 100 * time.Millisecond
	settings := ctypes.StartSettings{
		OpAMPServerURL: url,
		Header:         http.Header{"Authorization": []string{"Bearer " + o.token}},
		InstanceUid:    ctypes.InstanceUid(o.uid),
		Capabilities: protobufs.AgentCapabilities_AgentCapabilities_ReportsStatus |
			protobufs.AgentCapabilities_AgentCapabilities_ReportsHealth |
			protobufs.AgentCapabilities_AgentCapabilities_ReportsEffectiveConfig |
			protobufs.AgentCapabilities_AgentCapabilities_ReportsHeartbeat,
		HeartbeatInterval: &hb,
		Callbacks: ctypes.Callbacks{
			GetEffectiveConfig: func(context.Context) (*protobufs.EffectiveConfig, error) {
				return &protobufs.EffectiveConfig{ConfigMap: &protobufs.AgentConfigMap{ConfigMap: map[string]*protobufs.AgentConfigObject{
					"": {Body: []byte("receivers: {}\n"), ContentType: "text/yaml"},
				}}}, nil
			},
			OnError: func(_ context.Context, e *protobufs.ServerErrorResponse) {
				if o.onErr != nil {
					o.onErr(e)
				}
			},
			OnMessage: func(_ context.Context, m *ctypes.MessageData) {
				if m.AgentIdentification != nil && o.newUID != nil {
					o.newUID <- m.AgentIdentification.NewInstanceUid
				}
			},
		},
	}
	if o.http {
		c.(interface{ SetPollingInterval(time.Duration) }).SetPollingInterval(poll)
	}
	if err := c.Start(h.ctx, settings); err != nil {
		h.t.Fatal(err)
	}
	return c, o.uid
}

// ─── testler ───

func TestWSConnectRegistersAndDisconnectWithin1s(t *testing.T) {
	h := newHarness(t, Options{})
	c, uid := h.startAgent(agentOpts{})
	key := uid.String()
	took := h.waitFor("bağlı satır", func() bool { r, ok := h.store.row(key); return ok && r.Connected })
	r, _ := h.store.row(key)
	if r.Env != testEnv || r.AgentKind != "collector" || r.Transport != "ws" || r.Pod != "pod-a" || r.TokenID != "tok1" ||
		r.Health != 1 || r.EffectiveHash == "" || r.FirstSeen.IsZero() || r.ServiceName != "otelcol-contrib" {
		t.Fatalf("satır eksik: %+v", r)
	}
	t.Logf("envanter satırı %s'de", took)

	start := time.Now()
	if err := c.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
	h.waitFor("kopma", func() bool { r, _ := h.store.row(key); return !r.Connected })
	if d := time.Since(start); d > time.Second {
		t.Fatalf("kopma %s'de göründü, ≤ 1 sn beklenir", d)
	}
	kinds := strings.Join(h.store.eventKinds(key), ",")
	if !strings.HasPrefix(kinds, "connected") || !strings.Contains(kinds, "disconnected") {
		t.Fatalf("olaylar: %s", kinds)
	}
	h.store.mu.Lock()
	nb := len(h.store.blobs)
	h.store.mu.Unlock()
	if nb != 1 {
		t.Fatalf("efektif konfig gövdesi bir kez yazılmalı, %d", nb)
	}
}

func TestHTTPTransportRegisters(t *testing.T) {
	h := newHarness(t, Options{})
	c, uid := h.startAgent(agentOpts{http: true})
	defer func() { _ = c.Stop(context.Background()) }()
	h.waitFor("http satırı", func() bool { r, ok := h.store.row(uid.String()); return ok && r.Connected && r.Transport == "http" })
}

// Windows ajanı taşımayı kendisi seçer: HTTP → WS → (WS kesildi) → HTTP.
// Dönüşte satır hemen yeniden "bağlı, http" olmalı; eski HTTP kaydı kalırsa
// bir sonraki last_seen kovasına (5 dk) dek çevrimdışı görünür.
func TestTransportSwitchReregisters(t *testing.T) {
	h := newHarness(t, Options{})
	is := func(connected bool, tr string, uid uuid.UUID) func() bool {
		return func() bool {
			r, ok := h.store.row(uid.String())
			return ok && r.Connected == connected && r.Transport == tr
		}
	}
	c, uid := h.startAgent(agentOpts{http: true})
	h.waitFor("http satırı", is(true, "http", uid))
	_ = c.Stop(context.Background())
	c, _ = h.startAgent(agentOpts{uid: uid})
	h.waitFor("ws satırı", is(true, "ws", uid))
	_ = c.Stop(context.Background())
	h.waitFor("ws kapandı", is(false, "ws", uid))
	c, _ = h.startAgent(agentOpts{http: true, uid: uid})
	defer func() { _ = c.Stop(context.Background()) }()
	h.waitFor("yeniden http", is(true, "http", uid))
}

func TestBadTokenRejected(t *testing.T) {
	h := newHarness(t, Options{})
	c, uid := h.startAgent(agentOpts{token: "cma_ffff"})
	defer func() { _ = c.Stop(context.Background()) }()
	h.waitFor("401", func() bool { return h.srv.stats.RejectedAuth.Load() > 0 })
	if _, ok := h.store.row(uid.String()); ok {
		t.Fatal("geçersiz token'la satır yazıldı")
	}
}

func TestScopeMismatchRejected(t *testing.T) {
	h := newHarness(t, Options{})
	errs := make(chan string, 4)
	c, uid := h.startAgent(agentOpts{env: "other-env", onErr: func(e *protobufs.ServerErrorResponse) {
		select {
		case errs <- e.ErrorMessage:
		default:
		}
	}})
	defer func() { _ = c.Stop(context.Background()) }()
	select {
	case msg := <-errs:
		if !strings.Contains(msg, "scope_mismatch") {
			t.Fatalf("hata: %s", msg)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("ServerErrorResponse gelmedi")
	}
	time.Sleep(time.Second)
	if _, ok := h.store.row(uid.String()); ok {
		t.Fatal("kapsam dışı ajan için satır yazıldı")
	}
	// Reddedilen bağlantı açık tutulur: istemci yeniden bağlanma döngüsüne girmez.
	if n := h.srv.stats.Accepted.Load(); n != 1 {
		t.Fatalf("reddedilen ajan 1 sn'de %d kez bağlandı, 1 beklenir", n)
	}
	if k := h.store.eventKinds(uid.String()); len(k) == 0 || k[0] != "rejected" {
		t.Fatalf("rejected olayı yok: %v", k)
	}
}

func TestRevokedTokenDropsWithin1s(t *testing.T) {
	h := newHarness(t, Options{TokenRefresh: time.Hour})
	c, uid := h.startAgent(agentOpts{})
	defer func() { _ = c.Stop(context.Background()) }()
	key := uid.String()
	h.waitFor("bağlı", func() bool { r, ok := h.store.row(key); return ok && r.Connected })

	h.store.mu.Lock()
	h.store.tokens = nil // CH'de tombstone
	h.store.mu.Unlock()
	start := time.Now()
	if err := PublishRevoke(context.Background(), h.cache, "testdb", "tok1"); err != nil {
		t.Fatal(err)
	}
	h.waitFor("iptal kopması", func() bool { r, _ := h.store.row(key); return !r.Connected })
	if d := time.Since(start); d > time.Second {
		t.Fatalf("iptal %s'de koparttı, ≤ 1 sn beklenir", d)
	}
	h.store.mu.Lock()
	var reason string
	for _, e := range h.store.events {
		if e.InstanceUID == key && e.Kind == "disconnected" {
			reason = e.DetailJSON
		}
	}
	h.store.mu.Unlock()
	if !strings.Contains(reason, "token_revoked") {
		t.Fatalf("kopma nedeni: %s", reason)
	}
}

func TestDuplicateUIDGetsNewInstanceUID(t *testing.T) {
	h := newHarness(t, Options{})
	c1, uid := h.startAgent(agentOpts{})
	defer func() { _ = c1.Stop(context.Background()) }()
	h.waitFor("ilk bağlantı", func() bool { r, ok := h.store.row(uid.String()); return ok && r.Connected })
	got := make(chan []byte, 1)
	c2, _ := h.startAgent(agentOpts{uid: uid, newUID: got})
	defer func() { _ = c2.Stop(context.Background()) }()
	select {
	case b := <-got:
		u, err := opamp.ParseInstanceUID(b)
		if err != nil || u.String() == uid.String() || !u.V7() {
			t.Fatalf("yeni UID geçersiz: %v %s", err, u)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("new_instance_uid gelmedi")
	}
	if h.srv.stats.Duplicates.Load() == 0 {
		t.Fatal("duplicate sayılmadı")
	}
}

func TestSchemaGate503(t *testing.T) {
	st := newFakeStore()
	st.ready = false
	s := New(st, newPubsubMem(), staticLeader(true), Options{PodID: "p", DB: "d"})
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, Path, nil))
	if w.Code != http.StatusServiceUnavailable || w.Header().Get("Retry-After") != "60" {
		t.Fatalf("kod %d, Retry-After %q", w.Code, w.Header().Get("Retry-After"))
	}
	w = httptest.NewRecorder()
	s.Handler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/livez", nil))
	if w.Code != 200 {
		t.Fatalf("/livez %d", w.Code)
	}
}

func TestNotLoadedTokens503AndCapBusy(t *testing.T) {
	st := newFakeStore()
	s := New(st, newPubsubMem(), staticLeader(true), Options{PodID: "p", DB: "d", MaxConns: 1, AcceptRate: 1, AcceptBurst: 1})
	r := httptest.NewRequest(http.MethodGet, Path, nil)
	r.Header.Set("Authorization", "Bearer "+testToken)
	if resp := s.onConnecting(r); resp.Accept || resp.HTTPStatusCode != 503 {
		t.Fatalf("token yüklenmeden kabul: %+v", resp)
	}
	st.tokens = []chstore.OpampToken{{ID: "t", TokenHash: opamp.HashAgentToken(testToken), ScopeEnv: "e"}}
	if err := s.refreshTokens(context.Background()); err != nil {
		t.Fatal(err)
	}
	s.tokensLoaded.Store(true)
	if resp := s.onConnecting(r); !resp.Accept {
		t.Fatalf("ilk bağlantı reddedildi: %+v", resp)
	}
	// kova boş → 503 + Retry-After
	if resp := s.onConnecting(r); resp.Accept || resp.HTTPStatusCode != 503 || resp.HTTPResponseHeader["Retry-After"] == "" {
		t.Fatalf("hız tavanı: %+v", resp)
	}
	// HTTP poll hız / bağlantı tavanına girmez
	hr := httptest.NewRequest(http.MethodPost, Path, nil)
	hr.Header.Set("Authorization", "Bearer "+testToken)
	hr.Header.Set("Content-Type", "application/x-protobuf")
	if resp := s.onConnecting(hr); !resp.Accept {
		t.Fatalf("HTTP poll reddedildi: %+v", resp)
	}
}

func TestSweeperMarksDeadPodOffline(t *testing.T) {
	st := newFakeStore()
	c := newPubsubMem()
	now := time.Now()
	st.rows["a"] = chstore.OpampAgentRow{InstanceUID: "a", Connected: true, Transport: "ws", Pod: "pod-dead", Version: 1}
	st.rows["b"] = chstore.OpampAgentRow{InstanceUID: "b", Connected: true, Transport: "ws", Pod: "pod-live", Version: 1}
	st.rows["c"] = chstore.OpampAgentRow{InstanceUID: "c", Connected: true, Transport: "ws", Pod: "pod-self", Version: 1}
	st.rows["h"] = chstore.OpampAgentRow{InstanceUID: "h", Connected: true, Transport: "http", Pod: "x", LastSeen: now.Add(-time.Hour), Version: 1}
	st.pods = []string{"pod-dead", "pod-live", "pod-self"}
	_ = c.Set(context.Background(), LeaseKey("d", "pod-live"), []byte("1"), 30*time.Second)
	s := New(st, c, staticLeader(true), Options{PodID: "pod-self", DB: "d"})
	if err := s.sweep(context.Background()); err != nil {
		t.Fatal(err)
	}
	for uid, want := range map[string]bool{"a": false, "b": true, "c": true, "h": false} {
		if r := st.rows[uid]; r.Connected != want {
			t.Errorf("%s connected=%v, beklenen %v", uid, r.Connected, want)
		}
	}
	if len(st.offline) == 0 || strings.Join(st.offline[0].pods, ",") != "pod-dead" || st.offline[0].reason != "pod_lease_expired" {
		t.Fatalf("çağrı: %+v", st.offline)
	}
}

// TestSweeperForgetsAfter7Days — S1: 7 gün görülmeyen bağlantısız satır
// forgotten; bağlı ya da yakın zamanda görülen satır değişmez; tarama saatte
// bir koşar.
func TestSweeperForgetsAfter7Days(t *testing.T) {
	st := newFakeStore()
	c := newPubsubMem()
	now := time.Now()
	st.rows["old"] = chstore.OpampAgentRow{InstanceUID: "old", Transport: "ws", LastSeen: now.Add(-8 * 24 * time.Hour), Version: 1}
	st.rows["recent"] = chstore.OpampAgentRow{InstanceUID: "recent", Transport: "ws", LastSeen: now.Add(-6 * 24 * time.Hour), Version: 1}
	st.rows["live"] = chstore.OpampAgentRow{InstanceUID: "live", Connected: true, Transport: "ws", Pod: "pod-self", LastSeen: now.Add(-9 * 24 * time.Hour), Version: 1}
	st.pods = []string{"pod-self"}
	s := New(st, c, staticLeader(true), Options{PodID: "pod-self", DB: "d"})
	clock := now
	s.now = func() time.Time { return clock }
	if err := s.sweep(context.Background()); err != nil {
		t.Fatal(err)
	}
	for uid, want := range map[string]bool{"old": true, "recent": false, "live": false} {
		if r := st.rows[uid]; r.Forgotten != want {
			t.Errorf("%s forgotten=%v, beklenen %v", uid, r.Forgotten, want)
		}
	}
	clock = clock.Add(10 * time.Second)
	_ = s.sweep(context.Background())
	if st.forgets != 1 {
		t.Fatalf("forgotten taraması saatte bir koşmalı, %d kez koştu", st.forgets)
	}
	clock = clock.Add(forgetEvery)
	_ = s.sweep(context.Background())
	if st.forgets != 2 {
		t.Fatalf("bir saat sonra yeniden koşmalı, %d", st.forgets)
	}
}

// TestKilledPodOfflineWithin60s — kira TTL'i (30 sn) + süpürücü aralığı
// (10 sn) ≤ 60 sn: kira anahtarı düştükten sonraki ilk süpürmede kapanır.
func TestKilledPodOfflineWithin60s(t *testing.T) {
	st := newFakeStore()
	c := newPubsubMem()
	st.rows["a"] = chstore.OpampAgentRow{InstanceUID: "a", Connected: true, Transport: "ws", Pod: "pod-killed", Version: 1}
	st.pods = []string{"pod-killed"}
	opt := Options{PodID: "pod-self", DB: "d"}.Defaults()
	_ = c.Set(context.Background(), LeaseKey("d", "pod-killed"), []byte("1"), opt.LeaseTTL) // son yenileme t=0
	s := New(st, c, staticLeader(true), opt)
	var offlineAt time.Duration
	for at := time.Duration(0); at <= 60*time.Second; at += opt.SweepEvery {
		if at > 0 {
			c.Advance(opt.SweepEvery)
		}
		if err := s.sweep(context.Background()); err != nil {
			t.Fatal(err)
		}
		if !st.rows["a"].Connected {
			offlineAt = at
			break
		}
	}
	if offlineAt == 0 || offlineAt > 60*time.Second {
		t.Fatalf("öldürülen pod'un ajanı 60 sn içinde çevrimdışı olmadı (%s)", offlineAt)
	}
	t.Logf("çevrimdışı: t=%s (kira TTL %s, süpürme %s)", offlineAt, opt.LeaseTTL, opt.SweepEvery)
}

func TestTokenBucket(t *testing.T) {
	b := newTokenBucket(10, 2)
	t0 := time.Unix(0, 0)
	got := []bool{b.allow(t0), b.allow(t0), b.allow(t0)}
	if !got[0] || !got[1] || got[2] {
		t.Fatalf("kova kapasitesi 2: %v", got)
	}
	if !b.allow(t0.Add(100 * time.Millisecond)) {
		t.Fatal("100 ms'de 1 jeton dolmalı")
	}
}

// TestSeenBucketSpread — kova sınırları UID'lere yayılır: 1000 ajandan hiçbir
// 30 sn'lik pencerede %20'den fazlası kova değiştirmez (ortak sınır olsa %100).
func TestSeenBucketSpread(t *testing.T) {
	base := time.Unix(1_800_000_000, 0)
	var uids []string
	for i := 0; i < 1000; i++ {
		u, _ := uuid.NewV7()
		uids = append(uids, u.String())
	}
	for w := 0; w < 10; w++ {
		from, to := base.Add(time.Duration(w*30)*time.Second), base.Add(time.Duration(w*30+30)*time.Second)
		n := 0
		for _, u := range uids {
			if seenBucket(u, from) != seenBucket(u, to) {
				n++
			}
		}
		if n > 200 {
			t.Fatalf("pencere %d: %d/1000 ajan aynı anda kova değiştirdi", w, n)
		}
	}
	first, again := seenBucket(uids[0], base), seenBucket(uids[0], base)
	if first != again {
		t.Fatal("deterministik değil")
	}
}
