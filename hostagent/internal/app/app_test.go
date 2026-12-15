package app

import (
	"bytes"
	"context"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cilcenk/coremetry/hostagent/internal/config"
)

func testCfg(t *testing.T, skipValidate bool) *config.Config {
	t.Helper()
	dir := t.TempDir()
	return &config.Config{
		Gateway:     config.Gateway{Endpoint: "otel-gateway.example.internal:4317", Protocol: config.ProtocolGRPC},
		Environment: "prep",
		Collector:   config.Collector{Path: filepath.Join(dir, "missing-otelcol"), MemoryLimitMiB: 256, SkipValidate: skipValidate},
		Receivers:   config.Receivers{IIS: config.IISOff, CollectionInterval: "60s"},
		LogDir:      filepath.Join(dir, "logs"),
		StateDir:    filepath.Join(dir, "state"),
	}
}

func TestWriteCollectorConfig(t *testing.T) {
	var buf bytes.Buffer
	logger := log.New(&buf, "", 0)
	ctx := context.Background()

	// Validation off: written.
	cfg := testCfg(t, true)
	p, err := WriteCollectorConfig(ctx, cfg, logger)
	if err != nil {
		t.Fatal(err)
	}
	first, _ := os.ReadFile(p)
	if !strings.Contains(string(first), "otlp/gateway") {
		t.Fatalf("rendered: %s", first)
	}
	// Same input again: unchanged, no rewrite.
	if _, err := WriteCollectorConfig(ctx, cfg, logger); err != nil || !strings.Contains(buf.String(), "unchanged") {
		t.Fatalf("unchanged path: %v %s", err, buf.String())
	}

	// Validation on, collector missing, previous file present → keep previous.
	cfg.Collector.SkipValidate = false
	cfg.Environment = "prod"
	if _, err := WriteCollectorConfig(ctx, cfg, logger); err != nil {
		t.Fatalf("with previous file: %v", err)
	}
	kept, _ := os.ReadFile(p)
	if string(kept) != string(first) || !strings.Contains(buf.String(), "keeping previous") {
		t.Fatal("invalid config replaced the previous one")
	}
	if _, err := os.Stat(p + ".new"); !os.IsNotExist(err) {
		t.Fatal(".new left behind")
	}

	// Validation on, nothing to fall back to → error.
	if _, err := WriteCollectorConfig(ctx, testCfg(t, false), logger); err == nil {
		t.Fatal("want error without a previous config")
	}
}
