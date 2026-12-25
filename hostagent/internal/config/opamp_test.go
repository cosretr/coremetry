package config

import (
	"strings"
	"testing"
)

const opampYAML = validYAML + `opamp:
  endpoint: https://coremetry-opamp.example.internal
  token_file: C:\ProgramData\Coremetry\Agent\opamp-token
`

func TestOpAMPOptional(t *testing.T) {
	c, err := Parse([]byte(validYAML), "/base")
	if err != nil || c.OpAMP != nil {
		t.Fatalf("without the block: %+v %v", c.OpAMP, err)
	}
}

func TestOpAMPDefaults(t *testing.T) {
	c, err := Parse([]byte(opampYAML), "/base")
	if err != nil {
		t.Fatal(err)
	}
	o := c.OpAMP
	if o.Transport != OpAMPAuto || o.CAFile != c.Gateway.CAFile || o.Proxy != "" {
		t.Fatalf("defaults: %+v", o)
	}
	ws, web, err := o.URLs()
	if err != nil || ws != "wss://coremetry-opamp.example.internal/v1/opamp" || web != "https://coremetry-opamp.example.internal/v1/opamp" {
		t.Fatalf("urls: %s %s %v", ws, web, err)
	}
	// The plain-text lab setup does not inherit the gateway's CA.
	lab := strings.Replace(opampYAML, "https://coremetry-opamp.example.internal", "http://127.0.0.1:4320/v1/opamp", 1) + "  insecure: true\n"
	if c, err = Parse([]byte(lab), "/base"); err != nil {
		t.Fatal(err)
	}
	if ws, web, _ := c.OpAMP.URLs(); ws != "ws://127.0.0.1:4320/v1/opamp" || web != "http://127.0.0.1:4320/v1/opamp" {
		t.Fatalf("lab urls: %s %s", ws, web)
	}
}

func TestOpAMPRejects(t *testing.T) {
	sub := func(old, repl string) string { return strings.Replace(opampYAML, old, repl, 1) }
	const ep, tf = "https://coremetry-opamp.example.internal", `token_file: C:\ProgramData\Coremetry\Agent\opamp-token`
	for _, c := range []struct{ name, yaml, want string }{
		{"no scheme", sub(ep, "coremetry-opamp.example.internal:443"), "opamp.endpoint"},
		{"plaintext", sub(ep, "http://coremetry-opamp.example.internal"), "needs opamp.insecure"},
		{"insecure https", opampYAML + "  insecure: true\n", "only for http://"},
		{"credentials", sub(ep, "https://u:pw@coremetry-opamp.example.internal"), "credentials"},
		{"other scheme", sub(ep, "ftp://coremetry-opamp.example.internal"), "not allowed"},
		{"transport", opampYAML + "  transport: grpc\n", "opamp.transport"},
		{"no token", sub(tf, "fleet: web"), "exactly one of"},
		{"two tokens", opampYAML + "  token_env: X\n", "exactly one of"},
		{"relative token file", sub(tf, "token_file: opamp-token"), "opamp.token_file"},
		{"token pasted as env name", sub(tf, "token_env: cma_ab-cd"), "NAME of an environment variable"},
		{"real token pasted as env name", sub(tf, "token_env: cma_"+strings.Repeat("0a", 32)), "NAME of an environment variable"},
		{"token inline", opampYAML + "  token: x\n", "field token not found"},
		{"relative ca", opampYAML + "  ca_file: ca.pem\n", "opamp.ca_file"},
		{"proxy credentials", opampYAML + "  proxy: http://u:pw@proxy.example.internal:8080\n", "opamp.proxy"},
		{"fleet", opampYAML + "  fleet: Web_1\n", "opamp.fleet"},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, err := Parse([]byte(c.yaml), "/base")
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("err = %v, want containing %q", err, c.want)
			}
			if s := err.Error(); strings.Contains(s, "cma_") || strings.Contains(s, "pw@") {
				t.Fatalf("secret echoed: %s", s)
			}
		})
	}
}
