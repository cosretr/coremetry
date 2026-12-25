package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const opampYAML = validYAML + `opamp:
  endpoint: wss://opamp.example.internal/v1/opamp
  token_file: C:\ProgramData\Coremetry\Agent\opamp.token
  fleet: web
`

func TestOpAMPDefaults(t *testing.T) {
	if c, err := Parse([]byte(validYAML), "/base"); err != nil || c.OpAMP != nil {
		t.Fatalf("without the block: %v %+v", err, c.OpAMP)
	}
	c, err := Parse([]byte(opampYAML), "/base")
	if err != nil {
		t.Fatal(err)
	}
	o := c.OpAMP
	if o.Transport != TransportAuto || o.CAFile != c.Gateway.CAFile || o.Proxy != c.Gateway.Proxy || o.NoProxy != c.Gateway.NoProxy {
		t.Fatalf("defaults: %+v", o)
	}
	c, err = Parse([]byte(opampYAML+"  proxy: none\n  ca_file: C:\\own.pem\n  transport: http\n"), "/base")
	if err != nil {
		t.Fatal(err)
	}
	if o = c.OpAMP; o.Proxy != "" || o.NoProxy != "" || o.CAFile != `C:\own.pem` || o.Transport != TransportHTTP {
		t.Fatalf("own settings: %+v", o)
	}
}

func TestOpAMPRejects(t *testing.T) {
	rep := func(old, new string) string { return strings.Replace(opampYAML, old, new, 1) }
	const tokLine = "  token_file: C:\\ProgramData\\Coremetry\\Agent\\opamp.token\n"
	for _, c := range []struct{ name, yaml, want string }{
		{"plain token", rep(tokLine, "  token: cma_generated-in-test\n"), "opamp.token: a plain-text token is not accepted"},
		{"plain token next to a file", opampYAML + "  token: cma_generated-in-test\n", "plain-text token"},
		{"no token", rep(tokLine, ""), "token_file or opamp.token_env"},
		{"both", opampYAML + "  token_env: COREMETRY_OPAMP_TOKEN\n", "not both"},
		{"env name", rep(tokLine, "  token_env: 'cma_abc def'\n"), "opamp.token_env"},
		{"relative token file", rep(tokLine, "  token_file: opamp.token\n"), "opamp.token_file"},
		{"unknown key", opampYAML + "  interval: 5s\n", "field interval not found"},
		{"https", rep("wss://", "https://"), "opamp.endpoint"},
		{"ws", rep("wss://", "ws://"), "opamp.insecure"},
		{"no path", rep("/v1/opamp", ""), "/v1/opamp"},
		{"userinfo", rep("wss://", "wss://u:p@"), "opamp.endpoint"},
		{"query", rep("/v1/opamp", "/v1/opamp?token=x"), "opamp.endpoint"},
		{"fleet", rep("fleet: web", "fleet: Web Servers"), "opamp.fleet"},
		{"transport", opampYAML + "  transport: grpc\n", "opamp.transport"},
		{"proxy creds", opampYAML + "  proxy: http://u:pw@p:1\n", "opamp.proxy"},
		{"relative ca", opampYAML + "  ca_file: x.pem\n", "opamp.ca_file"},
	} {
		_, err := Parse([]byte(c.yaml), "/base")
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err = %v, want containing %q", c.name, err, c.want)
		}
		if err != nil && (strings.Contains(err.Error(), "generated-in-test") || strings.Contains(err.Error(), "token=x") || strings.Contains(err.Error(), "u:p")) {
			t.Errorf("%s: the message repeats a secret: %v", c.name, err)
		}
	}
	if _, err := Parse([]byte(rep("wss://", "ws://")+"  insecure: true\n"), "/base"); err != nil {
		t.Errorf("ws with insecure: %v", err)
	}
}

func TestReadToken(t *testing.T) {
	p := filepath.Join(t.TempDir(), "tok")
	write := func(s string) {
		if err := os.WriteFile(p, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	o := &OpAMP{TokenFile: p}
	if _, err := o.ReadToken(); err == nil {
		t.Fatal("missing file accepted")
	}
	write("\ufeffcma_abc123\r\n") // Notepad: BOM + CRLF
	if tok, err := o.ReadToken(); err != nil || tok != "cma_abc123" {
		t.Fatalf("%q %v", tok, err)
	}
	for _, bad := range []string{"", "cmk_abc", "cma_a\ncma_b", "Bearer cma_a"} {
		write(bad)
		if _, err := o.ReadToken(); err == nil || (bad != "" && strings.Contains(err.Error(), bad)) {
			t.Errorf("%q: %v", bad, err)
		}
	}
	t.Setenv("CMA_TEST_TOKEN", " cma_env1 ")
	if tok, err := (&OpAMP{TokenEnv: "CMA_TEST_TOKEN"}).ReadToken(); err != nil || tok != "cma_env1" {
		t.Fatalf("%q %v", tok, err)
	}
	if _, err := (&OpAMP{TokenEnv: "CMA_TEST_TOKEN_UNSET"}).ReadToken(); err == nil {
		t.Fatal("unset variable accepted")
	}
}
