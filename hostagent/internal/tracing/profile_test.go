package tracing

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/hostagent/internal/iispool"
)

func TestProfileBlock(t *testing.T) {
	ok := Facts{Admin: true, IISMajor: 10, NetRelease: 528049}
	v4 := iispool.Pool{Name: "OrdersPool", Runtime: "v4.0"}
	home := testRoot + `\1.21.0`
	with := func(env map[string]string) iispool.Pool { p := v4; p.Env = env; return p }
	traced := map[string]string{"COR_PROFILER": profilerCLSID, "COR_PROFILER_PATH_32": home + `\win-x86\` + nativeDLL, "COR_PROFILER_PATH_64": home + `\win-x64\` + nativeDLL}
	run := func(modules ...string) []Worker {
		return []Worker{{PID: 4100, Pool: "OrdersPool", Modules: append([]string{`C:\Windows\System32\inetsrv\w3wp.exe`, `C:\Windows\Microsoft.NET\Framework64\v4.0.30319\clr.dll`}, modules...)}}
	}
	for _, c := range []struct {
		what string
		f    Facts
		p    iispool.Pool
		r    *record
		ws   []Worker
		code string // "" = the profile can be taken
		text string
	}{
		{"a plain pool that runs", ok, v4, nil, run(), "", ""},
		{"traced by this agent", ok, with(traced), nil, run(traced["COR_PROFILER_PATH_64"]), "", ""},
		{"traced by this agent, the package has moved since: the books know the old path", ok,
			with(map[string]string{"COR_PROFILER": profilerCLSID, "COR_PROFILER_PATH_32": `E:\Old\win-x86\` + nativeDLL, "COR_PROFILER_PATH_64": `E:\Old\win-x64\` + nativeDLL}),
			&record{Change: &iispool.Change{Vars: []iispool.Var{{Name: "COR_PROFILER", Value: profilerCLSID}, {Name: "COR_PROFILER_PATH_32", Value: `E:\Old\win-x86\` + nativeDLL}, {Name: "COR_PROFILER_PATH_64", Value: `E:\Old\win-x64\` + nativeDLL}}}},
			run(`E:\Old\win-x64\` + nativeDLL), "", ""},
		{"OneAgent in the process", ok, v4, nil, run(`C:\Program Files\dynatrace\oneagent\agent\bin\oneagentdotnet.dll`), codeProfiler, "OneAgent"},
		{"another vendor's profiler in the process", ok, v4, nil, run(`C:\Program Files\Datadog\.NET Tracer\Datadog.Trace.ClrProfiler.Native.dll`), codeProfiler, "Datadog"},
		{"an OpenTelemetry somebody else installed, seen in the process", ok, v4, nil, run(`C:\otel\win-x64\` + nativeDLL), codeProfiler, "OpenTelemetry"},
		{"the second process of a web garden has it", ok, v4, nil, append(run(), run(`C:\x\ruxitagentproc.dll`)...), codeProfiler, "OneAgent"},
		{"another profiler in the pool's variables", ok, with(map[string]string{"cor_profiler": "{00000000-0000-0000-0000-000000000001}"}), nil, run(), codeProfiler, "COR_PROFILER"},
		{"our profiler's ID, somebody else's files", ok, with(map[string]string{"COR_PROFILER": profilerCLSID, "COR_PROFILER_PATH_64": `C:\otel\x.dll`}), nil, run(), codeProfiler, "COR_PROFILER"},
		{"an empty variable is no profiler", ok, with(map[string]string{"COR_PROFILER": ""}), nil, run(), "", ""},
		{"a profiler for every worker process of the server", Facts{Admin: true, NetRelease: 528049, Env: []EnvSource{{Where: "W3SVC", Vars: []iispool.Var{{Name: "COR_PROFILER", Value: "{1}"}}}}}, v4, nil, run(), codeProfiler, "W3SVC"},
		{"the pool does not run", ok, v4, nil, nil, "çalışmıyor", "süreci yok"},
		{"its process cannot be read", ok, v4, nil, []Worker{{PID: 7, Pool: "OrdersPool", Err: "Access is denied."}}, "süreç-okunamadı", "Access is denied."},
		{"No Managed Code", ok, iispool.Pool{Name: "CorePool"}, nil, run(), "havuz-clr", "No Managed Code"},
		{".NET 2.0", ok, iispool.Pool{Name: "Old", Runtime: "v2.0"}, nil, run(), "havuz-clr", "v2.0"},
		{".NET Framework older than 4.6.2", Facts{Admin: true, NetRelease: 394271}, v4, nil, run(), "net-sürümü", "4.6.2"},
	} {
		got := profileBlock(c.f, c.p, c.r, c.ws, testRoot)
		if got.Code != c.code || !strings.Contains(got.Text, c.text) {
			t.Errorf("%s: %+v, want code %q with %q", c.what, got, c.code, c.text)
		}
	}
}

func TestForProfile(t *testing.T) {
	f := newIIS(t)
	f.start("OrdersPool", true)
	f.forward(time.Minute)
	f.workers = append(f.workers, Worker{PID: 2001, Pool: "ordersPOOL", Started: f.now.Add(-time.Hour), Modules: []string{`C:\Windows\System32\inetsrv\w3wp.exe`}})
	f.start("Payments Api", true)
	before, state := string(f.file), filepath.Join(f.dir, stateFile)

	got, err := f.engine().ForProfile("orderspool") // as IIS compares names
	if err != nil || !got.Against.None() || got.Pool.Name != "OrdersPool" {
		t.Fatalf("%+v %v", got, err)
	}
	if len(got.Workers) != 2 || got.Workers[0].PID != 2001 {
		t.Errorf("both processes of the pool, oldest first: %+v", got.Workers)
	}

	if got, err = f.engine().ForProfile("Payments Api"); err != nil || !got.Against.None() || !got.Pool.X86 {
		t.Errorf("%+v %v", got, err)
	}
	if got, err = f.engine().ForProfile("CorePool"); err != nil || got.Against.Code != "havuz-clr" {
		t.Errorf("%+v %v", got, err)
	}
	if got, err = f.engine().ForProfile("Calm"); err != nil || got.Against.Code != "çalışmıyor" {
		t.Errorf("%+v %v", got, err)
	}
	if _, err = f.engine().ForProfile("Nowhere"); err == nil || !strings.Contains(err.Error(), "OrdersPool, Payments Api") {
		t.Errorf("a pool that is not there: %v", err)
	}

	f.extra = []string{`C:\Program Files\dynatrace\oneagent\agent\bin\oneagentdotnet.dll`}
	f.start("Payments Api", true)
	if got, err = f.engine().ForProfile("Payments Api"); err != nil || got.Against.Code != codeProfiler || !strings.Contains(got.Against.Text, "OneAgent") {
		t.Errorf("OneAgent in the pool: %+v %v", got, err)
	}

	f.facts.Admin = false
	if got, err = f.engine().ForProfile("OrdersPool"); err != nil || got.Against.Code != "yetki" {
		t.Errorf("not an administrator: %+v %v", got, err)
	}
	f.facts.Admin = true
	f.readErr = ErrNoIIS
	if _, err = f.engine().ForProfile("OrdersPool"); err != ErrNoIIS {
		t.Errorf("no IIS: %v", err)
	}

	// It only reads: applicationHost.config is the same, no state file, and
	// a damaged one is left where it is.
	if string(f.file) != before || f.replaced != 0 {
		t.Error("applicationHost.config was written")
	}
	if _, err := os.Stat(state); !os.IsNotExist(err) {
		t.Errorf("a state file was written: %v", err)
	}
	f.readErr = nil
	if err := os.WriteFile(state, []byte("{damaged"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err = f.engine().ForProfile("OrdersPool"); err != nil || !got.Against.None() {
		t.Errorf("with a damaged state file: %+v %v", got, err)
	}
	if b, _ := os.ReadFile(state); string(b) != "{damaged" {
		t.Errorf("the state file was touched: %q", b)
	}
}
