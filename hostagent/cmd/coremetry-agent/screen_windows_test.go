//go:build windows

package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestToCodePage(t *testing.T) {
	for _, c := range []struct {
		cp       uint32
		in, want string
	}{{857, "çalışıyor", "\x87al\x8d\x9f\x8dyor"}, {437, "bekleyen: ç", "bekleyen: \x87"}, {437, "ş", "s"}, {65001, "ş…", "ş…"}, {857, "", ""}} {
		if got, err := toCodePage(c.cp, c.in); err != nil || string(got) != c.want {
			t.Errorf("%d %q: %q %v, want %q", c.cp, c.in, got, err, c.want)
		}
	}
	f, err := os.Create(filepath.Join(t.TempDir(), "out.txt"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if isConsole(f) {
		t.Error("a file is no console")
	}
}
