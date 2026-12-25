package app

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/hostagent/internal/collectorcfg"
	"github.com/cilcenk/coremetry/hostagent/internal/config"
)

func testCfg(t *testing.T, skipValidate bool) *config.Config {
	t.Helper()
	dir := t.TempDir()
	return &config.Config{
		Gateway:     config.Gateway{Endpoint: "otel-gateway.example.internal:4317", Protocol: config.ProtocolGRPC},
		Environment: "prep",
		Collector:   config.Collector{Path: filepath.Join(dir, "missing-otelcol"), MemoryLimitMiB: 256, SkipValidate: skipValidate},
		Receivers:   config.Receivers{IIS: config.IISOff, CollectionInterval: "60s", Logs: config.LogsOn},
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

// Which saved event log positions the next Collector finds.
func TestWriteCollectorConfigDropsOldPositions(t *testing.T) {
	cfg := testCfg(t, true)
	external := cfg.Collector.Path
	var buf bytes.Buffer
	write := func(path string) {
		t.Helper()
		cfg.Collector.Path = path
		if _, err := WriteCollectorConfig(context.Background(), cfg, log.New(&buf, "", 0)); err != nil {
			t.Fatal(err)
		}
	}
	dir := filepath.Join(cfg.StateDir, collectorcfg.PositionsDir)
	file := filepath.Join(dir, "receiver_windowseventlog_system")
	save := func() {
		t.Helper()
		if err := os.MkdirAll(dir, 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	exists := func() bool { _, err := os.Stat(file); return err == nil }

	write("") // the built-in Collector
	save()
	write("")
	cfg.Environment = "test" // another config, still the built-in one
	write("")
	if !exists() {
		t.Fatalf("the position of the last run is gone: %s", buf.String())
	}
	write(external)
	write("")
	if exists() || !strings.Contains(buf.String(), "windowseventlog/system") {
		t.Errorf("the position from before collector.path is still there: %s", buf.String())
	}
	if left, _ := os.ReadDir(dir); len(left) != 0 {
		t.Errorf("left behind: %v", left)
	}
	// Cannot be removed (the renamed name is taken by a folder): it goes on.
	save()
	if err := os.MkdirAll(filepath.Join(file+".old", "x"), 0o750); err != nil {
		t.Fatal(err)
	}
	write(external)
	write("")
	if !strings.Contains(buf.String(), "may be sent twice") {
		t.Errorf("no warning: %s", buf.String())
	}
}

func TestCollectorVerifier(t *testing.T) {
	cfg := testCfg(t, true)
	if CollectorVerifier(cfg) != nil {
		t.Fatal("verifier without collector.sha256")
	}
	if err := os.WriteFile(cfg.Collector.Path, []byte("fake"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg.Collector.SHA256 = strings.Repeat("0", 64)
	if err := CollectorVerifier(cfg)(); err == nil || !strings.Contains(err.Error(), "sha256 mismatch") {
		t.Fatalf("wrong pin: %v", err)
	}
	sum := sha256.Sum256([]byte("fake"))
	cfg.Collector.SHA256 = hex.EncodeToString(sum[:])
	if err := CollectorVerifier(cfg)(); err != nil {
		t.Fatalf("correct pin rejected: %v", err)
	}
}

func mustExe(t *testing.T) string {
	t.Helper()
	p, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestPermissionTargets(t *testing.T) {
	cfg := testCfg(t, true)
	cfgPath := filepath.Join(t.TempDir(), "agent.yaml")
	got := PermissionTargets(cfgPath, cfg)
	want := map[string]string{
		"config file":   cfgPath,
		"data dir":      filepath.Dir(cfgPath),
		"log dir":       cfg.LogDir,
		"state dir":     cfg.StateDir,
		"collector":     cfg.Collector.Path,
		"collector dir": filepath.Dir(cfg.Collector.Path),
	}
	if len(got) != len(want) {
		t.Fatalf("targets = %+v", got)
	}
	for _, g := range got {
		if want[g.What] != g.Path || g.Dir != strings.HasSuffix(g.What, "dir") {
			t.Errorf("target %+v", g)
		}
	}
	// Built in: the agent's own binary is what must not be writable.
	embedded := *cfg
	embedded.Collector.Path = ""
	if b := CollectorBinary(&embedded); b.Path != mustExe(t) || len(b.Prefix) != 1 || PermissionTargets(cfgPath, &embedded)[4].Path != b.Path {
		t.Errorf("built-in collector: %+v", b)
	}
	cfg.OpAMP = &config.OpAMP{TokenFile: "/x/opamp-token"}
	got = PermissionTargets(cfgPath, cfg)
	if g := got[len(got)-1]; len(got) != len(want)+1 || g.Path != "/x/opamp-token" || !g.Secret {
		t.Errorf("token file target %+v", g)
	}
}

// The management connection is optional: whatever is wrong with it, the
// Collector side keeps running.
func TestBrokenOpAMPDoesNotStopTheAgent(t *testing.T) {
	cfg := testCfg(t, true)
	cfg.OpAMP = &config.OpAMP{Endpoint: "https://127.0.0.1:1", Transport: config.OpAMPAuto, TokenFile: filepath.Join(t.TempDir(), "none")}
	if err := os.MkdirAll(cfg.LogDir, 0o750); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	if err := Run(ctx, cfg, log.New(io.Discard, "", 0), nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(cfg.StateDir, CollectorConfigName)); err != nil {
		t.Fatalf("collector config not written: %v", err)
	}
}
