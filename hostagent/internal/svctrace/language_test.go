package svctrace

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/hostagent/internal/tracing"
)

// golden is the state file as v1.0.9 wrote it, when there was nothing but
// Java: testdata/<name>.json. A record without a kind is a Java one, and this
// program still writes the same bytes.
func golden(t *testing.T, b *bench, name string) {
	t.Helper()
	got, err := os.ReadFile(filepath.Join(b.dir, stateFile))
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join("testdata", name+".json")
	want, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	want = bytes.ReplaceAll(want, []byte("\r\n"), []byte("\n")) // git on Windows
	if !bytes.Equal(got, want) {
		t.Errorf("%s: the state is not what v1.0.9 wrote:\n%s", name, got)
	}
}

func TestJavaStateIsUnchanged(t *testing.T) {
	b := newBench(t, "Orders", "Shop")
	b.service("Orders", encode([]string{"JAVA_TOOL_OPTIONS=-Xmx512m", "REGION=tr"}))
	b.service("Shop", Value{})
	b.scm.facts.Machine = []Var{{varJava, "-Dserver=1"}}
	b.scm.start("Shop")
	b.after(time.Minute, "Orders")
	golden(t, b, "java-written")
	b.scm.now = b.scm.now.Add(time.Minute)
	b.scm.stop("Orders", 0)
	b.scm.event("Orders", evNoStart)
	b.scm.stop("Shop", 0)
	b.scm.start("Shop")
	b.after(proofTime+time.Second, "Orders")
	golden(t, b, "java-halted-and-proven")
}

// other is a language without an option: only variables of its own. Its
// processes are those with the version "other".
type other struct{ java }

const otherMark = "OTHER_PROFILER"

func (other) kind() Kind          { return "other" }
func (other) title() string       { return "Other" }
func (other) reads(n string) bool { return n == otherMark }
func (other) mark(world) string   { return otherMark + "=ours" }
func (other) change(_ world, before Value, vars []Var) (Change, error) {
	es, err := before.entries()
	c := Change{Kind: "other", Before: before, Vars: append([]Var{{otherMark, "ours"}}, vars...)}
	es = slices.Clone(es)
	for _, v := range c.Vars {
		es = append(es, v.Name+"="+v.Value)
	}
	c.After = encode(es)
	return c, err
}
func (other) strip(e string, _ Change) (string, bool) { return e, true }
func (other) mask(e string, _ Change) string          { return e }
func (other) holds(es []string, _ Change) bool        { return slices.Contains(es, otherMark+"=ours") }
func (o other) adopt(_ world, es []string) *Change {
	if !o.holds(es, Change{}) {
		return nil
	}
	return &Change{Kind: "other", Vars: append([]Var{{otherMark, "ours"}}, marked(es)...)}
}
func (other) processes(s Service, _ *Change) (out []running) {
	for _, j := range s.Java {
		if v, _ := find(j.Env, otherMark); j.Version == "other" {
			out = append(out, running{j.Started, v == "ours", v == "ours"})
		}
	}
	return out
}
func (o other) runs(_ world, s Service) bool {
	return slices.ContainsFunc(o.processes(s, nil), func(p running) bool { return p.ours })
}
func (other) knows(Service) bool                      { return false }
func (other) notes(world, Service) []string           { return nil }
func (other) foreign(world, Service) string           { return "" }
func (other) refuses(world, Service, []string) Reason { return Reason{} }
func (other) fits(world, Service, Change) Reason      { return Reason{} }

// notOther is Java beside it.
type notOther struct{ java }

func (notOther) processes(s Service, c *Change) []running {
	s.Java = slices.DeleteFunc(slices.Clone(s.Java), func(j JVM) bool { return j.Version == "other" })
	return java{}.processes(s, c)
}

func withOther(t *testing.T) {
	was := languages
	languages = []language{other{}, notOther{}}
	t.Cleanup(func() { languages = was })
}

// The engine writes, proves, guards and takes back a second language the same
// way, beside Java.
func TestSecondLanguage(t *testing.T) {
	withOther(t)
	b := newBench(t, "Orders", "Net")
	before := encode([]string{"REGION=tr", "JAVA_TOOL_OPTIONS=-Dnot-java"})
	b.service("Net", before)
	b.scm.version["Net"] = "other"
	b.scm.start("Net")
	restart := func() {
		b.scm.now = b.scm.now.Add(time.Minute)
		b.scm.stop("Net", 0)
		b.scm.start("Net")
	}
	b.want(b.after(time.Minute, "Net"), tracing.Waiting, "yeniden-başlamadı")
	if got := b.env("Net"); !slices.Equal(got[:3], []string{"REGION=tr", "JAVA_TOOL_OPTIONS=-Dnot-java", "OTHER_PROFILER=ours"}) || !slices.Contains(got, "OTEL_SERVICE_NAME=net") {
		t.Errorf("%q", got)
	}
	if got := b.env("Orders"); got[0] != `JAVA_TOOL_OPTIONS="-javaagent:`+testJar+`"` {
		t.Errorf("Java: %q", got)
	}
	b.after(time.Minute, "Net")
	if b.scm.writes != 2 {
		t.Errorf("%d writes", b.scm.writes)
	}
	restart()
	b.want(b.after(proofTime+time.Second, "Net"), tracing.Active, "")
	if st, _, _ := load(b.dir, "h", "WEB01"); !st.Services.at("Net").Proven || st.Services.at("Net").Change.Kind != "other" || st.Services.at("Orders").Change.Kind != KindJava {
		t.Errorf("%+v", st.Services)
	}

	// The books get lost: ours is found in the registry.
	if err := os.Remove(filepath.Join(b.dir, stateFile)); err != nil {
		t.Fatal(err)
	}
	if done, left, err := b.engine.TakeBackAll(context.Background()); len(done) != 2 || left != nil || err != nil {
		t.Errorf("%q %+v %v", done, left, err)
	}
	if !b.scm.svcs["Net"].Env.equal(before) || b.scm.svcs["Orders"].Env.Exists {
		t.Errorf("%q", b.env("Net"))
	}

	// A bad first start.
	b.fresh()
	b.after(time.Minute, "Net")
	restart()
	b.scm.now = b.scm.now.Add(3 * time.Second)
	b.scm.stop("Net", evDied)
	b.want(b.after(time.Second, "Net"), tracing.TakenBack, "çöktü")
	if !b.scm.svcs["Net"].Env.equal(before) {
		t.Errorf("%q", b.env("Net"))
	}
}

// An older agent on a server where a newer one wrote: what it does not know
// it does not judge, and never takes for Java.
func TestUnknownKind(t *testing.T) {
	setup := func(t *testing.T) (*bench, Value) {
		b := newBench(t, "Net")
		b.service("Net", encode([]string{"REGION=tr"}))
		t.Run("newer agent", func(t *testing.T) {
			withOther(t)
			b.scm.version["Net"] = "other"
			b.scm.start("Net")
			b.after(time.Minute, "Net")
		})
		b.fresh()
		return b, b.scm.svcs["Net"].Env
	}
	b, written := setup(t)
	s := b.after(time.Minute, "Net")
	b.want(s, tracing.Failed, codeKind)
	if !s.Written || !b.scm.svcs["Net"].Env.equal(written) {
		t.Errorf("touched: %+v %q", s, b.env("Net"))
	}
	b.cfg.ServiceTracing.Services = nil
	b.after(time.Minute, "Net")
	if got := b.env("Net"); !slices.Equal(got, []string{"REGION=tr"}) {
		t.Errorf("not taken back: %q", got)
	}

	// Changed by somebody else: this agent cannot tell the parts apart.
	b, written = setup(t)
	es, _ := written.entries()
	b.scm.svcs["Net"].Env = encode(append(slices.Clone(es), "NEW=1"))
	if done, left, err := b.engine.TakeBackAll(context.Background()); len(done) != 0 || len(left) != 1 || err != nil {
		t.Errorf("%q %+v %v", done, left, err)
	}

	// The newer agent died before its first write; nobody knows how far it got.
	b, _ = setup(t)
	st, _, _ := load(b.dir, "h", "WEB01")
	r := st.Services.at("Net")
	r.Change, r.Next = nil, r.Change
	if err := save(b.dir, st); err != nil {
		t.Fatal(err)
	}
	b.scm.svcs["Net"].Env = encode([]string{"REGION=tr"})
	b.want(b.after(time.Minute, "Net"), tracing.Failed, codeKind)
	if _, left, err := b.engine.TakeBackAll(context.Background()); len(left) != 1 || err != nil {
		t.Errorf("%+v %v", left, err)
	}
}

func TestOfServer(t *testing.T) {
	for name, want := range map[string]bool{"Java_Tool_Options": true, "otel_service_name": true, "OTEL": false, "PATH": false, "Cor_Profiler": true, "CORECLR_ENABLE_PROFILING": true, "DOTNET_STARTUP_HOOKS": true, "DOTNET_ROOT": false} {
		if ofServer(name) != want {
			t.Error(name)
		}
	}
}
