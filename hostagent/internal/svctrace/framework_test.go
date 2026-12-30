package svctrace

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
	"github.com/cilcenk/coremetry/hostagent/internal/tracing"
)

const (
	testExe  = `D:\apps\billing\Billing.exe`
	testCore = `C:\Program Files\dotnet\shared\Microsoft.NETCore.App\`
)

func framework48() NetProcess {
	return NetProcess{Exe: testExe, Assembly: "Billing", Runtime: NetFramework, Version: "4.8",
		Modules: []string{testExe, `C:\Windows\Microsoft.NET\Framework64\v4.0.30319\clr.dll`}}
}

// netBench has the .NET Framework service Billing with these variables.
func netBench(t *testing.T, env Value, selected ...string) *bench {
	b := newBench(t, selected...)
	b.netService("Billing", env, framework48())
	return b
}

func (b *bench) netService(name string, env Value, ps ...NetProcess) {
	b.scm.net[name] = ps
	b.service(name, env)
}

func (b *bench) restart(name string) {
	b.scm.now = b.scm.now.Add(time.Minute)
	b.scm.stop(name, 0)
	b.scm.start(name)
}

// From the first write to the way back, byte for byte.
func TestFrameworkLife(t *testing.T) {
	before := encode([]string{"REGION=tr", "SECRET=do-not-log"})
	b := netBench(t, before, "Billing")
	pid := b.scm.svcs["Billing"].PID
	s := b.after(time.Minute, "Billing")
	b.want(s, tracing.Waiting, "yeniden-başlamadı")
	if !s.Restart || s.Service != "billing" || s.Runtime != ".NET Framework 4.8" {
		t.Errorf("%+v", s)
	}
	want := []string{"REGION=tr", "SECRET=do-not-log",
		"COR_ENABLE_PROFILING=1", "COR_PROFILER={918728DD-259F-4A6A-AC2B-B85E1B658318}",
		"COR_PROFILER_PATH_32=" + testHome + `\win-x86\OpenTelemetry.AutoInstrumentation.Native.dll`,
		"COR_PROFILER_PATH_64=" + testHome + `\win-x64\OpenTelemetry.AutoInstrumentation.Native.dll`,
		"OTEL_DOTNET_AUTO_HOME=" + testHome,
		"OTEL_DOTNET_AUTO_EXCLUDE_PROCESSES=powershell.exe,pwsh.exe",
		"OTEL_DOTNET_AUTO_SQLCLIENT_NETFX_ILREWRITE_ENABLED=true",
		"OTEL_SERVICE_NAME=billing", "OTEL_EXPORTER_OTLP_ENDPOINT=http://127.0.0.1:4318", "OTEL_EXPORTER_OTLP_PROTOCOL=http/protobuf",
		"OTEL_LOGS_EXPORTER=none", "OTEL_RESOURCE_ATTRIBUTES=windows.service.name=Billing"}
	if got := b.env("Billing"); !slices.Equal(got, want) {
		t.Fatalf("written %q", got)
	}
	if b.scm.svcs["Billing"].PID != pid || b.net.unpacks != 1 {
		t.Errorf("restarted, or %d times unpacked", b.net.unpacks)
	}
	b.fresh()
	b.after(5*time.Minute, "Billing")
	if b.scm.writes != 1 || b.net.unpacks != 1 {
		t.Errorf("%d writes, %d times unpacked", b.scm.writes, b.net.unpacks)
	}
	b.restart("Billing")
	b.want(b.after(proofTime+time.Second, "Billing"), tracing.Active, "")
	st, _, _ := load(b.dir, "h", "WEB01")
	if r := st.Services.at("Billing"); !r.Proven || r.Change.Kind != KindFramework {
		t.Errorf("%+v", r)
	}
	b.cfg.ServiceTracing.Services = nil
	b.want(b.after(time.Minute, "Billing"), tracing.Waiting, "geri-alındı")
	if !b.scm.svcs["Billing"].Env.equal(before) {
		t.Errorf("not what it was: %q", b.env("Billing"))
	}
	if strings.Contains(b.log.String(), "do-not-log") {
		t.Error("a value of the service is in the log")
	}
}

// disable and uninstall, also when the state file is gone or somebody else
// has changed the value.
func TestFrameworkTakeBack(t *testing.T) {
	for _, before := range []Value{{}, encode([]string{"REGION=tr"})} {
		b := netBench(t, before, "Billing")
		b.after(time.Minute, "Billing")
		if err := os.Remove(filepath.Join(b.dir, stateFile)); err != nil {
			t.Fatal(err)
		}
		b.scm.svcs["Billing"].Env = encode(append(b.env("Billing"), "NEW=1"))
		if done, left, err := b.engine.TakeBackAll(context.Background()); len(done) != 1 || left != nil || err != nil {
			t.Errorf("%q %+v %v", done, left, err)
		}
		if got := b.env("Billing"); !slices.Equal(got, append(list(t, before), "NEW=1")) {
			t.Errorf("%q", got)
		}
	}
	b := netBench(t, Value{}, "Billing")
	b.after(time.Minute, "Billing")
	if _, _, err := b.engine.TakeBackAll(context.Background()); err != nil || b.scm.svcs["Billing"].Env.Exists {
		t.Errorf("%v %+v", err, b.scm.svcs["Billing"].Env)
	}
}

func TestFrameworkRemovedByHand(t *testing.T) {
	for _, name := range []string{"COR_ENABLE_PROFILING", "COR_PROFILER", varPath32, varPath64, varHome} {
		b := netBench(t, encode([]string{"A=1"}), "Billing")
		b.after(time.Minute, "Billing")
		b.scm.svcs["Billing"].Env = encode(slices.DeleteFunc(b.env("Billing"), func(e string) bool { return strings.HasPrefix(e, name+"=") }))
		b.want(b.after(time.Minute, "Billing"), tracing.TakenBack, "elle-silindi")
		if got := b.env("Billing"); !slices.Equal(got, []string{"A=1"}) {
			t.Errorf("%s: %q", name, got)
		}
	}
}

func TestFrameworkFirstStart(t *testing.T) {
	// It crashes.
	b := netBench(t, Value{}, "Billing")
	b.after(time.Minute, "Billing")
	b.restart("Billing")
	b.scm.now = b.scm.now.Add(3 * time.Second)
	b.scm.stop("Billing", evDied)
	b.want(b.after(time.Second, "Billing"), tracing.TakenBack, "çöktü")
	if b.scm.svcs["Billing"].Env.Exists || b.scm.svcs["Billing"].PID != 0 {
		t.Error("still there, or started by the agent")
	}
	// No .NET process stays.
	b = netBench(t, Value{}, "Billing")
	b.after(time.Minute, "Billing")
	b.restart("Billing")
	b.scm.svcs["Billing"].Net = nil
	b.want(b.after(2*time.Minute, "Billing"), tracing.Waiting, "net-bekleniyor")
	b.want(b.after(2*time.Minute, "Billing"), tracing.TakenBack, "net-açılmadı")
	// The profiler does not load.
	b = netBench(t, Value{}, "Billing")
	b.after(time.Minute, "Billing")
	b.scm.noAgent = true
	b.restart("Billing")
	b.want(b.after(2*time.Minute, "Billing"), tracing.Failed, "yüklenmedi")
	// The variables do not arrive.
	b.scm.svcs["Billing"].Net[0].Env = nil
	b.want(b.after(time.Second, "Billing"), tracing.Failed, "ulaşmadı")
}

// Whatever speaks against a service, its registry value stays as it is.
func TestFrameworkBlocked(t *testing.T) {
	proc := func(b *bench) *NetProcess { return &b.scm.svcs["Billing"].Net[0] }
	core := func(v string) func(b *bench) {
		return func(b *bench) {
			p := proc(b)
			p.Runtime, p.Version = NetCore, v
		}
	}
	env := func(e string) func(b *bench) {
		return func(b *bench) { b.netService("Billing", encode([]string{e}), framework48()) }
	}
	machine := func(n, v string) func(b *bench) {
		return func(b *bench) { b.scm.facts.Machine = []Var{{n, v}} }
	}
	for name, c := range map[string]struct {
		code, says string
		f          func(b *bench)
	}{
		".NET 6":            {"net-sürümü", ".NET 6.0.36", core("6.0.36")},
		".NET 8":            {"net-sürümü", ".NET 8.0.11", core("8.0.11")},
		".NET 9":            {"net-sürümü", ".NET 9.0.0", core("9.0.0")},
		".NET 10":           {"net-türü", ".NET 10.0.1", core("10.0.1")},
		".NET unknown":      {"net-sürümü", "okunamadı", core("")},
		"self-contained":    {"net-türü", "self-contained", func(b *bench) { proc(b).Runtime = NetBundled }},
		"CLR 2":             {"net-sürümü", "4.6.2", func(b *bench) { proc(b).Runtime = NetCLR2 }},
		"CLR 2 beside":      {"net-sürümü", "4.6.2", func(b *bench) { x := &b.scm.svcs["Billing"].Net; *x = append(*x, NetProcess{Runtime: NetCLR2}) }},
		"old Framework":     {"net-sürümü", "4.6.2", func(b *bench) { b.scm.facts.NetRelease = 394254 }},
		"only PowerShell":   {codeNoRuntime, "", func(b *bench) { proc(b).Exe = `C:\Windows\System32\WindowsPowerShell\v1.0\PowerShell.exe` }},
		"only WinSW":        {codeNoRuntime, "", func(b *bench) { proc(b).Assembly = "WinSW" }},
		"Java too":          {"iki-dil", "Java", func(b *bench) { b.scm.svcs["Billing"].Java = b.scm.svcs["Orders"].Java }},
		"OneAgent":          {codeForeign, "OneAgent", func(b *bench) { proc(b).Modules = append(proc(b).Modules, `C:\x\oneagentloader.dll`) }},
		"another profiler":  {codeForeign, "COR_PROFILER", env("COR_PROFILER={00000000-0000-0000-0000-000000000001}")},
		"its own of ours":   {codeForeign, "OpenTelemetry", env("cor_profiler=" + tracing.ProfilerCLSID)},
		"of the server":     {codeForeign, "COR_PROFILER", machine("Cor_Profiler", "{1}")},
		"in the process":    {codeForeign, "COR_PROFILER", func(b *bench) { proc(b).Env = []string{"COR_PROFILER={1}"} }},
		"module elsewhere":  {codeForeign, "OpenTelemetry", func(b *bench) { proc(b).Modules = append(proc(b).Modules, `C:\otel\win-x64\`+tracing.NativeDLL) }},
		"profiling off":     {"değişken-dolu", "COR_ENABLE_PROFILING", env("COR_ENABLE_PROFILING=0")},
		"CORECLR":           {"değişken-dolu", "CORECLR_PROFILER", env("CORECLR_PROFILER={1}")},
		"startup hook":      {"değişken-dolu", "DOTNET_STARTUP_HOOKS", machine("DOTNET_STARTUP_HOOKS", `C:\x.dll`)},
		"home":              {"değişken-dolu", varHome, env(varHome + `=C:\otel`)},
		"precompiled":       {"derlenmiş-kod", "", env(tracing.VarPrecompiled + "=true")},
		"precompiled there": {"derlenmiş-kod", "", machine(tracing.VarPrecompiled, "1")},
		"excluded":          {"hariç-tutulmuş", "Billing.exe", env(varExclude + "=x.exe, billing.EXE")},
		"files":             {"uygulama-okunamadı", "Billing.exe", func(b *bench) { b.scm.fails[testExe] = errors.New("access denied") }},
		"own OpenTelemetry": {"kendi-izlemesi", "Billing.exe", func(b *bench) {
			b.scm.files[testExe] = tracing.AppFiles{Libs: []netasm.Name{{Name: "OpenTelemetry", Version: netasm.Version{1}, Token: "7bd6737fe5b67e3c"}}}
		}},
		"server-wide OpenTelemetry": {"ortak-kitaplık", "GAC", func(b *bench) { b.net.gac = `C:\gac\OpenTelemetry.dll` }},
		"redirect": {"sürüm-yönlendirme", "DiagnosticSource", func(b *bench) {
			b.scm.files[testExe] = tracing.AppFiles{Redirects: []tracing.Redirect{{Name: "System.Diagnostics.DiagnosticSource", To: netasm.Version{65535}, New: netasm.Version{8}}}}
		}},
		"stopped":        {"çalışmıyor", ".NET", func(b *bench) { b.scm.stop("Billing", 0) }},
		"shared process": {"ortak-süreç", "", func(b *bench) { b.scm.svcs["Billing"].Single = false }},
		"no rights":      {"yetki", "", func(b *bench) { b.scm.facts.Admin = false }},
	} {
		t.Run(name, func(t *testing.T) {
			b := netBench(t, Value{}, "Billing")
			c.f(b)
			before := b.scm.svcs["Billing"].Env
			s := b.after(time.Minute, "Billing")
			b.want(s, tracing.Blocked, c.code)
			if !b.scm.svcs["Billing"].Env.equal(before) || b.scm.writes != 0 || b.net.unpacks != 0 || !strings.Contains(s.Reason.Text, c.says) {
				t.Errorf("touched, or %q", s.Reason.Text)
			}
			rep, err := b.engine.Look(context.Background())
			if l, _ := rep.Service("Billing"); err != nil || l.Reason != s.Reason {
				t.Errorf("the list says %+v %v", l, err)
			}
		})
	}
}

// Java goes on as before next to .NET that is not in question.
func TestJavaBesideNet(t *testing.T) {
	for name, p := range map[string]NetProcess{
		"WinSW":      {Exe: `D:\x\Orders.exe`, Assembly: "WinSW", Runtime: NetFramework},
		"PowerShell": {Exe: `C:\y\powershell.exe`, Runtime: NetFramework},
		".NET 8":     {Exe: `D:\x\Helper.exe`, Runtime: NetCore, Version: "8.0.1"},
		"bundled":    {Exe: `D:\x\Orders.exe`, Runtime: NetBundled},
	} {
		b := newBench(t, "Orders")
		b.scm.svcs["Orders"].Net = []NetProcess{p}
		if s := b.after(time.Minute, "Orders"); !s.Written || s.Runtime != "Java 17.0.9" || b.net.unpacks != 0 {
			t.Errorf("%s: %+v", name, s)
		}
	}
}

// What the operator has set stands; what changes for the application is said.
func TestFrameworkTheirsAndNotes(t *testing.T) {
	b := netBench(t, encode([]string{varExclude + "=tool.exe", tracing.VarSQLText + "=false", "OTEL_SERVICE_NAME=mine"}), "Billing")
	b.scm.files[testExe] = tracing.AppFiles{SQLClient: netasm.Version{3},
		Libs: []netasm.Name{{Name: "System.Diagnostics.DiagnosticSource", Version: netasm.Version{6}}}}
	s := b.after(time.Minute, "Billing")
	es := b.env("Billing")
	for _, n := range []string{varExclude, tracing.VarSQLText, varService} {
		if c := slices.IndexFunc(es[3:], func(e string) bool { return strings.HasPrefix(e, n+"=") }); c >= 0 {
			t.Errorf("%s was written over: %q", n, es)
		}
	}
	if s.Service != "mine" || len(s.Notes) != 2 || !strings.HasPrefix(s.Notes[0], "Billing.exe izlenirken") {
		t.Errorf("%+v", s)
	}
}

func TestFrameworkPackage(t *testing.T) {
	b := netBench(t, Value{}, "Billing", "Orders")
	b.net.err = errors.New("disk full")
	b.want(b.after(time.Minute, "Billing"), tracing.Failed, codeFile)
	if b.scm.svcs["Billing"].Env.Exists || !b.scm.svcs["Orders"].Env.Exists {
		t.Error("written without the package, or Java held up by it")
	}
	b.net.err = nil
	if s := b.after(time.Minute, "Billing"); !s.Written {
		t.Fatalf("%+v", s)
	}
	b.net.there = false // deleted: it is put back
	if s := b.after(time.Minute, "Billing"); !s.Written || !b.net.there {
		t.Errorf("%+v", s)
	}
	b.net.there, b.net.err = false, errors.New("disk full")
	b.want(b.after(time.Minute, "Billing"), tracing.Failed, codeFile)
	if b.scm.svcs["Billing"].Env.Exists {
		t.Error("still points to the package")
	}

	b = netBench(t, Value{}, "Billing")
	b.net.home = ""
	b.want(b.after(time.Minute, "Billing"), tracing.Failed, codeFile)

	// Another version of the agent: written anew, taken back to the same.
	b = netBench(t, encode([]string{"A=1"}), "Billing")
	b.net.home = testNetRoot + `\1.20.0`
	b.after(time.Minute, "Billing")
	b.net.home = testHome
	b.after(time.Minute, "Billing")
	if v, _ := find(b.env("Billing"), varHome); v != testHome || b.scm.writes != 2 || len(b.env("Billing")) != 13 {
		t.Errorf("%q", b.env("Billing"))
	}
	b.cfg.ServiceTracing.Services = nil
	if b.after(time.Minute, "Billing"); !slices.Equal(b.env("Billing"), []string{"A=1"}) {
		t.Errorf("%q", b.env("Billing"))
	}
}

// Another profiler comes to a traced service: ours goes.
func TestFrameworkForeignLater(t *testing.T) {
	b := netBench(t, Value{}, "Billing")
	b.after(time.Minute, "Billing")
	b.scm.facts.Machine = []Var{{tracing.VarProfiler, "{1}"}}
	b.want(b.after(time.Minute, "Billing"), tracing.Blocked, codeForeign)
	if b.scm.svcs["Billing"].Env.Exists {
		t.Error("ours is still there")
	}
}

// set gives variables of the service other values, as an operator or another
// tool does: in place, or at the end.
func (b *bench) set(name string, vars ...Var) {
	b.t.Helper()
	es := b.env(name)
	for _, v := range vars {
		i := slices.IndexFunc(es, func(e string) bool { n, _ := split(e); return strings.EqualFold(n, v.Name) })
		if i < 0 {
			es = append(es, "")
			i = len(es) - 1
		}
		es[i] = v.Name + "=" + v.Value
	}
	b.scm.svcs[name].Env = encode(es)
}

// Another tool takes the place of our profiler. COR_ENABLE_PROFILING=1 is the
// same for both, and so is COR_PROFILER when it is OpenTelemetry as well:
// without them it would not load any more.
func TestFrameworkReplaced(t *testing.T) {
	const other, id = `C:\tool\`, "{00000000-0000-0000-0000-000000000001}"
	for name, c := range map[string]struct {
		theirs []Var
		want   []string
	}{
		"another tool": {[]Var{{tracing.VarProfiler, id}, {varPath32, other + "32.dll"}, {varPath64, other + "64.dll"}},
			[]string{"A=1", "COR_ENABLE_PROFILING=1", "COR_PROFILER=" + id, varPath32 + "=" + other + "32.dll", varPath64 + "=" + other + "64.dll"}},
		"only its CLSID": {[]Var{{tracing.VarProfiler, id}, {varPath, other + "x.dll"}},
			[]string{"A=1", "COR_ENABLE_PROFILING=1", "COR_PROFILER=" + id, varPath + "=" + other + "x.dll"}},
		"another OpenTelemetry": {[]Var{{varPath32, other + "32.dll"}, {varPath64, other + "64.dll"}, {varHome, other}},
			[]string{"A=1", "COR_ENABLE_PROFILING=1", "COR_PROFILER=" + tracing.ProfilerCLSID, varPath32 + "=" + other + "32.dll", varPath64 + "=" + other + "64.dll", varHome + "=" + other}},
		"another one, 64 bit": {[]Var{{varPath64, other + "64.dll"}},
			[]string{"A=1", "COR_ENABLE_PROFILING=1", "COR_PROFILER=" + tracing.ProfilerCLSID, varPath64 + "=" + other + "64.dll"}},
	} {
		t.Run(name, func(t *testing.T) {
			start := func() *bench {
				b := netBench(t, encode([]string{"A=1"}), "Billing")
				b.after(time.Minute, "Billing")
				b.set("Billing", c.theirs...)
				return b
			}
			check := func(b *bench) {
				t.Helper()
				if got := b.env("Billing"); !slices.Equal(got, c.want) {
					t.Errorf("%q\nwant %q", got, c.want)
				}
			}
			b := start()
			b.want(b.after(time.Minute, "Billing"), tracing.Blocked, codeForeign)
			check(b)
			b.restart("Billing")
			b.want(b.after(time.Hour, "Billing"), tracing.Blocked, codeForeign)
			check(b)

			// The service already ran with ours: the reason is still said.
			b = netBench(t, encode([]string{"A=1"}), "Billing")
			b.after(time.Minute, "Billing")
			b.restart("Billing")
			b.after(time.Hour, "Billing")
			b.set("Billing", c.theirs...)
			for range 2 {
				b.want(b.after(time.Minute, "Billing"), tracing.Waiting, codeForeign)
			}
			check(b)

			b = start()
			if done, left, err := b.engine.TakeBackAll(context.Background()); len(done) != 1 || left != nil || err != nil {
				t.Errorf("%q %+v %v", done, left, err)
			}
			check(b)
		})
	}
}

// Files that came after the agent has written, before the service has started
// with it: nobody would see the application answer with errors.
func TestFrameworkFilesChange(t *testing.T) {
	own := tracing.AppFiles{Libs: []netasm.Name{{Name: "OpenTelemetry", Version: netasm.Version{1}, Token: "7bd6737fe5b67e3c"}}}
	before := encode([]string{"A=1"})
	b := netBench(t, before, "Billing")
	b.after(time.Minute, "Billing")
	b.scm.fails[testExe] = errors.New("in use") // no reason by itself
	b.want(b.after(time.Minute, "Billing"), tracing.Waiting, "yeniden-başlamadı")
	delete(b.scm.fails, testExe)
	b.scm.files[testExe] = own
	for range 2 {
		b.want(b.after(time.Minute, "Billing"), tracing.Blocked, "kendi-izlemesi")
		if !b.scm.svcs["Billing"].Env.equal(before) || b.scm.writes != 2 {
			t.Fatalf("%d writes, %q", b.scm.writes, b.env("Billing"))
		}
	}
	delete(b.scm.files, testExe) // put right
	if s := b.after(time.Minute, "Billing"); !s.Written {
		t.Errorf("%+v", s)
	}

	// It runs with ours already: it stays, and the list says it.
	b = netBench(t, before, "Billing")
	b.after(time.Minute, "Billing")
	b.restart("Billing")
	b.after(proofTime+time.Second, "Billing")
	b.scm.files[testExe] = own
	s := b.after(time.Minute, "Billing")
	b.want(s, tracing.Active, "")
	if b.scm.writes != 1 || len(s.Notes) != 1 || !strings.Contains(s.Notes[0], "OpenTelemetry") {
		t.Errorf("%d writes, %+v", b.scm.writes, s)
	}
}

// A new package is not written over the old one without a look at the files.
func TestFrameworkNewPackageLooksAgain(t *testing.T) {
	before := encode([]string{"A=1"})
	start := func() *bench {
		b := netBench(t, before, "Billing")
		b.net.home = testNetRoot + `\1.20.0`
		b.after(time.Minute, "Billing")
		b.restart("Billing")
		b.after(proofTime+time.Second, "Billing")
		b.net.home = testHome
		return b
	}
	home := func(b *bench) string { v, _ := find(b.env("Billing"), varHome); return v }

	b := start()
	b.scm.files[testExe] = tracing.AppFiles{Redirects: []tracing.Redirect{{Name: "System.Diagnostics.DiagnosticSource", To: netasm.Version{65535}, New: netasm.Version{8}}}}
	b.want(b.after(time.Minute, "Billing"), tracing.Waiting, "sürüm-yönlendirme")
	if !b.scm.svcs["Billing"].Env.equal(before) || b.scm.writes != 2 {
		t.Errorf("%d writes, %q", b.scm.writes, b.env("Billing"))
	}
	b.restart("Billing")
	b.want(b.after(time.Minute, "Billing"), tracing.Blocked, "sürüm-yönlendirme")

	// What cannot be looked at keeps the version it has.
	b = start()
	b.scm.fails[testExe] = errors.New("in use")
	s := b.after(time.Minute, "Billing")
	b.want(s, tracing.Active, "")
	if home(b) != testNetRoot+`\1.20.0` || len(s.Notes) != 1 {
		t.Errorf("%q %+v", home(b), s)
	}
	delete(b.scm.fails, testExe)
	b.scm.stop("Billing", 0)
	b.want(b.after(time.Minute, "Billing"), tracing.Waiting, "çalışmıyor")
	if home(b) != testNetRoot+`\1.20.0` {
		t.Errorf("%q", home(b))
	}
	b.scm.start("Billing")
	if b.after(time.Minute, "Billing"); home(b) != testHome {
		t.Errorf("%q", home(b))
	}
}

// The two settings the operator's guide tells to change, and others that
// tracing does without: the service is traced as before.
func TestFrameworkTheirsLater(t *testing.T) {
	for _, v := range []Var{
		{tracing.VarSQLText, "false"},
		{varExclude, excluded + ",tool.exe"},
		{varService, "mine"},
		{varEndpoint, "http://127.0.0.1:9999"},
	} {
		t.Run(v.Name, func(t *testing.T) {
			writes := 1
			if v.Name == varEndpoint { // an address of theirs: our protocol goes
				writes = 2
			}
			before := encode([]string{"A=1"})
			check := func(b *bench) {
				t.Helper()
				b.restart("Billing")
				b.want(b.after(2*time.Minute, "Billing"), tracing.Active, "")
				b.want(b.after(proofTime, "Billing"), tracing.Active, "")
				if s, _ := b.engine.Summary(); !s.Healthy {
					t.Errorf("%+v", s)
				}
				st, _, _ := load(b.dir, "h", "WEB01")
				if got, _ := find(b.env("Billing"), v.Name); !st.Services.at("Billing").Proven || got != v.Value || b.scm.writes != writes {
					t.Errorf("proven %v, %q, %d writes", st.Services.at("Billing").Proven, got, b.scm.writes)
				}
				// It has proved itself: one crash is its own.
				b.scm.stop("Billing", evDied)
				b.scm.start("Billing")
				b.want(b.after(2*time.Minute, "Billing"), tracing.Active, "")
				b.cfg.ServiceTracing.Services = nil
				if b.after(time.Minute, "Billing"); !slices.Equal(b.env("Billing"), []string{"A=1", v.Name + "=" + v.Value}) {
					t.Errorf("%q", b.env("Billing"))
				}
			}
			b := netBench(t, before, "Billing") // before the first restart
			b.after(time.Minute, "Billing")
			b.set("Billing", v)
			b.after(time.Minute, "Billing")
			check(b)

			b = netBench(t, before, "Billing") // after it
			b.after(time.Minute, "Billing")
			b.restart("Billing")
			b.after(proofTime+time.Second, "Billing")
			b.set("Billing", v)
			b.after(time.Minute, "Billing")
			check(b)
		})
	}
}

func TestLookShowsNet(t *testing.T) {
	b := netBench(t, Value{})
	b.netService("New", Value{}, NetProcess{Exe: `C:\n.exe`, Runtime: NetCore, Version: "8.0.11"})
	b.netService("Script", Value{}, NetProcess{Exe: `C:\powershell.exe`, Runtime: NetFramework})
	rep, err := b.engine.Look(context.Background())
	if err != nil || len(rep.Services) != 3 || b.scm.writes != 0 || b.net.unpacks != 0 {
		t.Fatalf("%+v %v", rep.Services, err)
	}
	if s, _ := rep.Service("Billing"); s.State != tracing.NotTraced || !s.Reason.None() || s.Runtime != ".NET Framework 4.8" {
		t.Errorf("%+v", s)
	}
	if s, _ := rep.Service("New"); s.State != tracing.Blocked || s.Runtime != ".NET 8.0.11" {
		t.Errorf("%+v", s)
	}
}

func TestNetRuntime(t *testing.T) {
	for _, c := range []struct {
		modules []string
		want    Runtime
		version string
	}{
		{[]string{`C:\a.exe`, `C:\Windows\Microsoft.NET\Framework\v4.0.30319\CLR.dll`}, NetFramework, ""},
		{[]string{`C:\Windows\Microsoft.NET\Framework\v2.0.50727\mscorwks.dll`}, NetCLR2, ""},
		{[]string{testCore + `8.0.11\coreclr.dll`}, NetCore, "8.0.11"},
		{[]string{testCore + `10.0.0-rc.1\coreclr.dll`}, NetCore, "10.0.0-rc.1"},
		{[]string{`D:\app\coreclr.dll`}, NetBundled, ""},
		{[]string{`D:\app\myclr.dll`}, "", ""},
	} {
		if r, _, v := netRuntime(c.modules); r != c.want || v != c.version {
			t.Errorf("%q: %q %q", c.modules, r, v)
		}
	}
	for r, want := range map[uint32]string{528040: "4.8", 528449: "4.8", 533320: "4.8.1", 460805: "4.7", 461814: "4.7.2", 394802: "4.6.2", 0: ""} {
		if got := frameworkVersion(r); got != want {
			t.Errorf("%d: %q", r, got)
		}
	}
}
