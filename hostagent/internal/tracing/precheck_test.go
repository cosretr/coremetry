package tracing

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/hostagent/internal/netasm"
	"github.com/cilcenk/coremetry/hostagent/internal/netasm/asmtest"
)

const (
	msToken   = "cc7b13ffcd2ddd51"
	otelToken = "7bd6737fe5b67e3c"
)

// testLibs — a part of what the package has.
var testLibs = map[string]netasm.Name{
	"opentelemetry":                                  {Name: "OpenTelemetry", Version: netasm.Version{1}, Token: otelToken},
	"opentelemetry.api":                              {Name: "OpenTelemetry.Api", Version: netasm.Version{1}, Token: otelToken},
	"system.diagnostics.diagnosticsource":            {Name: "System.Diagnostics.DiagnosticSource", Version: netasm.Version{11, 0, 0, 1}, Token: msToken},
	"system.memory":                                  {Name: "System.Memory", Version: netasm.Version{4, 0, 5, 0}, Token: msToken},
	"microsoft.extensions.logging":                   {Name: "Microsoft.Extensions.Logging", Version: netasm.Version{11, 0, 0, 1}, Token: "adb9793829ddae60"},
	"google.protobuf":                                {Name: "Google.Protobuf", Version: netasm.Version{3, 37, 0, 0}, Token: "a7d26565bac4d604"},
	"system.runtime.compilerservices.unsafe":         {Name: "System.Runtime.CompilerServices.Unsafe", Version: netasm.Version{6, 0, 3, 0}, Token: "b03f5f7f11d50a3a"},
	"microsoft.extensions.dependencyinjection.fake0": {Name: "Microsoft.Extensions.DependencyInjection.Fake0", Version: netasm.Version{11, 0, 0, 1}},
}

func webConfig(redirects string) string {
	return `<?xml version="1.0" encoding="windows-1254"?>
<configuration>
  <connectionStrings><add name="x" connectionString="a;b" /></connectionStrings>
  <runtime>
    <assemblyBinding xmlns="urn:schemas-microsoft-com:asm.v1">` + redirects + `</assemblyBinding>
  </runtime>
</configuration>`
}

func redirect(name, token, old, to string) string {
	return `<dependentAssembly><assemblyIdentity name="` + name + `" publicKeyToken="` + token + `" culture="neutral" /><bindingRedirect oldVersion="` + old + `" newVersion="` + to + `" /></dependentAssembly>`
}

func TestVerdict(t *testing.T) {
	const ds = "System.Diagnostics.DiagnosticSource"
	lib := func(name string, v ...uint16) netasm.Name {
		n := testLibs[strings.ToLower(name)]
		n.Version = netasm.Version{}
		copy(n.Version[:], v)
		return n
	}
	for _, c := range []struct {
		name string
		libs []netasm.Name
		web  string
		code string
		says []string // parts of the reason, or of the note
	}{
		{name: "nothing"},
		{name: "usual redirects", libs: []netasm.Name{lib(ds, 8, 0, 0, 1)}, web: redirect(ds, msToken, "0.0.0.0-8.0.0.1", "8.0.0.1"),
			says: []string{ds + " 8 → 11"}},
		// Measured: 500 on every call.
		{name: "redirects everything", web: redirect(ds, msToken, "0.0.0.0-65535.65535.65535.65535", "8.0.0.1"),
			code: "sürüm-yönlendirme", says: []string{ds, "11.0.0.1", "8.0.0.1"}},
		{name: "case and spaces", web: redirect(strings.ToUpper(ds), strings.ToUpper(msToken), " 0.0.0.0 - 12.0.0.0 ", "8.0.0.1"), code: "sürüm-yönlendirme"},
		{name: "exactly ours to older", web: redirect(ds, "", "11.0.0.1", "10.0.0.0"), code: "sürüm-yönlendirme"},
		{name: "ours to newer", web: redirect(ds, msToken, "0.0.0.0-12.0.0.0", "12.0.0.0")},
		{name: "ours to itself", web: redirect(ds, msToken, "0.0.0.0-11.0.0.1", "11.0.0.1")},
		{name: "another token", web: redirect(ds, "0000000000000000", "0.0.0.0-65535.0.0.0", "8.0.0.1")},
		{name: "not in our package", web: redirect("Newtonsoft.Json", "30ad4fe6b2a6aeed", "0.0.0.0-65535.0.0.0", "8.0.0.1")},
		{name: "for another CLR", web: `</assemblyBinding><assemblyBinding xmlns="urn:schemas-microsoft-com:asm.v1" appliesTo="v2.0.50727">` + redirect(ds, msToken, "0.0.0.0-65535.0.0.0", "8.0.0.1")},
		{name: "for ours", web: `</assemblyBinding><assemblyBinding xmlns="urn:schemas-microsoft-com:asm.v1" appliesTo="v4.0.30319">` + redirect(ds, msToken, "0.0.0.0-65535.0.0.0", "8.0.0.1"), code: "sürüm-yönlendirme"},
		{name: "own OpenTelemetry", libs: []netasm.Name{lib(ds, 8), lib("OpenTelemetry", 1)}, code: codeOwn, says: []string{"kendi OpenTelemetry"}},
		{name: "only its API", libs: []netasm.Name{lib("OpenTelemetry.Api", 1)}, code: codeOwn},
		{name: "same major", libs: []netasm.Name{lib("Google.Protobuf", 3, 6, 1, 0), lib("System.Memory", 4, 0, 1, 1)}},
		{name: "several older", libs: []netasm.Name{lib(ds, 5), lib("Microsoft.Extensions.Logging", 2, 1, 1, 0)},
			says: []string{"Microsoft.Extensions.Logging 2 → 11, " + ds + " 5 → 11"}},
		{name: "newer than ours", libs: []netasm.Name{lib(ds, 12), lib("Google.Protobuf", 3, 38)}},
	} {
		a := AppFiles{Libs: c.libs}
		var err error
		if a.Redirects, err = redirects([]byte(webConfig(c.web))); err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		why, note := a.verdict(testLibs)
		text := note
		if !why.None() {
			text = why.Text
		}
		if why.Code != c.code || !has(text, c.says...) || c.code == "" && c.says == nil && note != "" {
			t.Errorf("%s: %+v, note %q", c.name, why, note)
		}
	}
}

func TestRedirectsRefuses(t *testing.T) {
	for _, bad := range []string{"<configuration>", webConfig(redirect("X", "", "1.x", "2.0.0.0")), webConfig(redirect("X", "", "1.0.0.0", "")), "x"} {
		if r, err := redirects([]byte(bad)); err == nil {
			t.Errorf("%q: %v", bad, r)
		}
	}
	for _, none := range []string{"", " \r\n", "<configuration />", "\xef\xbb\xbf<configuration><appSettings><add key=\"\xfe\" /></appSettings></configuration>"} {
		if r, err := redirects([]byte(none)); err != nil || r != nil {
			t.Errorf("%q: %v %v", none, r, err)
		}
	}
	wide := []byte{0xff, 0xfe}
	for _, c := range strings.Replace(webConfig(redirect("X", "", "1.0.0.0-2.0.0.0", "3.0.0.0")), "windows-1254", "utf-16", 1) {
		wide = append(wide, byte(c), 0)
	}
	if r, err := redirects(wide); err != nil || len(r) != 1 || r[0].New != (netasm.Version{3}) {
		t.Errorf("UTF-16: %v %v", r, err)
	}
}

func TestInspect(t *testing.T) {
	d := t.TempDir()
	put := func(name string, b []byte) {
		t.Helper()
		p := filepath.Join(d, name)
		if err := errors.Join(os.MkdirAll(filepath.Dir(p), 0o755), os.WriteFile(p, b, 0o600)); err != nil {
			t.Fatal(err)
		}
	}
	look := func(dir string) AppFiles {
		t.Helper()
		a, err := inspect(dir, Libs(testLibs).has)
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	for _, dir := range []string{filepath.Join(d, "nope"), d} {
		if a := look(dir); a.Auto || a.Libs != nil || a.Redirects != nil {
			t.Fatalf("%s: %+v", dir, a)
		}
	}
	put("web.config", []byte(webConfig(redirect("X", "", "1.0.0.0", "2.0.0.0"))))
	put("bin/OPENTELEMETRY.DLL", asmtest.File("OpenTelemetry", [4]uint16{1}, asmtest.Key))
	put("bin/System.Memory.dll", []byte("not .NET"))
	put("bin/System.Memory.xml", nil)
	put("bin/Other.dll", nil)
	a := look(d)
	if a.Auto || len(a.Redirects) != 1 || len(a.Libs) != 1 || a.Libs[0] != testLibs["opentelemetry"] {
		t.Fatalf("%+v", a)
	}
	put("bin/OpenTelemetry.AutoInstrumentation.dll", nil)
	if !look(d).Auto {
		t.Fatal("its own instrumentation was not seen")
	}
	put("web.config", []byte("<configuration>"))
	if _, err := inspect(d, Libs(testLibs).has); err == nil {
		t.Fatal("a broken web.config was accepted")
	}
	if _, err := inspect(`\\no-such-server\share`, Libs(testLibs).has); err == nil {
		t.Fatal("a share that does not answer was accepted")
	}
	put("big/web.config", []byte(strings.Repeat(" ", maxWebConfig+1)))
	if _, err := inspect(filepath.Join(d, "big"), Libs(testLibs).has); err == nil {
		t.Fatal("no limit")
	}
}

// A program that is no web application: <program>.exe.config, and the
// libraries next to it and where the configuration says.
func TestInspectProgram(t *testing.T) {
	d := t.TempDir()
	exe := filepath.Join(d, "Billing.exe")
	put := func(name string, b []byte) {
		t.Helper()
		p := filepath.Join(d, name)
		if err := errors.Join(os.MkdirAll(filepath.Dir(p), 0o755), os.WriteFile(p, b, 0o600)); err != nil {
			t.Fatal(err)
		}
	}
	look := func() AppFiles {
		t.Helper()
		a, err := InspectProgram(exe, Libs(testLibs).Has)
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	put("web.config", []byte("<configuration>")) // not its own
	put("System.Memory.dll", asmtest.File("System.Memory", [4]uint16{4}, nil))
	put("bin/OpenTelemetry.dll", asmtest.File("OpenTelemetry", [4]uint16{1}, asmtest.Key))
	if a := look(); len(a.Libs) != 1 || a.Libs[0].Name != "System.Memory" || a.Redirects != nil {
		t.Fatalf("%+v", a)
	}
	const ds = "System.Diagnostics.DiagnosticSource"
	put("Billing.exe.config", []byte(webConfig(redirect(ds, msToken, "0.0.0.0-65535.0.0.0", "8.0.0.1"))))
	if why, notes := look().Verdict(testLibs); why.Code != "sürüm-yönlendirme" || !strings.HasPrefix(why.Text, "Billing.exe.config dosyası") || notes != nil {
		t.Fatalf("%+v %q", why, notes)
	}
	// Folders that lead outside are not looked at, one that is not there is no
	// error.
	put("Billing.exe.config", []byte(webConfig(`<probing privatePath="nope; ..\outside;sub\lib;bin" />`)))
	why, _ := look().Verdict(testLibs)
	if why.Code != codeOwn || !strings.HasPrefix(why.Text, "programın klasöründe") {
		t.Fatalf("%+v", why)
	}
	if got := privatePaths([]byte(webConfig(`<probing privatePath="nope; ..\outside;sub\lib;bin;." />`))); !slices.Equal(got, []string{"nope", filepath.Join("sub", "lib"), "bin"}) {
		t.Errorf("%q", got)
	}
	put("Billing.exe.config", []byte("<configuration>"))
	if _, err := InspectProgram(exe, Libs(testLibs).Has); err == nil {
		t.Error("a broken configuration was accepted")
	}
	if _, err := InspectProgram(filepath.Join(d, "gone", "x.exe"), Libs(testLibs).Has); err == nil {
		t.Error("a folder that is not there was accepted")
	}
}

func old8() []netasm.Name {
	n := testLibs["system.diagnostics.diagnosticsource"]
	n.Version = netasm.Version{8}
	return []netasm.Name{n}
}

// Look tells before anything is chosen; a pool that is traced already keeps
// running whatever the look finds.
func TestLookNamesWhatItFinds(t *testing.T) {
	f := newIIS(t, "OrdersPool")
	f.files[`C:\shop`] = AppFiles{Libs: old8()}
	f.files[`C:\pay`] = AppFiles{Libs: []netasm.Name{testLibs["opentelemetry"]}}
	e := f.engine()
	r := round(t, e)
	if p := want(t, r, "OrdersPool", Waiting, "çalışmıyor"); len(p.Notes) != 1 || !has(p.Notes[0], "Shop Site/ uygulaması", "8 → 11") {
		t.Fatalf("notes of the round: %q", p.Notes)
	}
	if !has(f.log.String(), "OrdersPool: Shop Site/ uygulaması") {
		t.Fatalf("log: %s", f.log.String())
	}
	f.files[`C:\shop`] = AppFiles{Redirects: []Redirect{{Name: "System.Memory", To: netasm.Version{9}, New: netasm.Version{4}}}}
	before := string(f.file)
	r, err := e.Look(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if p := want(t, r, "Payments Api", Blocked, codeOwn); !has(p.Reason.Text, "Shop Site/pay uygulaması", "kendi OpenTelemetry") {
		t.Fatal(p.Reason.Text)
	}
	if p := want(t, r, "OrdersPool", Waiting, "çalışmıyor"); len(p.Notes) != 1 || !has(p.Notes[0], "System.Memory") {
		t.Fatalf("notes of a traced pool: %q", p.Notes)
	}
	if round(t, e); string(f.file) != before {
		t.Fatal("a traced pool was changed for what the look found")
	}
}

func TestUnshadow(t *testing.T) {
	ctx := context.Background()
	shadow := []string{`D:\x\OpenTelemetry.dll`}

	// Nothing chosen, never used: still taken back.
	f := newIIS(t)
	f.shadow = shadow
	if _, err := f.engine().Reconcile(ctx); err != nil || f.shadow != nil {
		t.Fatal(err, f.shadow)
	}
	// A traced pool without an OpenTelemetry of its own does not need it.
	f = newIIS(t, "OrdersPool")
	e := f.engine()
	round(t, e)
	f.shadow = shadow
	if round(t, e); f.shadow != nil || !has(f.log.String(), "taken out of the global assembly cache") {
		t.Fatal(f.shadow, f.log.String())
	}
	// One that has, chosen by an earlier agent, does until it is taken out.
	f.files[`C:\shop`] = AppFiles{Libs: []netasm.Name{testLibs["opentelemetry"]}}
	f.shadow = shadow
	round(t, e)
	round(t, e)
	if f.shadow == nil || strings.Count(f.log.String(), `the applications of ["OrdersPool"] run with them`) != 1 {
		t.Fatal(f.shadow, f.log.String())
	}
	// Taken out, its old process still runs with them.
	f.start("OrdersPool", true)
	f.choose("DefaultAppPool")
	round(t, e) // takes the variables back
	round(t, e)
	if r, err := e.Look(ctx); err != nil || f.shadow == nil || !slices.Equal(r.Shadowed, []string{"OrdersPool"}) {
		t.Fatal(err, f.shadow, r.Shadowed)
	}
	f.forward(time.Minute)
	f.start("OrdersPool", true)
	if round(t, e); f.shadow != nil {
		t.Fatal(f.shadow)
	}
	// A failure is told, and does not keep the round from its work.
	f = newIIS(t, "OrdersPool")
	f.shadow, f.stopErr = shadow, errBoom
	r := round(t, f.engine())
	if want(t, r, "OrdersPool", Waiting, "çalışmıyor"); !slices.Equal(f.shadow, shadow) || !has(f.log.String(), "boom") {
		t.Fatal(f.log.String())
	}
}

// Another product's OpenTelemetry in the global assembly cache comes before
// ours: a new pool is not traced, a traced one stays and says so.
func TestOccupiedCache(t *testing.T) {
	f := newIIS(t, "OrdersPool")
	f.occupied = `C:\gac\OpenTelemetry.dll`
	e, before := f.engine(), string(f.file)
	if p := want(t, round(t, e), "OrdersPool", Blocked, codeOccupied); !has(p.Reason.Text, "GAC", f.occupied) || string(f.file) != before {
		t.Fatal(p.Reason.Text)
	}
	f.occupied, f.gacErr = "", errBoom
	if p := want(t, round(t, e), "OrdersPool", Blocked, "uygulama-okunamadı"); !has(p.Reason.Text, "GAC", "boom") || string(f.file) != before {
		t.Fatal(p.Reason.Text)
	}
	f.gacErr = nil
	want(t, round(t, e), "OrdersPool", Waiting, "çalışmıyor")
	written := string(f.file)
	f.occupied = `C:\gac\OpenTelemetry.dll`
	if round(t, e); string(f.file) != written {
		t.Fatal("a traced pool was changed")
	}
	r, err := e.Look(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if p := want(t, r, "OrdersPool", Waiting, "çalışmıyor"); len(p.Notes) != 1 || !has(p.Notes[0], "GAC") {
		t.Fatal(p.Notes)
	}
}
