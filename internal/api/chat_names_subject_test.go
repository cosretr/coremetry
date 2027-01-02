package api

import "testing"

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
		{"en çok hata alan servisler", true},
		{"timeout hataları nerede?", true},
		{"servislerimden orders-api nasıl?", true}, // takım biçimli soru değişmez
	} {
		if got := needsTeamScope(teamScopeCtx{Named: namesSubject(c.q, svcs, nil)}, c.q); got != c.need {
			t.Errorf("%q: takım gerekli=%v, beklenen %v", c.q, got, c.need)
		}
	}
}
