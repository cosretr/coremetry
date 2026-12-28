package tracing

import (
	"context"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/hostagent/internal/iispool"
	"github.com/cilcenk/coremetry/hostagent/internal/netasm"
	"github.com/cilcenk/coremetry/hostagent/internal/netasm/asmtest"
)

// SQL steps in the trace (docs/agent/iis-tracing-plan.md, "SQL adımları").
// Operator-reported: no SQL step in the trace of an application in IIS.

const sqlTextLine = "\n                    <add name=\"" + varSQLText + "\" value=\"true\" />"

// fromOlderAgent makes the server what an agent up to v0.10.2735 leaves: the
// pool runs with all of our variables but varSQLText.
func fromOlderAgent(t *testing.T, f *fakeIIS, pool string) {
	t.Helper()
	f.start(pool, true)
	round(t, f.engine())
	restart(f, pool)
	round(t, f.engine())
	if strings.Count(string(f.file), sqlTextLine) != 1 {
		t.Fatalf("%s", f.file)
	}
	strip := func(s string) string { return strings.Replace(s, sqlTextLine, "", 1) }
	f.file = []byte(strip(string(f.file)))
	s, _, err := load(f.dir, "id-"+f.host, f.host)
	if err != nil {
		t.Fatal(err)
	}
	c := s.Pools[iispool.Key(pool)].Change
	c.Vars = slices.DeleteFunc(c.Vars, func(v iispool.Var) bool { return v.Name == varSQLText })
	c.After = strip(c.After)
	if len(c.Vars) != 10 || c.Keep || c.After != iispool.Element(f.file, pool) {
		t.Fatalf("%+v", c)
	}
	if err := save(f.dir, s); err != nil {
		t.Fatal(err)
	}
}

// restart — somebody restarts the pool a while after the last round.
func restart(f *fakeIIS, pool string) {
	f.forward(time.Hour)
	f.start(pool, true)
	f.forward(time.Hour)
}

// The new agent finds pools that are traced already: the variable comes with
// the recycle setting, so nothing restarts (newIIS checks that at the end of
// every test), the running process keeps sending, and the way back still ends
// at the old bytes, or at the old settings when the state file is lost.
func TestUpgradeAddsTheSQLText(t *testing.T) {
	for _, pool := range []string{"OrdersPool", "Payments Api", "Calm"} {
		for _, lost := range []bool{false, true} { // the state file
			f := newIIS(t, pool)
			fromOlderAgent(t, f, pool)
			if lost {
				if err := os.Remove(filepath.Join(f.dir, stateFile)); err != nil {
					t.Fatal(err)
				}
			}
			pid := of(f.workers, pool)[0].PID
			f.forward(time.Hour)
			p := want(t, round(t, f.engine()), pool, Waiting, "yeniden-başlamadı")
			if x := f.pool(pool); !p.Written || x.Env[varSQLText] != "true" || !x.KeepOnChange || of(f.workers, pool)[0].PID != pid {
				t.Fatalf("%s, lost %v: %+v\n%s", pool, lost, p, f.file)
			}
			writes := f.replaced
			f.forward(time.Hour)
			if round(t, f.engine()); f.replaced != writes {
				t.Fatalf("%s: written again without a restart", pool)
			}
			restart(f, pool)
			round(t, f.engine())
			want(t, round(t, f.engine()), pool, Active, "")

			f.choose()
			round(t, f.engine())
			restart(f, pool)
			round(t, f.engine())
			if !lost {
				f.untouched(t)
			}
			// Without the old text the same settings may be written otherwise.
			if x, was := f.pool(pool), f.poolIn([]byte(iisConfig), pool); !maps.Equal(x.Env, was.Env) || x.KeepOnChange != was.KeepOnChange {
				t.Fatalf("%s: %+v, was %+v", pool, x, was)
			}
		}
	}
}

// The safety net covers the variable: three crashes take all of ours away.
func TestCrashesAfterTheUpgrade(t *testing.T) {
	f := newIIS(t, "OrdersPool")
	fromOlderAgent(t, f, "OrdersPool")
	round(t, f.engine())
	crashes(f, "OrdersPool", 3, time.Second)
	f.forward(time.Minute)
	want(t, round(t, f.engine()), "OrdersPool", TakenBack, "çöktü")
	if env := f.pool("OrdersPool").Env; len(env) > 0 {
		t.Fatalf("%v", env)
	}
	restart(f, "OrdersPool")
	round(t, f.engine())
	f.untouched(t)
}

// Whoever has set the variable keeps it, and is traced all the same.
func TestOwnSQLTextSettingStays(t *testing.T) {
	for _, value := range []string{"false", "true"} {
		for _, name := range []string{varSQLText, strings.ToLower(varSQLText)} {
			f := newIIS(t, "Payments Api")
			theirs := strings.Replace(iisConfig, `<add name="REGION" value="tr" />`, `<add name="`+name+`" value="`+value+`" />`, 1)
			f.file = []byte(theirs)
			f.start("Payments Api", true)
			round(t, f.engine())
			f.forward(time.Hour)
			restart(f, "Payments Api")
			want(t, round(t, f.engine()), "Payments Api", Active, "")
			if env := f.pool("Payments Api").Env; len(env) != 11 || env[name] != value {
				t.Fatalf("%v", env)
			}
			round(t, f.engine()) // the recycle setting has gone by now
			writes := f.replaced
			if round(t, f.engine()); f.replaced != writes {
				t.Fatal("written again")
			}
			if _, _, err := f.engine().TakeBackAll(context.Background(), nil); err != nil {
				t.Fatal(err)
			}
			restart(f, "Payments Api")
			if _, left, err := f.engine().TakeBackAll(context.Background(), nil); err != nil || len(left) > 0 || string(f.file) != theirs {
				t.Fatalf("%v %v\n%s", left, err, f.file)
			}
		}
	}
	// Switched off by hand after we wrote it.
	f := newIIS(t, "OrdersPool")
	f.start("OrdersPool", true)
	round(t, f.engine())
	f.file = []byte(strings.Replace(string(f.file), varSQLText+`" value="true"`, varSQLText+`" value="false"`, 1))
	for range 3 {
		f.forward(time.Hour)
		f.start("OrdersPool", true)
		round(t, f.engine())
	}
	want(t, round(t, f.engine()), "OrdersPool", Active, "")
	f.choose()
	f.forward(time.Hour)
	round(t, f.engine())
	if env := f.pool("OrdersPool").Env; len(env) != 1 || env[varSQLText] != "false" {
		t.Fatalf("%v", env)
	}
	// For the whole server.
	f = newIIS(t, "OrdersPool")
	f.facts.Env = []EnvSource{{"makine", []iispool.Var{{Name: varProfiler}, {Name: varSQLText, Value: "false"}}}}
	round(t, f.engine())
	if env := f.pool("OrdersPool").Env; len(env) != 10 || env[varSQLText] != "" {
		t.Fatalf("%v", env)
	}
}

// A traced pool that may not be changed without a restart goes on as it is.
func TestNoSQLTextAtThePriceOfARestart(t *testing.T) {
	f := newIIS(t, "OrdersPool")
	fromOlderAgent(t, f, "OrdersPool")
	f.file = []byte(strings.Replace(string(f.file), `<add name="OrdersPool">`, `<add name="OrdersPool">
                <recycling disallowRotationOnConfigChange="false" />`, 1))
	if !f.pool("OrdersPool").KeepRefused {
		t.Fatalf("%s", f.file)
	}
	before := string(f.file)
	want(t, round(t, f.engine()), "OrdersPool", Active, "")
	if string(f.file) != before {
		t.Fatalf("%s", f.file)
	}
}

func TestUnseenSQL(t *testing.T) {
	for major, seen := range map[uint16]bool{0: true, 1: true, 2: true, 3: false, 4: true, 5: true, 6: true} {
		if note := (AppFiles{SQLClient: netasm.Version{major, 1}}).unseenSQL(); (note == "") != seen {
			t.Errorf("%d: %q", major, note)
		}
	}
	d := t.TempDir()
	file := filepath.Join(d, "bin", "Microsoft.Data.SqlClient.dll")
	put := func(b []byte) AppFiles {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, b, 0o600); err != nil {
			t.Fatal(err)
		}
		a, err := inspect(d, Libs(testLibs).has)
		if err != nil || a.Libs != nil {
			t.Fatalf("%+v %v", a, err)
		}
		return a
	}
	if a := put(asmtest.File("Microsoft.Data.SqlClient", [4]uint16{3, 17}, asmtest.Key)); a.SQLClient != (netasm.Version{3, 17}) {
		t.Fatalf("%+v", a)
	}
	if a := put([]byte("damaged")); a.SQLClient != (netasm.Version{}) {
		t.Fatalf("%+v", a)
	}
}

// It is a note: the pool is chosen, written and traced like any other.
func TestUnseenSQLIsOnlyANote(t *testing.T) {
	f := newIIS(t, "OrdersPool")
	f.files[`C:\shop`] = AppFiles{Libs: old8(), SQLClient: netasm.Version{3, 17}}
	f.files[`C:\pay`] = AppFiles{SQLClient: netasm.Version{3}}
	p := want(t, round(t, f.engine()), "OrdersPool", Waiting, "çalışmıyor")
	if !p.Written || len(p.Notes) != 2 || !has(p.Notes[1], "Shop Site/ uygulaması Microsoft.Data.SqlClient 3.x", "SQL adımı çıkmaz") {
		t.Fatalf("%+v", p)
	}
	r, err := f.engine().Look(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if p := want(t, r, "OrdersPool", Waiting, "çalışmıyor"); len(p.Notes) != 2 {
		t.Fatalf("%q", p.Notes)
	}
	if p := want(t, r, "Payments Api", NotTraced, ""); len(p.Notes) != 1 || !has(p.Notes[0], "3.x") {
		t.Fatalf("%q", p.Notes)
	}
}
