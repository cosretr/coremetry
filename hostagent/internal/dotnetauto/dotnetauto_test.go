package dotnetauto

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func zipOf(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for n, s := range files {
		w, err := z.Create(n)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(s)); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

type calls struct {
	got        []string // base names registered last
	n, protect int
	err        error
	open       error
}

func fake(t *testing.T, files map[string]string) (*Package, *calls) {
	t.Helper()
	z := zipOf(t, files)
	sum := sha256.Sum256(z)
	c := &calls{}
	return &Package{install: t.TempDir(), zip: z, sum: hex.EncodeToString(sum[:]), system: system{
		trusted: func(string) error { return c.open },
		protect: func(string) error { c.protect++; return nil },
		register: func(_ context.Context, _ string, dlls []string) error {
			c.n, c.got = c.n+1, nil
			for _, d := range dlls {
				c.got = append(c.got, filepath.Base(filepath.Dir(d))+"/"+filepath.Base(d))
			}
			return c.err
		},
	}}, c
}

var small = map[string]string{
	"VERSION": "x", "win-x64/" + "native.dll": "64", "netfx/A.dll": "a", "netfx/A.pdb": "p", "netfx/grpc_csharp_ext.x64.dll": "g",
	"netfx/net472/_._": "", "netfx/net462/B.dll": "b", "netfx/net462/C.dll": "c",
	"netfx/net47/B.dll": "b47", "netfx/net47/C.dll.link": "net462",
}

func TestEnsure(t *testing.T) {
	p, c := fake(t, small)
	ctx := context.Background()
	want := func(n int, dlls string) {
		t.Helper()
		if c.n != n || strings.Join(c.got, " ") != dlls {
			t.Fatalf("registered %d times, last %q", c.n, c.got)
		}
	}
	if err := p.Ensure(ctx, 100000); err == nil || c.protect > 0 {
		t.Fatal("an old .NET Framework was accepted")
	}
	// Registration fails: not marked as done.
	c.err = errors.New("no")
	if err := p.Ensure(ctx, 460798); err == nil {
		t.Fatal("no error")
	}
	want(1, "netfx/A.dll net47/B.dll net462/C.dll")
	c.err = nil
	for range 2 {
		if err := p.Ensure(ctx, 460798); err != nil {
			t.Fatal(err)
		}
	}
	want(2, "netfx/A.dll net47/B.dll net462/C.dll")
	// A newer .NET Framework wants another choice.
	if err := p.Ensure(ctx, 533320); err != nil {
		t.Fatal(err)
	}
	want(3, "netfx/A.dll")
	if b, err := os.ReadFile(filepath.Join(p.Home(), "win-x64", "native.dll")); err != nil || string(b) != "64" || c.protect != 1 {
		t.Fatalf("%q %v protect=%d", b, err, c.protect)
	}
	// A file is missing: the folder is made anew, and registered again.
	if err := os.Remove(filepath.Join(p.Home(), "netfx", "A.dll")); err != nil {
		t.Fatal(err)
	}
	if err := p.Ensure(ctx, 533320); err != nil {
		t.Fatal(err)
	}
	want(4, "netfx/A.dll")
	es, err := os.ReadDir(p.Root())
	if err != nil || len(es) != 1 || es[0].Name() != Version {
		t.Fatalf("left in %s: %v %v", p.Root(), es, err)
	}
}

func TestEnsureRefuses(t *testing.T) {
	ctx := context.Background()
	p, c := fake(t, small)
	c.open = errors.New("open to everybody")
	if err := p.Ensure(ctx, 533320); !errors.Is(err, c.open) || c.n > 0 {
		t.Fatal(err)
	}
	p, _ = fake(t, small)
	p.sum = SHA256
	if err := p.Ensure(ctx, 533320); err == nil || !strings.Contains(err.Error(), "is not") {
		t.Fatalf("a different archive: %v", err)
	}
	for _, bad := range []string{"../x", "/x", "a/../../x", `a\b`, "C:/x", "a//b", "./x", "CON:x"} {
		p, _ := fake(t, map[string]string{bad: "x"})
		if err := p.Ensure(ctx, 533320); err == nil {
			t.Errorf("%q accepted", bad)
		}
		if es, _ := os.ReadDir(p.install); len(es) > 0 {
			t.Errorf("%q: something was written: %v", bad, es)
		}
	}
	p, _ = fake(t, map[string]string{"netfx/A.dll": "a", "netfx/net472/B.dll.link": "../../evil"})
	if err := p.Ensure(ctx, 533320); err == nil || !strings.Contains(err.Error(), "bad link") {
		t.Fatalf("link: %v", err)
	}
	none := New(t.TempDir())
	none.zip = nil
	if err := none.Ensure(ctx, 533320); !errors.Is(err, ErrNotIncluded) || none.Home() != "" {
		t.Fatalf("%v %q", err, none.Home())
	}
}

func TestFramework(t *testing.T) {
	for r, want := range map[uint32]string{0: "", 394801: "", 394802: "net462", 460797: "net462", 460798: "net47", 461308: "net471", 461808: "net472", 528049: "net472", 533509: "net472"} {
		if got, err := framework(r); got != want || (err == nil) != (want != "") {
			t.Errorf("%d: %q %v", r, got, err)
		}
	}
}

func TestFetchScript(t *testing.T) {
	b, err := os.ReadFile("../../scripts/fetch-dotnet-auto.sh")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"\nVERSION=" + Version + "\n", "\nSHA256=" + SHA256 + "\n", "\nASSET=" + Asset + "\n"} {
		if !strings.Contains(strings.ReplaceAll(string(b), "\r\n", "\n"), want) {
			t.Errorf("the script does not say %q", strings.TrimSpace(want))
		}
	}
}

func TestScriptFitsACommandLine(t *testing.T) {
	if strings.Contains(registerScript, `"`) || len(registerScript) > 8000 || !strings.Contains(registerScript, "$env:"+listVar) {
		t.Fatal("registerScript")
	}
}
