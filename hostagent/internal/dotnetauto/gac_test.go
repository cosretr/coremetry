package dotnetauto

import (
	"context"
	"encoding/base64"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/hostagent/internal/netasm/asmtest"
)

var testNow = time.Date(2026, 12, 31, 10, 15, 0, 0, time.UTC)

func plant(t *testing.T, at, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(at, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func asm(name, build string) string {
	return string(asmtest.File(name, [4]uint16{1}, asmtest.Key)) + build
}

// theCache is a server with caches in a folder.
type theCache struct {
	t       *testing.T
	windir  string
	user    bool            // not an administrator
	stuck   map[string]bool // files the cache does not give up, or take
	fail    error           // what the script says
	moves   int
	during  func() // runs while the script does
	procs   []process
	procErr error
	refs    map[string][]string // by name
	refErr  error
}

const token = "7bd6737fe5b67e3c"

func (c *theCache) file(cache, kind, name string) string {
	return Place{cache, kind, name, "1.0.0.0", "", token}.in(c.windir)
}

func (c *theCache) put(cache, kind, name, content string) string {
	c.t.Helper()
	at := c.file(cache, kind, name)
	plant(c.t, at, content)
	return at
}

func (c *theCache) want(there bool, files ...string) {
	c.t.Helper()
	for _, f := range files {
		if _, err := os.Stat(f); errors.Is(err, fs.ErrNotExist) == there {
			c.t.Errorf("%s: %v, want there = %v", f, err, there)
		}
	}
}

// server — a package with two OpenTelemetry libraries, and the caches.
func server(t *testing.T) (*Package, *theCache) {
	t.Helper()
	p, _ := fake(t, map[string]string{"netfx/OpenTelemetry.dll": asm("OpenTelemetry", "ours"), "netfx/net462/OpenTelemetry.Extra.dll": asm("OpenTelemetry.Extra", "ours")})
	c := &theCache{t: t, windir: t.TempDir(), stuck: map[string]bool{}, refs: map[string][]string{}}
	p.system.windir = func() (string, error) { return c.windir, nil }
	p.system.admin = func() (bool, error) { return !c.user, nil }
	p.system.fileVersion = func(string) string { return "1.4.0.802" }
	p.system.processes = func(context.Context) ([]process, []string, error) { return c.procs, nil, c.procErr }
	p.system.references = func(_ context.Context, of []Place) ([][]string, error) {
		out := make([][]string, len(of))
		for i, a := range of {
			out[i] = c.refs[a.Name]
		}
		return out, c.refErr
	}
	// As the cache does: by the identity in the file it is given.
	script := func(change func(at, content string) error) func(context.Context, string, []string) error {
		return func(_ context.Context, _ string, dlls []string) error {
			c.moves++
			if c.during != nil {
				c.during()
			}
			for _, d := range dlls {
				rel, err := filepath.Rel(p.BackupRoot(), d)
				if err != nil || !filepath.IsLocal(rel) {
					t.Errorf("%s is not of a backup", d)
				}
				b, err := os.ReadFile(d)
				if err != nil {
					return err
				}
				parts := strings.Split(filepath.ToSlash(rel), "/") // id, cache, kind, name, …
				if at := c.file(parts[1], parts[2], parts[3]); !c.stuck[at] {
					if err := change(at, string(b)); err != nil {
						return err
					}
				}
			}
			return c.fail
		}
	}
	p.system.unregister = script(func(at, _ string) error { return os.Remove(at) })
	p.system.register = script(func(at, content string) error { plant(t, at, content); return nil })
	return p, c
}

func look(t *testing.T, p *Package) *Cache {
	t.Helper()
	c, err := p.Cache(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func save(t *testing.T, p *Package) *Backup {
	t.Helper()
	b, err := p.Save(context.Background(), look(t, p).Removable(), testNow)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func removable(c *Cache) (out []string) {
	for _, x := range c.Removable() {
		out = append(out, x.Path)
	}
	return out
}

// Only a foreign core library is taken out. What the agent has put there, what
// does not stand in the way and everything that is not OpenTelemetry stays.
func TestCacheList(t *testing.T) {
	p, c := server(t)
	if x := look(t, p); len(x.Copies) != 0 {
		t.Fatalf("%+v", x)
	}
	foreign := c.put("v4", "GAC_MSIL", "OpenTelemetry", asm("OpenTelemetry", "old"))
	c.put("v4", "GAC_MSIL", "OpenTelemetry.Extra", asm("OpenTelemetry.Extra", "ours"))
	in64 := c.put("v4", "GAC_64", "OpenTelemetry.Api", asm("OpenTelemetry.Api", ""))
	in32 := c.put("v4", "GAC_32", "OpenTelemetry.Api", asm("OpenTelemetry.Api", "32"))
	in2 := c.put("v2", "GAC", "OpenTelemetry.Old", asm("OpenTelemetry.Old", ""))
	c.put("v4", "GAC_MSIL", "OpenTelemetryVendor", asm("OpenTelemetryVendor", ""))
	c.put("v4", "GAC_MSIL", "System.Memory", asm("System.Memory", ""))
	c.put("v4", "GAC_MSIL", "OpenTelemetry.Liar", asm("Another", ""))
	c.put("v4", "GAC_MSIL", "OpenTelemetry.Broken", "x")
	v2 := Place{"v4", "GAC_MSIL", "OpenTelemetry.Later", "2.0.0.0", "", token}.in(c.windir)
	plant(t, v2, string(asmtest.File("OpenTelemetry.Later", [4]uint16{2}, asmtest.Key)))
	plant(t, filepath.Join(c.windir, caches["v4"], "GAC_MSIL", "OpenTelemetry.Gone", "v4.0_1.0.0.0__"+token, "x.txt"), "") // the dll is gone

	x := look(t, p)
	if got, want := removable(x), []string{foreign, in64, in32, in2}; !slices.Equal(got, want) {
		t.Errorf("removable %q\nwant %q", got, want)
	}
	keep := map[string]string{}
	for _, y := range x.Copies {
		keep[y.Name] = y.Keep
	}
	want := map[string]string{"OpenTelemetry": "", "OpenTelemetry.Api": "", "OpenTelemetry.Old": "", "OpenTelemetry.Extra": "ajanın kendi kaydı",
		"OpenTelemetry.Later": "izlemeye engel değil", "OpenTelemetry.Liar": "klasörün adı dosyanın kimliğiyle uyuşmuyor"}
	broken := keep["OpenTelemetry.Broken"]
	delete(keep, "OpenTelemetry.Broken")
	if !reflect.DeepEqual(keep, want) || !strings.HasPrefix(broken, "dosya okunamadı") {
		t.Errorf("%q %q", keep, broken)
	}

	// The cache takes out by identity: one that must stay keeps its twin.
	c.put("v4", "GAC_64", "OpenTelemetry.Extra", asm("OpenTelemetry.Extra", "other"))
	if got := removable(look(t, p)); len(got) != 4 {
		t.Errorf("the twin of our own: %q", got)
	}
	// So does what an installer counts on. Not knowing is no reason.
	c.refs["OpenTelemetry"] = []string{"Some product"}
	if got := removable(look(t, p)); !slices.Equal(got, []string{in64, in32, in2}) {
		t.Errorf("%q", got)
	}
	c.refErr = errors.New("no")
	if x := look(t, p); x.RefErr == nil || len(x.Removable()) != 4 {
		t.Errorf("%v %q", x.RefErr, removable(x))
	}
}

// An agent of another version left its folder: that is ours, too.
func TestCacheOlderAgent(t *testing.T) {
	p, c := server(t)
	plant(t, filepath.Join(p.Root(), "1.20.0", "netfx", "OpenTelemetry.dll"), asm("OpenTelemetry", "1.20"))
	c.put("v4", "GAC_MSIL", "OpenTelemetry", asm("OpenTelemetry", "1.20"))
	if x := look(t, p); len(x.Copies) != 1 || !x.Copies[0].Ours || len(x.Removable()) != 0 {
		t.Fatalf("%+v", x.Copies)
	}
}

func TestCacheUsers(t *testing.T) {
	p, c := server(t)
	at := c.put("v4", "GAC_MSIL", "OpenTelemetry", asm("OpenTelemetry", "old"))
	c.put("v4", "GAC_MSIL", "OpenTelemetry.Api", asm("OpenTelemetry.Api", ""))
	c.procs = []process{
		{pool: "OrdersPool", pid: 1, files: []string{strings.ToUpper(at), filepath.Join(p.Root(), Version, "win-x64", "OpenTelemetry.AutoInstrumentation.Native.dll")}},
		{services: []string{"Billing", "Mail"}, pid: 2, files: []string{`C:\Windows\assembly\NativeImages_v4.0.30319_64\OpenTelemetry\0a\OpenTelemetry.ni.dll`}},
		{exe: "tool.exe", pid: 3, files: []string{`D:\apps\tool\OpenTelemetry.dll`}},
		{exe: "quiet.exe", pid: 4},
	}
	x := look(t, p)
	if want := []User{{Pool: "OrdersPool", PID: 1, Traced: true}, {Service: "Billing", PID: 2}, {Service: "Mail", PID: 2}}; !reflect.DeepEqual(x.Copies[0].Users, want) || x.Copies[1].Users != nil {
		t.Errorf("%+v", x.Copies)
	}
	if want := []Outside{{User{Exe: "tool.exe", PID: 3}, `D:\apps\tool\OpenTelemetry.dll`}}; !reflect.DeepEqual(x.Outside, want) {
		t.Errorf("%+v", x.Outside)
	}
	c.procs, c.procErr = nil, errors.New("no")
	if x := look(t, p); x.UserErr == nil || len(x.Removable()) != 2 {
		t.Errorf("%+v", x)
	}
}

func TestTakeOutAndPutBack(t *testing.T) {
	p, c := server(t)
	ctx := context.Background()
	one := c.put("v4", "GAC_MSIL", "OpenTelemetry", asm("OpenTelemetry", "old"))
	two := c.put("v2", "GAC_32", "OpenTelemetry.Api", asm("OpenTelemetry.Api", "old"))
	ours := c.put("v4", "GAC_MSIL", "OpenTelemetry.Extra", asm("OpenTelemetry.Extra", "ours"))
	b := save(t, p)
	c.want(true, one, two, ours)
	if p.InPlace(b) != 2 || c.moves != 0 {
		t.Fatal("saving changed something")
	}
	res, err := p.TakeOut(ctx, b)
	if err != nil || len(res) != 2 || res[0].Err != nil || res[1].Err != nil {
		t.Fatalf("%+v %v", res, err)
	}
	c.want(false, one, two)
	c.want(true, ours)
	if res, err := p.TakeOut(ctx, b); err != nil || !res[0].Already || !res[1].Already || c.moves != 1 {
		t.Fatalf("again: %+v %v", res, err)
	}

	// A new process finds the backup.
	all, bad, err := p.Backups()
	if err != nil || len(all) != 1 || bad != nil || all[0].ID != "20261231-101500" || p.InPlace(all[0]) != 0 {
		t.Fatalf("%+v %q %v", all, bad, err)
	}
	for range 2 {
		if res, err = p.PutBack(ctx, all[0]); err != nil || res[0].Err != nil || res[1].Err != nil {
			t.Fatalf("%+v %v", res, err)
		}
	}
	if !res[0].Already || c.moves != 2 {
		t.Errorf("%+v, %d moves", res, c.moves)
	}
	for at, want := range map[string]string{one: asm("OpenTelemetry", "old"), two: asm("OpenTelemetry.Api", "old")} {
		if b, err := os.ReadFile(at); err != nil || string(b) != want {
			t.Errorf("%s is not what it was: %v", at, err)
		}
	}
}

// One file stays: it is said, the other is gone, and both can be put back.
func TestTakeOutInPart(t *testing.T) {
	p, c := server(t)
	ctx := context.Background()
	one := c.put("v4", "GAC_MSIL", "OpenTelemetry", asm("OpenTelemetry", "old"))
	two := c.put("v4", "GAC_MSIL", "OpenTelemetry.Api", asm("OpenTelemetry.Api", "old"))
	b := save(t, p)
	c.stuck[two], c.fail = true, errors.New("exit status 3: failed for: OpenTelemetry.Api")
	res, err := p.TakeOut(ctx, b)
	if err != nil || res[0].Err != nil || res[1].Err == nil || !strings.Contains(res[1].Err.Error(), "exit status 3") {
		t.Fatalf("%+v %v", res, err)
	}
	c.want(false, one)
	c.want(true, two)
	c.fail = nil
	if res, err = p.PutBack(ctx, b); err != nil || res[0].Err != nil || !res[1].Already {
		t.Fatalf("%+v %v", res, err)
	}
	c.want(true, one, two)

	// The cache says nothing and has done nothing.
	c.stuck[one] = true
	if res, err = p.TakeOut(ctx, b); err != nil || res[0].Err == nil || res[1].Err == nil {
		t.Fatalf("%+v %v", res, err)
	}
	// Broken off in the middle: what has become of each is still said.
	c.stuck = map[string]bool{two: true}
	run, stop := context.WithCancel(ctx)
	c.during, c.fail = stop, context.Canceled
	if res, err = p.TakeOut(run, b); err != nil || res[0].Err != nil || !errors.Is(res[1].Err, context.Canceled) {
		t.Fatalf("%+v %v", res, err)
	}
	// Somebody has put another one there since: it stays.
	c.during, c.fail, c.stuck = nil, nil, map[string]bool{}
	c.put("v4", "GAC_MSIL", "OpenTelemetry", asm("OpenTelemetry", "newer"))
	if res, err = p.PutBack(ctx, b); err != nil || res[0].Err == nil {
		t.Fatalf("%+v %v", res, err)
	}
	if b, _ := os.ReadFile(one); string(b) != asm("OpenTelemetry", "newer") {
		t.Error("another copy was replaced")
	}
}

// Without a good backup, and without the right to it, nothing is taken out.
func TestTakeOutRefuses(t *testing.T) {
	ctx := context.Background()
	boom := errors.New("boom")
	for name, spoil := range map[string]func(*Package, *theCache, *Backup, string){
		"backup damaged": func(_ *Package, _ *theCache, b *Backup, _ string) {
			plant(t, b.Files[0].saved(b.dir), asm("OpenTelemetry", "damaged"))
		},
		"backup missing": func(_ *Package, _ *theCache, b *Backup, _ string) { _ = os.Remove(b.Files[0].saved(b.dir)) },
		"another library": func(_ *Package, _ *theCache, b *Backup, _ string) {
			plant(t, b.Files[0].saved(b.dir), asm("Evil", ""))
			b.Files[0].SHA256 = sum([]byte(asm("Evil", "")))
		},
		"changed since": func(_ *Package, _ *theCache, _ *Backup, at string) { plant(t, at, asm("OpenTelemetry", "new")) },
		"no admin":      func(_ *Package, c *theCache, _ *Backup, _ string) { c.user = true },
		"open folder": func(p *Package, _ *theCache, b *Backup, _ string) {
			p.system.trusted = func(at string) error {
				if at == b.dir {
					return boom
				}
				return nil
			}
		},
		"no lock": func(p *Package, _ *theCache, _ *Backup, _ string) {
			p.system.lock = func(context.Context, string) (func(), error) { return nil, boom }
		},
	} {
		t.Run(name, func(t *testing.T) {
			p, c := server(t)
			at := c.put("v4", "GAC_MSIL", "OpenTelemetry", asm("OpenTelemetry", "old"))
			b := save(t, p)
			spoil(p, c, b, at)
			if res, err := p.TakeOut(ctx, b); err == nil || res != nil || c.moves != 0 {
				t.Errorf("%+v %v, %d moves", res, err, c.moves)
			}
			c.want(true, at)
		})
	}
}

func TestSaveRefuses(t *testing.T) {
	ctx := context.Background()
	boom := errors.New("boom")
	for name, spoil := range map[string]func(*Package, *theCache, []Copy) []Copy{
		"nothing":  func(*Package, *theCache, []Copy) []Copy { return nil },
		"no admin": func(_ *Package, c *theCache, x []Copy) []Copy { c.user = true; return x },
		"changed since": func(_ *Package, _ *theCache, x []Copy) []Copy {
			plant(t, x[0].Path, asm("OpenTelemetry", "new"))
			return x
		},
		"must stay": func(_ *Package, _ *theCache, x []Copy) []Copy { x[0].Keep = "x"; return x },
		"elsewhere": func(_ *Package, c *theCache, x []Copy) []Copy {
			x[0].Path = filepath.Join(c.windir, "x.dll")
			return x
		},
		"cannot protect": func(p *Package, _ *theCache, x []Copy) []Copy {
			p.system.protect = func(string) error { return boom }
			return x
		},
		// The disk keeps something else than what was written.
		"damaged": func(p *Package, _ *theCache, x []Copy) []Copy {
			p.system.own = func(at string) error {
				if strings.HasSuffix(at, ".dll") {
					plant(t, at, "x")
				}
				return nil
			}
			return x
		},
	} {
		t.Run(name, func(t *testing.T) {
			p, c := server(t)
			c.put("v4", "GAC_MSIL", "OpenTelemetry", asm("OpenTelemetry", "old"))
			if b, err := p.Save(ctx, spoil(p, c, look(t, p).Removable()), testNow); err == nil || b != nil {
				t.Errorf("%+v %v", b, err)
			}
			if all, bad, err := p.Backups(); err != nil || all != nil || bad != nil {
				t.Errorf("left: %v %q %v", all, bad, err)
			}
		})
	}
}

func TestBackups(t *testing.T) {
	p, c := server(t)
	c.put("v4", "GAC_MSIL", "OpenTelemetry", asm("OpenTelemetry", "old"))
	first, second := save(t, p), save(t, p) // in the same second
	if first.ID == second.ID {
		t.Fatal("one name for two")
	}
	if err := p.Discard(first); err != nil {
		t.Fatal(err)
	}
	if err := p.Discard(&Backup{ID: ".."}); err == nil {
		t.Fatal("a path as a name")
	}
	// Broken off before the list was written.
	if err := os.MkdirAll(filepath.Join(p.BackupRoot(), "20260101-000000"), 0o755); err != nil {
		t.Fatal(err)
	}
	all, bad, err := p.Backups()
	if err != nil || len(all) != 1 || all[0].ID != second.ID || len(bad) != 1 {
		t.Fatalf("%+v %q %v", all, bad, err)
	}
}

// A list that names a place outside the cache is no backup.
func TestBackupPaths(t *testing.T) {
	good := Place{"v4", "GAC_MSIL", "OpenTelemetry", "1.0.0.0", "", token}
	if !good.valid() {
		t.Fatal("good one refused")
	}
	for _, change := range []func(*Place){
		func(a *Place) { a.Name = `OpenTelemetry\..\..\x` },
		func(a *Place) { a.Name = "OpenTelemetry/../../x" },
		func(a *Place) { a.Name = "OpenTelemetry..x" },
		func(a *Place) { a.Name = "System.Memory" },
		func(a *Place) { a.Name = "OpenTelemetryX" },
		func(a *Place) { a.Kind = ".." },
		func(a *Place) { a.Cache = "" },
		func(a *Place) { a.Version = "../1" },
		func(a *Place) { a.Version = "1.0" },
		func(a *Place) { a.Culture = "../x" },
		func(a *Place) { a.Culture = "tr|x" },
		func(a *Place) { a.Token = "../../../../../x" },
	} {
		a := good
		if change(&a); a.valid() {
			t.Errorf("%+v accepted", a)
		}
	}
	p, c := server(t)
	c.put("v4", "GAC_MSIL", "OpenTelemetry", asm("OpenTelemetry", "old"))
	b := save(t, p)
	list := filepath.Join(b.dir, backupList)
	raw, err := os.ReadFile(list)
	if err != nil {
		t.Fatal(err)
	}
	plant(t, list, strings.Replace(string(raw), `"name": "OpenTelemetry"`, `"name": "OpenTelemetry/../../../evil"`, 1))
	if all, bad, err := p.Backups(); err != nil || all != nil || len(bad) != 1 {
		t.Fatalf("%+v %q %v", all, bad, err)
	}
}

func TestReferences(t *testing.T) {
	line := func(s string) string { return "=" + base64.StdEncoding.EncodeToString([]byte(s)) + "\r\n" }
	got, err := parseRefs("noise\r\n"+line("")+
		line(installer+"\tMSI\tMSI\n"+installer+"\tMSI\tMSI\n2ec93463-b0c3-45e1-8364-327e96aea856\tid-1\tİzleme Ürünü\n")+
		line("2ec93463-b0c3-45e1-8364-327e96aea856\tid-2\t\n2ec93463-b0c3-45e1-8364-327e96aea856\t\t\n"), 3)
	want := [][]string{nil, {"Windows Installer ile kurulmuş bir ürün", "İzleme Ürünü (id-1)"}, {"adı yazmayan bir ürün", "id-2"}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("%q %v", got, err)
	}
	for _, bad := range []string{"", line("!80131047"), "=%%%\r\n", line("") + line("")} {
		if got, err := parseRefs(bad, 1); err == nil {
			t.Errorf("%q: %q", bad, got)
		}
	}
	if s := refNames([]Place{{"v4", "GAC_MSIL", "OpenTelemetry", "1.0.0.0", "", token}, {"v2", "GAC", "OpenTelemetry.Api", "1.0.0.0", "tr", token}}); s !=
		"OpenTelemetry, Version=1.0.0.0, Culture=neutral, PublicKeyToken=7bd6737fe5b67e3c, processorArchitecture=MSIL;"+
			"OpenTelemetry, Version=1.0.0.0, Culture=neutral, PublicKeyToken=7bd6737fe5b67e3c|OpenTelemetry.Api, Version=1.0.0.0, Culture=tr, PublicKeyToken=7bd6737fe5b67e3c" {
		t.Error(s)
	}
	if strings.Contains(refsScript, `"`) || len(refsScript) > 8000 || !strings.Contains(refsScript, "$env:"+namesVar) || strings.Count(refsScript, "~")%2 != 1 { // one more in Replace
		t.Error("refsScript does not fit a command line")
	}
}

// The agent service, and Coremetry through it, must never change the cache on
// account of another product: only cmd/coremetry-agent/gac.go calls these.
func TestOnlyTheCommandTakesOut(t *testing.T) {
	seen := 0
	err := filepath.WalkDir(filepath.Join("..", ".."), func(at string, e fs.DirEntry, err error) error {
		if err != nil || e.IsDir() || !strings.HasSuffix(at, ".go") || strings.HasSuffix(at, "_test.go") {
			return err
		}
		b, err := os.ReadFile(at)
		if err != nil {
			return err
		}
		if strings.Contains(string(b), ".TakeOut(") || strings.Contains(string(b), ".PutBack(") {
			if seen++; filepath.Base(at) != "gac.go" || filepath.Base(filepath.Dir(at)) != "coremetry-agent" {
				t.Errorf("%s changes the global assembly cache", at)
			}
		}
		return nil
	})
	if err != nil || seen != 1 {
		t.Errorf("%d files, %v", seen, err)
	}
}
