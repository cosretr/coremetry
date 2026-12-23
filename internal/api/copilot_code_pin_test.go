package api

import (
	"errors"
	"testing"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/devops"
)

func TestSiblingPinService(t *testing.T) {
	type row struct {
		repo string
		err  error
	}
	boom := errors.New("ch")
	for _, tt := range []struct {
		name  string
		stack string
		spans []string
		rows  map[string]row
		want  string
	}{
		{"log adının satırı yok, span yazımı pinli", "orders-api", []string{"edge", "orders-api-prod"},
			map[string]row{"orders-api-prod": {repo: "SHOP/orders"}}, "orders-api-prod"},
		{"log adının kendi satırı var", "orders-api", []string{"orders-api-prod"},
			map[string]row{"orders-api": {}, "orders-api-prod": {repo: "SHOP/orders"}}, "orders-api"},
		{"span yazımı pinsiz", "orders-api", []string{"orders-api-prod"},
			map[string]row{"orders-api-prod": {}}, "orders-api"},
		{"başka servisin pini alınmaz", "orders-api", []string{"billing-prod"},
			map[string]row{"billing-prod": {repo: "SHOP/billing"}}, "orders-api"},
		{"iki yazım farklı depoya pinli", "orders-api", []string{"orders-api-dev", "orders-api-prod"},
			map[string]row{"orders-api-dev": {repo: "a"}, "orders-api-prod": {repo: "b"}}, "orders-api"},
		{"iki yazım aynı depoya pinli", "orders-api", []string{"orders-api-dev", "orders-api-prod"},
			map[string]row{"orders-api-dev": {repo: "a"}, "orders-api-prod": {repo: "a"}}, "orders-api-dev"},
		{"yazımın satırı okunamadı → o yazım (çağıran iptal eder)", "orders-api", []string{"orders-api-prod"},
			map[string]row{"orders-api-prod": {err: boom}}, "orders-api-prod"},
		{"ad zaten span adı", "orders-api-prod", []string{"orders-api-dev", "orders-api-prod"},
			map[string]row{"orders-api-dev": {repo: "a"}}, "orders-api-prod"},
		{"boş ad", "", []string{"orders-api"}, nil, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := siblingPinService(tt.stack, tt.spans, devops.ResolveConfig{}, func(n string) (string, bool, error) {
				r, ok := tt.rows[n]
				return r.repo, ok, r.err
			})
			if got != tt.want {
				t.Fatalf("got %q, istenen %q", got, tt.want)
			}
		})
	}
}

func TestSpanServiceNames(t *testing.T) {
	got := spanServiceNames([]chstore.SpanRow{{ServiceName: "b"}, {ServiceName: ""}, {ServiceName: "a"}, {ServiceName: "b"}})
	if len(got) != 2 || got[0] != "a" || got[1] != "b" {
		t.Fatalf("%v", got)
	}
}
