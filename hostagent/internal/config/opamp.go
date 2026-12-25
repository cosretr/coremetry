package config

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"
)

// OpAMP transports. auto starts with WebSocket and changes to plain HTTPS
// polling on the same address when nothing answers over it (a load
// balancer or proxy that does not pass WebSocket).
const (
	OpAMPAuto = "auto"
	OpAMPWS   = "ws"
	OpAMPHTTP = "http"
)

// OpAMPPath — the server's only agent path; used when endpoint has none.
const OpAMPPath = "/v1/opamp"

// OpAMP is the management connection to Coremetry (Settings → Agents;
// docs/agent/opamp-server-design.md S1–S6). Optional: without the block the
// agent runs on its local file only. It never carries telemetry: that goes
// from the Collector to the gateway, whether or not this connection works.
type OpAMP struct {
	Endpoint  string `yaml:"endpoint"`  // https://host[:port][/v1/opamp]
	Transport string `yaml:"transport"` // auto (default) | ws | http
	// Token exists only to be refused with a clear message: the token never
	// stands in the configuration file.
	Token     string `yaml:"token"`
	TokenFile string `yaml:"token_file"` // file holding the cma_… token; read again for every connection
	TokenEnv  string `yaml:"token_env"`  // or: name of the environment variable holding it
	CAFile    string `yaml:"ca_file"`    // default: gateway.ca_file, else system roots
	// Proxy: http(s)://host:port, none = direct. Unset: the machine's
	// HTTPS_PROXY / NO_PROXY. Never taken from gateway.proxy: the way to
	// Coremetry and the way to the gateway are different.
	Proxy    string `yaml:"proxy"`
	NoProxy  string `yaml:"no_proxy"` // hosts that go direct, NO_PROXY syntax
	Fleet    string `yaml:"fleet"`    // coremetry.fleet; optional
	Insecure bool   `yaml:"insecure"` // plaintext; lab only
	// RemoteConfig: on (default) lets Coremetry change what is collected and
	// stop the Collector (package intent, an allow-list). off = report only;
	// settings received earlier are ignored too.
	RemoteConfig string `yaml:"remote_config"`
}

// Values of opamp.remote_config.
const (
	RemoteOn  = "on"
	RemoteOff = "off"
)

// RemoteAllowed — may Coremetry change settings on this host?
func (o *OpAMP) RemoteAllowed() bool { return o != nil && o.RemoteConfig != RemoteOff }

// ProxyNone — opamp.proxy value for "direct, also when the machine has HTTPS_PROXY set".
const ProxyNone = "none"

var (
	fleetRE   = regexp.MustCompile(`^[a-z0-9-]{1,63}$`) // same rule as the server (S2)
	envNameRE = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
)

func (o *OpAMP) applyDefaults(gw Gateway) {
	if o.Transport == "" {
		o.Transport = OpAMPAuto
	}
	if o.RemoteConfig == "" {
		o.RemoteConfig = RemoteOn
	}
	if o.CAFile == "" && !o.Insecure {
		o.CAFile = gw.CAFile
	}
}

// URLs returns the WebSocket and the HTTP form of the endpoint.
func (o *OpAMP) URLs() (ws, http string, err error) {
	u, err := url.Parse(strings.TrimSpace(o.Endpoint))
	if err != nil || u.Host == "" {
		return "", "", fmt.Errorf("not a URL (want https://host[:port])")
	}
	if u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", "", fmt.Errorf("credentials, query and fragment are not allowed")
	}
	secure := false
	switch u.Scheme {
	case "https", "wss":
		secure = true
	case "http", "ws":
	default:
		return "", "", fmt.Errorf("scheme %q not allowed", u.Scheme)
	}
	if !secure && !o.Insecure {
		return "", "", fmt.Errorf("%s:// needs opamp.insecure: true", u.Scheme)
	}
	if secure && o.Insecure {
		return "", "", fmt.Errorf("opamp.insecure is only for http://")
	}
	if u.Path == "" || u.Path == "/" {
		u.Path = OpAMPPath
	}
	w, h := *u, *u
	w.Scheme, h.Scheme = "ws", "http"
	if secure {
		w.Scheme, h.Scheme = "wss", "https"
	}
	return w.String(), h.String(), nil
}

func (o *OpAMP) validate(add func(string, ...any)) {
	if _, _, err := o.URLs(); err != nil {
		add("opamp.endpoint: %v", err)
	}
	switch o.Transport {
	case OpAMPAuto, OpAMPWS, OpAMPHTTP:
	default:
		add("opamp.transport: %q (want auto, ws or http)", o.Transport)
	}
	if o.RemoteConfig != RemoteOn && o.RemoteConfig != RemoteOff {
		add("opamp.remote_config: %q (want on or off)", o.RemoteConfig)
	}
	switch {
	case o.Token != "":
		add("opamp.token: a plain-text token is not accepted in the configuration file; put it into a file only Administrators and SYSTEM can read and set opamp.token_file, or name an environment variable in opamp.token_env")
	case (o.TokenFile == "") == (o.TokenEnv == ""):
		add("opamp: set exactly one of token_file and token_env")
	case o.TokenFile != "" && !isAbs(o.TokenFile):
		add("opamp.token_file: must be an absolute path")
	case o.TokenEnv != "" && (!envNameRE.MatchString(o.TokenEnv) || strings.HasPrefix(strings.ToLower(o.TokenEnv), "cma_")):
		// The value is not echoed: it may be a token pasted by mistake
		// (a real one is a valid variable name, hence the prefix).
		add("opamp.token_env: want the NAME of an environment variable")
	}
	if o.CAFile != "" && !isAbs(o.CAFile) {
		add("opamp.ca_file: must be an absolute path")
	}
	if o.CAFile != "" && o.Insecure {
		add("opamp: ca_file and insecure are mutually exclusive")
	}
	if o.Proxy != "" && o.Proxy != ProxyNone {
		if err := validateProxy(o.Proxy); err != nil {
			add("opamp.proxy: %v", err)
		}
	}
	if o.Fleet != "" && !fleetRE.MatchString(o.Fleet) {
		add("opamp.fleet: [a-z0-9-], ≤63 chars")
	}
}

func validateProxy(s string) error {
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("want http://host:port")
	}
	if u.User != nil {
		return fmt.Errorf("credentials in the proxy URL are not supported")
	}
	return nil
}
