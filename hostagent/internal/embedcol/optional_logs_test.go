package embedcol

import (
	"bytes"
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"go.opentelemetry.io/collector/pdata/pmetric/pmetricotlp"
	"google.golang.org/grpc"

	"github.com/cilcenk/coremetry/hostagent/internal/collectorcfg"
	"github.com/cilcenk/coremetry/hostagent/internal/delivery"
)

type metricsOnly struct {
	pmetricotlp.UnimplementedGRPCServer
}

func (*metricsOnly) Export(context.Context, pmetricotlp.ExportRequest) (pmetricotlp.ExportResponse, error) {
	return pmetricotlp.NewExportResponse(), nil
}

// The central Collector has no logs pipeline and the Windows events are on by
// default: the metrics are delivered, the refusal is noted apart and the
// Collector's log stays free of export errors. The event log exists on Windows
// only, so a log an application sends stands in for the events.
func TestCentralCollectorWithoutLogs(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	g := grpc.NewServer()
	pmetricotlp.RegisterGRPCServer(g, &metricsOnly{})
	go func() { _ = g.Serve(l) }()
	defer g.Stop()
	h := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/metrics" {
			http.NotFound(w, r)
		}
	}))
	defer h.Close()
	for name, c := range map[string]struct{ gateway, why string }{
		"grpc": {"  endpoint: " + l.Addr().String() + "\n  insecure: true\n", "unknown service opentelemetry.proto.collector.logs"},
		"http": {"  endpoint: " + h.URL + "\n  protocol: http\n  insecure: true\n", "answered 404 Not Found"},
	} {
		t.Run(name, func(t *testing.T) {
			p, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			_, port, _ := net.SplitHostPort(p.Addr().String())
			_ = p.Close()
			p, err = net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			_, port2, _ := net.SplitHostPort(p.Addr().String())
			_ = p.Close()
			file := render(t, c.gateway, collectorcfg.Input{PerfCountersOff: true, Channels: []string{}},
				"otlp: \"on\"\n  logs: \"on\"\n  otlp_http_port: "+port+"\n  otlp_grpc_port: "+port2)
			b, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			b = bytes.Replace(b, []byte("    coremetry_delivery:\n"), []byte("    coremetry_delivery:\n        logs_optional: true\n"), 1)
			if !bytes.Contains(b, []byte("logs_optional")) {
				t.Fatalf("the config has changed its form:\n%s", b)
			}
			if err := os.WriteFile(file, b, 0o600); err != nil {
				t.Fatal(err)
			}
			rec := regexp.MustCompile(`file: (\S+delivery\.json)`).FindStringSubmatch(string(b))[1]
			ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
			defer cancel()
			var log strings.Builder
			cmd := child(ctx, "--config="+file)
			cmd.Stdout, cmd.Stderr = &log, &log
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			var r delivery.Record
			for sent := false; r.NoLogs == "" || r.OK.IsZero(); r, _ = delivery.Read(rec) {
				if !sent {
					if resp, err := http.Post("http://127.0.0.1:"+port+"/v1/logs", "application/json",
						strings.NewReader(`{"resourceLogs":[{"scopeLogs":[{"logRecords":[{"body":{"stringValue":"x"}}]}]}]}`)); err == nil {
						_ = resp.Body.Close()
						sent = true
					}
				}
				if ctx.Err() != nil {
					break
				}
				time.Sleep(50 * time.Millisecond)
			}
			timeout := ctx.Err() != nil
			cancel()
			_ = cmd.Wait()
			if timeout || !strings.Contains(r.NoLogs, c.why) || !r.Since.IsZero() || r.Error != "" {
				t.Errorf("%+v\n%s", r, log.String())
			}
			if strings.Contains(log.String(), "Exporting failed") {
				t.Errorf("the refusal is in the Collector's log:\n%s", log.String())
			}
		})
	}
}
