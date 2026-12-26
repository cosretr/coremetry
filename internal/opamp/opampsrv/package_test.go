package opampsrv

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/open-telemetry/opamp-go/protobufs"
	"github.com/open-telemetry/opamp-go/server/types"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/opamp"
)

// Kurulum paketi iptal edilince ya da süresi dolunca: eklenmiş sunucu bağlı
// kalır ve yeniden bağlanabilir, yeni sunucu eklenemez.
func TestClosedPackageKeepsItsServers(t *testing.T) {
	const tok = "cma_00000000000000000000000000000000000000000000000000000000000000bb"
	for name, closePkg := range map[string]func(*chstore.OpampToken){
		"iptal": func(p *chstore.OpampToken) { p.Revoked = true },
		"süre":  func(p *chstore.OpampToken) { p.ExpiresAt = time.Now().Add(-time.Minute) },
	} {
		for _, poll := range []bool{false, true} {
			t.Run(fmt.Sprint(name, " http=", poll), func(t *testing.T) {
				t.Parallel()
				h := newHarness(t, Options{})
				set := func(p chstore.OpampToken) {
					h.store.mu.Lock()
					h.store.tokens = []chstore.OpampToken{p}
					h.store.mu.Unlock()
					if err := h.srv.refreshTokens(h.ctx); err != nil {
						t.Fatal(err)
					}
				}
				pkg := chstore.OpampToken{ID: opamp.PackageTokenPrefix + "1", TokenHash: opamp.HashAgentToken(tok), ScopeEnv: testEnv}
				set(pkg)
				up := func(uid uuid.UUID, want bool) func() bool {
					return func() bool { r, ok := h.store.row(uid.String()); return ok && r.Connected == want }
				}
				c, uid := h.startAgent(agentOpts{token: tok, http: poll})
				h.waitFor("eklendi", up(uid, true))

				closePkg(&pkg)
				set(pkg)
				time.Sleep(200 * time.Millisecond)
				if !up(uid, true)() {
					t.Fatal("eklenmiş sunucu düştü")
				}
				_ = c.Stop(context.Background())
				if !poll { // HTTP'de kopuşu süpürücü yazar
					h.waitFor("durdu", up(uid, false))
				}
				c, _ = h.startAgent(agentOpts{token: tok, http: poll, uid: uid})
				defer func() { _ = c.Stop(context.Background()) }()
				h.waitFor("yeniden bağlandı", up(uid, true))

				refused := make(chan struct{}, 8)
				c2, fresh := h.startAgent(agentOpts{token: tok, http: poll, onErr: func(*protobufs.ServerErrorResponse) {
					select {
					case refused <- struct{}{}:
					default:
					}
				}})
				defer func() { _ = c2.Stop(context.Background()) }()
				select {
				case <-refused:
				case <-time.After(5 * time.Second):
					t.Fatal("yeni sunucu reddedilmedi")
				}
				if _, ok := h.store.row(fresh.String()); ok {
					t.Fatal("kapanmış paketle satır yazıldı")
				}
			})
		}
	}
}

// Kurulum yoklaması: açık paket 200, kapanmış paket 403, tanınmayan 401; hiçbiri satır yazmaz.
func TestInstallProbe(t *testing.T) {
	h := newHarness(t, Options{})
	probe := func(tok string) int {
		req, _ := http.NewRequest(http.MethodPost, h.hs.URL+Path, http.NoBody)
		req.Header.Set("Content-Type", "application/x-protobuf")
		req.Header.Set("Authorization", "Bearer "+tok)
		req.Header.Set(HeaderInstall, "1")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		return resp.StatusCode
	}
	set := func(p chstore.OpampToken) {
		h.store.mu.Lock()
		h.store.tokens = []chstore.OpampToken{p}
		h.store.mu.Unlock()
		if err := h.srv.refreshTokens(h.ctx); err != nil {
			t.Fatal(err)
		}
	}
	pkg := chstore.OpampToken{ID: "pkg_1", TokenHash: opamp.HashAgentToken(testToken), ScopeEnv: testEnv}
	set(pkg)
	if c := probe(testToken); c != 200 {
		t.Fatalf("açık paket: %d", c)
	}
	if c := probe("cma_ff"); c != 401 {
		t.Fatalf("tanınmayan: %d", c)
	}
	pkg.Revoked = true
	set(pkg)
	if c := probe(testToken); c != 403 {
		t.Fatalf("kapanmış paket: %d", c)
	}
	if len(h.store.rows) != 0 {
		t.Fatal("yoklama satır yazdı")
	}
}

// rawConn — istemcisiz bağlantı: sunucunun geri çağrılarına doğrudan mesaj verir.
type rawConn struct{ dropped chan struct{} }

func (c *rawConn) Connection() net.Conn                                 { return nil }
func (c *rawConn) Send(context.Context, *protobufs.ServerToAgent) error { return nil }
func (c *rawConn) Disconnect() error                                    { close(c.dropped); return nil }
func (h *harness) connect(tok string, poll bool) types.ConnectionResponse {
	req, _ := http.NewRequest(http.MethodPost, Path, http.NoBody)
	req.Header.Set("Authorization", "Bearer "+tok)
	if poll {
		req.Header.Set("Content-Type", "application/x-protobuf")
	}
	return h.srv.onConnecting(req)
}

func (h *harness) setTokens(p ...chstore.OpampToken) {
	h.t.Helper()
	h.store.mu.Lock()
	h.store.tokens = p
	h.store.mu.Unlock()
	if err := h.srv.refreshTokens(h.ctx); err != nil {
		h.t.Fatal(err)
	}
}

// Paket kapanmadan açılıp bekletilen bağlantı da yeni sunucu ekleyemez; aynı
// bağlantının eklenmiş sunucusu çalışmayı sürdürür.
func TestClosedPackageHeldConnection(t *testing.T) {
	h := newHarness(t, Options{RejectHold: time.Hour})
	pkg := chstore.OpampToken{ID: "pkg_1", TokenHash: opamp.HashAgentToken(testToken), ScopeEnv: testEnv, ExpiresAt: time.Now().Add(time.Hour)}
	h.setTokens(pkg)
	open := func() (*rawConn, types.ConnectionCallbacks) {
		r := h.connect(testToken, false)
		if !r.Accept {
			t.Fatalf("bağlantı alınmadı: %d", r.HTTPStatusCode)
		}
		c := &rawConn{make(chan struct{})}
		r.ConnectionCallbacks.OnConnected(h.ctx, c)
		return c, r.ConnectionCallbacks
	}
	send := func(c *rawConn, cb types.ConnectionCallbacks) uuid.UUID {
		uid, _ := uuid.NewV7()
		cb.OnMessage(h.ctx, c, &protobufs.AgentToServer{InstanceUid: uid[:], AgentDescription: agentDescription(uid, testEnv)})
		return uid
	}
	registered := func(uid uuid.UUID) bool { _, ok := h.store.row(uid.String()); return ok }

	used, usedCB := open()
	first := send(used, usedCB)
	h.waitFor("eklendi", func() bool { return registered(first) })
	silent, _ := open()
	late, lateCB := open()

	// Süre dolar, tazeleme henüz koşmadı.
	h.srv.verifier.Load([]opamp.TokenRecord{{ID: pkg.ID, Hash: pkg.TokenHash, ScopeEnv: testEnv, ExpiresAt: time.Now().Add(-time.Second)}})
	fresh := send(late, lateCB)
	other := send(used, usedCB) // aynı bağlantıda ikinci kimlik
	time.Sleep(100 * time.Millisecond)
	if registered(fresh) || registered(other) {
		t.Fatal("kapanmış paketle bekletilen bağlantıdan sunucu eklendi")
	}

	pkg.Revoked = true
	h.setTokens(pkg)
	select {
	case <-silent.dropped:
	case <-time.After(time.Second):
		t.Fatal("sessiz bağlantı yer tutuyor")
	}
}

// Kapanmış paketle durmadan yeni sunucu deneyen, öbür ajanların yerini harcamaz.
func TestClosedPackageRefusalsAreBounded(t *testing.T) {
	for _, poll := range []bool{false, true} {
		t.Run(fmt.Sprint("http=", poll), func(t *testing.T) {
			h := newHarness(t, Options{AcceptRate: 1000, RejectHold: time.Hour})
			const pkgTok = "cma_00000000000000000000000000000000000000000000000000000000000000bb"
			h.setTokens(chstore.OpampToken{ID: "pkg_1", TokenHash: opamp.HashAgentToken(pkgTok), ScopeEnv: testEnv, Revoked: true},
				chstore.OpampToken{ID: "tok1", TokenHash: opamp.HashAgentToken(testToken), ScopeEnv: testEnv})
			// Paketin eklenmiş sunucusu bu pod'da biliniyor.
			mine, _ := uuid.NewV7()
			h.store.mu.Lock()
			h.store.rows[mine.String()] = chstore.OpampAgentRow{InstanceUID: mine.String(), TokenID: "pkg_1"}
			h.store.mu.Unlock()
			send := func(uid uuid.UUID) (reached, refused bool) {
				r := h.connect(pkgTok, poll)
				if !r.Accept {
					return false, true
				}
				c := &rawConn{make(chan struct{})}
				r.ConnectionCallbacks.OnConnected(h.ctx, c)
				m := r.ConnectionCallbacks.OnMessage(h.ctx, c, &protobufs.AgentToServer{InstanceUid: uid[:], AgentDescription: agentDescription(uid, testEnv)})
				return m.GetErrorResponse().GetType() != protobufs.ServerErrorResponseType_ServerErrorResponseType_Unavailable, m == nil || m.GetErrorResponse() != nil
			}
			if _, refused := send(mine); refused {
				t.Fatal("eklenmiş sunucu geri çevrildi")
			}
			n := 0
			for range 500 {
				uid, _ := uuid.NewV7()
				reached, refused := send(uid)
				if !refused {
					t.Fatal("yeni sunucu alındı")
				}
				if reached {
					n++
				}
			}
			if n < refuseFree || n > refuseFree+30 {
				t.Fatalf("500 denemenin %d'i ele alındı", n)
			}
			if poll {
				if _, refused := send(mine); refused {
					t.Fatal("bilinen sunucu sınıra takıldı")
				}
			}
			if r := h.connect(testToken, poll); !r.Accept {
				t.Fatalf("öbür token'ın ajanı alınmadı: %d", r.HTTPStatusCode)
			}
			rejected := func() (k int) {
				h.store.mu.Lock()
				defer h.store.mu.Unlock()
				for _, e := range h.store.events {
					if e.Kind == "rejected" {
						k++
					}
				}
				return k
			}
			h.waitFor("olay", func() bool { return rejected() > 0 })
			time.Sleep(100 * time.Millisecond)
			if k := rejected(); k != 1 {
				t.Fatalf("%d rejected olayı, 1 bekleniyordu", k)
			}
		})
	}
}

func TestRefusalsRecover(t *testing.T) {
	var r refusals
	now := time.Now()
	for range 100 {
		r.note("pkg_1", now)
	}
	allowed := func(at time.Time) (n int) {
		for range 50 {
			if r.allow("pkg_1", at) {
				n++
			}
		}
		return n
	}
	if n := allowed(now); n != refuseRate {
		t.Fatalf("sınır: %d", n)
	}
	if n := allowed(now.Add(3 * time.Minute)); n != 50 {
		t.Fatalf("durunca: %d", n)
	}
	if !r.allow("pkg_2", now) {
		t.Fatal("başka paket")
	}
}
