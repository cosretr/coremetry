package api

import (
	"testing"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// 4xx satırı: çağıran istek hata döndüyse başarı gibi görünmez.
func TestTraceFlow4xxFollowsCaller(t *testing.T) {
	mk := func(id, parent, kind string, http uint16, status string) chstore.SpanRow {
		sp := czSpan(id, parent, "sube-web", "op", kind, 0, 10, nil)
		sp.HTTPStatus, sp.StatusCode = http, status
		return sp
	}
	cases := []struct {
		name   string
		spans  []chstore.SpanRow // son eleman sınanan span
		failed bool
	}{
		{"kök 400", []chstore.SpanRow{mk("r", "", "server", 400, "")}, true},
		{"çağıran 400", []chstore.SpanRow{mk("r", "", "server", 400, ""), mk("c", "r", "client", 400, "")}, true},
		{"çağıran durumu hata", []chstore.SpanRow{mk("r", "", "server", 0, "error"), mk("c", "r", "client", 404, "")}, true},
		{"çağıran 200", []chstore.SpanRow{mk("r", "", "server", 200, ""), mk("c", "r", "client", 404, "")}, false},
		{"çağıran 200, kendi durumu hata", []chstore.SpanRow{mk("r", "", "server", 200, ""), mk("c", "r", "client", 404, "error")}, true},
		{"kodsuz iç adım atlanır", []chstore.SpanRow{mk("r", "", "server", 500, "error"), mk("i", "r", "internal", 0, ""), mk("c", "i", "client", 404, "")}, true},
		{"sonuç bilinmiyor", []chstore.SpanRow{mk("r", "", "server", 0, ""), mk("c", "r", "client", 404, "")}, false},
		// Aynı çağrının iki ucu: CLIENT'ın kendi 404'ü çağıranın hatası sayılmaz.
		{"çağrılan uç, istek 200", []chstore.SpanRow{mk("r", "", "server", 200, ""), mk("c", "r", "client", 404, ""), mk("s", "c", "server", 404, "")}, false},
		{"çağrılan uç, istek 400", []chstore.SpanRow{mk("r", "", "server", 400, ""), mk("c", "r", "client", 400, ""), mk("s", "c", "server", 400, "")}, true},
		{"üstü eksik giriş span'i", []chstore.SpanRow{mk("s", "gone", "server", 400, "")}, true},
		{"üstü eksik CLIENT", []chstore.SpanRow{mk("c", "gone", "client", 404, "")}, false},
		{"200 etkilenmez", []chstore.SpanRow{mk("r", "", "server", 500, "error"), mk("c", "r", "client", 200, "")}, false},
	}
	for _, c := range cases {
		byID := map[string]chstore.SpanRow{}
		for _, sp := range c.spans {
			byID[sp.SpanID] = sp
		}
		if _, got := traceFlowResult(c.spans[len(c.spans)-1], byID); got != c.failed {
			t.Errorf("%s: failed=%v, beklenen %v", c.name, got, c.failed)
		}
	}
}
