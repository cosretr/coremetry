package svctrace

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/hostagent/internal/tracing"
)

// KindFramework — .NET Framework 4.6.2 and later. The newer .NET (Core) needs
// other variables and is not traced yet.
const KindFramework Kind = "dotnet-framework"

// framework are the rules for OpenTelemetry .NET Automatic Instrumentation in
// a .NET Framework process: a profiler, chosen by variables of its own. The
// same package, variables and checks as for an IIS application pool (package
// tracing). It also knows what it cannot trace: the newer .NET and CLR 2.
type framework struct{}

const (
	varHome    = "OTEL_DOTNET_AUTO_HOME"
	varEnable  = "COR_ENABLE_PROFILING"
	varPath    = "COR_PROFILER_PATH" // counts where the next two are missing
	varPath32  = "COR_PROFILER_PATH_32"
	varPath64  = "COR_PROFILER_PATH_64"
	varExclude = "OTEL_DOTNET_AUTO_EXCLUDE_PROCESSES"
	// excluded — helpers that a service starts and that inherit its variables:
	// their spans would come under its name.
	excluded = "powershell.exe,pwsh.exe"
)

func (framework) kind() Kind    { return KindFramework }
func (framework) title() string { return ".NET" }

func (framework) reads(name string) bool {
	return strings.HasPrefix(name, "COR_") || strings.HasPrefix(name, "CORECLR_") || name == "DOTNET_STARTUP_HOOKS"
}

func (framework) mark(w world) string { return varPath64 + "=" + w.packs[KindFramework].root + `\` }

func (framework) words() words {
	return words{
		down:    Reason{Code: "net-açılmadı", Text: "izleme açıldıktan sonra servis başladı ama .NET süreci ayakta kalmadı"},
		awaited: Reason{Code: "net-bekleniyor", Text: "servis yeniden başladı; .NET süreci bekleniyor"},
		lost:    Reason{Code: "ulaşmadı", Text: "servis yeniden başladı ama ayar .NET sürecine ulaşmadı: servisi başlatan program değişkenleri değiştiriyor olabilir"},
	}
}

// profilerVars — without every one of them nothing is traced.
func profilerVars(home string) []Var {
	var out []Var
	for _, v := range tracing.ProfilerVars(home) {
		out = append(out, Var{v.Name, v.Value})
	}
	return out
}

// refinements — a service is traced without them too, and the value of
// somebody else stands.
var refinements = []Var{{varExclude, excluded}, {tracing.VarSQLText, tracing.SQLTextOn}}

func (framework) change(w world, before Value, vars []Var) (Change, error) {
	c := Change{Kind: KindFramework, Before: before}
	es, err := before.entries()
	if err != nil {
		return c, err
	}
	c.Vars = profilerVars(w.packs[KindFramework].file)
	for _, v := range c.Vars {
		if _, there := find(es, v.Name); there {
			return c, fmt.Errorf("serviste %s zaten tanımlı", v.Name)
		}
	}
	for _, v := range refinements {
		if _, there := find(es, v.Name); !there && w.machine(v.Name) == "" {
			c.Vars = append(c.Vars, v)
		}
	}
	c.Vars = append(c.Vars, vars...)
	es = slices.Clone(es)
	for _, v := range c.Vars {
		es = append(es, v.Name+"="+v.Value)
	}
	c.After = encode(es)
	return c, nil
}

// removable — when another profiler has moved in, what turns profiling on is
// its too, and so is the CLSID when it is a second OpenTelemetry.
func (framework) removable(entries []string, c Change) []Var {
	id, elsewhere := movedIn(entries, c.value(varHome), varPath, varPath32, varPath64)
	return slices.DeleteFunc(slices.Clone(c.Vars), func(v Var) bool {
		return v.Name == varEnable && (id || elsewhere) || v.Name == tracing.VarProfiler && elsewhere
	})
}

// movedIn — is there a COR_PROFILER that is not ours, and is there a path to a
// profiler outside root? A variable that is missing says neither.
func movedIn(entries []string, root string, paths ...string) (id, elsewhere bool) {
	for _, e := range entries {
		n, v := split(e)
		switch {
		case v == "":
		case strings.EqualFold(n, tracing.VarProfiler):
			id = id || !strings.EqualFold(v, tracing.ProfilerCLSID)
		case slices.ContainsFunc(paths, func(p string) bool { return strings.EqualFold(n, p) }):
			elsewhere = elsewhere || !tracing.Under(v, root)
		}
	}
	return id, elsewhere
}

func (framework) replaced(w world, entries []string) bool {
	return otherProfiler(entries, w.packs[KindFramework].root) != ""
}

// otherProfiler names the profiler in the variables when it is not ours.
func otherProfiler(entries []string, root string) string {
	id, _ := find(entries, tracing.VarProfiler)
	_, elsewhere := movedIn(entries, root, varPath32, varPath64)
	switch {
	case id == "":
		return ""
	case !strings.EqualFold(id, tracing.ProfilerCLSID):
		return "COR_PROFILER değişkeninde tanımlı"
	case elsewhere || !oursIn(entries, root):
		return "ayrı kurulmuş bir OpenTelemetry"
	}
	return ""
}

// All of ours are variables of our own: remove finds them by removable.
func (framework) strip(entry string, _ Change) (string, bool) { return entry, true }
func (framework) mask(entry string, _ Change) string          { return entry }

func (framework) holds(entries []string, c Change) bool {
	home := c.value(varHome)
	return home != "" && !slices.ContainsFunc(profilerVars(home), func(v Var) bool {
		got, _ := find(entries, v.Name)
		return got != v.Value
	})
}

func (framework) adopt(w world, entries []string) *Change {
	root := w.packs[KindFramework].root
	if !oursIn(entries, root) {
		return nil
	}
	home, _ := find(entries, varHome)
	c := &Change{Kind: KindFramework}
	for _, v := range append(profilerVars(home), refinements...) {
		if got, _ := find(entries, v.Name); got == v.Value && v.Value != "" {
			c.Vars = append(c.Vars, v)
		}
	}
	c.Vars = append(c.Vars, marked(entries)...)
	return c
}

// oursIn — do the variables name a profiler of ours, of whatever version?
func oursIn(entries []string, root string) bool {
	id, _ := find(entries, tracing.VarProfiler)
	p32, _ := find(entries, varPath32)
	p64, _ := find(entries, varPath64)
	return strings.EqualFold(id, tracing.ProfilerCLSID) && (tracing.Under(p64, root) || tracing.Under(p32, root))
}

// Runtime is the .NET that runs in a process.
type Runtime string

const (
	NetFramework Runtime = "framework" // clr.dll
	NetCLR2      Runtime = "clr2"      // mscorwks.dll: .NET Framework 2.0 to 3.5
	NetCore      Runtime = "core"      // coreclr.dll of the server
	NetBundled   Runtime = "bundled"   // coreclr.dll that the application brings along
)

// NetProcess is a running .NET process of a service: its own, or one it has
// started.
type NetProcess struct {
	PID      uint32
	Started  time.Time
	Exe      string
	Assembly string   // name inside Exe, "" = not known
	Env      []string // its variables, NAME=value
	Modules  []string // full paths
	Runtime  Runtime
	Version  string // "4.8", "8.0.11"; "" = not known
}

func fileName(path string) string { return path[strings.LastIndexAny(path, `\/`)+1:] }

// helper — a process that is not the application: WinSW, which makes a service
// of any program and is a .NET program itself, and PowerShell, see excluded.
func (p NetProcess) helper() bool {
	return strings.HasPrefix(strings.ToLower(p.Assembly), "winsw") || listed(excluded, p.Exe)
}

// listed — is the program in a list like varExclude?
func listed(list, exe string) bool {
	return slices.ContainsFunc(strings.Split(list, ","), func(n string) bool { return strings.EqualFold(strings.TrimSpace(n), fileName(exe)) })
}

// netApps — the .NET processes that are the application, of every runtime.
func netApps(s Service) []NetProcess {
	return slices.DeleteFunc(slices.Clone(s.Net), NetProcess.helper)
}

// traceable — those of them that can be traced.
func traceable(s Service) []NetProcess {
	return slices.DeleteFunc(netApps(s), func(p NetProcess) bool { return p.Runtime != NetFramework })
}

func (framework) knows(s Service) bool { return len(netApps(s)) > 0 }

func (framework) processes(s Service, c *Change) []running {
	var out []running
	for _, p := range traceable(s) {
		x := running{started: p.Started}
		if c != nil {
			// Only what traces: the rest is the operator's to change (SQL text,
			// excluded programs, OTEL_…), and the service is traced all the same.
			x.ours = framework{}.holds(p.Env, *c)
			x.loaded = slices.ContainsFunc(p.Modules, func(m string) bool {
				return strings.EqualFold(fileName(m), tracing.NativeDLL) && tracing.Under(m, c.value(varHome))
			})
		}
		out = append(out, x)
	}
	return out
}

func (p NetProcess) String() string {
	v := cmp.Or(p.Version, "sürümü okunamadı")
	switch p.Runtime {
	case NetFramework:
		return ".NET Framework " + v
	case NetCLR2:
		return ".NET Framework 2.0-3.5"
	}
	return ".NET " + v
}

func (framework) version(s Service) string {
	var vs []string
	for _, p := range netApps(s) {
		if v := p.String(); !slices.Contains(vs, v) {
			vs = append(vs, v)
		}
	}
	return strings.Join(vs, ", ")
}

func (framework) runs(w world, s Service) bool {
	return slices.ContainsFunc(s.Net, func(p NetProcess) bool { return oursIn(p.Env, w.packs[KindFramework].root) })
}

func (framework) foreign(w world, s Service) string {
	root := w.packs[KindFramework].root
	if t := otherProfiler([]string{tracing.VarProfiler + "=" + w.machine(tracing.VarProfiler)}, root); t != "" {
		return t
	}
	if es, err := s.Env.entries(); err == nil {
		if t := otherProfiler(es, root); t != "" {
			return t
		}
	}
	for _, p := range netApps(s) {
		if t := cmp.Or(tracing.ForeignProfiler(p.Modules, root), otherProfiler(p.Env, root)); t != "" {
			return t
		}
	}
	return ""
}

// minCore — the oldest .NET the package runs with.
const minCore = 10

func (p NetProcess) untraceable() Reason {
	switch {
	case p.Runtime == NetCLR2:
		return Reason{Code: "net-sürümü", Text: p.String() + ": en az .NET Framework 4.6.2 gerekir"}
	case p.Runtime == NetBundled:
		return Reason{Code: "net-türü", Text: p.String() + ", uygulamanın kendi içinde (self-contained): izleme bileşeni bunu desteklemiyor"}
	case p.Runtime == NetCore && major(p.Version) == 0:
		return Reason{Code: "net-sürümü", Text: ".NET sürümü okunamadı"}
	case p.Runtime == NetCore && major(p.Version) < minCore:
		return Reason{Code: "net-sürümü", Text: fmt.Sprintf("%s: izleme bileşeni .NET %d'dan eskisini desteklemiyor", p, minCore)}
	case p.Runtime == NetCore:
		return Reason{Code: "net-türü", Text: p.String() + ": ajan IIS dışında şimdilik yalnız .NET Framework servislerini izliyor"}
	}
	return Reason{}
}

func (framework) refuses(w world, s Service, entries []string) Reason {
	apps := traceable(s)
	for _, p := range netApps(s) {
		// The variables reach CLR 2 as well, and nobody has tried that.
		if len(apps) == 0 || p.Runtime == NetCLR2 {
			return p.untraceable()
		}
	}
	if len(apps) == 0 {
		return Reason{Code: codeNoRuntime, Text: "servisin .NET süreci yok"}
	}
	if w.facts.NetRelease < tracing.MinNetRelease {
		return Reason{Code: "net-sürümü", Text: "sunucuda .NET Framework 4.6.2 ya da üstü yok"}
	}
	for _, e := range entries {
		if n, _ := split(e); takenName(n) {
			return Reason{Code: "değişken-dolu", Text: "serviste " + n + " zaten tanımlı"}
		}
	}
	for _, v := range w.facts.Machine {
		if v.Value != "" && takenName(v.Name) {
			return Reason{Code: "değişken-dolu", Text: "sunucu genelinde " + v.Name + " tanımlı"}
		}
	}
	if v, there := find(entries, tracing.VarPrecompiled); on(v) || !there && on(w.machine(tracing.VarPrecompiled)) {
		return Reason{Code: "derlenmiş-kod", Text: tracing.VarPrecompiled + " açık; izleme onunla birlikte açılırsa uygulama hata verirdi"}
	}
	why, unseen := framework{}.clashes(w, s)
	if why.None() {
		return unseen
	}
	return why
}

func (framework) clashes(w world, s Service) (why, unseen Reason) {
	apps := traceable(s)
	if len(apps) == 0 {
		return why, Reason{Code: "çalışmıyor", Text: "programın dosyalarına servis çalışırken bakılır"}
	}
	for _, p := range apps {
		files, ours, err := w.files(p.Exe)
		if err != nil {
			unseen = Reason{Code: "uygulama-okunamadı", Text: fmt.Sprintf("%s programının dosyaları okunamıyor: %v", fileName(p.Exe), err)}
			continue
		}
		if v, _ := files.Verdict(ours); !v.None() {
			return Reason{Code: v.Code, Text: fileName(p.Exe) + ": " + v.Text}, unseen
		}
	}
	return why, unseen
}

// takenName — a profiler or a hook is set up by somebody else, or was.
func takenName(name string) bool {
	up := strings.ToUpper(name)
	return framework{}.reads(up) || up == varHome
}

func on(v string) bool { return v != "" && v != "0" && !strings.EqualFold(v, "false") }

func (framework) fits(w world, s Service, c Change) Reason {
	es, err := c.After.entries()
	if err != nil {
		return Reason{Code: "biçim", Text: err.Error()}
	}
	list, there := find(es, varExclude)
	if !there {
		list = w.machine(varExclude)
	}
	for _, p := range traceable(s) {
		if listed(list, p.Exe) {
			return Reason{Code: "hariç-tutulmuş", Text: fmt.Sprintf("%s değişkeni %s programını izleme dışında bırakıyor", varExclude, fileName(p.Exe))}
		}
	}
	return Reason{}
}

func (framework) notes(w world, s Service) []string {
	var out []string
	for _, p := range traceable(s) {
		files, ours, err := w.files(p.Exe)
		if err != nil {
			continue
		}
		_, notes := files.Verdict(ours)
		for _, n := range notes {
			if n = fileName(p.Exe) + " " + n; !slices.Contains(out, n) {
				out = append(out, n)
			}
		}
	}
	return out
}

// frameworkVersion names the "Release" value of .NET Framework 4.
func frameworkVersion(release uint32) string {
	for _, v := range []struct {
		from uint32
		name string
	}{{533320, "4.8.1"}, {528040, "4.8"}, {461808, "4.7.2"}, {461308, "4.7.1"}, {460798, "4.7"}, {394802, "4.6.2"}, {394254, "4.6.1"}, {393295, "4.6"}, {378389, "4.5"}} {
		if release >= v.from {
			return v.name
		}
	}
	return ""
}

// netRuntime tells the .NET of a process by its modules; dll is the one that
// says so, version what its path tells. "" = no .NET.
func netRuntime(modules []string) (r Runtime, dll, version string) {
	for _, m := range modules {
		switch strings.ToLower(fileName(m)) {
		case "clr.dll":
			return NetFramework, m, ""
		case "mscorwks.dll":
			r, dll = NetCLR2, m
		case "coreclr.dll":
			// …\dotnet\shared\Microsoft.NETCore.App\8.0.11\coreclr.dll
			r, dll = NetBundled, m
			dirs := strings.Split(m, `\`)
			if n := len(dirs); n >= 4 && strings.EqualFold(dirs[n-3], "Microsoft.NETCore.App") && strings.EqualFold(dirs[n-4], "shared") {
				r, version = NetCore, dirs[n-2]
			}
		}
	}
	return r, dll, version
}
