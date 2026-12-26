package config

import (
	"strings"
	"testing"
)

func TestAddCAFile(t *testing.T) {
	const path = `C:\ProgramData\Coremetry\Agent\ca.pem`
	src := "# mine\r\nenvironment: prep\r\ngateway:\r\n    # the gateway\r\n    endpoint: otel.example.internal:4317 # here\r\nopamp:\r\n  endpoint: https://c.example.internal\r\n  token_file: C:\\t\r\n"
	out, err := AddCAFile([]byte(src), path)
	if err != nil {
		t.Fatal(err)
	}
	c, err := Parse(out, t.TempDir()) // default log_dir needs a drive letter on Windows
	if err != nil || c.Gateway.CAFile != path || c.OpAMP.CAFile != path {
		t.Fatalf("%v\n%s", err, out)
	}
	rest := strings.ReplaceAll(strings.ReplaceAll(string(out), "    ca_file: '"+path+"'\r\n", ""), "  ca_file: '"+path+"'\r\n", "")
	if rest != src {
		t.Fatalf("other lines changed:\n%s", out)
	}
	if again, err := AddCAFile(out, `C:\other.pem`); err != nil || string(again) != string(out) {
		t.Fatalf("a ca_file that is there was changed: %v\n%s", err, again)
	}
	if _, err := AddCAFile([]byte("environment: prep\ngateway: {endpoint: 'otel.example.internal:4317'}\n"), path); err == nil {
		t.Fatal("a one-line block was edited")
	}
}
