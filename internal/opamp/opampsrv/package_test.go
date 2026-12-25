package opampsrv

import (
	"context"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/open-telemetry/opamp-go/protobufs"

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
