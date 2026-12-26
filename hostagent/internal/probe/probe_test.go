package probe

import (
	"context"
	"encoding/pem"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.opentelemetry.io/collector/pdata/pmetric/pmetricotlp"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"

	"github.com/cilcenk/coremetry/hostagent/internal/config"
)

type otlp struct {
	pmetricotlp.UnimplementedGRPCServer
}

func (*otlp) Export(context.Context, pmetricotlp.ExportRequest) (pmetricotlp.ExportResponse, error) {
	return pmetricotlp.NewExportResponse(), nil
}

func cfg(endpoint, protocol, ca string, plain bool) *config.Config {
	return &config.Config{Gateway: config.Gateway{Endpoint: endpoint, Protocol: protocol, CAFile: ca, Insecure: plain}}
}

func TestCollector(t *testing.T) {
	for _, k := range []string{"HTTPS_PROXY", "HTTP_PROXY", "https_proxy", "http_proxy"} {
		t.Setenv(k, "")
	}
	ctx := context.Background()
	answer := func(code int, typ string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/v1/metrics" {
				code = 404
			}
			w.Header().Set("Content-Type", typ)
			w.WriteHeader(code)
		}
	}
	good := httptest.NewTLSServer(answer(200, "application/x-protobuf"))
	defer good.Close()
	ca := filepath.Join(t.TempDir(), "ca.pem")
	if err := os.WriteFile(ca, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: good.Certificate().Raw}), 0o600); err != nil {
		t.Fatal(err)
	}
	down := httptest.NewServer(answer(503, "text/html"))
	defer down.Close()
	page := httptest.NewServer(answer(200, "text/html"))
	defer page.Close()

	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	gs := grpc.NewServer(grpc.Creds(credentials.NewServerTLSFromCert(&good.TLS.Certificates[0])))
	pmetricotlp.RegisterGRPCServer(gs, &otlp{})
	go func() { _ = gs.Serve(l) }()
	defer gs.Stop()
	other, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	empty := grpc.NewServer()
	go func() { _ = empty.Serve(other) }()
	defer empty.Stop()
	shut, _ := net.Listen("tcp", "127.0.0.1:0")
	closed := shut.Addr().String()
	_ = shut.Close()

	for name, c := range map[string]struct {
		cfg *config.Config
		why string // "" = reached
	}{
		"http":             {cfg(good.URL, "http", ca, false), ""},
		"grpc":             {cfg(l.Addr().String(), "grpc", ca, false), ""},
		"http unknown ca":  {cfg(good.URL, "http", "", false), "tanınmıyor"},
		"grpc unknown ca":  {cfg(l.Addr().String(), "grpc", "", false), "tanınmıyor"},
		"router":           {cfg(down.URL, "http", "", true), "çalışmıyor (503)"},
		"page":             {cfg(page.URL, "http", "", true), "web sayfası"},
		"http closed":      {cfg("http://"+closed, "http", "", true), "reddedildi"},
		"grpc closed":      {cfg(closed, "grpc", "", true), "reddedildi"},
		"not a collector":  {cfg(other.Addr().String(), "grpc", "", true), "bir Collector değil"},
		"tls on plaintext": {cfg(other.Addr().String(), "grpc", "", false), "TLS"},
		"no such name":     {cfg("nosuch.invalid:4317", "grpc", "", true), "DNS"},
	} {
		err := Collector(ctx, c.cfg)
		if c.why == "" {
			if err != nil {
				t.Errorf("%s: %v", name, err)
			}
			continue
		}
		if err == nil {
			t.Errorf("%s: reached", name)
			continue
		}
		if why, next := Explain(err, closed); !strings.Contains(why, c.why) || next == "" {
			t.Errorf("%s: %q / %q (%v)", name, why, next, err)
		}
	}
}

func TestCoremetry(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path != config.OpAMPPath || r.Header.Get(HeaderInstall) != "1":
			w.WriteHeader(404)
		case r.Header.Get("Authorization") != "Bearer cma_x":
			w.WriteHeader(401)
		}
	}))
	defer srv.Close()
	o := &config.OpAMP{Endpoint: srv.URL, Insecure: true, Proxy: config.ProxyNone}
	if err := Coremetry(context.Background(), o, "cma_x"); err != nil {
		t.Error(err)
	}
	if err := Coremetry(context.Background(), o, "cma_y"); err != (StatusError{Code: 401}) {
		t.Error(err)
	}
}

// The texts delivery/extension.go really records: plain strings, no types.
func TestExplainRecorded(t *testing.T) {
	for msg, want := range map[string]string{
		"context deadline exceeded":                                 "yanıt gelmiyor",
		"answered 503 Service Unavailable":                          "çalışmıyor (503)",
		"answered 401 Unauthorized":                                 "kabul etmedi (401)",
		"answered 429 Too Many Requests":                            "Collector dolu",
		"answered 400 Bad Request":                                  "kabul etmedi (400)",
		"answered 404 Not Found":                                    "beklenen servis orada değil",
		"answered with a web page: this is not a Collector address": "web sayfası",
		"unexpected HTTP status code received from server: 502 (Bad Gateway); transport: received unexpected content-type \"text/html\"": "çalışmıyor (502)",
		"dial tcp: lookup x.example.internal: no such host":                       "DNS",
		"name resolver error: produced zero addresses":                            "DNS",
		"unknown service opentelemetry.proto.collector.metrics.v1.MetricsService": "bir Collector değil",
		"data refused due to high memory usage":                                   "Collector dolu",
		`connection error: desc = "transport: authentication handshake failed: tls: failed to verify certificate: x509: certificate signed by unknown authority"`:                                   "tanınmıyor",
		`connection error: desc = "transport: Error while dialing: dial tcp 192.0.2.1:4317: connect: connection refused"`:                                                                           "reddedildi",
		`connection error: desc = "transport: authentication handshake failed: read tcp 127.0.0.1:58423->127.0.0.1:58408: wsarecv: An existing connection was forcibly closed by the remote host."`: "şifreleme (TLS) kurulurken kesildi",
		"read tcp 192.0.2.5:50000->192.0.2.1:4317: read: connection reset by peer":                                                                                                                  "bağlantıyı kesti",
		"something new": "Collector veriyi kabul etmedi: something new.",
	} {
		why, next := ExplainRecorded(msg, "otel.example.internal:4317")
		if !strings.Contains(why, want) || next == "" {
			t.Errorf("%q: %q / %q", msg, why, next)
		}
		if strings.Contains(next, "aynı komutu yeniden") || strings.Contains(why, "10 saniyede") {
			t.Errorf("%q: speaks of an install: %q / %q", msg, why, next)
		}
	}
}
