package config

import (
	"os"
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

// The commented opamp block works once its first level is uncommented.
func TestExampleOpAMPBlockParses(t *testing.T) {
	b, err := os.ReadFile("../../agent.example.yaml")
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(string(b), "\n")
	in := false
	for i, l := range lines {
		if strings.HasPrefix(l, "# opamp:") {
			in = true
		} else if !strings.HasPrefix(l, "#   ") {
			in = false
		}
		if in {
			lines[i] = strings.TrimPrefix(l, "# ")
		}
	}
	c, err := Parse([]byte(strings.Join(lines, "\n")), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if c.OpAMP == nil || c.OpAMP.Endpoint == "" || c.OpAMP.TokenFile == "" {
		t.Fatalf("opamp block: %+v", c.OpAMP)
	}
}
