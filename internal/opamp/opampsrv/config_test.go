package opampsrv

import (
	"context"
	"encoding/hex"
	"encoding/json"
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

	"github.com/cilcenk/coremetry/internal/cache"
	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/opamp"
)

// ─── fakeStore: konfig tabloları ───

type fakeConfig struct {
	mu     sync.Mutex
	layers map[string]chstore.OpampConfigLayer
	bodies map[string]string
	revs   []chstore.OpampConfigRevision
	werr   error // yazma hatası
}

func (f *fakeConfig) WriteOpampConfigLayer(_ context.Context, l chstore.OpampConfigLayer) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.werr == nil {
		f.layers[l.ID] = l
	}
	return f.werr
}
func (f *fakeConfig) InsertOpampConfigRevision(_ context.Context, r chstore.OpampConfigRevision) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.revs = append([]chstore.OpampConfigRevision{r}, f.revs...)
	return nil
}
func (f *fakeConfig) ListOpampConfigRevisions(_ context.Context, id string) (out []chstore.OpampConfigRevision, _ error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, r := range f.revs {
		if r.LayerID == id {
			out = append(out, r)
		}
	}
	return out, nil
}

func (f *fakeConfig) OpampConfigTablesReady(context.Context) (bool, error) { return true, nil }
func (f *fakeConfig) ListOpampConfigLayers(_ context.Context, activeOnly bool) ([]chstore.OpampConfigLayer, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []chstore.OpampConfigLayer
	for _, l := range f.layers {
		if l.Active || !activeOnly {
			out = append(out, l)
		}
	}
	return out, nil
}
func (f *fakeConfig) LoadOpampBlobs(_ context.Context, hashes []string) (map[string]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := map[string]string{}
	for _, h := range hashes {
		if b, ok := f.bodies[h]; ok {
			out[h] = b
		}
	}
	return out, nil
}

// put — katmanı yazar (yayın bildirimi YOK); boş gövde → katman kalkar.
func (f *fakeConfig) put(t *testing.T, scope opamp.LayerScope, name string, sel opamp.Selector, body string) (string, uint32) {
	t.Helper()
	l, err := opamp.NewLayer(scope, name, sel)
	if err != nil {
		t.Fatal(err)
	}
	sj, _ := json.Marshal(l.Selector)
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.layers == nil {
		f.layers, f.bodies = map[string]chstore.OpampConfigLayer{}, map[string]string{}
	}
	row := chstore.OpampConfigLayer{ID: l.ID, Name: l.Name, Scope: string(scope), SelectorJSON: string(sj), FileKey: l.FileKey,
		Revision: f.layers[l.ID].Revision + 1, BodyHash: "hash:" + body, Active: body != ""}
	f.layers[l.ID] = row
	if body != "" {
		f.bodies[row.BodyHash] = body
	}
	return row.ID, row.Revision
}

// ─── sahte Coremetry ajanı (gerçek opamp-go istemcisi) ───

type winAgent struct {
	c   client.OpAMPClient
	uid uuid.UUID

	once sync.Once
	mu   sync.Mutex
	got  []map[string]string // alınan AgentConfigMap'ler
	hash []string
	ids  []string // sunucunun verdiği yeni UID'ler
}

// stop — opamp-go istemcisinde ikinci Stop sonsuza dek bekler.
func (w *winAgent) stop() { w.once.Do(func() { _ = w.c.Stop(context.Background()) }) }

func (w *winAgent) received() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return len(w.got)
}

func (w *winAgent) renamed() []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return append([]string(nil), w.ids...)
}

func (w *winAgent) last() map[string]string {
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(w.got) == 0 {
		return nil
	}
	return w.got[len(w.got)-1]
}

type winOpts struct {
	http   bool
	kind   string
	fleet  string
	uid    uuid.UUID
	noCaps bool
	proc   string // HeaderProcess
	host   string // host.id (başlık + description)
	name   string // host.name; boş = agentDescription'daki
	// answer — alınan konfige bildirilecek durum; nil = APPLIED + aynı hash.
	answer func(hash []byte) *protobufs.RemoteConfigStatus
	status *protobufs.RemoteConfigStatus // ajanın saklı durumu (yeniden bağlanma)
}

func startWin(t *testing.T, base string, o winOpts) *winAgent {
	t.Helper()
	if o.uid == uuid.Nil {
		o.uid, _ = uuid.NewV7()
	}
	if o.kind == "" {
		o.kind = opamp.WindowsAgentKind
	}
	w := &winAgent{uid: o.uid}
	url := strings.Replace(base, "http://", "ws://", 1) + Path
	if o.http {
		hc := client.NewHTTP(nil)
		hc.SetPollingInterval(50 * time.Millisecond)
		w.c, url = hc, base+Path
	} else {
		w.c = client.NewWebSocket(nil)
	}
	d := agentDescription(o.uid, testEnv)
	for _, a := range d.NonIdentifyingAttributes {
		if a.Key == "coremetry.agent.kind" {
			a.Value = kv("", o.kind).Value
		}
	}
	hdr := http.Header{"Authorization": []string{"Bearer " + testToken}}
	if o.proc != "" {
		hdr.Set(HeaderProcess, o.proc)
	}
	if o.host != "" {
		hdr.Set(HeaderHostID, o.host)
		for _, a := range d.NonIdentifyingAttributes {
			if a.Key == "host.id" {
				a.Value = kv("", o.host).Value
			}
		}
	}
	for _, a := range d.NonIdentifyingAttributes {
		if a.Key == "host.name" && o.name != "" {
			a.Value = kv("", o.name).Value
		}
	}
	if o.fleet != "" {
		d.NonIdentifyingAttributes = append(d.NonIdentifyingAttributes, kv("coremetry.fleet", o.fleet))
	}
	if err := w.c.SetAgentDescription(d); err != nil {
		t.Fatal(err)
	}
	if err := w.c.SetHealth(&protobufs.ComponentHealth{Healthy: true}); err != nil {
		t.Fatal(err)
	}
	caps := protobufs.AgentCapabilities_AgentCapabilities_ReportsStatus | protobufs.AgentCapabilities_AgentCapabilities_ReportsHealth |
		protobufs.AgentCapabilities_AgentCapabilities_ReportsHeartbeat
	if !o.noCaps {
		caps |= protobufs.AgentCapabilities_AgentCapabilities_AcceptsRemoteConfig | protobufs.AgentCapabilities_AgentCapabilities_ReportsRemoteConfig
	}
	ctx, cancel := context.WithCancel(context.Background())
	err := w.c.Start(ctx, ctypes.StartSettings{
		OpAMPServerURL: url, Header: hdr,
		InstanceUid: ctypes.InstanceUid(o.uid), Capabilities: caps, RemoteConfigStatus: o.status,
		Callbacks: ctypes.Callbacks{OnMessage: func(_ context.Context, m *ctypes.MessageData) {
			if m.AgentIdentification != nil {
				u, _ := uuid.FromBytes(m.AgentIdentification.NewInstanceUid)
				w.mu.Lock()
				w.ids = append(w.ids, u.String())
				w.mu.Unlock()
				// Gerçek ajan hemen yeni kimlikle bağlanır; opamp-go istemcisi
				// ise sonraki mesajını beklerdi.
				time.AfterFunc(20*time.Millisecond, func() {
					_ = w.c.SetHealth(&protobufs.ComponentHealth{Healthy: true, Status: "renamed"})
				})
			}
			if m.RemoteConfig == nil {
				return
			}
			files := map[string]string{}
			for k, f := range m.RemoteConfig.GetConfig().GetConfigMap() {
				files[k] = string(f.Body)
				if f.ContentType != opamp.IntentContentType {
					t.Errorf("content_type %q", f.ContentType)
				}
			}
			w.mu.Lock()
			w.got = append(w.got, files)
			w.hash = append(w.hash, hex.EncodeToString(m.RemoteConfig.ConfigHash))
			w.mu.Unlock()
			st := &protobufs.RemoteConfigStatus{LastRemoteConfigHash: m.RemoteConfig.ConfigHash,
				Status: protobufs.RemoteConfigStatuses_RemoteConfigStatuses_APPLIED}
			if o.answer != nil {
				st = o.answer(m.RemoteConfig.ConfigHash)
			}
			if st != nil {
				_ = w.c.SetRemoteConfigStatus(st)
			}
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { w.stop(); cancel() })
	return w
}

func (h *harness) state(uid uuid.UUID) (r chstore.OpampAgentRow) {
	r, _ = h.store.row(uid.String())
	return r
}

func (h *harness) connected(uid uuid.UUID) {
	h.t.Helper()
	h.waitFor("bağlı", func() bool { return h.state(uid).Connected })
}

// ─── testler ───

// Yayın → pub/sub → ≤ 1 sn'de ajanda; APPLIED satıra döner; Collector'a ve
// yeteneksiz ajana hiçbir şey gitmez.
func TestConfigPushedOnPublish(t *testing.T) {
	h := newHarness(t, Options{ConfigEvery: time.Hour})
	win := startWin(t, h.hs.URL, winOpts{fleet: "iis"})
	col := startWin(t, h.hs.URL, winOpts{kind: "collector"})
	old := startWin(t, h.hs.URL, winOpts{noCaps: true})
	for _, a := range []*winAgent{win, col, old} {
		h.connected(a.uid)
	}
	if win.received() != 0 {
		t.Fatal("katman yokken konfig gitti")
	}
	h.store.put(t, opamp.ScopeEnv, "", opamp.Selector{Env: "other-env"}, "agent: off\n")
	h.store.put(t, opamp.ScopeBase, "std", opamp.Selector{}, "collection_interval: 30s\n")
	id, rev := h.store.put(t, opamp.ScopeFleet, "", opamp.Selector{Fleet: "iis"}, "instrumentation: off\n")
	start := time.Now()
	if err := PublishConfig(context.Background(), h.cache, "testdb", id, rev); err != nil {
		t.Fatal(err)
	}
	h.waitFor("uygulandı", func() bool {
		r := h.state(win.uid)
		return r.ConfigStatus == "applied" && r.AppliedHash != "" && r.AppliedHash == r.DesiredHash
	})
	if d := time.Since(start); d > time.Second {
		t.Fatalf("yayın %s'de ulaştı", d)
	}
	got := win.last()
	if len(got) != 2 || got["10-base-std.yaml"] != "collection_interval: 30s\n" || got["40-fleet-iis.yaml"] != "instrumentation: off\n" {
		t.Fatalf("konfig: %v", got)
	}
	if win.received() != 1 || col.received() != 0 || old.received() != 0 {
		t.Fatalf("gönderim sayısı: win=%d collector=%d yeteneksiz=%d", win.received(), col.received(), old.received())
	}
	if h.state(col.uid).DesiredHash != "" {
		t.Fatal("Collector'a istenen konfig yazıldı")
	}
}

// Son katman kalkınca boş map değil açık varsayılan niyet gider.
func TestConfigLastLayerRemovedSendsDefault(t *testing.T) {
	h := newHarness(t, Options{ConfigEvery: 30 * time.Millisecond})
	h.store.put(t, opamp.ScopeEnv, "", opamp.Selector{Env: testEnv}, "agent: off\n")
	win := startWin(t, h.hs.URL, winOpts{})
	h.waitFor("ilk konfig", func() bool { return win.received() == 1 })
	h.store.put(t, opamp.ScopeEnv, "", opamp.Selector{Env: testEnv}, "")
	h.waitFor("varsayılan", func() bool { return win.received() == 2 })
	if got := win.last(); len(got) != 1 || got[opamp.DefaultIntentKey] != opamp.DefaultIntentBody {
		t.Fatalf("%v", got)
	}
}

// Redis yok (Noop) ve düz HTTP: bildirim olmadan uzlaştırma yakınsatır.
func TestConfigConvergesWithoutRedisOverHTTP(t *testing.T) {
	st := newFakeStore()
	st.tokens = []chstore.OpampToken{{ID: "tok1", TokenHash: opamp.HashAgentToken(testToken), ScopeEnv: testEnv}}
	h := &harness{t: t, store: st}
	noop, _ := cache.NewNoop()
	h.srv, h.hs = startPod(t, st, noop, "pod-a")
	win := startWin(t, h.hs.URL, winOpts{http: true})
	h.connected(win.uid)
	st.put(t, opamp.ScopeHost, "h", opamp.Selector{Env: testEnv, UID: win.uid.String()}, "agent: off\n")
	h.waitFor("uygulandı", func() bool { return h.state(win.uid).ConfigStatus == "applied" })
	if got := win.last(); got["80-host-"+win.uid.String()+".yaml"] != "agent: off\n" {
		t.Fatalf("%v", got)
	}
}

func startPod(t *testing.T, st *fakeStore, c cache.Cache, pod string) (*Server, *httptest.Server) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	s := New(st, c, staticLeader(true), Options{PodID: pod, DB: "testdb", FlushEvery: 10 * time.Millisecond, ConfigEvery: 50 * time.Millisecond, ProbeWait: 300 * time.Millisecond, ConfigSpread: -1})
	s.Start(ctx)
	hs := httptest.NewUnstartedServer(s.Handler())
	hs.Config.ConnContext = s.connCtx
	hs.Start()
	t.Cleanup(func() { hs.CloseClientConnections(); hs.Close(); cancel() })
	for i := 0; !s.tokensLoaded.Load(); i++ {
		if i > 500 {
			t.Fatal("token yükü")
		}
		time.Sleep(10 * time.Millisecond)
	}
	return s, hs
}

// Yayın anında pod ölür (bildirim hiç gitmedi): ajan başka pod'a bağlanınca
// yeni konfigi alır, önceki satırın istenen hash'i taşınır.
func TestConfigPodDiesDuringPublish(t *testing.T) {
	h := newHarness(t, Options{ConfigEvery: time.Hour})
	uid, _ := uuid.NewV7()
	h.store.put(t, opamp.ScopeEnv, "", opamp.Selector{Env: testEnv}, "agent: on\n")
	if err := h.srv.refreshConfig(context.Background()); err != nil {
		t.Fatal(err)
	}
	first := startWin(t, h.hs.URL, winOpts{uid: uid})
	h.waitFor("ilk konfig", func() bool { return h.state(uid).ConfigStatus == "applied" })
	applied := h.state(uid).AppliedHash

	h.store.put(t, opamp.ScopeEnv, "", opamp.Selector{Env: testEnv}, "agent: off\n") // yayın bildirimi yok
	first.stop()
	h.waitFor("koptu", func() bool { return !h.state(uid).Connected })

	_, hs := startPod(t, h.store, newPubsubMem(), "pod-b")
	raw, _ := hex.DecodeString(applied)
	second := startWin(t, hs.URL, winOpts{uid: uid, status: &protobufs.RemoteConfigStatus{LastRemoteConfigHash: raw,
		Status: protobufs.RemoteConfigStatuses_RemoteConfigStatuses_APPLIED}})
	h.waitFor("yeni konfig", func() bool {
		r := h.state(uid)
		return r.Pod == "pod-b" && r.ConfigStatus == "applied" && r.AppliedHash != applied && r.AppliedHash == r.DesiredHash
	})
	if second.last()["20-env-"+testEnv+".yaml"] != "agent: off\n" {
		t.Fatalf("%v", second.last())
	}
}

// Ajan reddederse FAILED + hata metni satıra ve olaya döner, konfig tekrar tekrar gönderilmez.
func TestConfigFailedIsReportedOnce(t *testing.T) {
	h := newHarness(t, Options{ConfigEvery: 20 * time.Millisecond})
	h.store.put(t, opamp.ScopeEnv, "", opamp.Selector{Env: testEnv}, "agent: on\n")
	win := startWin(t, h.hs.URL, winOpts{answer: func(hash []byte) *protobufs.RemoteConfigStatus {
		return &protobufs.RemoteConfigStatus{LastRemoteConfigHash: hash, ErrorMessage: "validate: x",
			Status: protobufs.RemoteConfigStatuses_RemoteConfigStatuses_FAILED}
	}})
	h.waitFor("failed", func() bool { return h.state(win.uid).ConfigStatus == "failed" })
	time.Sleep(200 * time.Millisecond)
	if n := win.received(); n != 1 {
		t.Fatalf("başarısız konfig %d kez gönderildi", n)
	}
	h.store.mu.Lock()
	defer h.store.mu.Unlock()
	for _, e := range h.store.events {
		if e.Kind == "config_status" && strings.Contains(e.DetailJSON, "validate: x") {
			return
		}
	}
	t.Fatal("hata metni olayda yok")
}

// Eski konfige dönen (APPLIED + başka hash) ajana bağlantı başına en çok maxSends.
func TestConfigRolledBackAgentIsNotLooped(t *testing.T) {
	h := newHarness(t, Options{ConfigEvery: 20 * time.Millisecond})
	h.store.put(t, opamp.ScopeEnv, "", opamp.Selector{Env: testEnv}, "agent: on\n")
	win := startWin(t, h.hs.URL, winOpts{answer: func([]byte) *protobufs.RemoteConfigStatus {
		return &protobufs.RemoteConfigStatus{LastRemoteConfigHash: []byte{1}, Status: protobufs.RemoteConfigStatuses_RemoteConfigStatuses_APPLIED}
	}})
	h.waitFor("durum", func() bool { return h.state(win.uid).ConfigStatus == "applied" })
	time.Sleep(150 * time.Millisecond)
	if win.received() != 1 {
		t.Fatalf("%d gönderim", win.received())
	}
	r := h.state(win.uid)
	if !opamp.RolledBack(opamp.ConfigStatus(r.ConfigStatus), r.DesiredHash, r.AppliedHash) {
		t.Fatalf("geri döndü görünmüyor: %+v", r)
	}
	a := h.srv.byUIDForTest(win.uid.String())
	a.mu.Lock()
	defer a.mu.Unlock()
	for i := 1; i < 10; i++ {
		_, _ = h.srv.offerLocked(a, time.Now().Add(time.Duration(i)*2*resendAfter))
	}
	if a.sends != maxSends {
		t.Fatalf("sends=%d", a.sends)
	}
}

func (s *Server) byUIDForTest(uid string) *agentState {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.byUID[uid]
}

// Gövdesi okunamayan katman: görüntü değişmez, ajana eksik konfig gitmez.
func TestConfigMissingBodyKeepsSnapshot(t *testing.T) {
	st := newFakeStore()
	st.put(t, opamp.ScopeBase, "a", opamp.Selector{}, "agent: on\n")
	s := New(st, newPubsubMem(), nil, Options{})
	if err := s.refreshConfig(context.Background()); err != nil {
		t.Fatal(err)
	}
	st.put(t, opamp.ScopeBase, "b", opamp.Selector{}, "agent: off\n")
	delete(st.bodies, "hash:agent: off\n")
	if err := s.refreshConfig(context.Background()); err == nil {
		t.Fatal("eksik gövde hata vermeli")
	}
	if got := s.config.Load(); len(got.layers) != 1 {
		t.Fatalf("görüntü değişti: %+v", got.layers)
	}
}
