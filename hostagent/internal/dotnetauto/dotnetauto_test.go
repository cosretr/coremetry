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

	"github.com/cilcenk/coremetry/hostagent/internal/netasm"
	"github.com/cilcenk/coremetry/hostagent/internal/netasm/asmtest"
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
	foreign    map[string]bool // paths that belong to somebody else
	cache      string          // the global assembly cache
}

func fake(t *testing.T, files map[string]string) (*Package, *calls) {
	t.Helper()
	z := zipOf(t, files)
	sum := sha256.Sum256(z)
	c := &calls{foreign: map[string]bool{}, cache: t.TempDir()}
	return &Package{install: t.TempDir(), zip: z, sum: hex.EncodeToString(sum[:]), system: system{
		trusted: func(path string) error {
			if c.foreign[path] {
				return errors.New("belongs to somebody else")
			}
			return c.open
		},
		protect: func(dir string) error { c.protect++; delete(c.foreign, dir); return nil },
		own:     func(path string) error { delete(c.foreign, path); return nil },
		register: func(_ context.Context, _ string, dlls []string) error {
			c.n, c.got = c.n+1, nil
			for _, d := range dlls {
				c.got = append(c.got, filepath.Base(filepath.Dir(d))+"/"+filepath.Base(d))
			}
			return c.err
		},
		lock:   func(context.Context, string) (func(), error) { return func() {}, nil },
		cached: func(n netasm.Name) (string, error) { return filepath.Join(c.cache, n.Name+".dll"), nil },
		unregister: func(_ context.Context, _ string, dlls []string) error {
			for _, d := range dlls {
				if err := os.Remove(filepath.Join(c.cache, filepath.Base(d))); err != nil {
					return err
				}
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

// A Windows service gets the folder, and nothing in the cache.
func TestUnpack(t *testing.T) {
	const native = "OpenTelemetry.AutoInstrumentation.Native.dll"
	p, c := fake(t, map[string]string{"win-x64/" + native: "64", "win-x86/" + native: "32", "netfx/A.dll": "a", "netfx/net472/_._": ""})
	ctx := context.Background()
	if p.There() {
		t.Fatal("there before it was unpacked")
	}
	c.open = errors.New("everybody may write")
	if err := p.Unpack(ctx); err == nil || p.There() {
		t.Fatal("unpacked into a folder that is not safe")
	}
	c.open = nil
	for range 2 {
		if err := p.Unpack(ctx); err != nil || !p.There() || c.n != 0 {
			t.Fatalf("%v, there %v, registered %d times", err, p.There(), c.n)
		}
	}
	if err := os.Remove(filepath.Join(p.Home(), "win-x86", native)); err != nil {
		t.Fatal(err)
	}
	if p.There() {
		t.Error("a missing file was not noticed")
	}
	if err := p.Unpack(ctx); err != nil || !p.There() {
		t.Errorf("not put back: %v", err)
	}
	// An IIS pool comes later: the same folder, and now the cache.
	if err := p.Ensure(ctx, 533320); err != nil || c.n != 1 {
		t.Errorf("%v, registered %d times", err, c.n)
	}
	if err := (&Package{}).Unpack(ctx); !errors.Is(err, ErrNotIncluded) {
		t.Errorf("%v", err)
	}
}

// What says Version=1.0.0.0 in every release must not come before the
// applications' own copies.
func TestShadowing(t *testing.T) {
	lib := func(name string, v ...uint16) string {
		var full [4]uint16
		copy(full[:], v)
		return string(asmtest.File(name, full, asmtest.Key))
	}
	p, c := fake(t, map[string]string{
		"netfx/OpenTelemetry.dll": lib("OpenTelemetry", 1), "netfx/OpenTelemetry.Api.dll": lib("OpenTelemetry.Api", 1),
		"netfx/OpenTelemetry.Instrumentation.Wcf.dll": lib("OpenTelemetry.Instrumentation.Wcf", 1, 22, 0, 1705),
		"netfx/System.Memory.dll":                     lib("System.Memory", 4, 0, 5), "netfx/native.dll": "x",
		"netfx/net472/X.dll.link": "net462", "netfx/net462/X.dll": lib("X", 4, 2), "netfx/net462/Y.dll": lib("Y", 4, 2),
	})
	ctx := context.Background()
	if got, err := p.Shadowing(); err != nil || got != nil {
		t.Fatal(got, err) // not even unpacked
	}
	libs, err := p.Libs(533320)
	if err != nil || len(libs) != 5 || libs["x"].Version != (netasm.Version{4, 2}) || libs["opentelemetry"].Token != "7bd6737fe5b67e3c" {
		t.Fatal(libs, err)
	}
	if err := p.Ensure(ctx, 533320); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(c.got, " "); got != "netfx/OpenTelemetry.Instrumentation.Wcf.dll netfx/System.Memory.dll netfx/native.dll net462/X.dll" {
		t.Fatalf("registered %s", got)
	}
	// An earlier agent did; the other one is of somebody else.
	write(t, filepath.Join(c.cache, "OpenTelemetry.dll"), lib("OpenTelemetry", 1))
	write(t, filepath.Join(c.cache, "OpenTelemetry.Api.dll"), lib("OpenTelemetry.Api", 1)+"another build")
	if got, err := p.Shadowing(); err != nil || len(got) != 1 || filepath.Base(got[0]) != "OpenTelemetry.dll" {
		t.Fatal(got, err)
	}
	c.foreign[p.Root()] = true
	if err := p.StopShadowing(ctx); err == nil {
		t.Fatal("a folder of somebody else was trusted")
	}
	delete(c.foreign, p.Root())
	for range 2 {
		if err := p.StopShadowing(ctx); err != nil {
			t.Fatal(err)
		}
	}
	es, err := os.ReadDir(c.cache)
	if err != nil || len(es) != 1 || es[0].Name() != "OpenTelemetry.Api.dll" {
		t.Fatal(es, err)
	}
}

// A folder that lay there before the agent came: whoever made it knows the
// marker and the sizes, and may still own the files.
func TestPlantedPackageIsReplaced(t *testing.T) {
	native := filepath.Join("win-x64", "native.dll")
	for name, plant := range map[string]func(t *testing.T, p *Package, c *calls){
		"same size, other content": func(t *testing.T, p *Package, _ *calls) {
			write(t, filepath.Join(p.Home(), native), "66")
		},
		"one more assembly": func(t *testing.T, p *Package, _ *calls) {
			write(t, filepath.Join(p.Home(), "netfx", "Evil.dll"), "e")
		},
		"one more folder": func(t *testing.T, p *Package, _ *calls) {
			if err := os.Mkdir(filepath.Join(p.Home(), "extra"), 0o755); err != nil {
				t.Fatal(err)
			}
		},
		"a link": func(t *testing.T, p *Package, _ *calls) {
			file, other := filepath.Join(p.Home(), native), filepath.Join(t.TempDir(), "x")
			write(t, other, "64")
			if err := errors.Join(os.Remove(file), os.Symlink(other, file)); err != nil {
				t.Skip(err)
			}
		},
		"a file of somebody else":   func(_ *testing.T, p *Package, c *calls) { c.foreign[filepath.Join(p.Home(), native)] = true },
		"a folder of somebody else": func(_ *testing.T, p *Package, c *calls) { c.foreign[filepath.Join(p.Home(), "netfx")] = true },
		"the root of somebody else": func(_ *testing.T, p *Package, c *calls) { c.foreign[p.Root()] = true },
	} {
		t.Run(name, func(t *testing.T) {
			p, c := fake(t, small)
			ctx := context.Background()
			for range 2 { // the second one finds everything done
				if err := p.Ensure(ctx, 533320); err != nil || c.n != 1 || c.protect != 1 {
					t.Fatalf("%v, registered %d, protected %d", err, c.n, c.protect)
				}
			}
			plant(t, p, c)
			if err := p.Ensure(ctx, 533320); err != nil {
				t.Fatal(err)
			}
			if c.n != 2 || c.protect != 2 || strings.Join(c.got, " ") != "netfx/A.dll" {
				t.Fatalf("registered %d times, last %q, protected %d", c.n, c.got, c.protect)
			}
			fi, err := os.Lstat(filepath.Join(p.Home(), native))
			if b, _ := os.ReadFile(filepath.Join(p.Home(), native)); err != nil || !fi.Mode().IsRegular() || string(b) != "64" {
				t.Fatalf("%q %v", b, err)
			}
		})
	}
}

func write(t *testing.T, file, s string) {
	t.Helper()
	if err := os.WriteFile(file, []byte(s), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestChildEnv(t *testing.T) {
	in := []string{"PATH=x", `psmodulepath=C:\Program Files\PowerShell\7\Modules`, "PSModulePathX=1", "=C:=C:\\"}
	if got := strings.Join(childEnv(in, "A=b"), "|"); got != `PATH=x|PSModulePathX=1|=C:=C:\|A=b` || len(in) != 4 || !strings.HasPrefix(in[1], "psmodulepath") {
		t.Fatalf("%s %q", got, in)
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
	for _, s := range []string{registerScript, unregisterScript} {
		if strings.Contains(s, `"`) || len(s) > 8000 || !strings.Contains(s, "$env:"+listVar) {
			t.Fatal(s)
		}
	}
}

// Only another build of a core library is in the way, and it is not touched.
func TestOccupied(t *testing.T) {
	lib := func(name string, v uint16) string {
		return string(asmtest.File(name, [4]uint16{v}, asmtest.Key))
	}
	p, c := fake(t, map[string]string{"netfx/OpenTelemetry.dll": lib("OpenTelemetry", 1), "netfx/System.Memory.dll": lib("System.Memory", 4),
		"netfx/net472/OpenTelemetry.Api.dll.link": "net462", "netfx/net462/OpenTelemetry.Api.dll": lib("OpenTelemetry.Api", 1)})
	want := func(file string) {
		t.Helper()
		if file != "" {
			file = filepath.Join(c.cache, file)
		}
		if got, err := p.Occupied(533320); err != nil || got != file {
			t.Fatalf("%q %v, want %q", got, err, file)
		}
	}
	want("")
	write(t, filepath.Join(c.cache, "OpenTelemetry.dll"), lib("OpenTelemetry", 1)) // the same build
	write(t, filepath.Join(c.cache, "System.Memory.dll"), "another")               // has a version of its own
	want("")
	write(t, filepath.Join(c.cache, "OpenTelemetry.Api.dll"), lib("OpenTelemetry.Api", 1)+"another build")
	want("OpenTelemetry.Api.dll")
	if _, err := os.Stat(filepath.Join(c.cache, "OpenTelemetry.Api.dll")); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Occupied(1); err == nil {
		t.Fatal("an old .NET Framework was accepted")
	}
}
