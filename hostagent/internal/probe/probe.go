// Package probe asks, before anything is installed, whether this server
// reaches the central Collector and Coremetry: with the addresses, the
// certificates and the proxy the agent will use, and with a real request.
package probe

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"time"

	"go.opentelemetry.io/collector/pdata/pmetric/pmetricotlp"
	"golang.org/x/net/http/httpproxy"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"

	"github.com/cilcenk/coremetry/hostagent/internal/config"
	"github.com/cilcenk/coremetry/hostagent/internal/delivery"
	"github.com/cilcenk/coremetry/hostagent/internal/opampclient"
)

// Timeout of one probe.
const Timeout = 10 * time.Second

// StatusError — the other side answered, but not with a yes.
type StatusError struct {
	Code int
	Page bool // a web page with status 200
}

func (e StatusError) Error() string {
	if e.Page {
		return "answered with a web page"
	}
	return fmt.Sprintf("answered %d", e.Code)
}

// Collector sends an export request without data: every OTLP receiver
// accepts it and nothing is stored.
func Collector(ctx context.Context, cfg *config.Config) error {
	ctx, cancel := context.WithTimeout(ctx, Timeout)
	defer cancel()
	g := cfg.Gateway
	var tc *tls.Config
	if !g.Insecure {
		var err error
		if tc, err = opampclient.TLS(g.CAFile); err != nil {
			return err
		}
	}
	if g.Protocol == config.ProtocolHTTP {
		body, err := pmetricotlp.NewExportRequest().MarshalProto()
		if err != nil {
			return err
		}
		u := strings.TrimRight(g.Endpoint, "/") + "/v1/metrics"
		proxy, err := gatewayProxy(g, u)
		if err != nil {
			return err
		}
		resp, err := post(ctx, u, nil, body, tc, proxy)
		if err != nil {
			return err
		}
		return resp
	}
	proxy, err := gatewayProxy(g, "https://"+g.Endpoint)
	if err != nil {
		return err
	}
	creds := insecure.NewCredentials()
	if tc != nil {
		creds = credentials.NewTLS(tc)
	}
	// The last network error says more than gRPC's "context deadline exceeded".
	var dialErr atomic.Pointer[error]
	dial := opampclient.Dialer(proxy, tc)
	conn, err := grpc.NewClient("passthrough:///"+g.Endpoint, grpc.WithTransportCredentials(creds), grpc.WithNoProxy(),
		grpc.WithContextDialer(func(ctx context.Context, addr string) (net.Conn, error) {
			c, err := dial(ctx, "tcp", addr)
			if err != nil {
				dialErr.Store(&err)
			}
			return c, err
		}))
	if err != nil {
		return err
	}
	defer conn.Close()
	if _, err = pmetricotlp.NewGRPCClient(conn).Export(ctx, pmetricotlp.NewExportRequest()); err != nil {
		if e := dialErr.Load(); e != nil {
			return *e
		}
	}
	return err
}

// gatewayProxy — what the Collector process will use: gateway.proxy, else the
// machine's environment.
func gatewayProxy(g config.Gateway, target string) (*url.URL, error) {
	u, err := url.Parse(target)
	if err != nil {
		return nil, err
	}
	pc := httpproxy.FromEnvironment()
	if g.Proxy != "" {
		pc.HTTPProxy, pc.HTTPSProxy = g.Proxy, g.Proxy
	}
	if g.NoProxy != "" {
		pc.NoProxy = g.NoProxy
	}
	return pc.ProxyFunc()(u)
}

// HeaderInstall marks the probe: Coremetry answers 403 when the package is
// closed (a package that is closed still serves the servers it added).
const HeaderInstall = "Coremetry-Agent-Install"

// Coremetry checks the management address and the package's token. The
// message carries no identity, so nothing is registered.
func Coremetry(ctx context.Context, o *config.OpAMP, token string) error {
	ctx, cancel := context.WithTimeout(ctx, Timeout)
	defer cancel()
	_, target, err := o.URLs()
	if err != nil {
		return err
	}
	proxy, err := opampclient.Proxy(o, target)
	if err != nil {
		return err
	}
	var tc *tls.Config
	if !o.Insecure {
		if tc, err = opampclient.TLS(o.CAFile); err != nil {
			return err
		}
	}
	answer, err := post(ctx, target, http.Header{"Authorization": {"Bearer " + token}, HeaderInstall: {"1"}}, nil, tc, proxy)
	if err != nil {
		return err
	}
	return answer
}

// post returns the transport error and, apart from it, what the answer says.
func post(ctx context.Context, target string, h http.Header, body []byte, tc *tls.Config, proxy *url.URL) (answer, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	for k, v := range h {
		req.Header[k] = v
	}
	req.Header.Set("Content-Type", "application/x-protobuf")
	tr := &http.Transport{TLSClientConfig: tc, DisableKeepAlives: true}
	tr.DialContext = opampclient.Dialer(proxy, tc) // the proxy, if any, is inside the dialer
	c := &http.Client{Transport: tr, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := c.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err // the address is printed anyway
		}
		return nil, err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
	// 400 / 429: a Collector that dislikes the empty request or is busy.
	if delivery.Answer(resp) == nil || resp.StatusCode == http.StatusBadRequest || resp.StatusCode == http.StatusTooManyRequests {
		return nil, nil
	}
	return StatusError{Code: resp.StatusCode, Page: resp.StatusCode < 300}, nil
}
