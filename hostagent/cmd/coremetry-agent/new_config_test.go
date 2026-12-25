package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cilcenk/coremetry/hostagent/internal/config"
)

func TestCreateConfigFromFlags(t *testing.T) {
	base := t.TempDir()
	ca := filepath.Join(base, "company.pem")
	if err := os.WriteFile(ca, []byte("PEM"), 0o600); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(base, "Coremetry", "Agent", "agent.yaml") // the folders do not exist
	n := NewConfig{Endpoint: "otel-gateway.example.internal:4317", Environment: "prep", ServiceName: "orders-web", CAFile: ca}
	undo, err := createConfig(path, n)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	copied := filepath.Join(filepath.Dir(path), "ca.pem")
	if cfg.Gateway.Endpoint != n.Endpoint || cfg.Environment != "prep" || cfg.ServiceName != "orders-web" || cfg.Gateway.CAFile != copied {
		t.Errorf("config %+v", cfg)
	}
	if b, _ := os.ReadFile(copied); string(b) != "PEM" {
		t.Errorf("ca copy %q", b)
	}
	// Flags never change a file that is there; without flags it is used as is.
	if _, err := createConfig(path, n); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Errorf("second run with flags: %v", err)
	}
	if u, err := createConfig(path, NewConfig{}); err != nil {
		t.Error(err)
	} else if u(); !exists(path) {
		t.Error("undo removed a file this call did not create")
	}
	undo()
	if exists(path) || exists(copied) || !exists(ca) {
		t.Error("undo: created files stay or the source is gone")
	}
}

func TestCreateConfigRefusals(t *testing.T) {
	for name, n := range map[string]NewConfig{
		"no env":      {Endpoint: "gw.example.internal:4317"},
		"no endpoint": {Environment: "prep"},
		"bad address": {Endpoint: "gw.example.internal", Environment: "prep"},
		"no such ca":  {Endpoint: "gw.example.internal:4317", Environment: "prep", CAFile: "/nope/ca.pem"},
	} {
		path := filepath.Join(t.TempDir(), "agent", "agent.yaml")
		if _, err := createConfig(path, n); err == nil {
			t.Errorf("%s: accepted", name)
		}
		if exists(filepath.Dir(path)) {
			t.Errorf("%s: something was written", name)
		}
	}
}

func TestCreateConfigHTTPS(t *testing.T) {
	path := filepath.Join(t.TempDir(), "agent.yaml")
	if _, err := createConfig(path, NewConfig{Endpoint: "https://gw.example.internal:4318", Environment: "prep"}); err != nil {
		t.Fatal(err)
	}
	if cfg, err := config.Load(path); err != nil || cfg.Gateway.Protocol != config.ProtocolHTTP {
		t.Fatalf("%v %v", cfg, err)
	}
}

// Plain "install" on a new server: folder + starter file, nothing installed.
func TestCreateConfigStarter(t *testing.T) {
	path := filepath.Join(t.TempDir(), "Coremetry", "Agent", "agent.yaml")
	if _, err := createConfig(path, NewConfig{}); !errors.Is(err, errFillIn) {
		t.Fatalf("err = %v", err)
	}
	if _, err := config.Load(path); err == nil || !strings.Contains(err.Error(), "gateway.endpoint") {
		t.Errorf("empty starter: %v", err)
	}
	b, _ := os.ReadFile(path)
	b = []byte(strings.Replace(string(b), `endpoint: ""`, "endpoint: gw.example.internal:4317", 1))
	if _, err := config.Parse(b, filepath.Dir(path)); err != nil {
		t.Errorf("filled-in starter: %v", err)
	}
}

func exists(p string) bool { _, err := os.Stat(p); return err == nil }
