package config

import (
	"os"
	"path/filepath"
	"testing"
)

// agent.yaml files as published versions left them on servers: 0.10.2707 is
// its example filled in, with the line install added; 0.10.2716 is what
// "install" and the questions about the IIS pools wrote. An upgrade never
// changes the file, so it has to load for good.
func TestPublishedFilesLoad(t *testing.T) {
	load := func(version string) (*Config, []byte) {
		t.Helper()
		p := filepath.Join("testdata", "agent-"+version+".yaml")
		c, err := Load(p)
		if err != nil {
			t.Fatalf("%s: %v", version, err)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		return c, b
	}
	for _, v := range []string{"0.10.2707", "0.10.2716"} {
		c, b := load(v)
		if c.Gateway.Endpoint != "otel-gateway.example.internal:4317" || c.Environment != "prep" || c.LogDir != `E:\Logs\Coremetry\Agent` ||
			!c.Collector.Embedded() || c.Receivers.Logs != LogsOff || c.Receivers.Connections != ConnectionsOff || len(c.Gateway.AllowedDomains) != 0 {
			t.Errorf("%s: %+v", v, c)
		}
		// Pools can be chosen in it, and the names given before stay.
		want := Tracing{Pools: PoolChoice{All: true}}
		if c.Tracing != nil {
			want.ServiceNames = c.Tracing.ServiceNames
		}
		if _, err := SetTracing(b, want); err != nil {
			t.Errorf("%s: %v", v, err)
		}
	}
	if c, _ := load("0.10.2707"); c.Tracing != nil || c.OpAMP == nil || c.OpAMP.TokenFile == "" || c.Gateway.Proxy == "" {
		t.Errorf("0.10.2707: %+v", c)
	}
	if c, _ := load("0.10.2716"); !c.Tracing.Selects("OrdersPool") || !c.Tracing.Selects("Payments Api") || c.Tracing.ServiceName("OrdersPool") != "orders" || c.ServiceName != "app-win-01" {
		t.Errorf("0.10.2716: %+v", c.Tracing)
	}
}
