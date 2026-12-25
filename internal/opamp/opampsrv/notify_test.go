package opampsrv

import (
	"context"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/cache"
	"github.com/cilcenk/coremetry/internal/opamp"
)

// Redis'siz all modu: yayın aynı süreçteki sunucuya tik beklemeden ulaşır.
// Süreçte sunucu yoksa (ayrık roller) çağıran hata görür, "bildirildi" demez.
func TestNoticeWithoutRedis(t *testing.T) {
	h := newHarness(t, Options{ConfigEvery: time.Hour})
	noop, _ := cache.NewNoop()
	if err := PublishConfig(context.Background(), noop, "no-server-db", "x", 1); err == nil {
		t.Fatal("sunucusuz süreçte hata bekleniyordu")
	}
	win := startWin(t, h.hs.URL, winOpts{})
	h.connected(win.uid)
	id, rev := h.store.put(t, opamp.ScopeEnv, "", opamp.Selector{Env: testEnv}, "agent: off\n")
	if err := PublishConfig(context.Background(), noop, "testdb", id, rev); err != nil {
		t.Fatal(err)
	}
	if d := h.waitFor("uygulandı", func() bool { return h.state(win.uid).ConfigStatus == "applied" }); d > time.Second {
		t.Fatalf("yayın %s'de ulaştı", d)
	}
}
