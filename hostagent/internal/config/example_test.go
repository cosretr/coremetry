package config

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// The shipped example must stay valid. The base dir must be absolute on
// the host OS: "/base" is not absolute on Windows (no drive), which made
// the default log_dir fail there (first Windows CI run, 2026-12-15).
func TestExampleFileParses(t *testing.T) {
	b, err := os.ReadFile("../../agent.example.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Parse(b, t.TempDir()); err != nil {
		t.Fatal(err)
	}
}

// The commented opamp block is valid once its "# " is removed.
func TestExampleOpAMPBlock(t *testing.T) {
	b, err := os.ReadFile("../../agent.example.yaml")
	if err != nil {
		t.Fatal(err)
	}
	s := strings.ReplaceAll(string(b), "\r\n", "\n")
	i := strings.Index(s, "# opamp:\n")
	j := strings.Index(s, "# log_dir:")
	if i < 0 || j < i {
		t.Fatal("no opamp block in the example")
	}
	on := s[:i] + regexp.MustCompile(`(?m)^# `).ReplaceAllString(s[i:j], "") + s[j:]
	on = regexp.MustCompile(`token_file: [^\s]+`).ReplaceAllString(on, "token_file: '"+t.TempDir()+"/tok'")
	c, err := Parse([]byte(on), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if c.OpAMP == nil || c.OpAMP.Fleet != "web" || c.OpAMP.Proxy != c.Gateway.Proxy {
		t.Fatalf("%+v", c.OpAMP)
	}
}
