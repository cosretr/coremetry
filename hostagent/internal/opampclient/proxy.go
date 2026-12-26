package opampclient

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/base64"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"time"

	"github.com/gorilla/websocket"
	"golang.org/x/net/http/httpproxy"

	"github.com/cilcenk/coremetry/hostagent/internal/config"
)

// The WebSocket library's own proxy code panics on a CONNECT answer without
// a reason phrase, in a goroutine nobody can recover, and knows no https://
// proxy. A panic there would take the Collector down, so it is switched off
// (opamp-go copies DefaultDialer) and dialer() below speaks to the proxy.
func init() { websocket.DefaultDialer.Proxy = nil }

// proxyFor returns the proxy for target; nil = direct. An opamp.proxy is used
// for every address no_proxy does not name. Without one the machine's
// environment decides (HTTPS_PROXY / NO_PROXY); none = direct in any case.
// gateway.proxy is never used here.
func proxyFor(o *config.OpAMP, target string) (*url.URL, error) {
	if o.Proxy == config.ProxyNone {
		return nil, nil
	}
	if o.Proxy != "" && o.NoProxy == "" {
		return url.Parse(o.Proxy)
	}
	u, err := url.Parse(target)
	if err != nil {
		return nil, err
	}
	pc := httpproxy.FromEnvironment()
	if o.Proxy != "" {
		pc = &httpproxy.Config{HTTPProxy: o.Proxy, HTTPSProxy: o.Proxy}
	}
	if o.NoProxy != "" {
		pc.NoProxy = o.NoProxy
	}
	return pc.ProxyFunc()(u)
}

// Proxy and Dialer — the same way out for the check before an install.
func Proxy(o *config.OpAMP, target string) (*url.URL, error) { return proxyFor(o, target) }

// Dialer connects to an address through proxy (nil = direct).
func Dialer(proxy *url.URL, tlsCfg *tls.Config) func(ctx context.Context, network, addr string) (net.Conn, error) {
	return dialer(proxy, tlsCfg)
}

// dialer connects through proxy (nil = direct). Every step ends with ctx.
func dialer(proxy *url.URL, tlsCfg *tls.Config) func(ctx context.Context, network, addr string) (net.Conn, error) {
	d := &net.Dialer{Timeout: 30 * time.Second}
	if proxy == nil {
		return d.DialContext
	}
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		port := proxy.Port()
		if port == "" {
			port = map[string]string{"http": "80", "https": "443"}[proxy.Scheme]
		}
		conn, err := d.DialContext(ctx, network, net.JoinHostPort(proxy.Hostname(), port))
		if err != nil {
			return nil, fmt.Errorf("proxy: %w", err)
		}
		// Reads below do not know ctx: its end expires them.
		release := context.AfterFunc(ctx, func() { _ = conn.SetDeadline(time.Unix(1, 0)) })
		out, err := connect(ctx, conn, proxy, addr, tlsCfg)
		if !release() && err == nil {
			err = context.Cause(ctx)
		}
		if err != nil {
			_ = conn.Close()
			return nil, fmt.Errorf("proxy: %w", err)
		}
		return out, nil
	}
}

func connect(ctx context.Context, conn net.Conn, proxy *url.URL, addr string, tlsCfg *tls.Config) (net.Conn, error) {
	switch proxy.Scheme {
	case "http":
	case "https":
		c := &tls.Config{MinVersion: tls.VersionTLS12}
		if tlsCfg != nil {
			c = tlsCfg.Clone()
		}
		c.ServerName = proxy.Hostname()
		tc := tls.Client(conn, c)
		if err := tc.HandshakeContext(ctx); err != nil {
			return nil, err
		}
		conn = tc
	default:
		return nil, fmt.Errorf("scheme %q is not supported", proxy.Scheme)
	}
	req := &http.Request{Method: http.MethodConnect, URL: &url.URL{Opaque: addr}, Host: addr, Header: http.Header{}}
	if u := proxy.User; u != nil { // only possible from the environment
		pw, _ := u.Password()
		req.Header.Set("Proxy-Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte(u.Username()+":"+pw)))
	}
	if err := req.Write(conn); err != nil {
		return nil, err
	}
	// Nothing follows the answer until we speak, so the reader can go.
	resp, err := http.ReadResponse(bufio.NewReader(conn), req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("CONNECT %s answered %d", addr, resp.StatusCode)
	}
	return conn, nil
}
