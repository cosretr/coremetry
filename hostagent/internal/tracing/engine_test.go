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

	"github.com/cilcenk/coremetry/hostagent/internal/config"
	"github.com/cilcenk/coremetry/hostagent/internal/iispool"
	"github.com/cilcenk/coremetry/hostagent/internal/intent"
)

func (f *fakeIIS) untouched(t *testing.T) {
	t.Helper()
	if string(f.file) != iisConfig {
		t.Fatalf("applicationHost.config is not what it was:\n%s", f.file)
	}
}

// The whole life of a pool: selected, waiting, active, taken out again. The
// file ends up byte for byte as it began and no pool is ever restarted.
func TestLifeOfAPool(t *testing.T) {
	for _, pool := range []string{"OrdersPool", "Payments Api", "Calm"} {
		t.Run(pool, func(t *testing.T) {
			f := newIIS(t, strings.ToUpper(pool))
			e := f.engine()
			f.start(pool, true)
			f.forward(time.Hour)
			p := want(t, round(t, e), pool, Waiting, "yeniden-başlamadı")
			if !p.Written || p.Guarded == (pool == "Calm") || f.ensured != 1 || !f.pool(pool).KeepOnChange {
				t.Fatalf("%+v ensured=%d", p, f.ensured)
			}
			env := f.pool(pool).Env
			for k, v := range map[string]string{
				"COR_ENABLE_PROFILING": "1", "COR_PROFILER": "{918728DD-259F-4A6A-AC2B-B85E1B658318}",
				"COR_PROFILER_PATH_32":        `D:\Coremetry\Agent\dotnet\1.21.0\win-x86\OpenTelemetry.AutoInstrumentation.Native.dll`,
				"COR_PROFILER_PATH_64":        `D:\Coremetry\Agent\dotnet\1.21.0\win-x64\OpenTelemetry.AutoInstrumentation.Native.dll`,
				"OTEL_DOTNET_AUTO_HOME":       `D:\Coremetry\Agent\dotnet\1.21.0`,
				"OTEL_EXPORTER_OTLP_ENDPOINT": "http://127.0.0.1:4318", "OTEL_EXPORTER_OTLP_PROTOCOL": "http/protobuf",
				"OTEL_LOGS_EXPORTER": "none", "OTEL_SERVICE_NAME": plain(pool),
				"OTEL_RESOURCE_ATTRIBUTES": "iis.application_pool=" + strings.ReplaceAll(pool, " ", "%20"),
			} {
				if env[k] != v {
					t.Errorf("%s = %q, want %q", k, env[k], v)
				}
			}
			writes := f.replaced
			f.forward(time.Hour)
			round(t, e) // nothing to do, and the setting stays: no restart yet
			if f.replaced != writes || !f.pool(pool).KeepOnChange {
				t.Fatal("written again without a reason")
			}
			f.start(pool, false)
			f.forward(20 * time.Minute)
			want(t, round(t, e), pool, Waiting, codeRequest) // no request: the CLR is not even loaded
			f.start(pool, true)
			f.forward(time.Minute)
			p = want(t, round(t, e), pool, Active, "")
			if p = want(t, round(t, e), pool, Active, ""); p.Guarded || p.Service != plain(pool) {
				t.Fatalf("%+v", p)
			}
			if f.pool(pool).KeepOnChange != (pool == "Calm") {
				t.Fatal("the recycle setting is still there")
			}

			f.choose()
			f.forward(time.Hour)
			p = want(t, round(t, e), pool, Waiting, "geri-alındı") // the process still runs with it
			if p.Written || f.pool(pool).Env["COR_PROFILER"] != "" {
				t.Fatalf("%+v", p)
			}
			if pool != "Calm" && string(f.file) == iisConfig {
				t.Fatal("the recycle setting went with the variables")
			}
			f.forward(24 * time.Hour)
			round(t, e)
			if pool != "Calm" && string(f.file) == iisConfig {
				t.Fatal("the recycle setting went although the pool has not restarted")
			}
			f.start(pool, true)
			f.forward(time.Hour)
			round(t, e)
			f.untouched(t)
			if r := round(t, e); len(r.Pools) > 0 { // back to a server that never used it
				t.Errorf("%+v", r)
			}
			if _, err := os.Stat(filepath.Join(f.dir, stateFile)); !os.IsNotExist(err) {
				t.Errorf("state file left: %v", err)
			}
			if len(f.asked) > 0 {
				t.Errorf("the agent restarted %q", f.asked)
			}
		})
	}
}

// 2709 → this version: no block, no pool touched, not even looked at.
func TestNothingSelectedNothingHappens(t *testing.T) {
	f := newIIS(t)
	f.readErr = errBoom
	if r := round(t, f.engine()); len(r.Pools) != 0 {
		t.Fatalf("%+v", r)
	}
	f.choose([]string{}...)
	e := f.engine()
	round(t, e)
	if _, ok := e.Summary(); ok || f.checks > 0 || f.ensured > 0 || f.log.Len() > 0 {
		t.Fatalf("something happened: %s", &f.log)
	}
	f.untouched(t)
}

// A missing precondition: nothing written, the reason named.
func TestWritesNothingWithoutPreconditions(t *testing.T) {
	cases := []struct {
		name, pool, code string
		set              func(f *fakeIIS)
	}{
		{"not admin", "", "yetki", func(f *fakeIIS) { f.facts.Admin = false }},
		{"farm", "", "paylaşılan-ayar", func(f *fakeIIS) { f.facts.SharedConfig = true }},
		{"virtual account", "OrdersPool", "hesap", func(f *fakeIIS) { f.facts.ServiceAccount = `NT SERVICE\coremetry-agent` }},
		{"IIS 8.5", "OrdersPool", "iis-sürümü", func(f *fakeIIS) { f.facts.IISMajor = 8 }},
		{"old .NET", "OrdersPool", "net-sürümü", func(f *fakeIIS) { f.facts.NetRelease = 394271 }},
		{"pool defaults", "OrdersPool", "havuz-varsayılanı", func(f *fakeIIS) {
			f.file = []byte(strings.Replace(iisConfig, `managedRuntimeVersion="v4.0" />`, `managedRuntimeVersion="v4.0"><environmentVariables><add name="A" value="1" /></environmentVariables></applicationPoolDefaults>`, 1))
		}},
		{"service profiler", "OrdersPool", codeProfiler, func(f *fakeIIS) {
			f.facts.Env = []EnvSource{{"W3SVC", []iispool.Var{{Name: "cor_profiler", Value: "{0}"}}}}
		}},
		{"upstream install", "OrdersPool", codeProfiler, func(f *fakeIIS) {
			f.facts.Env = []EnvSource{{"WAS", []iispool.Var{{Name: "COR_PROFILER", Value: profilerCLSID}}}}
		}},
		{"core pool", "CorePool", "havuz-clr", nil},
		{"wants restarts", "Strict", "koruma-reddi", nil},
		{"tool in the process", "OrdersPool", codeProfiler, func(f *fakeIIS) {
			f.extra = []string{`C:\Program Files\dynatrace\oneagent\agent\bin\oneagentdotnet.dll`}
			f.start("OrdersPool", true)
		}},
		{"tool next door", "OrdersPool", codeProfiler, func(f *fakeIIS) {
			f.extra = []string{`C:\x\OneAgentLoader.dll`}
			f.start("CorePool", true)
		}},
		{"other OpenTelemetry", "OrdersPool", codeProfiler, func(f *fakeIIS) { f.extra = []string{`C:\otel\win-x64\` + nativeDLL}; f.start("OrdersPool", true) }},
		{"process not readable", "OrdersPool", "süreç-okunamadı", func(f *fakeIIS) { f.start("OrdersPool", true).Err = "access denied" }},
		{"pool profiler", "OrdersPool", codeProfiler, func(f *fakeIIS) { f.setEnv("COR_PROFILER", "{0}") }},
		{"pool variable", "OrdersPool", "değişken-dolu", func(f *fakeIIS) { f.setEnv("otel_service_name", "x") }},
		{"own tracing", "OrdersPool", "kendi-izlemesi", func(f *fakeIIS) { f.own[`C:\shop`] = nil }},
		{"folder not readable", "OrdersPool", "uygulama-okunamadı", func(f *fakeIIS) { f.own[`C:\shop`] = errBoom }},
		{"receiver off", "OrdersPool", "alıcı-kapalı", func(f *fakeIIS) { f.cfg.Receivers.OTLP = config.OTLPOff }},
		{"no package", "OrdersPool", "paket-yok", func(f *fakeIIS) { f.home = "" }},
		{"intent unknown", "OrdersPool", codeUnknown, func(f *fakeIIS) { f.known = false }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newIIS(t, "OrdersPool", "CorePool", "Strict")
			if c.pool != "" {
				f.choose(c.pool)
			}
			if c.set != nil {
				c.set(f)
			}
			before := string(f.file)
			e := f.engine()
			r := round(t, e)
			if string(f.file) != before || f.replaced > 0 || f.ensured > 0 {
				t.Fatal("something was written")
			}
			if c.pool == "" {
				if r.Server.Code != c.code || len(r.Pools) > 0 {
					t.Fatalf("%+v", r)
				}
			} else {
				p := want(t, r, c.pool, Blocked, c.code)
				if p.Reason.Text == "" || p.Written {
					t.Fatalf("%+v", p)
				}
				if l, err := e.Look(context.Background()); err != nil || func() bool { p, _ := l.Pool(c.pool); return p.Selectable() }() {
					t.Errorf("Look calls it selectable (%v)", err)
				}
			}
			if s, ok := e.Summary(); !ok || s.Text == "" {
				t.Errorf("summary %+v %v", s, ok)
			}
		})
	}
}

func (f *fakeIIS) setEnv(k, v string) {
	f.file = []byte(strings.Replace(iisConfig, `<add name="OrdersPool" />`,
		`<add name="OrdersPool"><environmentVariables><add name="`+k+`" value="`+v+`" /></environmentVariables></add>`, 1))
}

func TestErrorsChangeNothing(t *testing.T) {
	for name, set := range map[string]func(f *fakeIIS){
		"agent.yaml":         func(f *fakeIIS) { f.loadErr = errBoom },
		"applicationHost":    func(f *fakeIIS) { f.readErr = errBoom },
		"IIS broken already": func(f *fakeIIS) { f.checkErr = func(int) error { return errBoom } },
		"state dir":          func(f *fakeIIS) { f.dir = filepath.Join(f.dir, "file"); _ = os.WriteFile(f.dir, nil, 0o600) },
	} {
		t.Run(name, func(t *testing.T) {
			f := newIIS(t, "OrdersPool")
			set(f)
			e := f.engine()
			if _, err := e.Reconcile(context.Background()); err == nil {
				t.Fatal("no error")
			}
			f.untouched(t)
			if s, ok := e.Summary(); ok && s.Healthy {
				t.Errorf("summary %+v", s)
			}
		})
	}
	// The package does not install: the pool is named, nothing written.
	f := newIIS(t, "OrdersPool")
	f.pkgErr = errBoom
	want(t, round(t, f.engine()), "OrdersPool", Failed, codePackage)
	f.untouched(t)
}

// agent.yaml breaks while pools are traced: they stay as they are.
func TestBrokenConfigKeepsPools(t *testing.T) {
	f := newIIS(t, "OrdersPool")
	e := f.engine()
	round(t, e)
	written := string(f.file)
	f.loadErr = errBoom
	f.forward(time.Hour)
	if _, err := e.Reconcile(context.Background()); err == nil || string(f.file) != written {
		t.Fatalf("err=%v", err)
	}
	s, ok := e.Summary()
	if !ok || s.Healthy || !has(s.Error, "boom") || !has(s.Text, "1 havuz") {
		t.Fatalf("%+v", s)
	}
}

func TestRemoteOnlyNarrows(t *testing.T) {
	f := newIIS(t, "OrdersPool")
	e := f.engine()
	f.in = intent.Intent{Instrumentation: intent.Auto, ServiceNames: map[string]string{"iis:orderspool": "from-coremetry"}}
	f.name("OrdersPool", "from-file")
	r := round(t, e)
	if p, _ := r.Pool("OrdersPool"); p.Service != "from-coremetry" {
		t.Fatalf("%+v", p)
	}
	want(t, r, "Payments Api", NotTraced, "") // auto selects nothing

	// The rename goes away: rewritten in one go.
	f.in, f.now = intent.Intent{}, f.now.Add(time.Hour)
	n := f.replaced
	r = round(t, e)
	if p, _ := r.Pool("OrdersPool"); p.Service != "from-file" || f.replaced != n+1 {
		t.Fatalf("%+v", p)
	}
	// Nobody can say what Coremetry wants: what is written stays, nothing new.
	f.known = false
	f.choose("OrdersPool", "Payments Api")
	f.name("OrdersPool", "another")
	r = round(t, e)
	if p, _ := r.Pool("OrdersPool"); p.Service != "from-file" || !p.Written || f.replaced != n+1 {
		t.Fatalf("%+v", p)
	}
	want(t, r, "Payments Api", Blocked, codeUnknown)

	f.known = true
	for _, in := range []intent.Intent{{Exclude: []string{"iis:ORDERS*"}}, {Instrumentation: intent.Off}} {
		f.in = in
		f.forward(time.Hour)
		p := want(t, round(t, e), "OrdersPool", NotTraced, "coremetry-kapattı")
		if p.Written || !p.Selected {
			t.Fatalf("%+v", p)
		}
		f.in = intent.Intent{}
		f.forward(time.Hour)
		round(t, e)
	}
	f.in = intent.Intent{Instrumentation: intent.Off}
	round(t, e)
	f.forward(guardHold)
	round(t, e)
	f.untouched(t)
}

func crashes(f *fakeIIS, pool string, n int, every time.Duration) {
	for i := range n {
		pid := uint32(5000 + i)
		at := f.now.Add(time.Duration(i) * every)
		f.events = append(f.events, Event{Time: at, ID: evFatal, Pool: pool, PID: pid},
			Event{Time: at.Add(time.Second), ID: evDied, Pool: pool, PID: pid}, // the same one again
			Event{Time: at, ID: evAppError, PID: pid, What: "ntdll.dll"})
	}
}

func TestCrashesTakeThePoolBack(t *testing.T) {
	f := newIIS(t, "OrdersPool", "Payments Api")
	e := f.engine()
	old := f.start("OrdersPool", true)
	round(t, e)
	f.start("Payments Api", true)
	f.forward(time.Minute)
	crashes(f, "OrdersPool", 2, time.Second)
	f.events = append(f.events, Event{Time: f.now, ID: evDied, Pool: "OrdersPool", PID: old.PID}) // not our doing
	f.forward(time.Minute)
	want(t, round(t, e), "OrdersPool", Waiting, "yeniden-başlamadı")

	f.events = nil
	crashes(f, "orderspool", 3, 4*time.Minute)
	f.forward(9 * time.Minute)
	r := round(t, e)
	p := want(t, r, "OrdersPool", TakenBack, "çöktü")
	if p.Written || !has(p.Reason.Text, "ntdll.dll") {
		t.Fatalf("%+v", p)
	}
	if p, _ := r.Pool("Payments Api"); !p.Written {
		t.Fatal("the other pool lost its variables too")
	}
	if len(f.sink.got) != 1 || !has(f.sink.got[0], "122 ", "OrdersPool") {
		t.Fatalf("event log %q", f.sink.got)
	}
	// Not again: not on the next round, not after a restart of the agent.
	f.forward(time.Hour)
	f.start("OrdersPool", true)
	f.forward(time.Hour)
	round(t, e)
	e = f.engine()
	want(t, round(t, e), "OrdersPool", TakenBack, "çöktü")
	if s, ok := e.Summary(); !ok || s.Healthy || !has(s.Error, "OrdersPool") || !has(s.Text, "2 havuz", "1 geri-alındı") {
		t.Fatalf("%+v", s)
	}
	if f.pool("OrdersPool").Env["COR_PROFILER"] != "" || f.pool("OrdersPool").KeepOnChange {
		t.Fatal("something is left")
	}
	// Selected again, by command.
	r, err := e.Selected(context.Background(), []string{"orderspool"})
	if err != nil {
		t.Fatal(err)
	}
	if p, _ := r.Pool("OrdersPool"); !p.Written {
		t.Fatalf("%+v", p)
	}
	// IIS closes the pool.
	f.events = append(f.events, Event{Time: f.now.Add(time.Minute), ID: evDisabled, Pool: "OrdersPool"})
	f.forward(2 * time.Minute)
	want(t, round(t, e), "OrdersPool", TakenBack, "havuz-kapandı")
	// Selected again by hand: out of agent.yaml, and in again.
	f.forward(time.Hour)
	f.choose("Payments Api")
	round(t, e)
	f.choose("Payments Api", "OrdersPool")
	r = round(t, e)
	if p, _ := r.Pool("OrdersPool"); !p.Written {
		t.Fatalf("%+v", p)
	}
}

// Without the event log nothing new is written, not even the first pool. The
// variables can go; the recycle setting waits, for IIS may have missed that.
func TestBlindSafetyNet(t *testing.T) {
	f := newIIS(t, "OrdersPool")
	e := f.engine()
	f.eventErr = errBoom
	want(t, round(t, e), "OrdersPool", Blocked, "olay-günlüğü")
	f.untouched(t)
	f.eventErr = nil
	round(t, e)
	f.eventErr = errBoom
	f.choose("OrdersPool", "Payments Api")
	r := round(t, e)
	want(t, r, "Payments Api", Blocked, "olay-günlüğü")
	if p, _ := r.Pool("OrdersPool"); !p.Written {
		t.Fatalf("%+v", p)
	}
	f.choose()
	for range 2 {
		f.forward(time.Hour)
		if r = round(t, e); !r.Unread || has(string(f.file), "COR_PROFILER") || !f.pool("OrdersPool").KeepOnChange {
			t.Fatalf("%+v\n%s", r, f.file)
		}
	}
	f.eventErr = nil
	round(t, e)
	f.untouched(t)
}

func TestSlowCrashesDoNotCount(t *testing.T) {
	f := newIIS(t, "OrdersPool")
	e := f.engine()
	round(t, e)
	f.forward(time.Minute)
	crashes(f, "OrdersPool", 6, 6*time.Minute)
	f.forward(time.Hour)
	if p, _ := round(t, e).Pool("OrdersPool"); !p.Written {
		t.Fatalf("%+v", p)
	}
}

func TestAnotherToolArrives(t *testing.T) {
	f := newIIS(t, "OrdersPool")
	e := f.engine()
	round(t, e)
	f.forward(time.Hour)
	f.extra = []string{`C:\dd\Datadog.Trace.ClrProfiler.Native.dll`}
	f.start("OrdersPool", true)
	if p := want(t, round(t, e), "OrdersPool", Blocked, codeProfiler); p.Written {
		t.Fatalf("%+v", p)
	}
	// Idle: the last answer stands. Running without it: traced again.
	f.workers = nil
	f.forward(time.Hour)
	want(t, round(t, e), "OrdersPool", Blocked, codeProfiler)
	f.extra = nil
	f.start("OrdersPool", true)
	if p, _ := round(t, e).Pool("OrdersPool"); !p.Written {
		t.Fatalf("%+v", p)
	}
}

// The agent dies at every possible moment of a write; the next one finds out
// what happened, and the way back still leads to the original bytes.
func TestDyingInTheMiddle(t *testing.T) {
	type phase struct {
		name string
		do   func(f *fakeIIS)
	}
	die := errors.New("died")
	for _, before := range []bool{true, false} {
		for _, ph := range []phase{
			{"add", func(f *fakeIIS) {}},
			{"update", func(f *fakeIIS) { f.name("OrdersPool", "renamed") }},
			{"take back", func(f *fakeIIS) { f.choose() }},
			{"release", func(f *fakeIIS) { f.forward(time.Hour); f.start("OrdersPool", true); f.forward(time.Hour) }},
		} {
			for _, edited := range []bool{false, true} {
				f := newIIS(t, "OrdersPool")
				if ph.name != "add" {
					round(t, f.engine())
				}
				ph.do(f)
				if before {
					f.onWrite = func() error { return die }
				} else {
					f.afterErr = die
				}
				if _, err := f.engine().Reconcile(context.Background()); !errors.Is(err, die) {
					t.Fatalf("%s: %v", ph.name, err)
				}
				f.onWrite, f.afterErr = nil, nil
				if edited { // and somebody touches the pool before the agent is back
					f.file = []byte(strings.Replace(string(f.file), `<add name="OrdersPool"`, `<add name="OrdersPool" autoStart="true"`, 1))
				}
				e := f.engine()
				r := round(t, e)
				p, _ := r.Pool("OrdersPool")
				if wantWritten := ph.name != "take back"; p.Written != wantWritten {
					t.Fatalf("%s before=%v edited=%v: %+v", ph.name, before, edited, p)
				}
				if ph.name == "update" && p.Service != "renamed" {
					t.Fatalf("update: %+v", p)
				}
				f.choose()
				f.forward(time.Hour)
				round(t, e)
				if ph.name == "release" {
					f.forward(time.Minute)
					f.start("OrdersPool", true)
				}
				f.forward(time.Hour)
				round(t, e)
				left := strings.Replace(string(f.file), ` autoStart="true"`, "", 1)
				if edited {
					left = strings.Replace(left, "<add name=\"OrdersPool\">\n            </add>", `<add name="OrdersPool" />`, 1)
				}
				if left != iisConfig {
					t.Fatalf("%s before=%v edited=%v: not restored\n%s", ph.name, before, edited, left)
				}
			}
		}
	}
}

func TestSomebodyWritesAtTheSameTime(t *testing.T) {
	f := newIIS(t, "OrdersPool")
	n := 0
	f.onWrite = func() error {
		if n++; n == 1 {
			f.file = []byte(strings.Replace(string(f.file), `<add name="CorePool"`, `<add name="NewPool" /><add name="CorePool"`, 1))
		}
		return nil
	}
	if p, _ := round(t, f.engine()).Pool("OrdersPool"); !p.Written || !has(string(f.file), "NewPool") || n != 2 {
		t.Fatalf("%+v after %d tries", p, n)
	}
}

func TestIISRefusesTheFile(t *testing.T) {
	f := newIIS(t, "OrdersPool")
	f.checkErr = func(n int) error {
		if n == 2 || n == 3 { // the first one is before the write
			return errBoom
		}
		return nil
	}
	if _, err := f.engine().Reconcile(context.Background()); err != nil || f.replaced != 1 {
		t.Fatalf("taken back although IIS reads it: %v", err)
	}

	f = newIIS(t, "OrdersPool")
	f.checkErr = func(n int) error {
		if n >= 2 && n <= 4 {
			return errBoom
		}
		return nil
	}
	e := f.engine()
	if _, err := e.Reconcile(context.Background()); err == nil {
		t.Fatal("no error")
	}
	f.untouched(t)
	f.forward(2 * time.Hour)
	want(t, round(t, e), "OrdersPool", TakenBack, refused)
	if f.replaced != 2 {
		t.Fatalf("%d writes", f.replaced)
	}
	if r, err := e.Selected(context.Background(), []string{"OrdersPool"}); err != nil || !func() bool { p, _ := r.Pool("OrdersPool"); return p.Written }() {
		t.Fatalf("selected again: %+v %v", r, err)
	}
}

func TestRenamedCopiedAndDeletedPools(t *testing.T) {
	f := newIIS(t, "OrdersPool")
	round(t, f.engine())
	f.file = []byte(strings.Replace(string(f.file), `"OrdersPool"`, `"SalesPool"`, 1)) // renamed in IIS Manager
	f.forward(time.Hour)
	r := round(t, f.engine())
	if p, _ := r.Pool("SalesPool"); p.Written || f.pool("SalesPool").Env["COR_PROFILER"] != "" {
		t.Fatalf("not selected under its new name, still traced: %+v", p)
	}
	f.forward(time.Hour)
	round(t, f.engine())
	if has(string(f.file), "disallowRotationOnConfigChange=\"true\" />\n            </add>\n            <add name=\"Payments") {
		t.Fatalf("recycle setting left\n%s", f.file)
	}

	// The state file is lost: ours is found by what it says.
	f = newIIS(t, "Payments Api")
	round(t, f.engine())
	if err := os.WriteFile(filepath.Join(f.dir, stateFile), []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	f.choose()
	round(t, f.engine())
	if env := f.pool("Payments Api").Env; len(env) != 1 || env["REGION"] != "tr" {
		t.Fatalf("%v", env)
	}
	if _, err := os.Stat(filepath.Join(f.dir, stateFile+".damaged")); err != nil {
		t.Error(err)
	}
}

func TestRemovedByHandStaysRemoved(t *testing.T) {
	f := newIIS(t, "OrdersPool")
	e := f.engine()
	round(t, e)
	f.file = []byte(iisConfig)
	f.forward(time.Hour)
	want(t, round(t, e), "OrdersPool", TakenBack, haltGone)
	f.untouched(t)
	if r, err := e.Selected(context.Background(), []string{"OrdersPool"}); err != nil || !func() bool { p, _ := r.Pool("OrdersPool"); return p.Written }() {
		t.Fatalf("%+v %v", r, err)
	}
}

// A server made from an image of this one: the changes are real there too,
// what happened to the pools here is not.
func TestClonedServer(t *testing.T) {
	f := newIIS(t, "OrdersPool", "Payments Api")
	e := f.engine()
	round(t, e)
	f.events = []Event{{Time: f.now.Add(time.Second), ID: evDisabled, Pool: "Payments Api"}}
	f.forward(time.Minute)
	want(t, round(t, e), "Payments Api", TakenBack, "havuz-kapandı")
	f.host, f.events = "WEB02", nil
	f.forward(time.Hour)
	r := round(t, f.engine())
	for _, n := range []string{"OrdersPool", "Payments Api"} {
		if p, _ := r.Pool(n); !p.Written {
			t.Fatalf("%+v", p)
		}
	}
	f.choose()
	for range 2 {
		f.forward(time.Hour)
		round(t, f.engine())
	}
	f.untouched(t)
}

func TestTakeBackAll(t *testing.T) {
	f := newIIS(t, "*")
	f.start("OrdersPool", true)
	round(t, f.engine())
	f.forward(time.Hour)
	round(t, f.engine()) // the idle ones lose the recycle setting
	f.loadErr = errBoom  // uninstall works with a broken agent.yaml
	e := f.engine()
	names := func(left []Left, restart bool) string {
		var out []string
		for _, l := range left {
			if l.Restart == restart {
				out = append(out, l.Pool)
			}
		}
		return strings.Join(out, ",")
	}
	done, left, err := e.TakeBackAll(context.Background(), nil)
	if err != nil || strings.Join(done, ",") != "OrdersPool,Payments Api,Calm,DefaultAppPool" ||
		names(left, true) != "OrdersPool" || names(left, false) != "Payments Api,DefaultAppPool" {
		t.Fatalf("done %q left %+v err %v", done, left, err)
	}
	if has(string(f.file), "COR_PROFILER") || slices.ContainsFunc(left, func(l Left) bool { return l.Variables }) {
		t.Fatalf("%s\n%+v", f.file, left)
	}
	ctx, cancel := context.WithCancel(context.Background())
	var told []string
	_, left, err = e.TakeBackAll(ctx, func(until time.Time, pools []string) {
		told = pools
		if d := until.Sub(f.now); d <= 0 || d > guardHold {
			t.Errorf("until %v", until)
		}
		cancel()
	})
	if !errors.Is(err, context.Canceled) || len(left) != 3 || len(told) != 2 {
		t.Fatalf("%v %+v %q", err, left, told)
	}
	asked := 0
	_, left, err = e.TakeBackAll(context.Background(), func(time.Time, []string) { asked++ })
	if err != nil || asked != 1 || names(left, true) != "OrdersPool" || len(left) != 1 {
		t.Fatalf("%v %+v", err, left)
	}
	// Restarted on the operator's word, the rest goes too.
	f.loadErr = nil
	f.choose()
	if err := e.Recycle(context.Background(), []string{"OrdersPool"}, func(p PoolStatus, err error) {
		if err != nil || p.State != NotTraced || p.Restart {
			t.Errorf("%+v %v", p, err)
		}
	}); err != nil {
		t.Fatal(err)
	}
	if _, left, err = e.TakeBackAll(context.Background(), func(time.Time, []string) {}); err != nil || len(left) != 0 {
		t.Fatalf("%v %+v", err, left)
	}
	f.untouched(t)

	// The owner has since asked for a restart on every change: named, not forced.
	f = newIIS(t, "OrdersPool")
	round(t, f.engine())
	f.file = []byte(strings.Replace(string(f.file), `<recycling disallowRotationOnConfigChange="true" />`, `<recycling disallowRotationOnConfigChange="false" />`, 1))
	_, left, err = f.engine().TakeBackAll(context.Background(), nil)
	if err != nil || len(left) != 1 || left[0].Pool != "OrdersPool" || !left[0].Variables || !has(string(f.file), "COR_PROFILER") {
		t.Fatalf("%v %+v", err, left)
	}

	// Nothing there at all.
	f = newIIS(t)
	f.readErr = ErrNoIIS
	if done, left, err := f.engine().TakeBackAll(context.Background(), nil); err != nil || done != nil || left != nil {
		t.Fatalf("%v %v %v", done, left, err)
	}
	// Not allowed to look.
	f = newIIS(t, "OrdersPool")
	round(t, f.engine())
	f.facts.SharedConfig = true
	if _, left, err := f.engine().TakeBackAll(context.Background(), nil); err == nil || len(left) != 1 || !left[0].Variables {
		t.Fatalf("%v %v", left, err)
	}
}

func TestRecycleIsOnlyForPoolsThatNeedIt(t *testing.T) {
	f := newIIS(t, "OrdersPool", "Payments Api", "Calm")
	f.start("OrdersPool", true)
	f.start("Payments Api", true)
	f.start("Calm", true)
	f.start("CorePool", true)
	f.states[iispool.Key("Payments Api")] = Stopped
	e := f.engine()
	round(t, e)
	f.forward(time.Minute)
	f.start("Calm", false) // restarted already, no request yet
	f.forward(time.Minute)
	got := map[string]error{}
	if err := e.Recycle(context.Background(), []string{"orderspool", "Payments Api", "Calm", "CorePool", "nope"}, func(p PoolStatus, err error) {
		if got[p.Name] = err; err == nil && (p.State != Active || p.Restart || p.Workers != 1) {
			t.Errorf("%+v", p)
		}
	}); err != nil {
		t.Fatal(err)
	}
	if strings.Join(f.asked, ",") != "OrdersPool" || got["OrdersPool"] != nil || !errors.Is(got["Payments Api"], ErrNotNeeded) ||
		!errors.Is(got["Calm"], ErrNotNeeded) || !errors.Is(got["CorePool"], ErrNotNeeded) || !errors.Is(got["nope"], iispool.ErrNoPool) {
		t.Fatalf("asked %q, %v", f.asked, got)
	}
	r, err := e.Look(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want(t, r, "OrdersPool", Active, "")
}

// IIS misses a write: the same bytes again, and the recycle setting stays
// until a process shows that they were read. The fake recycles a pool as IIS
// would, and fails the test, if the setting goes too early.
func TestIISMissesAWrite(t *testing.T) {
	for miss := 1; miss <= 3; miss++ {
		for _, back := range []bool{false, true} {
			f := newIIS(t, "OrdersPool")
			e := f.engine()
			f.start("OrdersPool", true)
			if back {
				round(t, e)
				f.start("OrdersPool", true)
				f.forward(time.Hour)
				want(t, round(t, e), "OrdersPool", Active, "")
				f.choose()
			}
			n := f.replaced
			f.miss = miss
			r := round(t, e)
			if r.Unread != (miss > 1) || f.replaced != n+2 {
				t.Fatalf("miss %d: unread %v, %d writes", miss, r.Unread, f.replaced-n)
			}
			if miss > 1 {
				if len(f.sink.got) != 1 || !has(f.sink.got[0], "5053") {
					t.Fatalf("%q", f.sink.got)
				}
				if s, ok := e.Summary(); !back && (!ok || s.Healthy || !has(s.Error, "doğrulanamadı")) {
					t.Fatalf("%+v", s)
				}
				asked := len(f.asked)
				if err := e.Recycle(context.Background(), []string{"OrdersPool"}, func(PoolStatus, error) { t.Error("tried") }); err == nil || len(f.asked) != asked {
					t.Fatalf("recycled blindly: %v", err)
				}
				// It restarts by itself, with the environment IIS knows.
				f.start("OrdersPool", true)
				f.forward(10 * time.Minute)
				if round(t, e); f.replaced != n+2 || !f.pool("OrdersPool").KeepOnChange {
					t.Fatal("written again within the hour, or released")
				}
				f.forward(time.Hour)
				if r = round(t, e); miss == 3 {
					if !r.Unread {
						t.Fatal("confirmed although missed")
					}
					f.forward(2 * time.Hour)
					r = round(t, e)
				}
				if r.Unread || !f.pool("OrdersPool").KeepOnChange {
					t.Fatalf("%+v", r)
				}
			}
			f.forward(time.Minute)
			f.start("OrdersPool", true)
			f.forward(time.Hour)
			round(t, e)
			if f.pool("OrdersPool").KeepOnChange {
				t.Fatal("not released")
			}
			if back {
				f.untouched(t)
			}
		}
	}
}

// The agent is stopped while it waits for IIS: the next one asks.
func TestStoppedBeforeIISHasRead(t *testing.T) {
	f := newIIS(t, "OrdersPool")
	f.start("OrdersPool", true)
	ctx, cancel := context.WithCancel(context.Background())
	e := f.engine()
	f.miss = 1
	f.onWrite = func() error { cancel(); return nil }
	if _, err := e.Reconcile(ctx); err != nil || f.replaced != 1 || f.slept != 0 {
		t.Fatalf("%v, %d writes, slept %v", err, f.replaced, f.slept)
	}
	f.onWrite = nil
	f.start("OrdersPool", true) // with the old environment
	f.forward(time.Hour)
	if r := round(t, f.engine()); f.replaced != 2 || r.Unread {
		t.Fatalf("%d writes, %+v", f.replaced, r)
	}
	if p := want(t, round(t, f.engine()), "OrdersPool", Waiting, "yeniden-başlamadı"); !p.Guarded || !p.Restart {
		t.Fatalf("%+v", p)
	}
}

// Unpacking takes minutes: a process that started meanwhile is an old one.
func TestTimeOfTheWrite(t *testing.T) {
	f := newIIS(t, "OrdersPool")
	f.slow = func() { f.forward(4 * time.Minute); f.start("OrdersPool", true); f.forward(time.Minute) }
	p := want(t, round(t, f.engine()), "OrdersPool", Waiting, "çalışmıyor")
	if p.WrittenAt.Before(f.workers[0].Started) {
		t.Fatalf("%v", p.WrittenAt)
	}
	f.forward(time.Hour)
	if p := want(t, round(t, f.engine()), "OrdersPool", Waiting, "yeniden-başlamadı"); !p.Guarded {
		t.Fatalf("%+v", p)
	}
}

func TestLookChangesNothing(t *testing.T) {
	f := newIIS(t)
	f.states[iispool.Key("OrdersPool")] = Started
	r, err := f.engine().Look(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for name, service := range map[string]string{"OrdersPool": "orderspool", "Payments Api": "payments-api", "DefaultAppPool": "web-home"} {
		if p := want(t, r, name, NotTraced, ""); p.Service != service || !p.Selectable() || p.Selected {
			t.Errorf("%+v", p)
		}
	}
	want(t, r, "CorePool", Blocked, "havuz-clr")
	want(t, r, "Strict", Blocked, "koruma-reddi")
	if p, _ := r.Pool("orderspool"); p.Run != Started || strings.Join(p.Sites, ",") != "Shop Site" {
		t.Errorf("%+v", p)
	}
	f.untouched(t)
	if _, err := os.Stat(filepath.Join(f.dir, stateFile)); !os.IsNotExist(err) || f.ensured > 0 {
		t.Fatal("Look left something behind")
	}
	// Two pools under one name: said, not forbidden.
	f.choose("OrdersPool", "Payments Api", "Calm")
	f.name("Payments Api", "orderspool")
	if r, err = f.engine().Look(context.Background()); err != nil || len(r.SameName()) != 1 || strings.Join(r.SameName()[0], ",") != "OrdersPool,Payments Api" {
		t.Fatalf("%v %v", r.SameName(), err)
	}
}

func TestSelectedButNotThere(t *testing.T) {
	f := newIIS(t, "OrdersPool", "Nope")
	e := f.engine()
	if r := round(t, e); strings.Join(r.Missing, ",") != "Nope" {
		t.Fatalf("%+v", r)
	}
	if s, _ := e.Summary(); s.Text != "1 havuz: 1 bekleyen-restart; 1 seçili havuz bu sunucuda yok" || !s.Healthy {
		t.Fatalf("%+v", s)
	}
	f = newIIS(t, "Nope")
	e = f.engine()
	round(t, e)
	if s, ok := e.Summary(); !ok || s.Text != "seçilen havuzlar bu sunucuda yok" {
		t.Fatalf("%+v", s)
	}
}

// The name nobody chose does not change under a traced pool.
func TestAutomaticNameStays(t *testing.T) {
	f := newIIS(t, "DefaultAppPool")
	e := f.engine()
	round(t, e)
	f.forward(time.Hour)
	round(t, e) // the recycle setting goes
	n := f.replaced
	f.file = []byte(strings.Replace(string(f.file), "</sites>", `<site name="Second" id="3"><application path="/" /></site></sites>`, 1))
	f.forward(time.Hour)
	if p, _ := round(t, e).Pool("DefaultAppPool"); p.Service != "web-home" || f.replaced != n {
		t.Fatalf("%+v", p)
	}
	f.name("DefaultAppPool", "chosen")
	if p, _ := round(t, e).Pool("DefaultAppPool"); p.Service != "chosen" {
		t.Fatalf("%+v", p)
	}
	f.cfg.Tracing.ServiceNames = nil
	if p, _ := round(t, e).Pool("DefaultAppPool"); p.Service != "web01-defaultapppool" {
		t.Fatalf("%+v", p)
	}
}

func TestRunListensAndSurvives(t *testing.T) {
	f := newIIS(t, "OrdersPool")
	e := f.engine()
	first := make(chan struct{}, 8)
	calls := 0
	e.o.Load = func() (*config.Config, error) {
		if calls++; calls == 3 { // the second round
			defer func() { first <- struct{}{} }()
			panic("defect")
		}
		first <- struct{}{}
		return f.cfg, nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { e.Run(ctx); close(done) }()
	wait := func() {
		t.Helper()
		select {
		case <-first:
		case <-time.After(5 * time.Second):
			t.Fatal("no round")
		}
	}
	wait()
	wait()
	e.Kick()
	wait() // panics
	e.Kick()
	wait() // and goes on
	cancel()
	<-done
	if !has(f.log.String(), "internal error: defect") {
		t.Error(f.log.String())
	}
}
