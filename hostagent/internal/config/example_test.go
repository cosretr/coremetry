package config

import (
	"os"
	"testing"
)

// The shipped example must stay valid.
func TestExampleFileParses(t *testing.T) {
	b, err := os.ReadFile("../../agent.example.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Parse(b, "/base"); err != nil {
		t.Fatal(err)
	}
}
