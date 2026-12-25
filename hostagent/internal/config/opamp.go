package config

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"regexp"
	"strings"
)

// OpAMP transports.
const (
	TransportAuto = "auto" // WebSocket; HTTP polling where WebSocket is cut
	TransportWS   = "ws"
	TransportHTTP = "http"
)

// OpAMP is the optional connection to Coremetry's management endpoint
// (Settings → Agents). Without the block the agent opens no connection and
// behaves as it did before the block existed. Nothing here can be changed
// from remote.
type OpAMP struct {
	Endpoint string `yaml:"endpoint"` // wss://host[:port]/v1/opamp
	// Token exists only to be refused with a clear message: the token never
	// stands in the configuration file.
	Token     string `yaml:"token"`
	TokenFile string `yaml:"token_file"` // absolute path; read again for every connection
	TokenEnv  string `yaml:"token_env"`  // name of an environment variable
	Fleet     string `yaml:"fleet"`      // coremetry.fleet; optional
	CAFile    string `yaml:"ca_file"`    // default: gateway.ca_file
	Proxy     string `yaml:"proxy"`      // default: gateway.proxy; "none" = direct
	NoProxy   string `yaml:"no_proxy"`   // default: gateway.no_proxy
	Transport string `yaml:"transport"`  // auto (default) | ws | http
	Insecure  bool   `yaml:"insecure"`   // allows ws:// (plaintext); lab only
}

// ProxyNone — opamp.proxy value for "do not use the gateway's proxy".
const ProxyNone = "none"

var (
	fleetRE   = regexp.MustCompile(`^[a-z0-9-]{1,63}$`)
	envNameRE = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,127}$`)
	tokenRE   = regexp.MustCompile(`^cma_[A-Za-z0-9_-]{1,256}$`)
)

func (o *OpAMP) applyDefaults(g Gateway) {
	if o.Transport == "" {
		o.Transport = TransportAuto
	}
	if o.CAFile == "" {
		o.CAFile = g.CAFile
	}
	switch o.Proxy {
	case "":
		o.Proxy = g.Proxy
		if o.NoProxy == "" {
			o.NoProxy = g.NoProxy
		}
	case ProxyNone:
		o.Proxy, o.NoProxy = "", ""
	}
}

func (o *OpAMP) validate(add func(string, ...any)) {
	// Messages never repeat the endpoint or proxy: a mistyped value may
	// carry a credential.
	u, err := url.Parse(o.Endpoint)
	switch {
	case err != nil || u.Host == "" || (u.Scheme != "wss" && u.Scheme != "ws"):
		add("opamp.endpoint: want wss://host[:port]/v1/opamp")
	case u.User != nil || u.RawQuery != "" || u.Fragment != "":
		add("opamp.endpoint: no credentials, query or fragment allowed")
	case u.Path == "" || u.Path == "/":
		add("opamp.endpoint: the path is missing (Coremetry listens on /v1/opamp)")
	case u.Scheme == "ws" && !o.Insecure:
		add("opamp.endpoint: ws:// sends the token in plain text and needs opamp.insecure: true (lab only)")
	}
	switch {
	case o.Token != "":
		add("opamp.token: a plain-text token is not accepted in the configuration file; put it into a file only Administrators and SYSTEM can read and set opamp.token_file, or name an environment variable in opamp.token_env")
	case o.TokenFile == "" && o.TokenEnv == "":
		add("opamp: set opamp.token_file or opamp.token_env")
	case o.TokenFile != "" && o.TokenEnv != "":
		add("opamp: set token_file or token_env, not both")
	case o.TokenFile != "" && !isAbs(o.TokenFile):
		add("opamp.token_file: must be an absolute path")
	case o.TokenEnv != "" && !envNameRE.MatchString(o.TokenEnv):
		add("opamp.token_env: want the NAME of an environment variable")
	}
	if o.Fleet != "" && !fleetRE.MatchString(o.Fleet) {
		add("opamp.fleet: lower case letters, digits and -, ≤63 chars")
	}
	if o.CAFile != "" && !isAbs(o.CAFile) {
		add("opamp.ca_file: must be an absolute path")
	}
	if o.Proxy != "" {
		p, err := url.Parse(o.Proxy)
		if err != nil || (p.Scheme != "http" && p.Scheme != "https") || p.Host == "" || p.User != nil {
			add("opamp.proxy: want http://host:port without credentials, or none")
		}
	}
	switch o.Transport {
	case TransportAuto, TransportWS, TransportHTTP:
	default:
		add("opamp.transport: %q (want auto, ws or http)", o.Transport)
	}
}

// ReadToken resolves the reference. Called for every connection, so a
// rotated token file is picked up without a restart. Errors never contain
// the token.
func (o *OpAMP) ReadToken() (string, error) {
	var raw, from string
	if o.TokenFile != "" {
		from = "opamp.token_file"
		b, err := os.ReadFile(o.TokenFile)
		if err != nil {
			return "", fmt.Errorf("%s: %w", from, err)
		}
		if len(b) > 4096 {
			return "", errors.New(from + ": the file is too big for a token")
		}
		raw = strings.TrimPrefix(string(b), "\ufeff")
	} else {
		from = "opamp.token_env " + o.TokenEnv
		raw = os.Getenv(o.TokenEnv)
	}
	tok := strings.TrimSpace(raw)
	switch {
	case tok == "":
		return "", errors.New(from + ": empty")
	case !tokenRE.MatchString(tok):
		return "", errors.New(from + ": not a Coremetry agent token (one line, starts with cma_)")
	}
	return tok, nil
}
