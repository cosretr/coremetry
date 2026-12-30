// Package config loads and validates the agent's local configuration
// file (docs/agent/windows-agent-design.md, Faz 1). Platform-neutral:
// default paths are derived from %ProgramData% on Windows and from the
// working directory elsewhere, but the rules are the same everywhere.
package config

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"

	"gopkg.in/yaml.v3"
)

// IIS receiver modes.
const (
	IISAuto = "auto" // enable when the IIS service (W3SVC) is installed
	IISOn   = "on"
	IISOff  = "off"
)

// Local OTLP receiver switch.
const (
	OTLPOn  = "on"
	OTLPOff = "off"
)

// Log switch.
const (
	LogsOn  = "on"
	LogsOff = "off"
)

// Windows services switch.
const (
	ServicesOn  = "on"
	ServicesOff = "off"
)

// Windows events switch.
const (
	EventsOn  = "on"
	EventsOff = "off"
)

// Connections switch.
const (
	ConnectionsOn  = "on"
	ConnectionsOff = "off"
)

// Exporter protocols toward the organisation's gateway Collector.
const (
	ProtocolGRPC = "grpc"
	ProtocolHTTP = "http"
)

// Gateway is the organisation's gateway Collector (OTLP target). The
// agent never talks to Coremetry ingest directly.
type Gateway struct {
	Endpoint string `yaml:"endpoint"` // grpc: host:port · http: https://host[:port]
	Protocol string `yaml:"protocol"` // grpc (default) | http
	CAFile   string `yaml:"ca_file"`  // PEM bundle of the organisation CA; empty = system roots
	Insecure bool   `yaml:"insecure"` // plaintext; lab only
	Proxy    string `yaml:"proxy"`    // http(s)://host:port; passed as HTTPS_PROXY to the Collector
	NoProxy  string `yaml:"no_proxy"` // passed as NO_PROXY
	Compress *bool  `yaml:"compress"` // gzip; default true
	// AllowedDomains: the only names endpoint may have, a domain with
	// everything below it. Written by a package install and never changed
	// from Coremetry; empty = no limit.
	AllowedDomains []string `yaml:"allowed_domains"`
}

// Collector is the child process that collects and sends. By default it is
// the one built into the agent; Path names a separately installed
// otelcol-contrib instead (installs from before v0.10.2707).
type Collector struct {
	Path           string `yaml:"path"`             // absolute path to otelcol-contrib(.exe); empty = built in
	MemoryLimitMiB int    `yaml:"memory_limit_mib"` // memory_limiter limit; default 256
	SkipValidate   bool   `yaml:"skip_validate"`    // do not run "<path> validate" before start
	// SHA256 pins the binary: when set, the agent hashes path before every
	// start (and before validate) and refuses to run it on a mismatch.
	SHA256 string `yaml:"sha256"`
}

// Embedded — use the Collector built into the agent.
func (c Collector) Embedded() bool { return c.Path == "" }

// Receivers holds the few switches the allow-list template exposes.
type Receivers struct {
	IIS                string `yaml:"iis"`                 // auto (default) | on | off
	CollectionInterval string `yaml:"collection_interval"` // default 60s
	// Local OTLP receiver for application telemetry (traces, metrics, logs
	// from SDKs or auto-instrumentation on this host). Bound to 127.0.0.1
	// only: the agent never accepts telemetry from other machines.
	OTLP         string `yaml:"otlp"`           // on (default) | off
	OTLPGRPCPort int    `yaml:"otlp_grpc_port"` // default 4317
	OTLPHTTPPort int    `yaml:"otlp_http_port"` // default 4318
	// Logs covers every log this host sends: the Application and System event
	// logs and the logs applications hand to the local OTLP receiver. Off by
	// default (operator 2026-12-25): log volume is a cost to opt in to. An
	// event log list set in Coremetry still counts, it is an explicit choice.
	Logs string `yaml:"logs"` // off (default) | on
	// Services: which Windows services run, stand still or ended with an error.
	// Read only, by the built-in Collector.
	Services string `yaml:"services"` // on (default) | off
	// Events: the few Windows events that explain an outage (a stopped or
	// crashed IIS pool, a crashed program, a restart nobody asked for), picked
	// out by Windows itself. Not the logs: those stay with Logs. Read by the
	// built-in Collector. On by default (operator 2026-12-29).
	Events string `yaml:"events"` // on (default) | off
	// Connections: which process talks to which address and port, from the TCP
	// table of Windows. Read only, by the built-in Collector. Off by default:
	// the load on a real server is not measured yet (operator 2026-12-30).
	Connections string `yaml:"connections"` // off (default) | on
}

// Config is the whole agent configuration file.
type Config struct {
	Gateway          Gateway `yaml:"gateway"`
	Environment      string  `yaml:"environment"`       // deployment.environment.name
	ServiceNamespace string  `yaml:"service_namespace"` // service.namespace; optional
	// The teams this server belongs to, under the names pods use for them.
	UGTeam      string    `yaml:"ug_team"`      // owner; optional
	SYTeam      string    `yaml:"sy_team"`      // operations (SRE); optional
	HostName    string    `yaml:"host_name"`    // host.name override; empty = OS hostname
	ServiceName string    `yaml:"service_name"` // service.name of the host's own data; empty = host name
	Collector   Collector `yaml:"collector"`
	Receivers   Receivers `yaml:"receivers"`
	LogDir      string    `yaml:"log_dir"`
	StateDir    string    `yaml:"state_dir"`
	OpAMP       *OpAMP    `yaml:"opamp"`   // nil = no management connection
	Tracing     *Tracing  `yaml:"tracing"` // nil = no IIS application pool is traced
	// ServiceTracing — the same for Windows services (Java); nil = none.
	ServiceTracing *ServiceTracing `yaml:"service_tracing"`

	// File — where Load read this from; "" for a config made in memory. Not a setting.
	File string `yaml:"-"`
}

// Log retention: two streams (agent.log, otelcol.log), each one active
// file plus LogBackups rotated files of at most LogMaxBytes — together
// ≤ 50 MB (design doc K9 / Faz 1 acceptance).
const (
	LogMaxBytes = 5 << 20
	LogBackups  = 4
)

// DefaultBaseDir — %ProgramData%\Coremetry\Agent on Windows, ./coremetry-agent elsewhere.
func DefaultBaseDir() string {
	if runtime.GOOS == "windows" {
		pd := os.Getenv("ProgramData")
		if pd == "" {
			pd = `C:\ProgramData`
		}
		return filepath.Join(pd, "Coremetry", "Agent")
	}
	return "coremetry-agent"
}

// DefaultPath — the config file location when -config is not given.
func DefaultPath() string { return filepath.Join(DefaultBaseDir(), "agent.yaml") }

// Load reads, defaults and validates the file.
func Load(path string) (*Config, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("config: %w", err)
	}
	c, err := Parse(b, DefaultBaseDir())
	if err != nil {
		return nil, err
	}
	c.File = path
	return c, nil
}

// Parse decodes YAML strictly (unknown keys are errors — the file is an
// allow-list), applies defaults and validates.
func Parse(b []byte, baseDir string) (*Config, error) {
	var c Config
	dec := yaml.NewDecoder(strings.NewReader(string(b)))
	dec.KnownFields(true)
	if err := dec.Decode(&c); err != nil {
		return nil, fmt.Errorf("config: %w", err)
	}
	c.applyDefaults(baseDir)
	if err := c.Validate(); err != nil {
		return nil, err
	}
	return &c, nil
}

func (c *Config) applyDefaults(baseDir string) {
	if c.Gateway.Protocol == "" {
		c.Gateway.Protocol = ProtocolGRPC
	}
	if c.Gateway.Compress == nil {
		t := true
		c.Gateway.Compress = &t
	}
	if c.Collector.MemoryLimitMiB == 0 {
		c.Collector.MemoryLimitMiB = 256
	}
	if c.Receivers.IIS == "" {
		c.Receivers.IIS = IISAuto
	}
	if c.Receivers.CollectionInterval == "" {
		c.Receivers.CollectionInterval = "60s"
	}
	if c.Receivers.OTLP == "" {
		c.Receivers.OTLP = OTLPOn
	}
	if c.Receivers.Logs == "" {
		c.Receivers.Logs = LogsOff
	}
	if c.Receivers.Services == "" {
		c.Receivers.Services = ServicesOn
	}
	if c.Receivers.Events == "" {
		c.Receivers.Events = EventsOn
	}
	if c.Receivers.Connections == "" {
		c.Receivers.Connections = ConnectionsOff
	}
	if c.Receivers.OTLPGRPCPort == 0 {
		c.Receivers.OTLPGRPCPort = 4317
	}
	if c.Receivers.OTLPHTTPPort == 0 {
		c.Receivers.OTLPHTTPPort = 4318
	}
	if c.LogDir == "" {
		c.LogDir = filepath.Join(baseDir, "logs")
	}
	if c.StateDir == "" {
		c.StateDir = filepath.Join(baseDir, "state")
	}
	if c.OpAMP != nil {
		c.OpAMP.applyDefaults(c.Gateway)
	}
}

// attribute values go verbatim into resource attributes; keep them to a
// conservative charset so the YAML and the backend stay boring.
var (
	teamRE      = regexp.MustCompile(`^[^\s$"'\pC]([^$"'\pC]{0,98}[^\s$"'\pC])?$`) // $: the Collector would expand it
	attrValueRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._\-]{0,62}$`)
	domainRE    = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9.\-]{0,251}[A-Za-z0-9])?$`)
	intervalRE  = regexp.MustCompile(`^[1-9][0-9]*(s|m)$`)
	sha256RE    = regexp.MustCompile(`^[0-9a-fA-F]{64}$`)
)

// Validate reports every problem at once.
func (c *Config) Validate() error {
	var errs []error
	add := func(format string, a ...any) { errs = append(errs, fmt.Errorf(format, a...)) }

	switch c.Gateway.Protocol {
	case ProtocolGRPC:
		if err := validateHostPort(c.Gateway.Endpoint); err != nil {
			add("gateway.endpoint: %v (grpc wants host:port)", err)
		}
	case ProtocolHTTP:
		u, err := url.Parse(c.Gateway.Endpoint)
		switch {
		case err != nil || u.Host == "":
			add("gateway.endpoint: %q is not a URL (http wants https://host[:port])", c.Gateway.Endpoint)
		case u.Scheme == "http" && !c.Gateway.Insecure:
			add("gateway.endpoint: http:// needs gateway.insecure: true")
		case u.Scheme != "https" && u.Scheme != "http":
			add("gateway.endpoint: scheme %q not allowed", u.Scheme)
		}
	default:
		add("gateway.protocol: %q (want grpc or http)", c.Gateway.Protocol)
	}
	for _, d := range c.Gateway.AllowedDomains {
		if !domainRE.MatchString(d) {
			add("gateway.allowed_domains: %q (want example.internal)", d)
		}
	}
	if h := endpointHost(c.Gateway); len(c.Gateway.AllowedDomains) > 0 && h != "" && !domainAllowed(h, c.Gateway.AllowedDomains) {
		add("gateway.endpoint: %s is not under gateway.allowed_domains", h)
	}
	if c.Gateway.CAFile != "" && !isAbs(c.Gateway.CAFile) {
		add("gateway.ca_file: must be an absolute path")
	}
	if c.Gateway.Insecure && c.Gateway.CAFile != "" {
		add("gateway: ca_file and insecure are mutually exclusive")
	}
	if c.Gateway.Proxy != "" {
		if err := validateProxy(c.Gateway.Proxy); err != nil {
			add("gateway.proxy: %v", err)
		}
	}
	if !attrValueRE.MatchString(c.Environment) {
		add("environment: required, [A-Za-z0-9._-], ≤63 chars")
	}
	if c.ServiceNamespace != "" && !attrValueRE.MatchString(c.ServiceNamespace) {
		add("service_namespace: [A-Za-z0-9._-], ≤63 chars")
	}
	c.UGTeam, c.SYTeam = strings.TrimSpace(c.UGTeam), strings.TrimSpace(c.SYTeam) // blank = not set
	for _, t := range [][2]string{{"ug_team", c.UGTeam}, {"sy_team", c.SYTeam}} {
		if t[1] != "" && !teamRE.MatchString(t[1]) {
			add("%s: at most 100 characters; no $, quotes or line breaks", t[0])
		}
	}
	if c.ServiceName != "" && !attrValueRE.MatchString(c.ServiceName) {
		add("service_name: [A-Za-z0-9._-], ≤63 chars")
	}
	if c.HostName != "" && !attrValueRE.MatchString(c.HostName) {
		add("host_name: [A-Za-z0-9._-], ≤63 chars")
	}
	if c.Collector.Path != "" && !isAbs(c.Collector.Path) {
		add("collector.path: absolute path to otelcol-contrib, or leave it out to use the built-in Collector")
	}
	if c.Collector.SHA256 != "" && c.Collector.Path == "" {
		add("collector.sha256: only together with collector.path")
	}
	if c.Collector.SHA256 != "" && !sha256RE.MatchString(c.Collector.SHA256) {
		add("collector.sha256: 64 hex characters (sha256 of otelcol-contrib.exe)")
	}
	if c.Collector.MemoryLimitMiB < 64 || c.Collector.MemoryLimitMiB > 4096 {
		add("collector.memory_limit_mib: 64..4096")
	}
	switch c.Receivers.IIS {
	case IISAuto, IISOn, IISOff:
	default:
		add("receivers.iis: %q (want auto, on or off)", c.Receivers.IIS)
	}
	switch c.Receivers.OTLP {
	case OTLPOn, OTLPOff:
	default:
		add("receivers.otlp: %q (want on or off)", c.Receivers.OTLP)
	}
	switch c.Receivers.Logs {
	case LogsOn, LogsOff:
	default:
		add("receivers.logs: %q (want on or off)", c.Receivers.Logs)
	}
	switch c.Receivers.Services {
	case ServicesOn, ServicesOff:
	default:
		add("receivers.services: %q (want on or off)", c.Receivers.Services)
	}
	switch c.Receivers.Events {
	case EventsOn, EventsOff:
	default:
		add("receivers.events: %q (want on or off)", c.Receivers.Events)
	}
	switch c.Receivers.Connections {
	case ConnectionsOn, ConnectionsOff:
	default:
		add("receivers.connections: %q (want on or off)", c.Receivers.Connections)
	}
	for _, p := range []struct {
		name string
		v    int
	}{{"otlp_grpc_port", c.Receivers.OTLPGRPCPort}, {"otlp_http_port", c.Receivers.OTLPHTTPPort}} {
		if p.v < 1024 || p.v > 65535 {
			add("receivers.%s: %d (1024..65535)", p.name, p.v)
		}
	}
	if c.Receivers.OTLP == OTLPOn && c.Receivers.OTLPGRPCPort == c.Receivers.OTLPHTTPPort {
		add("receivers: otlp_grpc_port and otlp_http_port must differ")
	}
	if !intervalRE.MatchString(c.Receivers.CollectionInterval) {
		add("receivers.collection_interval: %q (e.g. 60s, 1m)", c.Receivers.CollectionInterval)
	}
	if !isAbs(c.LogDir) && runtime.GOOS == "windows" {
		add("log_dir: must be an absolute path")
	}
	if !isAbs(c.StateDir) && runtime.GOOS == "windows" {
		add("state_dir: must be an absolute path")
	}
	if c.OpAMP != nil {
		c.OpAMP.validate(add)
	}
	if c.Tracing != nil {
		c.Tracing.validate(add)
	}
	if c.ServiceTracing != nil {
		c.ServiceTracing.validate(add)
	}
	return errors.Join(errs...)
}

// endpointHost — the name in gateway.endpoint; "" when it is not valid.
func endpointHost(g Gateway) string {
	if g.Protocol == ProtocolHTTP {
		if u, err := url.Parse(g.Endpoint); err == nil {
			return u.Hostname()
		}
		return ""
	}
	h, _, _ := net.SplitHostPort(g.Endpoint)
	return h
}

func domainAllowed(host string, domains []string) bool {
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	for _, d := range domains {
		if d = strings.ToLower(d); host == d || strings.HasSuffix(host, "."+d) {
			return true
		}
	}
	return false
}

func validateHostPort(s string) error {
	if strings.Contains(s, "://") {
		return fmt.Errorf("%q has a scheme", s)
	}
	h, p, err := net.SplitHostPort(s)
	if err != nil {
		return err
	}
	if h == "" || p == "" {
		return fmt.Errorf("%q: empty host or port", s)
	}
	// What dialing would say later, and there it reads like a network problem.
	if n, err := net.LookupPort("tcp", p); err != nil || n == 0 {
		return fmt.Errorf("%q: port %s is not a number from 1 to 65535", s, p)
	}
	return nil
}

// isAbs accepts both Windows (C:\…, \\server\share) and POSIX absolute
// paths so the same file validates in tests on any OS.
func isAbs(p string) bool {
	if filepath.IsAbs(p) || strings.HasPrefix(p, "/") || strings.HasPrefix(p, `\\`) {
		return true
	}
	return len(p) >= 3 && p[1] == ':' && (p[2] == '\\' || p[2] == '/') &&
		((p[0] >= 'A' && p[0] <= 'Z') || (p[0] >= 'a' && p[0] <= 'z'))
}

// ChildEnv returns the environment additions for the Collector process:
// proxy settings (honoured by both the gRPC and HTTP exporters).
func (c *Config) ChildEnv() []string {
	var env []string
	if c.Gateway.Proxy != "" {
		env = append(env, "HTTPS_PROXY="+c.Gateway.Proxy, "HTTP_PROXY="+c.Gateway.Proxy)
	}
	if c.Gateway.NoProxy != "" {
		env = append(env, "NO_PROXY="+c.Gateway.NoProxy)
	}
	return env
}
