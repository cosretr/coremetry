package opampclient

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/open-telemetry/opamp-go/protobufs"
	"golang.org/x/net/http/httpproxy"
	"google.golang.org/protobuf/proto"

	"github.com/cilcenk/coremetry/hostagent/internal/config"
)

// maxMessage bounds what the agent reads from the server; an intent layer
// is at most 64 KiB.
const maxMessage = 4 << 20

// requestTimeout covers one HTTP poll including the body.
const requestTimeout = 30 * time.Second

// tlsConfig — own CA file or the system roots; nil for ws://.
func tlsConfig(o *config.OpAMP) (*tls.Config, error) {
	if !strings.HasPrefix(o.Endpoint, "wss:") {
		return nil, nil
	}
	c := &tls.Config{MinVersion: tls.VersionTLS12}
	if o.CAFile != "" {
		b, err := os.ReadFile(o.CAFile)
		if err != nil {
			return nil, fmt.Errorf("opamp.ca_file: %w", err)
		}
		c.RootCAs = x509.NewCertPool()
		if !c.RootCAs.AppendCertsFromPEM(b) {
			return nil, errors.New("opamp.ca_file: no certificate in the file")
		}
	}
	return c, nil
}

// proxyFor resolves proxy and no_proxy for the endpoint with the same
// library the Collector's HTTPS_PROXY / NO_PROXY go through; "" = direct.
func proxyFor(o *config.OpAMP) (string, error) {
	if o.Proxy == "" {
		return "", nil
	}
	u, err := url.Parse(httpURL(o.Endpoint))
	if err != nil {
		return "", err
	}
	pc := httpproxy.Config{HTTPProxy: o.Proxy, HTTPSProxy: o.Proxy, NoProxy: o.NoProxy}
	p, err := pc.ProxyFunc()(u)
	if err != nil || p == nil {
		return "", err
	}
	return p.String(), nil
}

// httpURL — the plain HTTP transport uses the same path (K1).
func httpURL(ws string) string {
	if rest, ok := strings.CutPrefix(ws, "wss:"); ok {
		return "https:" + rest
	}
	return "http:" + strings.TrimPrefix(ws, "ws:")
}

// errRedirect — following a redirect would hand the token to another host.
var errRedirect = errors.New("the server answered with a redirect; the agent does not follow it (the token would go to another address)")

// pollTransport sits under opamp-go's HTTP client. It keeps the pace,
// adds the token and turns every answer other than 200 into an error:
// opamp-go then repeats the same message instead of dropping it.
type pollTransport struct {
	l     *link
	next  http.RoundTripper
	token func() (string, error)
	ident func(http.Header)
}

func (p *pollTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if !p.l.before(req.Context(), true) {
		return nil, context.Canceled
	}
	tok, err := p.token()
	if err != nil {
		p.l.failed(err.Error(), 0, 0)
		return nil, err
	}
	ctx, cancel := context.WithTimeout(req.Context(), requestTimeout)
	defer cancel()
	req = req.Clone(ctx)
	req.Header.Set("Authorization", "Bearer "+tok)
	p.ident(req.Header)
	resp, err := p.next.RoundTrip(req)
	if err != nil {
		if errors.Is(req.Context().Err(), context.Canceled) {
			return nil, context.Canceled
		}
		p.l.failed(err.Error(), 0, 0)
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		err := fmt.Errorf("server answered %s", resp.Status)
		if resp.StatusCode >= 300 && resp.StatusCode < 400 {
			err = errRedirect
		}
		secs, _ := strconv.Atoi(resp.Header.Get("Retry-After"))
		p.l.failed(err.Error(), resp.StatusCode, time.Duration(secs)*time.Second)
		return nil, err
	}
	// Read here, so the timeout covers the body as well.
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxMessage+1))
	if err == nil && len(body) > maxMessage {
		err = errors.New("the answer is too big")
	}
	var msg protobufs.ServerToAgent
	if err == nil && proto.Unmarshal(body, &msg) != nil {
		err = errors.New("the answer is not OpAMP (a proxy page?)")
	}
	if err != nil {
		p.l.failed(err.Error(), 0, 0)
		return nil, err
	}
	resp.Body = io.NopCloser(bytes.NewReader(body))
	if e := msg.GetErrorResponse(); e != nil {
		p.l.polled(refusal(e))
	} else {
		p.l.polled("")
	}
	return resp, nil
}

func newHTTPClient(l *link, token func() (string, error), ident func(http.Header), tc *tls.Config, proxy string) (*http.Client, error) {
	tr := &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		DialContext:           (&net.Dialer{Timeout: 10 * time.Second}).DialContext,
		TLSClientConfig:       tc,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: requestTimeout,
		IdleConnTimeout:       90 * time.Second,
		MaxIdleConns:          2,
		ForceAttemptHTTP2:     true,
	}
	if proxy != "" {
		u, err := url.Parse(proxy)
		if err != nil {
			return nil, err
		}
		tr.Proxy = http.ProxyURL(u)
	}
	return &http.Client{Transport: &pollTransport{l: l, next: tr, token: token, ident: ident}}, nil
}
