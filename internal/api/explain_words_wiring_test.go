package api

// explain_words_wiring_test.go — kurucuların modele giden metni sunucu
// sözlerini taşır (explain_words_test.go'nun saf işlevleri gerçekten bağlı).

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// oldDeployStore — xrStore + başlangıçtan 196 dk önceki tek deploy.
type oldDeployStore struct{ xrStore }

func (oldDeployStore) GetServiceDeploys(context.Context, string, time.Time, time.Time) ([]chstore.Deploy, error) {
	return []chstore.Deploy{{Version: "1.4.1", TimeUnixNs: xrT0.Add(-196 * time.Minute).UnixNano()}}, nil
}

func TestExplainBuildersCarryServerWords(t *testing.T) {
	s := xrServer(t, newDefProvider(t, "x"))
	prev := explainStoreSeam
	explainStoreSeam = oldDeployStore{}
	t.Cleanup(func() { explainStoreSeam = prev })
	an, err := s.buildAnomalyExplain(context.Background(), xrAnomalyID)
	if err != nil {
		t.Fatal(err)
	}
	sh, err := s.buildServiceHealthExplain(context.Background(), "orders-api", xrT0.Add(-time.Hour), xrT0)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ name, user, want string }{
		{"anomali oranı", an.User, "normalin 6,5 katı (%550 artış)"},
		{"anomali deploy kanıtı", an.User, "1.4.1 (grubun başlangıcından 196 dk ÖNCE)"},
		{"anomali deploy hükmü", an.User, "listedeki deploy'lar sebep sayılmaz"},
		{"servis sözü", sh.User, "GET /orders p99: 1 ile 3 ms arasında, ortalama 2 ms, son 3 ms; oynak."},
		{"servis JSON'u", sh.User, `"p99MsByOperation":[{"name":"GET /orders","min":1,"max":3,"avg":2,"current":3}]`},
	} {
		if !strings.Contains(c.user, c.want) {
			t.Errorf("%s: %q yok:\n%s", c.name, c.want, c.user)
		}
	}
}
