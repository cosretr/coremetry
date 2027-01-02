package embedcol

import (
	"bytes"
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"go.opentelemetry.io/collector/pdata/plog/plogotlp"
	"go.opentelemetry.io/collector/pdata/pmetric"
	"go.opentelemetry.io/collector/pdata/pmetric/pmetricotlp"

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

func render(t *testing.T, gateway string, in collectorcfg.Input, receivers ...string) string {
	t.Helper()
	recv := `otlp: "off"`
	if len(receivers) > 0 {
		recv = receivers[0]
	}
	cfg, err := config.Parse([]byte("environment: prep\nreceivers:\n  collection_interval: 1s\n  "+recv+"\ngateway:\n"+gateway), t.TempDir())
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
		out, err := child(context.Background(), "validate", "--config="+render(t, gw, collectorcfg.Input{IIS: true}, `connections: "on"`)).CombinedOutput()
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

// Host metrics really leave the machine, with the host attributes, also when
// the folder for the event log positions cannot be used.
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
	// The event log receivers exist on Windows only; their extension does not.
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	b = bytes.Replace(b, []byte("\nextensions:\n"), []byte("\nextensions:\n    file_storage:\n        directory: '"+file+"'\n"), 1)
	b = bytes.Replace(b, []byte("\n    extensions:\n"), []byte("\n    extensions:\n        - file_storage\n"), 1)
	if !bytes.Contains(b, []byte("- file_storage\n        - coremetry_delivery\n")) {
		t.Fatalf("the config has changed its form:\n%s", b)
	}
	if err := os.WriteFile(file, b, 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := child(context.Background(), "validate", "--config="+file).CombinedOutput(); err != nil {
		t.Errorf("validate: %v\n%s", err, out)
	}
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

// Host data carries the server's name as service.name; an application's own
// name is never replaced (operator 2026-12-25). Logs, and only logs, carry the
// marker Coremetry recognises server logs by.
func TestServiceName(t *testing.T) {
	seen := make(chan pmetric.ResourceMetrics, 100)
	logKind := make(chan string, 1)
	// The receiver keeps getting data after the test has read what it needs.
	// Its sends end with ctx, or a full channel would keep srv.Close waiting.
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		b, err := io.ReadAll(r.Body)
		if err != nil {
			return // the agent was stopped while sending; a cut body is not bad data
		}
		if r.URL.Path == "/v1/logs" {
			req := plogotlp.NewExportRequest()
			if err := req.UnmarshalProto(b); err != nil {
				t.Error(err)
			}
			for _, rl := range req.Logs().ResourceLogs().All() {
				kind, _ := rl.Resource().Attributes().Get("coremetry.agent.kind")
				select {
				case logKind <- kind.AsString():
				case <-ctx.Done():
				}
			}
			return
		}
		req := pmetricotlp.NewExportRequest()
		if err := req.UnmarshalProto(b); err != nil {
			t.Error(err)
		}
		for _, rm := range req.Metrics().ResourceMetrics().All() {
			select {
			case seen <- rm:
			case <-ctx.Done():
				return
			}
		}
	}))
	defer srv.Close()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	_ = l.Close()
	_, port, _ := net.SplitHostPort(addr)
	b, err := os.ReadFile(render(t, "  endpoint: "+srv.URL+"\n  protocol: http\n  insecure: true\n  compress: false\n",
		collectorcfg.Input{PerfCountersOff: true, Channels: []string{}}, "otlp: \"on\"\n  otlp_http_port: "+port+"\n  otlp_grpc_port: 0\n  logs: on"))
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "collector.yaml")
	// The gRPC port is of no interest here and may be taken on this machine.
	if err := os.WriteFile(file, bytes.ReplaceAll(b, []byte("127.0.0.1:4317"), []byte("127.0.0.1:0")), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := child(ctx, "--config="+file)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { cancel(); _ = cmd.Wait() }()
	post := func(path, body string) {
		for ctx.Err() == nil {
			resp, err := http.Post("http://"+addr+path, "application/json", strings.NewReader(body))
			if err == nil {
				_ = resp.Body.Close()
				if resp.StatusCode == http.StatusOK {
					return
				}
			}
			time.Sleep(100 * time.Millisecond)
		}
	}
	send := func(metric, attrs string) {
		post("/v1/metrics", `{"resourceMetrics":[{"resource":{"attributes":[`+attrs+`]},"scopeMetrics":[{"metrics":[{"name":"`+metric+`","gauge":{"dataPoints":[{"asInt":"1","timeUnixNano":"1"}]}}]}]}]}`)
	}
	send("app.named", `{"key":"service.name","value":{"stringValue":"orders-api"}}`)
	send("app.nameless", "")
	want := map[string]string{"system.memory.utilization": "APP-01", "app.named": "orders-api", "app.nameless": "APP-01"}
	for len(want) > 0 {
		select {
		case <-ctx.Done():
			t.Fatalf("not received: %v", want)
		case rm := <-seen:
			name, _ := rm.Resource().Attributes().Get("service.name")
			if _, ok := rm.Resource().Attributes().Get("coremetry.agent.kind"); ok {
				t.Error("metrics carry the log marker")
			}
			for _, sm := range rm.ScopeMetrics().All() {
				for _, m := range sm.Metrics().All() {
					if w, ok := want[m.Name()]; ok {
						if name.AsString() != w {
							t.Errorf("%s: service.name %q, want %q", m.Name(), name.AsString(), w)
						}
						delete(want, m.Name())
					}
				}
			}
		}
	}
	post("/v1/logs", `{"resourceLogs":[{"resource":{},"scopeLogs":[{"logRecords":[{"body":{"stringValue":"started"}}]}]}]}`)
	select {
	case <-ctx.Done():
		t.Fatal("no log received")
	case kind := <-logKind:
		if kind != "windows-agent" {
			t.Errorf("log marker %q", kind)
		}
	}
}
