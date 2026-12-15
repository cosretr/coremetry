package config

import (
	"os"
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
