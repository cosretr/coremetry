package config

import (
	"strings"
	"testing"
)

const validYAML = `
gateway:
  endpoint: otel-gateway.example.internal:4317
  ca_file: C:\ProgramData\Coremetry\Agent\ca.pem
  proxy: http://proxy.example.internal:8080
  no_proxy: .example.internal
environment: prep
service_namespace: payments
collector:
  path: C:\Program Files\OpenTelemetry Collector\otelcol-contrib.exe
log_dir: C:\ProgramData\Coremetry\Agent\logs
state_dir: C:\ProgramData\Coremetry\Agent\state
`

func TestParseDefaults(t *testing.T) {
	c, err := Parse([]byte(validYAML), "/base")
	if err != nil {
		t.Fatal(err)
	}
	if c.Gateway.Protocol != ProtocolGRPC || !*c.Gateway.Compress || c.Collector.MemoryLimitMiB != 256 ||
		c.Receivers.IIS != IISAuto || c.Receivers.CollectionInterval != "60s" || c.Receivers.Connections != ConnectionsOff {
		t.Fatalf("defaults: %+v", c)
	}
	pinned := strings.Replace(validYAML, "otelcol-contrib.exe\n", "otelcol-contrib.exe\n  sha256: "+strings.Repeat("aB", 32)+"\n", 1)
	if p, err := Parse([]byte(pinned), "/base"); err != nil || p.Collector.SHA256 == "" {
		t.Fatalf("sha256 pin: %v", err)
	}
	env := strings.Join(c.ChildEnv(), " ")
	if env != "HTTPS_PROXY=http://proxy.example.internal:8080 HTTP_PROXY=http://proxy.example.internal:8080 NO_PROXY=.example.internal" {
		t.Fatalf("child env: %s", env)
	}
}

func TestParseRejects(t *testing.T) {
	base := strings.Replace(validYAML, "environment: prep", "environment: %s", 1)
	cases := []struct {
		name, yaml, want string
	}{
		{"unknown key", validYAML + "extra: 1\n", "field extra not found"},
		{"connections", validYAML + "receivers:\n  connections: maybe\n", "receivers.connections"},
		{"no env", strings.Replace(base, "%s", `""`, 1), "environment"},
		{"bad env", strings.Replace(base, "%s", `"a b"`, 1), "environment"},
		{"team the Collector would expand", validYAML + "ug_team: \"${env:X}\"\n", "ug_team"},
		{"team over two lines", validYAML + "sy_team: \"a\\nb\"\n", "sy_team"},
		{"bad service_name", validYAML + "service_name: \"a b\"\n", "service_name"},
		{"grpc with scheme", strings.Replace(validYAML, "otel-gateway.example.internal:4317", "https://otel-gateway.example.internal:4317", 1), "has a scheme"},
		{"no port", strings.Replace(validYAML, "otel-gateway.example.internal:4317", "otel-gateway.example.internal", 1), "gateway.endpoint"},
		{"port text", strings.Replace(validYAML, "example.internal:4317", "example.internal:abc", 1), "1 to 65535"},
		{"port too big", strings.Replace(validYAML, "example.internal:4317", "example.internal:99999", 1), "1 to 65535"},
		{"relative ca", strings.Replace(validYAML, `C:\ProgramData\Coremetry\Agent\ca.pem`, "ca.pem", 1), "ca_file"},
		{"proxy creds", strings.Replace(validYAML, "http://proxy.example.internal:8080", "http://user:pw@proxy.example.internal:8080", 1), "credentials"},
		{"proxy scheme", strings.Replace(validYAML, "http://proxy.example.internal:8080", "socks5://proxy.example.internal:1080", 1), "gateway.proxy"},
		{"sha256 without path", strings.Replace(validYAML, "  path: C:\\Program Files\\OpenTelemetry Collector\\otelcol-contrib.exe\n", "  sha256: "+strings.Repeat("a", 64)+"\n", 1), "collector.sha256"},
		{"relative collector", strings.Replace(validYAML, `C:\Program Files\OpenTelemetry Collector\otelcol-contrib.exe`, "otelcol-contrib.exe", 1), "collector.path"},
		{"iis value", validYAML + "receivers:\n  iis: maybe\n", "receivers.iis"},
		{"logs value", validYAML + "receivers:\n  logs: errors\n", "receivers.logs"},
		{"interval", validYAML + "receivers:\n  collection_interval: 5h\n", "collection_interval"},
		{"protocol", strings.Replace(validYAML, "gateway:\n", "gateway:\n  protocol: kafka\n", 1), "gateway.protocol"},
		{"sha256 short", strings.Replace(validYAML, "otelcol-contrib.exe\n", "otelcol-contrib.exe\n  sha256: abc123\n", 1), "collector.sha256"},
		{"sha256 not hex", strings.Replace(validYAML, "otelcol-contrib.exe\n", "otelcol-contrib.exe\n  sha256: "+strings.Repeat("z", 64)+"\n", 1), "collector.sha256"},
		{"http plaintext", strings.Replace(strings.Replace(validYAML, "otel-gateway.example.internal:4317", "http://otel-gateway.example.internal:4318", 1), "gateway:\n", "gateway:\n  protocol: http\n", 1), "insecure"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := Parse([]byte(c.yaml), "/base")
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("err = %v, want containing %q", err, c.want)
			}
		})
	}
}

func TestParseHTTPS(t *testing.T) {
	y := strings.Replace(strings.Replace(validYAML, "otel-gateway.example.internal:4317", "https://otel-gateway.example.internal:4318", 1), "gateway:\n", "gateway:\n  protocol: http\n", 1)
	if _, err := Parse([]byte(y), "/base"); err != nil {
		t.Fatal(err)
	}
}

func TestIsAbs(t *testing.T) {
	for p, want := range map[string]bool{
		`C:\x`: true, `c:/x`: true, `\\server\share\x`: true, `/opt/x`: true,
		`x`: false, `C:x`: false, `.\x`: false, ``: false,
	} {
		if got := isAbs(p); got != want {
			t.Errorf("isAbs(%q) = %v, want %v", p, got, want)
		}
	}
}

// Teams are optional: a missing, empty or blank value is no team, not an error.
func TestTeamsAreOptional(t *testing.T) {
	for in, want := range map[string][2]string{
		"":                                     {},
		"ug_team:\nsy_team:\n":                 {},
		"ug_team: \"\"\nsy_team: \"  \"\n":     {},
		"ug_team: Ödeme Geliştirme\n":          {"Ödeme Geliştirme", ""},
		"ug_team: X\nsy_team: Web & Ops (1)\n": {"X", "Web & Ops (1)"},
	} {
		c, err := Parse([]byte(validYAML+in), t.TempDir())
		if err != nil {
			t.Errorf("%q: %v", in, err)
			continue
		}
		if got := [2]string{c.UGTeam, c.SYTeam}; got != want {
			t.Errorf("%q: %q", in, got)
		}
	}
}
