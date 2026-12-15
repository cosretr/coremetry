package metricsrc

import (
	"testing"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/vmetrics"
)

// vmetrics.Service.SystemHostsPrimary, Decide'ın system.* kuralıyla aynı
// cevabı vermeli (vmetrics metricsrc'yi içe aktaramaz: test döngüsü).
func TestSystemHostsPrimaryMatchesDecide(t *testing.T) {
	for _, name := range chstore.HostSystemSources {
		if f := FamilyOf(name); f != FamilyOTelInfra {
			t.Fatalf("%s ailesi %s, otel_infra bekleniyor", name, f)
		}
	}
	off := vmetrics.New()
	on := vmetrics.New()
	on.Configure(vmetrics.Settings{Enabled: true, BaseURL: "http://vm.invalid:8428"})
	for _, svc := range []*vmetrics.Service{off, on} {
		want := UsesVM(FamilyOf(chstore.HostSysMemUse), svc.Configured())
		if got := svc.SystemHostsPrimary(); got != want {
			t.Fatalf("SystemHostsPrimary=%v, Decide=%v", got, want)
		}
	}
	if !on.SystemHostsPrimary() || off.SystemHostsPrimary() {
		t.Fatal("yapılandırılmış VM birincil olmalı, yapılandırılmamış olmamalı")
	}
}
