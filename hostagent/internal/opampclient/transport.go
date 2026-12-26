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
	"time"

	"github.com/open-telemetry/opamp-go/protobufs"
	"google.golang.org/protobuf/proto"

	"github.com/cilcenk/coremetry/hostagent/internal/config"
)

// maxMessage bounds what the agent reads from the server; an intent layer
// is at most 64 KiB.
const maxMessage = 4 << 20

// requestTimeout covers one HTTP poll including the body.
const requestTimeout = 30 * time.Second

// tlsConfig — the system roots plus opamp.ca_file; nil for a plaintext
// connection (opamp-go turns any non-nil config into wss).
func tlsConfig(o *config.OpAMP) (*tls.Config, error) {
	if o.Insecure {
		return nil, nil
	}
	return TLS(o.CAFile)
}

// TLS — the system roots plus the certificates in caFile ("" = none).
func TLS(caFile string) (*tls.Config, error) {
	c := &tls.Config{MinVersion: tls.VersionTLS12}
	if p := caFile; p != "" {
		b, err := os.ReadFile(p)
		if err != nil {
			return nil, fmt.Errorf("ca_file: %w", err)
		}
		pool, err := x509.SystemCertPool()
		if err != nil {
			pool = x509.NewCertPool()
		}
		if !pool.AppendCertsFromPEM(b) {
			return nil, fmt.Errorf("ca_file %s: no PEM certificate in it", p)
		}
		c.RootCAs = pool
	}
	return c, nil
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

func newHTTPClient(l *link, token func() (string, error), ident func(http.Header), tc *tls.Config, proxy *url.URL) *http.Client {
	tr := &http.Transport{
		Proxy:                 http.ProxyURL(proxy), // nil = direct
		DialContext:           (&net.Dialer{Timeout: 10 * time.Second}).DialContext,
		TLSClientConfig:       tc.Clone(),
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: requestTimeout,
		IdleConnTimeout:       90 * time.Second,
		MaxIdleConns:          2,
		// HTTP/1.1 only: net/http would offer h2 to an https:// proxy too and
		// then send it an HTTP/1.1 CONNECT.
		Protocols: new(http.Protocols),
	}
	tr.Protocols.SetHTTP1(true)
	return &http.Client{Transport: &pollTransport{l: l, next: tr, token: token, ident: ident}}
}
