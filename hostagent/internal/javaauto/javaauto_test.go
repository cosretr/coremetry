package javaauto

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func pack(t *testing.T) *Package {
	t.Helper()
	b := []byte("jar")
	sum := sha256.Sum256(b)
	ok := func(string) error { return nil }
	return &Package{install: t.TempDir(), jar: b, sum: hex.EncodeToString(sum[:]), system: system{
		trusted: func(p string) error { _, err := os.Lstat(p); return err }, protect: ok, own: ok}}
}

func TestEnsure(t *testing.T) {
	p := pack(t)
	for _, was := range []string{"", "damaged", "jar"} { // missing, somebody's, ours
		if was != "" {
			if err := os.WriteFile(p.Jar(), []byte(was), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if err := p.Ensure(); err != nil {
			t.Fatalf("%q: %v", was, err)
		}
		if b, _ := os.ReadFile(p.Jar()); string(b) != "jar" {
			t.Fatalf("%q: now %q", was, b)
		}
	}
	if es, _ := os.ReadDir(filepath.Dir(p.Jar())); len(es) != 1 {
		t.Errorf("left behind: %v", es)
	}
}

func TestEnsureRefuses(t *testing.T) {
	p := pack(t)
	p.system.trusted = func(string) error { return errors.New("open to everybody") }
	if err := p.Ensure(); err == nil {
		t.Error("a folder of somebody else was trusted")
	}
	if _, err := os.Stat(p.Root()); !os.IsNotExist(err) {
		t.Errorf("something was written: %v", err)
	}
	p = pack(t)
	p.jar = []byte("other")
	if err := p.Ensure(); err == nil {
		t.Error("a file that is not the pinned one was accepted")
	}
	p.jar = nil
	if err := p.Ensure(); !errors.Is(err, ErrNotIncluded) || p.Jar() != "" {
		t.Errorf("without a file: %v, %q", err, p.Jar())
	}
}

// The script that fetches the file pins the same release.
func TestFetchScript(t *testing.T) {
	b, err := os.ReadFile("../../scripts/fetch-java-auto.sh")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"\nVERSION=" + Version + "\n", "\nSHA256=" + SHA256 + "\n", "\nASSET=" + Asset + "\n"} {
		if !strings.Contains(strings.ReplaceAll(string(b), "\r\n", "\n"), want) {
			t.Errorf("no %q", want)
		}
	}
	if Included() {
		if sum := sha256.Sum256(archive); hex.EncodeToString(sum[:]) != SHA256 {
			t.Error("the file in this build is not the pinned one")
		}
	}
}
