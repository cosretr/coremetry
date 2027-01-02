package api

import (
	"context"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/mcptools"
)

// Küçük harfle yazılmış veritabanı adı biçimden değil katalogdan tanınır.
func TestChatNamesSubjectFromCatalog(t *testing.T) {
	old := dbHealthCatalogFn
	t.Cleanup(func() { dbHealthCatalogFn = old })
	dbHealthCatalogFn = func(context.Context, time.Time, time.Time) ([]mcptools.DBHealthRow, error) {
		return []mcptools.DBHealthRow{{System: "oracle", Instance: "db-1", DBName: "orders"}}, nil
	}
	s := guidedTestServer(t)
	for q, want := range map[string]bool{"orders veritabanı yavaş mı": true, "en sorunlu veritabanı hangisi": false} {
		if got := s.chatNamesSubject(context.Background(), q); got != want {
			t.Errorf("%q: %v", q, got)
		}
	}
}

func TestNamedSubjectNeedsNoTeam(t *testing.T) {
	svcs := []string{"orders-api", "billing-service", "orders-worker"}
	for _, c := range []struct {
		q    string
		need bool
	}{
		{"orders-api hata oranını göster", false},
		{"billing servisi yavaş mı", false},
		{"ORA-00060 ne zaman başladı, hangi servislerde kaç kez?", false},
		{"SHOPDB veritabanına kimler bağlanıyor", false},
		{"APP_USER kullanıcısı ne zaman hata aldı", false},
		{"hangi veritabanı yavaş?", true},
		{"ekibimin veritabanları yavaş mı", true},
		{"en sorunlu veritabanı hangisi", true},
		{"Ekibimin veritabanları yavaş mı", true},
		{"shop_db veritabanı yavaş mı", false},
		{"en çok hata alan servisler", true},
		{"timeout hataları nerede?", true},
		{"servislerimden orders-api nasıl?", true}, // takım biçimli soru değişmez
	} {
		if got := needsTeamScope(teamScopeCtx{Named: namesSubject(c.q, svcs, nil)}, c.q); got != c.need {
			t.Errorf("%q: takım gerekli=%v, beklenen %v", c.q, got, c.need)
		}
	}
}
