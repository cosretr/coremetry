package embedcol

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/hostagent/internal/collectorcfg"
	"github.com/cilcenk/coremetry/hostagent/internal/config"
	"github.com/cilcenk/coremetry/hostagent/internal/delivery"
)

// TestMain doubles as the agent: "<test binary> collector …" is the child.
func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == Subcommand {
		os.Exit(Main(os.Args[2:]))
	}
	os.Exit(m.Run())
}

func render(t *testing.T, gateway string, in collectorcfg.Input) string {
	t.Helper()
	cfg, err := config.Parse([]byte("environment: prep\nreceivers:\n  collection_interval: 1s\n  otlp: \"off\"\ngateway:\n"+gateway), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(cfg.StateDir, 0o750); err != nil { // the agent does this
		t.Fatal(err)
	}
	in.Cfg, in.Host = cfg, collectorcfg.Host{Name: "APP-01", ID: "guid-1", OSType: "windows"}
	b, _, err := collectorcfg.Render(in)
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(t.TempDir(), "collector.yaml")
	if err := os.WriteFile(p, b, 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func child(ctx context.Context, args ...string) *exec.Cmd {
	return exec.CommandContext(ctx, os.Args[0], append([]string{Subcommand}, args...)...)
}

// Every component the template can render is linked in: the config must get
// past decoding. Windows receivers cannot be created elsewhere, which is a
// different error than an unknown type.
func TestEveryRenderedComponentIsKnown(t *testing.T) {
	for name, gw := range map[string]string{
		"grpc": "  endpoint: 127.0.0.1:4317\n  insecure: true\n",
		"http": "  endpoint: http://127.0.0.1:4318\n  protocol: http\n  insecure: true\n",
	} {
		out, err := child(context.Background(), "validate", "--config="+render(t, gw, collectorcfg.Input{IIS: true})).CombinedOutput()
		if strings.Contains(string(out), "unknown type") || strings.Contains(string(out), "decoding failed") {
			t.Errorf("%s: %v\n%s", name, err, out)
		}
		portable := collectorcfg.Input{PerfCountersOff: true, Channels: []string{}}
		if out, err := child(context.Background(), "validate", "--config="+render(t, gw, portable)).CombinedOutput(); err != nil {
			t.Errorf("%s, portable part: %v\n%s", name, err, out)
		}
	}
	bad := filepath.Join(t.TempDir(), "bad.yaml")
	_ = os.WriteFile(bad, []byte("receivers:\n  nosuch: {}\n"), 0o600)
	if err := child(context.Background(), "validate", "--config="+bad).Run(); err == nil {
		t.Error("a broken config passed validate")
	}
}

func TestVersionOutput(t *testing.T) {
	out, err := child(context.Background(), "--version").CombinedOutput()
	if err != nil || !regexp.MustCompile(`version [0-9]+\.[0-9]+\.[0-9]+`).Match(out) {
		t.Errorf("%v: %s", err, out)
	}
}

// Host metrics really leave the machine, with the host attributes.
func TestSendsHostMetrics(t *testing.T) {
	got := make(chan string, 100)
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		select {
		case got <- r.URL.Path + " " + string(b):
		default:
		}
	}))
	defer srv.Close()
	file := render(t, "  endpoint: "+srv.URL+"\n  protocol: http\n  insecure: true\n  compress: false\n",
		collectorcfg.Input{PerfCountersOff: true, Channels: []string{}})
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	var log strings.Builder
	cmd := child(ctx, "--config="+file)
	cmd.Stdout, cmd.Stderr = &log, &log
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	var body string
	select {
	case body = <-got:
	case <-ctx.Done():
	}
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	rec := regexp.MustCompile(`file: (\S+delivery\.json)`).FindStringSubmatch(string(b))[1]
	for r, _ := delivery.Read(rec); r.OK.IsZero(); r, _ = delivery.Read(rec) {
		if ctx.Err() != nil {
			t.Fatalf("no delivery noted in %s\n%s", rec, log.String())
		}
		time.Sleep(50 * time.Millisecond)
	}
	cancel()
	_ = cmd.Wait()
	for _, want := range []string{"/v1/metrics", "system.memory.utilization", "host.name", "APP-01", "host.id", "guid-1", "os.type", "deployment.environment.name", "prep"} {
		if !strings.Contains(body, want) {
			t.Errorf("no %q in the first request (%d bytes)\n%s", want, len(body), log.String())
			return
		}
	}
}
