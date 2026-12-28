package config

import (
	"os"
	"strings"
	"testing"
)

// The shipped example must stay valid. The base dir must be absolute on
// the host OS: "/base" is not absolute on Windows (no drive), which made
// the default log_dir fail there (first Windows CI run, 2026-12-15).
func TestExampleFileParses(t *testing.T) {
	b, err := os.ReadFile("../../agent.example.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Parse(b, t.TempDir()); err != nil {
		t.Fatal(err)
	}
}

// uncommented — the example with the first level of one commented block on.
func uncommented(t *testing.T, block string) *Config {
	t.Helper()
	b, err := os.ReadFile("../../agent.example.yaml")
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(string(b), "\n")
	in := false
	for i, l := range lines {
		if strings.HasPrefix(l, "# "+block+":") {
			in = true
		} else if !strings.HasPrefix(l, "#   ") {
			in = false
		}
		if in {
			lines[i] = strings.TrimPrefix(l, "# ")
		}
	}
	c, err := Parse([]byte(strings.Join(lines, "\n")), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestExampleOpAMPBlockParses(t *testing.T) {
	c := uncommented(t, "opamp")
	if c.OpAMP == nil || c.OpAMP.Endpoint == "" || c.OpAMP.TokenFile == "" {
		t.Fatalf("opamp block: %+v", c.OpAMP)
	}
}

func TestExampleServiceTracingBlockParses(t *testing.T) {
	c := uncommented(t, "service_tracing")
	if !c.ServiceTracing.Selects("tomcat10") || !c.ServiceTracing.Selects("OrdersApi") || c.ServiceTracing.ServiceName("TOMCAT10") != "shop" {
		t.Fatalf("service_tracing block: %+v", c.ServiceTracing)
	}
}

func TestExampleTracingBlockParses(t *testing.T) {
	c := uncommented(t, "tracing")
	if !c.Tracing.Selects("OrdersPool") || !c.Tracing.Selects("Payments Api") || c.Tracing.ServiceName("OrdersPool") == "" {
		t.Fatalf("tracing block: %+v", c.Tracing)
	}
}
