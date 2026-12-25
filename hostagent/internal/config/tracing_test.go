package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestTracingBlock(t *testing.T) {
	c, err := Parse([]byte(validYAML), "/base")
	if err != nil || c.Tracing != nil || c.Tracing.Any() || c.Tracing.Selects("x") || c.Tracing.ServiceName("x") != "" {
		t.Fatalf("no block: %+v %v", c.Tracing, err)
	}
	c, err = Parse([]byte(validYAML+"tracing:\n  iis_pools: [OrdersPool, \"Payments Api\"]\n  service_names: { orderspool: siparis }\n"), "/base")
	if err != nil {
		t.Fatal(err)
	}
	tr := c.Tracing
	if !tr.Any() || !tr.Selects("ORDERSPOOL") || !tr.Selects("payments api") || tr.Selects("other") || tr.ServiceName("OrdersPool") != "siparis" || tr.ServiceName("Payments Api") != "" {
		t.Fatalf("%+v", tr)
	}
	for body, any := range map[string]bool{"iis_pools: all": true, "iis_pools: []": false, "service_names: {a: b}": false} {
		c, err := Parse([]byte(validYAML+"tracing:\n  "+body+"\n"), "/base")
		if err != nil || c.Tracing.Any() != any || c.Tracing.Selects("whatever") != any {
			t.Errorf("%s: %+v %v", body, c, err)
		}
	}
	// a pool that is called "all" can be named in a list
	c, err = Parse([]byte(validYAML+"tracing:\n  iis_pools: [all]\n"), "/base")
	if err != nil || c.Tracing.Selects("other") || !c.Tracing.Selects("All") {
		t.Errorf("a pool called all: %+v %v", c, err)
	}
}

func TestTracingRejects(t *testing.T) {
	for body, want := range map[string]string{
		"iis_pools: OrdersPool":                      "want a list",
		"iis_pools: {a: b}":                          "want a list",
		"iis_pools: [2024]":                          "quote names",
		"iis_pools: [[a]]":                           "every entry must be text",
		"iis_pools: ['']":                            "not a pool name",
		"iis_pools: [' a']":                          "not a pool name",
		"iis_pools: [Orders, orders]":                "listed twice",
		"iis_pool: [Orders]":                         "field iis_pool not found",
		"service_names: {Orders: 'a b'}":             "service_names.Orders",
		"service_names: {Orders: a, ORDERS: b}":      "listed twice",
		"service_names: {Orders: '-a'}":              "service_names.Orders",
		"iis_pools: [Orders]\n  recycle: true":       "field recycle not found",
		"iis_pools: [Orders]\n  service_names: [ab]": "cannot unmarshal",
	} {
		if _, err := Parse([]byte(validYAML+"tracing:\n  "+body+"\n"), "/base"); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: err = %v, want %q", body, err, want)
		}
	}
}

func TestPoolChoiceRoundTrip(t *testing.T) {
	for _, in := range []Tracing{{Pools: PoolChoice{All: true}}, {Pools: PoolChoice{Names: []string{"2024", "Payments Api"}}}, {}} {
		b, err := yaml.Marshal(in)
		if err != nil {
			t.Fatal(err)
		}
		var out Tracing
		if err := yaml.Unmarshal(b, &out); err != nil || out.Pools.All != in.Pools.All || strings.Join(out.Pools.Names, "|") != strings.Join(in.Pools.Names, "|") {
			t.Errorf("%s: %+v %v", b, out, err)
		}
	}
}

func TestLoadRemembersTheFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "agent.yaml")
	y := strings.Replace(validYAML, "log_dir: C:\\ProgramData\\Coremetry\\Agent\\logs\nstate_dir: C:\\ProgramData\\Coremetry\\Agent\\state\n", "", 1)
	if err := os.WriteFile(p, []byte(y), 0o600); err != nil {
		t.Fatal(err)
	}
	if c, err := Load(p); err != nil || c.File != p {
		t.Fatalf("%+v %v", c, err)
	}
	if _, err := Parse([]byte(y+"file: x\n"), "/base"); err == nil {
		t.Fatal("file is not a setting")
	}
}
