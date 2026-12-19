package api

import (
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// Sıfır exception kanıtı, okumanın kapsamını söyler: exception olmaması span
// hatası olmadığı anlamına gelmez, anlatım sağlık hükmü vermemeli.
func TestRenderServiceExceptionsZeroScopeNote(t *testing.T) {
	out := renderServiceExceptionsTR("orders-api", nil, 3600)
	for _, want := range []string{"teknik hata (exception) yok", "span hata oranı", "sağlık hükmü verme"} {
		if !strings.Contains(out, want) {
			t.Errorf("sıfır exception kanıtında %q yok:\n%s", want, out)
		}
	}
	full := renderServiceExceptionsTR("orders-api", []chstore.ExceptionRow{{Type: "java.io.IOException", Count: 3}}, 3600)
	if strings.Contains(full, "sağlık hükmü verme") {
		t.Errorf("dolu exception kanıtına kapsam notu girmemeli:\n%s", full)
	}
}

// Deploy etkisi: bir pencerede trafik yoksa sıfırlar kıyas gibi yazılmaz.
func TestRenderDeployEvidenceNoTrafficWindow(t *testing.T) {
	now := time.Now()
	ts := now.Add(-2 * time.Hour).UnixNano()
	cases := []struct {
		name          string
		before, after chstore.DeployImpactStats
		want, notWant []string
	}{
		{"öncesi boş", chstore.DeployImpactStats{}, chstore.DeployImpactStats{Count: 10, RPS: 0.02, ErrorRate: 0.2, P99Ms: 1399},
			[]string{"öncesinde trafik yok", "sonrası 10 span", "p99 1399ms", "error %20.00"}, []string{"0ms→", "%0.00→"}},
		{"sonrası boş", chstore.DeployImpactStats{Count: 50, RPS: 0.1, P99Ms: 210}, chstore.DeployImpactStats{},
			[]string{"sonrasında trafik yok", "öncesi 50 span"}, []string{"→0ms"}},
		{"ikisi boş", chstore.DeployImpactStats{}, chstore.DeployImpactStats{},
			[]string{"öncesinde ve sonrasında trafik yok"}, []string{"p99"}},
		{"ikisi dolu", chstore.DeployImpactStats{Count: 50, RPS: 0.1, P99Ms: 210}, chstore.DeployImpactStats{Count: 60, RPS: 0.1, P99Ms: 480},
			[]string{"p99 210ms→480ms"}, []string{"trafik yok"}},
	}
	for _, c := range cases {
		imp := &chstore.DeployImpact{Service: "orders-api", Version: "v2", Before: c.before, After: c.after}
		out := renderDeployEvidenceTR([]guidedDeployRef{{Service: "orders-api", Version: "v2", TimeNs: ts}}, []*chstore.DeployImpact{imp}, 24*time.Hour, now)
		for _, w := range c.want {
			if !strings.Contains(out, w) {
				t.Errorf("%s: %q yok:\n%s", c.name, w, out)
			}
		}
		for _, w := range c.notWant {
			if strings.Contains(out, w) {
				t.Errorf("%s: %q olmamalı:\n%s", c.name, w, out)
			}
		}
		if strings.Count(out, "\n") != 2 {
			t.Errorf("%s: satır sayısı bozuk:\n%q", c.name, out)
		}
	}
}
