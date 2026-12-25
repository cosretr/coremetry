package opampsrv

import (
	"context"
	"encoding/hex"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/open-telemetry/opamp-go/protobufs"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/opamp"
)

// heldAgent — bağlı, ilk ayarını almış yönetilen ajan; ağ yok, saat elde.
type heldAgent struct {
	t  *testing.T
	s  *Server
	st *fakeStore
	a  *agentState
	at time.Time
}

func newHeld(t *testing.T, transport string) *heldAgent {
	t.Helper()
	st := newFakeStore()
	st.put(t, opamp.ScopeEnv, "", opamp.Selector{Env: testEnv}, "collection_interval: 30s\n")
	h := &heldAgent{t: t, st: st, s: New(st, newPubsubMem(), nil, Options{}), at: time.Now()}
	uid, _ := uuid.NewV7()
	h.a = &agentState{uid: uid.String(), registered: true, row: chstore.OpampAgentRow{InstanceUID: uid.String(), Env: testEnv, Fleet: "iis",
		Transport: transport, AgentKind: opamp.WindowsAgentKind, Capabilities: uint64(
			protobufs.AgentCapabilities_AgentCapabilities_AcceptsRemoteConfig | protobufs.AgentCapabilities_AgentCapabilities_ReportsRemoteConfig)}}
	if h.offer() == nil {
		t.Fatal("bağlantının ilk ayarı bekletildi")
	}
	h.applied()
	return h
}

func (h *heldAgent) offer() *protobufs.AgentRemoteConfig {
	h.t.Helper()
	if err := h.s.refreshConfig(context.Background()); err != nil {
		h.t.Fatal(err)
	}
	h.a.mu.Lock()
	defer h.a.mu.Unlock()
	rc, _ := h.s.offerLocked(h.a, h.at)
	return rc
}

func (h *heldAgent) applied() {
	h.a.row.AppliedHash, h.a.row.ConfigStatus = h.a.row.DesiredHash, "applied"
}

func (h *heldAgent) put(scope opamp.LayerScope, body string) {
	h.t.Helper()
	sel := map[opamp.LayerScope]opamp.Selector{opamp.ScopeEnv: {Env: testEnv}, opamp.ScopeFleet: {Fleet: "iis"},
		opamp.ScopeHost: {Env: testEnv, UID: h.a.uid}, opamp.ScopeBase: {}}[scope]
	h.st.put(h.t, scope, "std", sel, body)
}

func (h *heldAgent) state() opamp.ConfigState {
	_, want := opamp.DesiredConfig(h.s.config.Load().layers, opamp.Target{Env: testEnv, Fleet: "iis", UID: h.a.uid}, true)
	return opamp.DeriveConfigState(want, opamp.HealthInput{Now: h.at, ConfigStatus: opamp.ConfigStatus(h.a.row.ConfigStatus),
		ConfigStatusSince: h.a.row.ConfigStatusAt, DesiredHash: h.a.row.DesiredHash, AppliedHash: h.a.row.AppliedHash})
}

func TestRolloutScopes(t *testing.T) {
	for _, c := range []struct {
		name  string
		scope opamp.LayerScope
		body  string
		held  bool
	}{
		{"ortam", opamp.ScopeEnv, "collection_interval: 60s\n", true},
		{"fleet", opamp.ScopeFleet, "collection_interval: 60s\n", true},
		{"genel", opamp.ScopeBase, "instrumentation: off\n", true},
		{"ortam katmanı kalktı", opamp.ScopeEnv, "", true},
		{"tek sunucu", opamp.ScopeHost, "collection_interval: 60s\n", false},
		{"ajanı kapat", opamp.ScopeHost, "agent: off\n", false},
		{"ortam kapatması", opamp.ScopeEnv, "agent: off\n", false},
		{"fleet kapatması", opamp.ScopeFleet, "agent: off\ncollection_interval: 60s\n", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := newHeld(t, "ws")
			h.put(c.scope, c.body)
			if held := h.offer() == nil; held != c.held {
				t.Fatalf("bekletildi=%v", held)
			}
			if !c.held {
				return
			}
			if st := h.state(); st != opamp.ConfigStatePending {
				t.Fatalf("beklerken durum %q", st)
			}
			until := h.a.holdUntil
			if d := until.Sub(h.at); d <= 0 || d > time.Minute {
				t.Fatalf("gecikme %s", d)
			}
			h.at = until.Add(-time.Millisecond)
			if h.offer() != nil {
				t.Fatal("erken gitti")
			}
			h.at = until
			if h.offer() == nil {
				t.Fatal("süresi dolunca gitmedi")
			}
			if st := h.state(); st != opamp.ConfigStateApplying {
				t.Fatalf("gönderilince durum %q", st)
			}
		})
	}
}

// Kapatılmış ajanın ortamdan açılması yayılır, düğmeyle açılması beklemez.
func TestRolloutSwitchOn(t *testing.T) {
	h := newHeld(t, "ws")
	h.put(opamp.ScopeHost, "agent: off\n")
	if h.offer() == nil {
		t.Fatal("kapatma bekledi")
	}
	h.applied()
	h.put(opamp.ScopeHost, "agent: on\n")
	if h.offer() == nil {
		t.Fatal("açma bekledi")
	}
}

// Beklerken gelen yeni yayın: eskisi hiç gitmez, süre baştan başlamaz; araya
// giren kapatma ya da host yayını beklemeyi bitirir ve bekleyeni de taşır.
func TestRolloutNewerConfigWins(t *testing.T) {
	h := newHeld(t, "ws")
	h.put(opamp.ScopeEnv, "collection_interval: 60s\n")
	h.offer()
	until := h.a.holdUntil
	h.at = h.at.Add(until.Sub(h.at) / 2)
	h.put(opamp.ScopeEnv, "collection_interval: 90s\n")
	if h.offer() != nil || !h.a.holdUntil.Equal(until) {
		t.Fatalf("süre değişti: %s → %s", until, h.a.holdUntil)
	}
	h.at = until
	rc := h.offer()
	if got := string(rc.GetConfig().GetConfigMap()["20-env-"+testEnv+".yaml"].GetBody()); got != "collection_interval: 90s\n" {
		t.Fatalf("giden %q", got)
	}
	h.applied()

	h.put(opamp.ScopeEnv, "collection_interval: 60s\n")
	if h.offer() != nil {
		t.Fatal("bekletilmedi")
	}
	h.put(opamp.ScopeHost, "agent: off\n")
	if rc = h.offer(); len(rc.GetConfig().GetConfigMap()) != 2 || !h.a.holdUntil.IsZero() {
		t.Fatalf("araya giren host yayını: %v", rc)
	}
	h.applied()
	h.at = h.at.Add(time.Hour)
	if h.offer() != nil {
		t.Fatal("eski bekleyen sonradan gitti")
	}
}

// Yayın beklerken geri alınırsa ajana hiçbir şey gitmez.
func TestRolloutWithdrawnWhileWaiting(t *testing.T) {
	h := newHeld(t, "ws")
	h.put(opamp.ScopeEnv, "collection_interval: 60s\n")
	h.offer()
	h.put(opamp.ScopeEnv, "collection_interval: 30s\n")
	h.at = h.at.Add(time.Hour)
	if h.offer() != nil || !h.a.holdUntil.IsZero() || h.state() != opamp.ConfigStateApplied {
		t.Fatalf("durum %q", h.state())
	}
}

// "Geri al" beklemez, araya giren bekleyeni de bitirir; sonraki olağan yayın
// yine yayılır. Kaynağı geçmiş satırı değil katman satırıdır (LastAction).
func TestRolloutUndoIsImmediate(t *testing.T) {
	h := newHeld(t, "ws")
	undo := func(body string) {
		h.put(opamp.ScopeEnv, body)
		h.st.mu.Lock()
		defer h.st.mu.Unlock()
		for id, r := range h.st.layers {
			r.LastAction = RevisionRollback
			h.st.layers[id] = r
		}
	}
	h.put(opamp.ScopeEnv, "collection_interval: 60s\n")
	h.offer()
	h.at = h.a.holdUntil
	if h.offer() == nil {
		t.Fatal("yayın gitmedi")
	}
	h.applied()
	undo("collection_interval: 30s\n")
	if h.offer() == nil {
		t.Fatal("geri alma bekletildi")
	}
	h.applied()
	undo("collection_interval: 45s\n") // art arda ikinci geri alma
	if h.offer() == nil {
		t.Fatal("ikinci geri alma bekletildi")
	}
	h.applied()
	h.put(opamp.ScopeFleet, "collection_interval: 90s\n")
	if h.offer() != nil {
		t.Fatal("eski geri alma sonraki yayını da beklemesiz yaptı")
	}
}

// İki katman geri alınmışken birine yapılan olağan yayın ya da kaldırma yeni
// bir geri alma değildir: yayılma atlanmaz.
func TestRolloutOrdinaryPublishAfterTwoUndos(t *testing.T) {
	for name, body := range map[string]string{"yayın": "collection_interval: 90s\n", "kaldırma": ""} {
		t.Run(name, func(t *testing.T) {
			h := newHeld(t, "ws")
			h.put(opamp.ScopeFleet, "instrumentation: off\n")
			h.st.mu.Lock()
			for id, r := range h.st.layers {
				r.LastAction = RevisionRollback
				h.st.layers[id] = r
			}
			h.st.mu.Unlock()
			if h.offer() == nil {
				t.Fatal("geri alma bekletildi")
			}
			h.applied()
			h.put(opamp.ScopeEnv, body)
			if h.offer() != nil {
				t.Fatal("olağan değişiklik yayılmayı atladı")
			}
		})
	}
}

// Geride kalmış kopyadan okuma eldeki yeni ayarı ezmez; süre dolunca kabul edilir.
func TestRefreshConfigKeepsNewerRevision(t *testing.T) {
	h := newHeld(t, "ws")
	h.st.mu.Lock()
	old := make(map[string]chstore.OpampConfigLayer, len(h.st.layers))
	for id, r := range h.st.layers {
		old[id] = r
	}
	h.st.mu.Unlock()
	h.put(opamp.ScopeEnv, "agent: off\n")
	if h.offer() == nil {
		t.Fatal("kapatma gitmedi")
	}
	seen := h.s.config.Load()
	h.st.mu.Lock()
	h.st.layers = old
	h.st.mu.Unlock()
	if err := h.s.refreshConfig(context.Background()); err == nil || h.s.config.Load() != seen {
		t.Fatalf("eski okuma kabul edildi (err=%v)", err)
	}
	aged := *seen
	aged.at = time.Now().Add(-staleKeep)
	h.s.config.Store(&aged)
	if err := h.s.refreshConfig(context.Background()); err != nil {
		t.Fatalf("süre dolduğu halde reddedildi: %v", err)
	}
}

// Pay ajana göre sabit, aralığa yayılmış; HTTP ajanı poll'uyla birlikte de
// aralığı aşmaz.
func TestRolloutDelaySpreads(t *testing.T) {
	s := New(newFakeStore(), newPubsubMem(), nil, Options{})
	buckets := make([]int, 6)
	for range 6000 {
		uid, _ := uuid.NewV7()
		a := &agentState{uid: uid.String(), row: chstore.OpampAgentRow{Transport: "ws"}}
		d := s.rolloutDelay(a)
		if d < 0 || d >= time.Minute || d != s.rolloutDelay(a) {
			t.Fatalf("%s", d)
		}
		buckets[d/(10*time.Second)]++
		a.row.Transport = "http"
		if d := s.rolloutDelay(a); d < 0 || d+s.opt.HTTPPoll > time.Minute {
			t.Fatalf("http %s", d)
		}
	}
	for _, n := range buckets {
		if n < 800 || n > 1200 {
			t.Fatalf("dağılım %v", buckets)
		}
	}
}

// Gerçek bağlantılar: bekletilen WS ajanı uzlaştırma tik'ini beklemeden
// sırası gelince alır; beklerken kopan ajan başka pod'da hemen alır.
func TestRolloutOverTheWire(t *testing.T) {
	h := newHarness(t, Options{ConfigEvery: time.Hour, ConfigSpread: 1500 * time.Millisecond})
	var wins []*winAgent
	for range 8 {
		w := startWin(t, h.hs.URL, winOpts{})
		h.connected(w.uid)
		wins = append(wins, w)
	}
	id, rev := h.store.put(t, opamp.ScopeEnv, "", opamp.Selector{Env: testEnv}, "collection_interval: 30s\n")
	if err := PublishConfig(context.Background(), h.cache, "testdb", id, rev); err != nil {
		t.Fatal(err)
	}
	early := -1
	h.waitFor("hepsi uygulandı", func() bool {
		n := 0
		for _, w := range wins {
			if h.state(w.uid).ConfigStatus == "applied" {
				n++
			}
		}
		if early < 0 && n > 0 {
			early = n
		}
		return n == len(wins)
	})
	if early == len(wins) {
		t.Fatal("hepsi aynı anda aldı")
	}
	for _, w := range wins {
		if w.received() != 1 {
			t.Fatalf("%d gönderim", w.received())
		}
	}
}

func TestRolloutSurvivesDisconnect(t *testing.T) {
	h := newHarness(t, Options{ConfigEvery: 20 * time.Millisecond, ConfigSpread: time.Hour})
	h.store.put(t, opamp.ScopeEnv, "", opamp.Selector{Env: testEnv}, "collection_interval: 30s\n")
	if err := h.srv.refreshConfig(context.Background()); err != nil {
		t.Fatal(err)
	}
	uid, _ := uuid.NewV7()
	first := startWin(t, h.hs.URL, winOpts{uid: uid})
	h.waitFor("ilk ayar", func() bool { return h.state(uid).ConfigStatus == "applied" })
	applied, _ := hex.DecodeString(h.state(uid).AppliedHash)
	h.store.put(t, opamp.ScopeEnv, "", opamp.Selector{Env: testEnv}, "collection_interval: 60s\n")
	h.waitFor("bekliyor", func() bool {
		a := h.srv.byUIDForTest(uid.String())
		a.mu.Lock()
		defer a.mu.Unlock()
		return !a.holdUntil.IsZero()
	})
	if first.received() != 1 {
		t.Fatal("beklemedi")
	}
	first.stop()
	h.waitFor("koptu", func() bool { return !h.state(uid).Connected })

	_, hs := startPod(t, h.store, newPubsubMem(), "pod-b")
	second := startWin(t, hs.URL, winOpts{uid: uid, status: &protobufs.RemoteConfigStatus{LastRemoteConfigHash: applied,
		Status: protobufs.RemoteConfigStatuses_RemoteConfigStatuses_APPLIED}})
	h.waitFor("yeni pod'da hemen", func() bool { return second.received() == 1 })
	if got := second.last()["20-env-"+testEnv+".yaml"]; got != "collection_interval: 60s\n" {
		t.Fatalf("%q", got)
	}
}
