package opampsrv

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/opamp"
)

// claim_test.go — S1 karar tablosu: sessiz kopma, süreç yeniden başlaması,
// klon. Zorunlu sonuç: kapatılmış Collector kimlik değişiminde açılmaz.

const offBody = "agent: off\n"

func (h *harness) proxy() *cutProxy { return newCutProxy(h.t, strings.TrimPrefix(h.hs.URL, "http://")) }

// switchOff — ajanın host katmanı `agent: off`; uygulanana dek bekler.
func (h *harness) switchOff(w *winAgent) {
	h.t.Helper()
	h.store.put(h.t, opamp.ScopeHost, "h", opamp.Selector{Env: testEnv, UID: w.uid.String()}, offBody)
	h.waitFor("kapatma", func() bool { return h.state(w.uid).ConfigStatus == "applied" })
}

// neverOn — ajana giden hiçbir konfig Collector'ı açmamalı.
func neverOn(t *testing.T, w *winAgent) {
	t.Helper()
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, files := range w.got {
		off := false
		for _, b := range files {
			off = off || b == offBody
		}
		if !off {
			t.Fatalf("kapalı ajana açan konfig gitti: %v", files)
		}
	}
}

func (h *harness) rowCount() int {
	h.store.mu.Lock()
	defer h.store.mu.Unlock()
	return len(h.store.rows)
}

func (h *harness) stillMine(uid uuid.UUID, d time.Duration) {
	h.t.Helper()
	for end := time.Now().Add(d); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if !h.state(uid).Connected {
			h.t.Fatal("bağlı ajan çevrimdışı görüldü")
		}
	}
	if k := h.store.eventKinds(uid.String()); slices.Contains(k, "disconnected") || slices.Contains(k, "duplicate_uid") {
		h.t.Fatalf("olaylar: %v", k)
	}
	if n := h.srv.stats.Duplicates.Load(); n != 0 {
		h.t.Fatalf("%d yeni kimlik verildi", n)
	}
}

// Ortadaki aracı yalnız ajan tarafını kapatır; aynı süreç hemen döner.
func TestSilentDropSameProcessReconnects(t *testing.T) {
	h := newHarness(t, Options{ConfigEvery: 20 * time.Millisecond})
	px := h.proxy()
	w := startWin(t, px.url(), winOpts{proc: "p1", host: "guid-1"})
	h.connected(w.uid)
	h.switchOff(w)
	old := h.srv.byUIDForTest(w.uid.String())
	px.cut()
	h.waitFor("devralma", func() bool { a := h.srv.byUIDForTest(w.uid.String()); return a != nil && a != old })
	h.stillMine(w.uid, 300*time.Millisecond) // eski bağlantının geç kapanışı dahil
	if h.rowCount() != 1 || len(w.renamed()) != 0 {
		t.Fatalf("satır=%d yeni kimlik=%v", h.rowCount(), w.renamed())
	}
	neverOn(t, w)
	h.srv.mu.Lock()
	n := len(h.srv.conns)
	h.srv.mu.Unlock()
	if n != 1 {
		t.Fatalf("eski bağlantı kapanmadı: %d açık", n)
	}
}

// Makine / servis yeniden başladı: süreç kimliği yeni, eski bağlantı yanıtsız.
func TestSilentDropProcessRestart(t *testing.T) {
	for _, host := range []string{"guid-1", ""} { // MachineGuid okunamasa da
		h := newHarness(t, Options{ConfigEvery: 20 * time.Millisecond, ProbeWait: 200 * time.Millisecond})
		px := h.proxy()
		w := startWin(t, px.url(), winOpts{proc: "p1", host: host})
		h.connected(w.uid)
		h.switchOff(w)
		old := h.srv.byUIDForTest(w.uid.String())
		px.kill()
		w2 := startWin(t, h.hs.URL, winOpts{uid: w.uid, proc: "p2", host: host, status: appliedStatus(h.state(w.uid).AppliedHash)})
		h.waitFor("devralma", func() bool { a := h.srv.byUIDForTest(w.uid.String()); return a != nil && a != old })
		h.stillMine(w.uid, 200*time.Millisecond)
		neverOn(t, w2)
	}
}

// Kopyalanmış makine (aynı UID ve MachineGuid), ikisi de canlı: sonraki yeni
// kimlik alır, kapatma onunla gelir, ilk ajan etkilenmez, çekişme olmaz.
func TestCloneWithSameMachineGUIDIsSeparated(t *testing.T) {
	for name, o := range map[string]winOpts{
		"aynı MachineGuid":     {proc: "p2", host: "guid-1"},
		"farklı MachineGuid":   {proc: "p2", host: "guid-2"},
		"kimlik göndermeyen":   {},
		"HTTP, aynı makine":    {proc: "p2", host: "guid-1", http: true},
		"bellekle kopyalanmış": {proc: "p1", host: "guid-1"},
	} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t, Options{ConfigEvery: 20 * time.Millisecond, ProbeWait: 2 * time.Second})
			w := startWin(t, h.hs.URL, winOpts{proc: "p1", host: "guid-1"})
			h.connected(w.uid)
			h.switchOff(w)
			o.uid, o.status = w.uid, appliedStatus(h.state(w.uid).AppliedHash)
			c := startWin(t, h.hs.URL, o)
			got := func() []string { return append(c.renamed(), w.renamed()...) }
			for end := time.Now().Add(15 * time.Second); len(got()) == 0 && time.Now().Before(end); {
				time.Sleep(10 * time.Millisecond)
			}
			if len(got()) == 0 {
				t.Fatal("klon ayrılmadı")
			}
			next, _ := uuid.Parse(got()[0])
			h.waitFor("ikisi de bağlı", func() bool { return h.state(w.uid).Connected && h.state(next).Connected })
			h.waitFor("klon kapalı", func() bool { r := h.state(next); return r.ConfigStatus == "applied" && r.AppliedHash == r.DesiredHash })
			time.Sleep(300 * time.Millisecond)
			if len(got()) != 1 || h.rowCount() != 2 || !h.state(w.uid).Connected || !h.state(next).Connected {
				t.Fatalf("kararlı değil: %v, %d satır", got(), h.rowCount())
			}
			neverOn(t, w)
			neverOn(t, c)
			h.store.fakeConfig.mu.Lock()
			defer h.store.fakeConfig.mu.Unlock()
			if len(h.store.revs) != 1 || h.store.revs[0].Author != cloneAuthor {
				t.Fatalf("host katmanı bir kez taşınmalı: %+v", h.store.revs)
			}
		})
	}
}

// v0.10.2698–2700 ajanı kimlik başlığı göndermez ve uzak ayar istemez.
// Listelenir, ayar almaz; sessizce kopan kendi bağlantısı onu klon yapmaz.
func TestPublishedAgentWithoutHeaders(t *testing.T) {
	first := func(t *testing.T) (*harness, *cutProxy, *winAgent, *agentState) {
		h := newHarness(t, Options{ConfigEvery: 20 * time.Millisecond, ProbeWait: 200 * time.Millisecond})
		h.store.put(t, opamp.ScopeBase, "std", opamp.Selector{}, "collection_interval: 30s\n")
		h.store.put(t, opamp.ScopeEnv, "", opamp.Selector{Env: testEnv}, "agent: off\n")
		px := h.proxy()
		w := startWin(t, px.url(), winOpts{noCaps: true})
		h.connected(w.uid)
		return h, px, w, h.srv.byUIDForTest(w.uid.String())
	}
	check := func(h *harness, ws ...*winAgent) {
		h.t.Helper()
		h.stillMine(ws[0].uid, 300*time.Millisecond)
		for _, w := range ws {
			if len(w.renamed()) != 0 || w.received() != 0 {
				h.t.Fatalf("yeni kimlik %v, konfig %d", w.renamed(), w.received())
			}
		}
		if r := h.state(ws[0].uid); h.rowCount() != 1 || r.DesiredHash != "" || r.HostName == "" {
			h.t.Fatalf("%d satır, %+v", h.rowCount(), r)
		}
	}
	took := func(h *harness, old *agentState) func() bool {
		return func() bool { a := h.srv.byUIDForTest(old.uid); return a != nil && a != old }
	}
	t.Run("sessiz kopma, aynı süreç", func(t *testing.T) {
		h, px, w, old := first(t)
		px.cut()
		h.waitFor("devralma", took(h, old))
		check(h, w)
	})
	t.Run("süreç yeniden başladı", func(t *testing.T) {
		h, px, w, old := first(t)
		px.kill()
		w2 := startWin(t, h.hs.URL, winOpts{uid: w.uid, noCaps: true})
		h.waitFor("devralma", took(h, old))
		check(h, w, w2)
	})
	t.Run("yeni ajana yükseltildi", func(t *testing.T) {
		h, px, w, old := first(t)
		px.kill()
		w2 := startWin(t, h.hs.URL, winOpts{uid: w.uid, proc: "p1", host: h.state(w.uid).HostID})
		h.waitFor("devralma", took(h, old))
		h.waitFor("ayar", func() bool { return w2.received() > 0 })
		if len(w2.renamed()) != 0 || h.rowCount() != 1 {
			t.Fatalf("yeni kimlik %v, %d satır", w2.renamed(), h.rowCount())
		}
	})
	t.Run("WebSocket sustu, HTTP'ye indi", func(t *testing.T) {
		h, px, w, old := first(t)
		px.kill()
		old.mu.Lock()
		old.lastMsg = time.Now().Add(-time.Hour) // ajan ancak 100 sn sessizlikten sonra iner
		old.mu.Unlock()
		p := startWin(t, h.hs.URL, winOpts{uid: w.uid, noCaps: true, http: true})
		h.waitFor("http", func() bool { return h.state(w.uid).Transport == "http" })
		check(h, w, p)
	})
}

// HTTP'de klon ayrılana dek iki süreç aynı satıra yazar; ayrıldıktan sonra
// ilk ajanın satırı klonun description'ında kalmamalı (her host bir satır).
func TestHTTPCloneDoesNotLeaveItsDescriptionOnTheOwner(t *testing.T) {
	h := newHarness(t, Options{ConfigEvery: 20 * time.Millisecond})
	w := startWin(t, h.hs.URL, winOpts{proc: "p1", host: "guid-1", name: "host-1", http: true})
	h.connected(w.uid)
	c := startWin(t, h.hs.URL, winOpts{uid: w.uid, proc: "p2", host: "guid-1", name: "host-2", http: true})
	h.waitFor("klon ayrıldı", func() bool { return len(c.renamed())+len(w.renamed()) > 0 })
	ids := append(c.renamed(), w.renamed()...)
	next, _ := uuid.Parse(ids[0])
	stays, moves := "host-1", "host-2"
	if len(w.renamed()) > 0 {
		stays, moves = moves, stays
	}
	h.waitFor("iki satır kendi host adıyla", func() bool {
		return h.state(w.uid).HostName == stays && h.state(next).HostName == moves
	})
}

// Host katmanı yazılamıyorsa yeni kimlik de verilmez.
func TestCloneNotRenamedWhenLayerCannotBeCopied(t *testing.T) {
	h := newHarness(t, Options{ConfigEvery: 20 * time.Millisecond})
	w := startWin(t, h.hs.URL, winOpts{proc: "p1", host: "guid-1"})
	h.connected(w.uid)
	h.switchOff(w)
	h.store.fakeConfig.mu.Lock()
	h.store.werr = errors.New("ch yok")
	h.store.fakeConfig.mu.Unlock()
	c := startWin(t, h.hs.URL, winOpts{uid: w.uid, proc: "p2", host: "guid-2"})
	time.Sleep(300 * time.Millisecond)
	if len(c.renamed()) != 0 || c.received() != 0 {
		t.Fatalf("yeni kimlik %v, konfig %d", c.renamed(), c.received())
	}
}

// WebSocket sessizce koptu, ajan HTTP'ye indi, sonra WebSocket'e döndü.
func TestSilentDropThenHTTPThenWS(t *testing.T) {
	h := newHarness(t, Options{ConfigEvery: 20 * time.Millisecond})
	px := h.proxy()
	w := startWin(t, px.url(), winOpts{proc: "p1", host: "guid-1"})
	h.connected(w.uid)
	h.switchOff(w)
	px.kill()
	st := appliedStatus(h.state(w.uid).AppliedHash)
	p := startWin(t, h.hs.URL, winOpts{uid: w.uid, proc: "p1", host: "guid-1", http: true, status: st})
	h.waitFor("http", func() bool { return h.state(w.uid).Transport == "http" })
	h.stillMine(w.uid, 200*time.Millisecond)
	neverOn(t, p)
	b := startWin(t, h.hs.URL, winOpts{uid: w.uid, proc: "p1", host: "guid-1", status: st})
	h.waitFor("ws", func() bool { return h.state(w.uid).Transport == "ws" })
	neverOn(t, b)
}

// HTTP'de sahip yoklanamaz: süreç değişimi kabul edilir, eski süreç yeniden
// sorarsa ikisi de yaşıyordur.
func TestHTTPProcessChange(t *testing.T) {
	s := New(newFakeStore(), newPubsubMem(), nil, Options{})
	cs := func(proc, host string) *connState { return &connState{transport: "http", proc: proc, hostID: host} }
	step := func(proc, host string, want claimed) {
		t.Helper()
		if _, got := s.claimHTTP(cs(proc, host), "u"); got != want {
			t.Fatalf("%s/%s: %v, beklenen %v", proc, host, got, want)
		}
	}
	step("", "", claimOwned)
	step("p1", "g", claimOwned)
	step("p2", "g", claimOwned) // yeniden başladı
	step("p2", "g", claimOwned)
	step("p1", "g", claimOwned) // p1 hâlâ yaşıyor
	step("p2", "g", claimClone)
	step("p1", "g", claimOwned)
	step("p3", "other", claimClone) // başka makine
}

func TestJudge(t *testing.T) {
	now := time.Now()
	s := New(newFakeStore(), newPubsubMem(), nil, Options{})
	owner := func(f func(*agentState)) *agentState {
		a := &agentState{uid: "u", proc: "p1", hostID: "g1", lastMsg: now.Add(-time.Second)}
		if f != nil {
			f(a)
		}
		return a
	}
	for _, c := range []struct {
		name, proc, host string
		o                *agentState
		want             verdict
	}{
		{"aynı süreç", "p1", "g1", owner(nil), verdictTake},
		{"aynı süreç üst üste", "p1", "g1", owner(func(a *agentState) { a.takeovers = maxTakeovers }), verdictProbe},
		{"süreç yeni, makine aynı", "p2", "g1", owner(nil), verdictProbe},
		{"süreç yeni, makine bilinmiyor", "p2", "", owner(nil), verdictProbe},
		{"makine farklı", "p2", "g2", owner(nil), verdictClone},
		{"kimliksiz", "", "", owner(nil), verdictProbe},
		{"ikisi de kimliksiz", "", "", owner(func(a *agentState) { a.proc, a.hostID = "", "" }), verdictProbe},
		{"kimliksiz, sahip sessiz", "", "", owner(func(a *agentState) { a.lastMsg = now.Add(-31 * time.Second) }), verdictTake},
		{"sahip vedalaştı", "p2", "g1", owner(func(a *agentState) { a.left = true }), verdictTake},
		{"sahip kimliksiz, makine description'dan", "p2", "g2", owner(func(a *agentState) { a.proc, a.hostID, a.row.HostID = "", "", "g1" }), verdictClone},
	} {
		if got := s.judge(c.proc, c.host, c.o, now); got != c.want {
			t.Errorf("%s: %v, beklenen %v", c.name, got, c.want)
		}
	}
}

func TestCloneUID(t *testing.T) {
	k, _ := uuid.NewV7()
	a, b := cloneUID(k.String(), "p"), cloneUID(k.String(), "p")
	r1, r2 := cloneUID(k.String(), ""), cloneUID(k.String(), "") // süreç bilinmiyor: rasgele
	if a != b || a == k || a.Version() != 7 || a.Variant() != uuid.RFC4122 || cloneUID(k.String(), "q") == a || r1 == r2 {
		t.Fatal(a, b, r1, r2)
	}
}

// ─── iki pod ───

type twoPods struct {
	a, b *harness
}

// newTwoPods — ortak depo; bus=false → bildirim ulaşmaz.
func newTwoPods(t *testing.T, bus bool) twoPods {
	st := newFakeStore()
	st.tokens = []chstore.OpampToken{{ID: "tok1", TokenHash: opamp.HashAgentToken(testToken), ScopeEnv: testEnv}}
	ca, cb := newPubsubMem(), newPubsubMem()
	if bus {
		cb = ca
	}
	a, b := &harness{t: t, store: st, cache: ca}, &harness{t: t, store: st, cache: cb}
	a.srv, a.hs = startPod(t, st, ca, "pod-a")
	b.srv, b.hs = startPod(t, st, cb, "pod-b")
	if bus {
		a.waitFor("abonelik", func() bool { ca.mu.Lock(); defer ca.mu.Unlock(); return len(ca.subs[Channel("testdb")]) == 2 })
	}
	return twoPods{a, b}
}

func TestSilentDropReconnectOnOtherPod(t *testing.T) {
	for _, proc2 := range []string{"p1", "p2"} { // aynı süreç, yeniden başlamış süreç
		for _, bus := range []bool{true, false} {
			p := newTwoPods(t, bus)
			px := p.a.proxy()
			w := startWin(t, px.url(), winOpts{proc: "p1", host: "guid-1"})
			p.a.connected(w.uid)
			p.a.switchOff(w)
			px.kill()
			w2 := startWin(t, p.b.hs.URL, winOpts{uid: w.uid, proc: proc2, host: "guid-1", status: appliedStatus(p.a.state(w.uid).AppliedHash)})
			p.b.waitFor("pod-b", func() bool { r := p.b.state(w.uid); return r.Connected && r.Pod == "pod-b" })
			zombie := func() *agentState { return p.a.srv.byUIDForTest(w.uid.String()) }
			if bus {
				p.a.waitFor("eski pod bıraktı", func() bool { return zombie() == nil })
			} else { // bekçinin geç kapanışı
				p.a.srv.markClosed(zombie(), "heartbeat_timeout", time.Now())
			}
			p.b.stillMine(w.uid, 200*time.Millisecond)
			if r := p.b.state(w.uid); r.Pod != "pod-b" {
				t.Fatalf("satır %s'de", r.Pod)
			}
			neverOn(t, w2)
		}
	}
}

func TestCloneOnOtherPodIsSeparated(t *testing.T) {
	p := newTwoPods(t, true)
	w := startWin(t, p.a.hs.URL, winOpts{proc: "p1", host: "guid-1"})
	p.a.connected(w.uid)
	p.a.switchOff(w)
	c := startWin(t, p.b.hs.URL, winOpts{uid: w.uid, proc: "p2", host: "guid-1", status: appliedStatus(p.a.state(w.uid).AppliedHash)})
	p.b.waitFor("yeni kimlik", func() bool { return len(c.renamed()) > 0 })
	next, _ := uuid.Parse(c.renamed()[0])
	p.b.waitFor("klon ayrı satırda ve kapalı", func() bool { r := p.b.state(next); return r.Connected && r.ConfigStatus == "applied" })
	time.Sleep(200 * time.Millisecond)
	if r := p.a.state(w.uid); !r.Connected || r.Pod != "pod-a" || len(w.renamed()) != 0 {
		t.Fatalf("asıl ajan etkilendi: %+v", r)
	}
	neverOn(t, c)
}

// ─── yarıda kalan yazım ───

func TestCommitLayerMarksAbortedRevision(t *testing.T) {
	ctx := context.Background()
	f := &fakeConfig{layers: map[string]chstore.OpampConfigLayer{}}
	row := chstore.OpampConfigLayer{ID: "l"}
	commit := func(hash string) error {
		_, err := CommitLayer(ctx, f, row, chstore.OpampConfigRevision{Action: "publish", BodyHash: hash, Author: "a"})
		if err == nil {
			row = f.layers["l"]
		}
		return err
	}
	if err := commit("h1"); err != nil {
		t.Fatal(err)
	}
	f.werr = errors.New("öldü")
	if commit("h2") == nil {
		t.Fatal("hata yutuldu")
	}
	if !NeverLive(f.revs, row.Revision)[2] {
		t.Fatal("r2 yayında değilken öyle görünüyor")
	}
	f.werr = nil
	for _, h := range []string{"h3", "h4"} {
		if err := commit(h); err != nil {
			t.Fatal(err)
		}
	}
	never := NeverLive(f.revs, row.Revision)
	if row.Revision != 4 || row.BodyHash != "h4" || !never[2] || len(never) != 1 || len(f.revs) != 5 {
		t.Fatalf("satır %+v, yayına girmeyen %v, geçmiş %+v", row, never, f.revs)
	}
}

// v0.10.2705: ajan başka pod'da kapatıldı, bu pod'un katman görüntüsü henüz
// eski (bildirim kayıp, tik gelmedi). Yeniden bağlanan ajana eski "açık" konfig
// gitmez; pod hemen yeniden okur, güncel konfig zaten uygulanmıştır.
func TestReconnectNeverGetsStaleConfig(t *testing.T) {
	for _, http := range []bool{false, true} {
		h := newHarness(t, Options{ConfigEvery: time.Hour, HTTPPoll: 50 * time.Millisecond})
		uid, _ := uuid.NewV7()
		env := opamp.Selector{Env: testEnv}
		h.store.put(t, opamp.ScopeEnv, "", env, "agent: on\n")
		if err := h.srv.refreshConfig(context.Background()); err != nil {
			t.Fatal(err)
		}
		stale := h.srv.config.Load()
		h.store.put(t, opamp.ScopeHost, "h", opamp.Selector{Env: testEnv, UID: uid.String()}, offBody)
		layers, err := ActiveLayers(context.Background(), h.store, mustLayers(t, h.store))
		if err != nil {
			t.Fatal(err)
		}
		_, off := opamp.DesiredConfig(layers, opamp.Target{Env: testEnv, UID: uid.String()}, true)
		h.store.mu.Lock()
		h.store.rows[uid.String()] = chstore.OpampAgentRow{InstanceUID: uid.String(), Env: testEnv, AgentKind: opamp.WindowsAgentKind,
			FirstSeen: time.Now().Add(-time.Hour), DesiredHash: off, AppliedHash: off, ConfigStatus: "applied", Pod: "pod-x", Transport: "ws"}
		h.store.mu.Unlock()

		w := startWin(t, h.hs.URL, winOpts{uid: uid, http: http, status: appliedStatus(off)})
		h.connected(uid)
		h.waitFor("taze okuma", func() bool { return h.srv.config.Load() != stale })
		time.Sleep(200 * time.Millisecond)
		neverOn(t, w)
		if r := h.state(uid); r.AppliedHash != off || r.DesiredHash != off {
			t.Fatalf("http=%v: istenen %s, uygulanan %s, beklenen %s", http, r.DesiredHash, r.AppliedHash, off)
		}
	}
}

func mustLayers(t *testing.T, st ConfigStore) []chstore.OpampConfigLayer {
	t.Helper()
	rows, err := st.ListOpampConfigLayers(context.Background(), true)
	if err != nil {
		t.Fatal(err)
	}
	return rows
}
