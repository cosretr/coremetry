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

	"github.com/cilcenk/coremetry/hostagent/internal/config"
	"github.com/cilcenk/coremetry/hostagent/internal/intent"
	"github.com/cilcenk/coremetry/hostagent/internal/tracing"
)

// From the first write to the way back: nothing is restarted by the agent.
func TestLife(t *testing.T) {
	b := newBench(t, "orders")
	before := encode([]string{"JAVA_TOOL_OPTIONS=-Xmx512m", "REGION=tr"})
	b.service("Orders", before)
	b.service("Other", encode([]string{"JAVA_TOOL_OPTIONS=-Dx"}))
	pid := b.scm.svcs["Orders"].PID

	s := b.after(time.Minute, "Orders")
	b.want(s, tracing.Waiting, "yeniden-başlamadı")
	if !s.Restart || s.Service != "orders" {
		t.Errorf("%+v", s)
	}
	want := []string{`JAVA_TOOL_OPTIONS=-Xmx512m "-javaagent:` + testJar + `"`, "REGION=tr", "OTEL_SERVICE_NAME=orders",
		"OTEL_EXPORTER_OTLP_ENDPOINT=http://127.0.0.1:4318", "OTEL_EXPORTER_OTLP_PROTOCOL=http/protobuf", "OTEL_LOGS_EXPORTER=none",
		"OTEL_RESOURCE_ATTRIBUTES=windows.service.name=Orders"}
	if got := b.env("Orders"); !slices.Equal(got, want) {
		t.Fatalf("written %q", got)
	}
	if b.scm.svcs["Orders"].PID != pid || !slices.Equal(b.env("Other"), []string{"JAVA_TOOL_OPTIONS=-Dx"}) {
		t.Error("restarted, or another service touched")
	}
	b.after(5*time.Minute, "Orders")
	b.fresh()
	b.after(5*time.Minute, "Orders")
	if b.scm.writes != 1 {
		t.Errorf("%d writes", b.scm.writes)
	}

	b.scm.stop("Orders", 0)
	b.want(b.after(time.Second, "Orders"), tracing.Waiting, "çalışmıyor")
	b.scm.start("Orders")
	b.want(b.after(30*time.Second, "Orders"), tracing.Active, "")
	if sum, ok := b.engine.Summary(); !ok || !sum.Healthy || sum.Text != "1 servis: 1 aktif" {
		t.Errorf("summary %+v %v", sum, ok)
	}

	b.cfg.ServiceTracing.Services = nil
	s = b.after(time.Minute, "Orders")
	b.want(s, tracing.Waiting, "geri-alındı")
	if !b.scm.svcs["Orders"].Env.equal(before) {
		t.Errorf("not what it was: %q", b.env("Orders"))
	}
	if _, err := os.Stat(filepath.Join(b.dir, stateFile)); !os.IsNotExist(err) {
		t.Errorf("state file: %v", err)
	}
}

// A server on which nothing was ever selected is not even looked at.
func TestNeverUsed(t *testing.T) {
	b := newBench(t)
	b.after(0, "")
	b.cfg.ServiceTracing = nil
	b.after(0, "")
	if b.scm.looks != 0 {
		t.Error("looked")
	}
	if _, ok := b.engine.Summary(); ok {
		t.Error("a summary without a choice")
	}
}

// The first start with our variables fails: they go, and stay away until
// somebody asks again. The agent starts nothing.
func TestFailedFirstStart(t *testing.T) {
	for _, id := range troubles {
		b := newBench(t, "Orders")
		b.after(time.Minute, "Orders")
		b.scm.now = b.scm.now.Add(time.Hour)
		b.scm.stop("Orders", 0)
		b.scm.now = b.scm.now.Add(2 * time.Second)
		if id == evDied || id == evEnded {
			b.scm.start("Orders")
			b.scm.now = b.scm.now.Add(3 * time.Second)
			b.scm.stop("Orders", id)
		} else {
			b.scm.event("Orders", id)
		}
		b.want(b.after(time.Second, "Orders"), tracing.TakenBack, "çöktü")
		if b.scm.svcs["Orders"].Env.Exists || b.scm.svcs["Orders"].PID != 0 {
			t.Fatalf("%d: %q", id, b.env("Orders"))
		}
		b.scm.start("Orders")
		b.fresh()
		b.want(b.after(time.Hour, "Orders"), tracing.TakenBack, "çöktü")
		if b.scm.writes != 2 {
			t.Fatalf("%d: %d writes", id, b.scm.writes)
		}
		if sum, _ := b.engine.Summary(); sum.Healthy || !strings.HasPrefix(sum.Error, "Orders: ") {
			t.Errorf("summary %+v", sum)
		}
		rep, err := b.engine.Retry(context.Background(), []string{"ORDERS"})
		if s, _ := rep.Service("Orders"); err != nil || !s.Written || s.State != tracing.Waiting {
			t.Fatalf("%d: retry: %+v %v", id, s, err)
		}
		// Troubles from before count no more.
		b.want(b.after(time.Minute, "Orders"), tracing.Waiting, "yeniden-başlamadı")
	}
}

// disable and enable, while the process still runs with what was written: it
// is written again. A service that failed stays without.
func TestDisableAndEnable(t *testing.T) {
	b := newBench(t, "Orders", "Bad")
	b.service("Orders", encode([]string{"JAVA_TOOL_OPTIONS=-Xmx1g"}))
	b.service("Bad", Value{})
	b.after(time.Minute, "Orders")
	b.scm.now = b.scm.now.Add(time.Minute)
	b.scm.stop("Orders", 0)
	b.scm.start("Orders")
	b.scm.stop("Bad", 0)
	b.scm.start("Bad")
	b.scm.now = b.scm.now.Add(time.Second)
	b.scm.stop("Bad", evDied)
	s := b.after(time.Second, "Bad")
	b.want(s, tracing.TakenBack, "çöktü")
	if !strings.HasSuffix(s.Reason.Text, "siz başlatmalısınız") {
		t.Errorf("%+v", s)
	}
	b.scm.start("Bad")
	if s = b.after(time.Second, "Bad"); strings.Contains(s.Reason.Text, "başlatmalısınız") {
		t.Errorf("it runs: %+v", s)
	}
	if _, left, err := b.engine.TakeBackAll(context.Background()); err != nil || left != nil {
		t.Fatal(left, err)
	}
	b.fresh()
	if s = b.after(time.Minute, "Orders"); !s.Written {
		t.Errorf("not again: %+v", s)
	}
	b.want(b.after(time.Minute, "Bad"), tracing.TakenBack, "çöktü")
	if b.scm.svcs["Bad"].Env.Exists {
		t.Error("the service that failed got it again")
	}
}

// Taken out of the list and put in again is asking again, too.
func TestSelectingAgainResets(t *testing.T) {
	b := newBench(t, "Orders")
	b.after(time.Minute, "Orders")
	b.scm.now = b.scm.now.Add(time.Minute)
	b.scm.stop("Orders", 0)
	b.scm.event("Orders", evNoStart)
	b.want(b.after(time.Second, "Orders"), tracing.TakenBack, "çöktü")
	b.scm.start("Orders")
	b.cfg.ServiceTracing.Services = nil
	b.after(time.Minute, "Orders")
	b.cfg.ServiceTracing.Services = []string{"Orders"}
	if s := b.after(time.Minute, "Orders"); !s.Written {
		t.Errorf("%+v", s)
	}
}

// The process from before the write never saw our variables: what happens to
// it is not our fault. But it ends only once.
func TestOldProcessIsNotBlamed(t *testing.T) {
	b := newBench(t, "Orders")
	b.after(time.Minute, "Orders")
	b.scm.now = b.scm.now.Add(time.Minute)
	b.scm.event("Orders", evDied) // of a helper; the process is still there
	b.want(b.after(time.Second, "Orders"), tracing.Waiting, "yeniden-başlamadı")
	b.scm.events = nil
	b.scm.stop("Orders", evOwnError)
	if s := b.after(time.Second, "Orders"); !s.Written {
		t.Fatalf("the end of the old process took it back: %+v", s)
	}
	b.scm.start("Orders")
	b.want(b.after(30*time.Second, "Orders"), tracing.Active, "")
	b.scm.stop("Orders", evDiedNoHelp)
	b.want(b.after(time.Second, "Orders"), tracing.TakenBack, "çöktü")
}

// The agent was away while the old process ended and a new one crashed.
func TestCrashWhileAgentWasAway(t *testing.T) {
	b := newBench(t, "Orders")
	b.after(time.Minute, "Orders")
	b.scm.watched = map[uint32]bool{} // the handle is gone with the agent
	b.scm.now = b.scm.now.Add(time.Minute)
	b.scm.stop("Orders", evOwnError)
	b.fresh()
	// Whose end that was nobody can tell: better without traces.
	b.want(b.after(time.Minute, "Orders"), tracing.TakenBack, "çöktü")
}

func TestJavaDoesNotStay(t *testing.T) {
	b := newBench(t, "Orders")
	b.after(time.Minute, "Orders")
	b.scm.now = b.scm.now.Add(time.Minute)
	b.scm.stop("Orders", 0)
	b.scm.start("Orders") // WinSW runs on, its Java does not
	b.scm.svcs["Orders"].Java = nil
	b.want(b.after(2*time.Minute, "Orders"), tracing.Waiting, "java-bekleniyor")
	b.want(b.after(2*time.Minute, "Orders"), tracing.TakenBack, "java-açılmadı")
}

// After ten good minutes one failure is the service's own business.
func TestProvenService(t *testing.T) {
	b := newBench(t, "Orders")
	b.after(time.Minute, "Orders")
	b.scm.now = b.scm.now.Add(time.Minute)
	b.scm.stop("Orders", 0)
	b.scm.start("Orders")
	b.want(b.after(proofTime+time.Second, "Orders"), tracing.Active, "")
	crash := func() Status {
		b.scm.now = b.scm.now.Add(time.Minute)
		b.scm.stop("Orders", evDied)
		b.scm.start("Orders")
		return b.after(time.Second, "Orders")
	}
	for range 2 {
		if s := crash(); !s.Written {
			t.Fatalf("%+v", s)
		}
	}
	b.want(crash(), tracing.TakenBack, "çöktü")
}

// Whatever speaks against a service, its registry value stays as it is.
func TestBlocked(t *testing.T) {
	jvm := func(b *bench) *JVM { return &b.scm.svcs["Orders"].Java[0] }
	for name, c := range map[string]struct {
		code string
		f    func(b *bench)
	}{
		"own -javaagent in the registry": {codeForeign, func(b *bench) {
			b.service("Orders", encode([]string{`JAVA_TOOL_OPTIONS=-javaagent:C:\apm\agent.jar`}))
		}},
		"own -javaagent on the command line": {codeForeign, func(b *bench) { jvm(b).Line = `java -javaagent:"C:\a b\x.jar" -jar a.jar` }},
		"-agentpath":                         {codeForeign, func(b *bench) { jvm(b).Line = `java -agentpath:C:\p.dll -jar a.jar` }},
		"-agentlib":                          {codeForeign, func(b *bench) { jvm(b).Line = `java -agentlib:other -jar a.jar` }},
		"Procrun options":                    {codeForeign, func(b *bench) { b.scm.svcs["Orders"].Settings = []string{"-Dx", `-javaagent:C:\x.jar`} }},
		"JDK_JAVA_OPTIONS":                   {codeForeign, func(b *bench) { jvm(b).Env = append(jvm(b).Env, `JDK_JAVA_OPTIONS=-javaagent:C:\x.jar`) }},
		"server variable": {codeForeign, func(b *bench) {
			b.scm.facts.Machine = []Var{{varJava, `-javaagent:C:\x.jar`}}
			b.scm.start("Orders")
		}},
		"an agent in the process": {codeForeign, func(b *bench) { jvm(b).Modules = append(jvm(b).Modules, `C:\jdk\bin\instrument.dll`) }},
		"OneAgent": {codeForeign, func(b *bench) {
			jvm(b).Modules = append(jvm(b).Modules, `C:\Program Files\dynatrace\oneagent\agent\lib64\oneagentjava.dll`)
		}},
		"not Java":                {codeNoRuntime, func(b *bench) { b.scm.svcs["Orders"].Java = nil }},
		"stopped":                 {"çalışmıyor", func(b *bench) { b.scm.stop("Orders", 0) }},
		"starting":                {"çalışmıyor", func(b *bench) { b.scm.svcs["Orders"].State = Between }},
		"shared process":          {"ortak-süreç", func(b *bench) { b.scm.svcs["Orders"].Single = false }},
		"process not readable":    {"süreç-okunamadı", func(b *bench) { b.scm.svcs["Orders"].Err = "access denied" }},
		"Java 7":                  {"java-sürümü", func(b *bench) { jvm(b).Version = "1.7.0_80" }},
		"unknown Java":            {"java-sürümü", func(b *bench) { jvm(b).Version = "" }},
		"OpenJ9":                  {"java-türü", func(b *bench) { jvm(b).Modules = append(jvm(b).Modules, `C:\j9\bin\default\j9vm29.dll`) }},
		"variable set by wrapper": {"değişken-başka", func(b *bench) { jvm(b).Env = []string{"JAVA_TOOL_OPTIONS=-Dwrapper"} }},
		"open quote":              {"tırnak", func(b *bench) { b.service("Orders", encode([]string{`JAVA_TOOL_OPTIONS=-Dx="a`})) }},
		"security manager":        {"security-manager", func(b *bench) { jvm(b).Line = "java -Djava.security.manager -jar a.jar" }},
		"Java 8, long": {"uzun", func(b *bench) {
			b.service("Orders", encode([]string{"JAVA_TOOL_OPTIONS=-Dx=" + strings.Repeat("a", 950)}))
			jvm(b).Version = "1.8.0_392"
		}},
		"unknown form":        {"biçim", func(b *bench) { b.scm.svcs["Orders"].Env = Value{Exists: true, Type: 1, Data: []byte{65, 0, 0, 0}} }},
		"no rights":           {"yetki", func(b *bench) { b.scm.facts.Admin = false }},
		"agent account":       {"hesap", func(b *bench) { b.scm.facts.ServiceAccount = `NT SERVICE\coremetry-agent` }},
		"receiver off":        {"alıcı-kapalı", func(b *bench) { b.cfg.Receivers.OTLP = "off" }},
		"event log closed":    {"olay-günlüğü", func(b *bench) { b.scm.eventErr = errors.New("x") }},
		"Coremetry not heard": {codeUnknown, func(b *bench) { b.known = false }},
	} {
		t.Run(name, func(t *testing.T) {
			b := newBench(t, "Orders")
			c.f(b)
			before := b.scm.svcs["Orders"].Env
			b.want(b.after(time.Minute, "Orders"), tracing.Blocked, c.code)
			if !b.scm.svcs["Orders"].Env.equal(before) || b.scm.writes != 0 {
				t.Error("touched")
			}
		})
	}
}

// Tools of the JVM itself, and what only looks like an agent.
func TestNotBlocked(t *testing.T) {
	for _, line := range []string{"java -agentlib:jdwp=transport=dt_socket -jar a.jar", "java -Djava.security.manager=allow -jar a.jar", `java -Dname=javaagent -jar a.jar`} {
		b := newBench(t, "Orders")
		b.scm.svcs["Orders"].Java[0].Line = line
		if s := b.after(time.Minute, "Orders"); !s.Written {
			t.Errorf("%s: %+v", line, s)
		}
	}
}

// Another tool comes to a traced service: ours goes.
func TestForeignToolComesLater(t *testing.T) {
	b := newBench(t, "Orders")
	b.after(time.Minute, "Orders")
	b.scm.svcs["Orders"].Settings = []string{`-javaagent:C:\x.jar`}
	b.want(b.after(time.Minute, "Orders"), tracing.Blocked, codeForeign)
	if b.scm.svcs["Orders"].Env.Exists {
		t.Error("ours is still there")
	}
}

func TestIntent(t *testing.T) {
	b := newBench(t, "Orders")
	b.in = intent.Intent{ServiceNames: map[string]string{"svc:ORDERS": "shop"}}
	if s := b.after(time.Minute, "Orders"); s.Service != "shop" {
		t.Errorf("%+v", s)
	}
	b.in = intent.Intent{ServiceNames: map[string]string{"svc:orders": "shop2"}}
	if b.after(time.Minute, "Orders"); !slices.Contains(b.env("Orders"), "OTEL_SERVICE_NAME=shop2") {
		t.Errorf("renamed: %q", b.env("Orders"))
	}
	for _, off := range []intent.Intent{{Instrumentation: intent.Off}, {Agent: intent.Off}, {Exclude: []string{"svc:Ord*"}}} {
		b.in = off
		b.want(b.after(time.Minute, "Orders"), tracing.NotTraced, tracing.CodeRemoteOff)
		if b.scm.svcs["Orders"].Env.Exists {
			t.Errorf("%+v: still there", off)
		}
		b.in = intent.Intent{Exclude: []string{"iis:Orders"}}
		if s := b.after(time.Minute, "Orders"); !s.Written {
			t.Errorf("not back: %+v", s)
		}
	}
	// Not known any more: what is written stays.
	b.known = false
	if s := b.after(time.Minute, "Orders"); !s.Written {
		t.Errorf("%+v", s)
	}
}

// Variables the operator has set are theirs.
func TestTheirOTelVariables(t *testing.T) {
	b := newBench(t, "Orders")
	b.service("Orders", encode([]string{"OTEL_SERVICE_NAME=mine", "Otel_Exporter_Otlp_Traces_Endpoint=http://x"}))
	b.scm.facts.Machine = []Var{{varLogs, "otlp"}}
	b.scm.start("Orders")
	s := b.after(time.Minute, "Orders")
	want := []string{"OTEL_SERVICE_NAME=mine", "Otel_Exporter_Otlp_Traces_Endpoint=http://x", `JAVA_TOOL_OPTIONS="-javaagent:` + testJar + `"`, "OTEL_RESOURCE_ATTRIBUTES=windows.service.name=Orders"}
	if got := b.env("Orders"); !slices.Equal(got, want) || s.Service != "mine" || len(s.Notes) != 1 {
		t.Errorf("%q %+v", got, s)
	}
}

// Somebody else changes other variables of a traced service: no reason to
// write, and what was proved stays proved.
func TestTheirChangeIsNotAnswered(t *testing.T) {
	b := newBench(t, "Orders")
	b.after(time.Minute, "Orders")
	b.scm.svcs["Orders"].Env = encode(append([]string{"NEW=1"}, append(b.env("Orders"), "LAST=2")...))
	if s := b.after(time.Minute, "Orders"); !s.Written || b.scm.writes != 1 {
		t.Errorf("%d writes, %+v", b.scm.writes, s)
	}
	b.scm.facts.Machine = []Var{{varJava, "-Dserver"}}
	if b.after(time.Minute, "Orders"); b.scm.writes != 2 || !strings.HasPrefix(b.env("Orders")[2], "JAVA_TOOL_OPTIONS=-Dserver \"-javaagent:") {
		t.Errorf("a new option of the server: %d writes, %q", b.scm.writes, b.env("Orders"))
	}
	b.cfg.ServiceTracing.Services = nil
	if b.after(time.Minute, "Orders"); !slices.Equal(b.env("Orders"), []string{"NEW=1", "LAST=2"}) {
		t.Errorf("%q", b.env("Orders"))
	}
}

// The agent dies around a write, in every place it can.
func TestDiedInBetween(t *testing.T) {
	b := newBench(t, "Orders")
	before := encode([]string{"JAVA_TOOL_OPTIONS=-Xmx1g"})
	b.service("Orders", before)
	b.after(time.Minute, "Orders")
	written := b.scm.svcs["Orders"].Env
	st, _, _ := load(b.dir, "h", "WEB01")
	r := st.Services.at("Orders")
	put := func(change, next *Change, env Value) {
		b.scm.svcs["Orders"].Env = env
		r.Change, r.Next = change, next
		if err := save(b.dir, st); err != nil {
			t.Fatal(err)
		}
		b.fresh()
	}
	ch := r.Change
	back := &Change{After: before}
	for name, c := range map[string]struct {
		change, next *Change
		env          Value
	}{
		"before the first write": {nil, ch, before},
		"after the first write":  {nil, ch, written},
		"before taking back":     {ch, back, written},
		"after taking back":      {ch, back, before},
	} {
		put(c.change, c.next, c.env)
		b.cfg.ServiceTracing.Services = []string{"Orders"}
		if s := b.after(time.Second, "Orders"); !s.Written || !b.scm.svcs["Orders"].Env.equal(written) {
			t.Errorf("%s: %+v %q", name, s, b.env("Orders"))
		}
		put(c.change, c.next, c.env)
		b.cfg.ServiceTracing.Services = nil
		if b.after(time.Second, "Orders"); !b.scm.svcs["Orders"].Env.equal(before) {
			t.Errorf("%s, not wanted: %q", name, b.env("Orders"))
		}
	}
}

func TestStateLost(t *testing.T) {
	for _, damaged := range []bool{false, true} {
		b := newBench(t, "Orders")
		b.service("Orders", encode([]string{"JAVA_TOOL_OPTIONS=-Xmx1g", "A=1"}))
		b.after(time.Minute, "Orders")
		file := filepath.Join(b.dir, stateFile)
		if damaged {
			if err := os.WriteFile(file, []byte("{"), 0o600); err != nil {
				t.Fatal(err)
			}
			b.cfg.ServiceTracing.Services = nil
			b.after(time.Minute, "Orders")
		} else {
			if err := os.Remove(file); err != nil {
				t.Fatal(err)
			}
			if _, _, err := b.engine.TakeBackAll(context.Background()); err != nil {
				t.Fatal(err)
			}
		}
		if got := b.env("Orders"); !slices.Equal(got, []string{"JAVA_TOOL_OPTIONS=-Xmx1g", "A=1"}) {
			t.Errorf("damaged %v: %q", damaged, got)
		}
	}
}

func TestRemovedByHand(t *testing.T) {
	b := newBench(t, "Orders")
	b.after(time.Minute, "Orders")
	b.scm.svcs["Orders"].Env = encode([]string{"OTEL_LOGS_EXPORTER=none", "MINE=1"})
	b.want(b.after(time.Minute, "Orders"), tracing.TakenBack, "elle-silindi")
	if got := b.env("Orders"); !slices.Equal(got, []string{"MINE=1"}) {
		t.Errorf("%q", got)
	}
	b.want(b.after(time.Minute, "Orders"), tracing.TakenBack, "elle-silindi")
}

// disable and uninstall need no agent.yaml, and one service in the way does
// not hold up the others.
func TestTakeBackAll(t *testing.T) {
	b := newBench(t, "Orders", "Shop")
	b.service("Shop", Value{})
	b.after(time.Minute, "Orders")
	pid := b.scm.svcs["Orders"].PID
	b.cfg = nil
	b.scm.svcs["Shop"].Env = Value{Exists: true, Type: 1, Data: []byte{65, 0, 0, 0}}
	done, left, err := b.engine.TakeBackAll(context.Background())
	if err != nil || !slices.Equal(done, []string{"Orders"}) || len(left) != 1 || left[0].Service != "Shop" {
		t.Errorf("%q %+v %v", done, left, err)
	}
	if b.scm.svcs["Orders"].Env.Exists || b.scm.svcs["Orders"].PID != pid {
		t.Error("Orders is not what it was")
	}
	if done, left, err = New(b.engine.o).TakeBackAll(context.Background()); len(done) != 0 || len(left) != 1 || err != nil {
		t.Errorf("again: %q %+v %v", done, left, err)
	}
}

// A Java does not start with a file that is not there.
func TestJarGone(t *testing.T) {
	b := newBench(t, "Orders")
	b.after(time.Minute, "Orders")
	b.jar.err = errors.New("disk full")
	b.want(b.after(time.Minute, "Orders"), tracing.Failed, codeFile)
	if b.scm.svcs["Orders"].Env.Exists {
		t.Error("still points to the file")
	}
	b = newBench(t, "Orders")
	b.jar.err = errors.New("disk full")
	if b.want(b.after(time.Minute, "Orders"), tracing.Failed, codeFile); b.scm.writes != 0 {
		t.Error("written")
	}
}

func TestWriteFails(t *testing.T) {
	b := newBench(t, "Orders")
	b.scm.writeErr = errors.New("access denied")
	rep, err := b.engine.Reconcile(context.Background())
	if s, _ := rep.Service("Orders"); err == nil || s.State != tracing.Failed || s.Written {
		t.Errorf("%+v %v", s, err)
	}
	b.scm.writeErr = ErrChanged
	if _, err := b.engine.Reconcile(context.Background()); err == nil {
		t.Error("no error")
	}
	b.scm.writeErr = nil
	if s := b.after(time.Minute, "Orders"); !s.Written {
		t.Errorf("%+v", s)
	}
}

func TestVariablesDoNotArrive(t *testing.T) {
	b := newBench(t, "Orders")
	b.after(time.Minute, "Orders")
	b.scm.now = b.scm.now.Add(time.Minute)
	b.scm.stop("Orders", 0)
	b.scm.start("Orders")
	j := &b.scm.svcs["Orders"].Java[0]
	j.Env, j.Modules = nil, j.Modules[:1]
	b.want(b.after(2*time.Minute, "Orders"), tracing.Failed, "ulaşmadı")
	b.scm.noAgent = true
	b.scm.stop("Orders", 0)
	b.scm.start("Orders")
	b.want(b.after(2*time.Minute, "Orders"), tracing.Failed, "yüklenmedi")
}

// Look shows every Java service and why one could not be traced; it writes
// nothing.
func TestLook(t *testing.T) {
	b := newBench(t, "Orders", "Gone")
	b.service("Tomcat10", Value{})
	b.service("Own", encode([]string{`JAVA_TOOL_OPTIONS=-javaagent:C:\x.jar`}))
	b.service("Plain", Value{})
	b.scm.svcs["Plain"].Java = nil
	rep, err := b.engine.Look(context.Background())
	if err != nil || b.scm.writes != 0 || !slices.Equal(rep.Missing, []string{"Gone"}) || len(rep.Services) != 3 {
		t.Fatalf("%+v %v", rep, err)
	}
	tomcat, _ := rep.Service("tomcat10")
	if tomcat.State != tracing.NotTraced || tomcat.Service != "web01-tomcat10" || tomcat.Runtime != "Java 17.0.9" || tomcat.Selected {
		t.Errorf("%+v", tomcat)
	}
	if own, _ := rep.Service("Own"); own.Reason.Code != codeForeign {
		t.Errorf("%+v", own)
	}
}

// A server cloned from an image has the changes; what happened over there
// says nothing here.
func TestClonedServer(t *testing.T) {
	b := newBench(t, "Orders")
	b.after(time.Minute, "Orders")
	st, _, _ := load(b.dir, "h2", "WEB02")
	if r := st.Services.at("Orders"); !r.written() || r.Old != nil {
		t.Errorf("%+v", r)
	}
}

func TestParseEvent(t *testing.T) {
	e, err := parseEvent(`<Event xmlns='http://schemas.microsoft.com/win/2004/08/events/event'><System><Provider Name='Service Control Manager'/><EventID Qualifiers='49152'>7034</EventID><TimeCreated SystemTime='2026-12-28T10:00:00.1234567Z'/></System><EventData><Data Name='param1'>Orders Service</Data><Data Name='param2'>1</Data><Binary>4F00</Binary></EventData></Event>`)
	if err != nil || e.ID != evDiedNoHelp || !e.about(Service{Name: "Orders", Display: "orders service"}) || e.about(Service{Name: "Other", Display: "Other"}) || e.Time.IsZero() {
		t.Errorf("%+v %v", e, err)
	}
}

func TestMajor(t *testing.T) {
	for v, want := range map[string]int{"1.8.0_392": 8, "21.0.5": 21, "9": 9, "17-ea": 17, "": 0, "x": 0} {
		if major(v) != want {
			t.Errorf("%q: %d", v, major(v))
		}
	}
	if v := releaseVersion([]byte("IMPLEMENTOR=\"x\"\r\nJAVA_VERSION=\"17.0.9\"\r\n")); v != "17.0.9" {
		t.Error(v)
	}
}

func TestConfigSelects(t *testing.T) {
	var none *config.ServiceTracing
	if none.Any() || none.Selects("x") || none.ServiceName("x") != "" {
		t.Error("nil selects")
	}
}
