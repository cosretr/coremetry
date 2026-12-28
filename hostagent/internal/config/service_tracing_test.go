package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestServiceTracing(t *testing.T) {
	load := func(block string) (*Config, error) {
		file := filepath.Join(t.TempDir(), "agent.yaml")
		if err := os.WriteFile(file, []byte("gateway: {endpoint: 'gw.example.internal:4317'}\nenvironment: prep\n"+block), 0o600); err != nil {
			t.Fatal(err)
		}
		return Load(file)
	}
	c, err := load("")
	if err != nil || c.ServiceTracing.Any() || c.ServiceTracing.Selects("Tomcat10") {
		t.Fatalf("default: %+v %v", c, err)
	}
	c, err = load("service_tracing: {services: [Tomcat10, 'Orders Api'], service_names: {TOMCAT10: shop}}\n")
	if err != nil || !c.ServiceTracing.Selects("ORDERS api") || c.ServiceTracing.Selects("Orders") || c.ServiceTracing.ServiceName("tomcat10") != "shop" || c.ServiceTracing.ServiceName("x") != "" {
		t.Fatalf("%+v %v", c, err)
	}
	if c, err = load("service_tracing: {services: []}\n"); err != nil || c.ServiceTracing.Any() {
		t.Fatalf("%+v %v", c, err)
	}
	for block, want := range map[string]string{
		"service_tracing: all\n":                                              "want services",
		"service_tracing: {services: all}\n":                                  "want a list",
		"service_tracing: {services: [2024]}\n":                               "quote names",
		"service_tracing: {services: ['*']}\n":                                "not a service name",
		"service_tracing: {services: ['a\\b']}\n":                             "not a service name",
		"service_tracing: {services: ['']}\n":                                 "not a service name",
		"service_tracing: {services: [A, a]}\n":                               "listed twice",
		"service_tracing: {pools: [A]}\n":                                     "unknown key pools",
		"service_tracing: {services: [A], service_names: {A: 'two words'}}\n": "service_names.A",
		"service_tracing: {services: [A], service_names: {A: x, a: y}}\n":     "listed twice",
	} {
		if _, err := load(block); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", block, err)
		}
	}
}
