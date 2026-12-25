package iispool

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

const sample = "\xef\xbb\xbf" + `<?xml version="1.0" encoding="UTF-8"?>
<!-- <add name="orders"> in a comment -->
<configuration>
    <configSections>
        <sectionGroup name="system.applicationHost">
            <section name="applicationPools" />
        </sectionGroup>
    </configSections>
    <system.applicationHost>
        <applicationPools>
            <add name="orders" />
            <add name="Payments Api" managedRuntimeVersion="" autoStart="true">
                <processModel identityType="NetworkService" />
            </add>
            <add name="legacy" enable32BitAppOnWin64="true">
                <environmentVariables>
                    <add name="REGION" value="a &amp; b" />
                </environmentVariables>
                <recycling logEventOnRecycle="Time" />
            </add>
            <add name="empty"><environmentVariables /></add>
            <applicationPoolDefaults managedRuntimeVersion="v4.0">
                <processModel identityType="ApplicationPoolIdentity" />
            </applicationPoolDefaults>
        </applicationPools>
        <sites>
            <site name="Shop" id="1">
                <application path="/" applicationPool="orders">
                    <virtualDirectory path="/" physicalPath="%SystemDrive%\sites\shop" />
                    <virtualDirectory path="/img" physicalPath="D:\img" />
                </application>
                <application path="/pay" applicationPool="payments api" />
                <application path="/two" applicationPool="orders" />
            </site>
            <site name="Old" id="2">
                <application path="/" />
            </site>
            <applicationDefaults applicationPool="legacy" />
        </sites>
    </system.applicationHost>
    <location path="Shop"><system.webServer /></location>
</configuration>
`

var vars = []Var{{"COR_ENABLE_PROFILING", "1"}, {"OTEL_SERVICE_NAME", `a"b<c>&d`}}

func TestPools(t *testing.T) {
	got, defs, err := Pools([]byte(sample))
	if err != nil || defs {
		t.Fatalf("err=%v defaultsEnv=%v", err, defs)
	}
	want := []Pool{
		{Name: "orders", Runtime: "v4.0", Sites: []string{"Shop"}, Env: map[string]string{},
			Apps: []App{{"Shop", "/", `%SystemDrive%\sites\shop`}, {"Shop", "/two", ""}}},
		{Name: "Payments Api", Runtime: "", Sites: []string{"Shop"}, Env: map[string]string{}, Apps: []App{{"Shop", "/pay", ""}}},
		{Name: "legacy", Runtime: "v4.0", X86: true, Sites: []string{"Old"}, Env: map[string]string{"REGION": "a & b"},
			Apps: []App{{"Old", "/", ""}}},
		{Name: "empty", Runtime: "v4.0", Env: map[string]string{}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got  %+v\nwant %+v", got, want)
	}
	withDefs := strings.Replace(sample, `<processModel identityType="ApplicationPoolIdentity" />`,
		`<environmentVariables><add name="A" value="1" /></environmentVariables>`, 1)
	if _, defs, err = Pools([]byte(withDefs)); err != nil || !defs {
		t.Fatalf("variables in the pool defaults not seen: %v %v", defs, err)
	}
	for _, bad := range []string{"", "<a/>", "<configuration>"} {
		if _, _, err := Pools([]byte(bad)); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

// Every pool shape, both line ends: added, then taken back byte for byte.
func TestAddThenRemoveIsByteForByte(t *testing.T) {
	for _, src := range []string{sample, strings.ReplaceAll(sample, "\n", "\r\n")} {
		for _, keep := range []bool{false, true} {
			for _, pool := range []string{"orders", "payments api", "legacy", "empty"} {
				out, c, err := Add([]byte(src), pool, vars, keep)
				if err != nil {
					t.Fatalf("%s: %v", pool, err)
				}
				if strings.Contains(src, "\r\n") && strings.Count(string(out), "\n") != strings.Count(string(out), "\r\n") {
					t.Errorf("%s: mixed line ends", pool)
				}
				ps, _, err := Pools(out)
				if err != nil {
					t.Fatal(err)
				}
				before, _, _ := Pools([]byte(src))
				for i, p := range ps {
					if !strings.EqualFold(p.Name, pool) {
						if !reflect.DeepEqual(p, before[i]) {
							t.Errorf("adding to %s changed %s", pool, p.Name)
						}
						continue
					}
					for _, v := range vars {
						if p.Env[v.Name] != v.Value {
							t.Errorf("%s: %s = %q", pool, v.Name, p.Env[v.Name])
						}
					}
					if p.KeepOnChange != keep || len(p.Env) != len(before[i].Env)+len(vars) {
						t.Errorf("%s: %+v", pool, p)
					}
				}
				back, err := Remove(out, c)
				if err != nil || string(back) != src {
					t.Errorf("%s keep=%v: not restored (%v)\n%s", pool, keep, err, back)
				}
			}
		}
	}
}

// The recycle setting goes first, the variables later: still byte for byte.
func TestReleaseThenRemove(t *testing.T) {
	for _, pool := range []string{"orders", "payments api", "legacy", "empty"} {
		for _, vs := range [][]Var{vars, nil} {
			out, c, err := Add([]byte(sample), pool, vs, true)
			if err != nil || !c.Keep {
				t.Fatalf("%s: %v %+v", pool, err, c)
			}
			free, c2, err := Release(out, c)
			if err != nil || c2.Keep || c2.After != Element(free, pool) {
				t.Fatalf("%s: %v %+v", pool, err, c2)
			}
			want, _, err := Add([]byte(sample), pool, vs, false)
			if err != nil {
				t.Fatal(err)
			}
			if vs != nil && string(free) != string(want) {
				t.Errorf("%s: after the release\n%s", pool, free)
			}
			held, c3, err := Guard(free, c2)
			if err != nil || !c3.Keep || c3.After != Element(held, pool) {
				t.Fatalf("%s: %v %+v", pool, err, c3)
			}
			if again, c4, err := Guard(held, c3); err != nil || string(again) != string(held) || !reflect.DeepEqual(c3, c4) {
				t.Fatalf("%s: %v %+v\n%s", pool, err, c4, again)
			}
			if back, err := Remove(held, c3); err != nil || string(back) != sample {
				t.Errorf("%s: not restored from the guarded text (%v)\n%s", pool, err, back)
			}
			if back, err := Remove(free, c2); err != nil || string(back) != sample {
				t.Errorf("%s: not restored (%v)\n%s", pool, err, back)
			}
		}
	}
	// somebody edited the pool in between
	out, c, _ := Add([]byte(sample), "orders", vars, true)
	edited := strings.Replace(string(out), "<recycling disallow", "<recycling logEventOnRecycle=\"Time\" disallow", 1)
	free, c, err := Release([]byte(edited), c)
	if err != nil || strings.Contains(string(free), "disallow") || !strings.Contains(string(free), `<recycling logEventOnRecycle="Time" />`) {
		t.Fatalf("%v\n%s", err, free)
	}
	held, c, err := Guard(free, c)
	if err != nil || !c.Keep || !strings.Contains(string(held), keepAttr) {
		t.Fatalf("%v\n%s", err, held)
	}
	back, err := Remove(held, c)
	if err != nil || strings.Contains(string(back), "disallow") || !strings.Contains(string(back), "logEventOnRecycle=\"Time\"") {
		t.Fatalf("%v\n%s", err, back)
	}
	back, err = Remove(free, c)
	if err != nil || strings.Contains(string(back), "COR_") || !strings.Contains(string(back), "logEventOnRecycle=\"Time\"") {
		t.Fatalf("%v\n%s", err, back)
	}
}

// Entries behind a <clear /> count, entries in front of it do not. And what
// is not ours stays.
func TestClearInTheList(t *testing.T) {
	src := strings.Replace(sample, `<environmentVariables />`, `<environmentVariables><clear /></environmentVariables>`, 1)
	out, c, err := Add([]byte(src), "empty", vars, false)
	if err != nil || strings.Index(string(out), "<clear />") > strings.Index(string(out), "COR_ENABLE") {
		t.Fatalf("%v\n%s", err, out)
	}
	c.After = "" // as if edited
	if back, err := Remove(out, c); err != nil || string(back) != src {
		t.Fatalf("%v\n%s", err, back)
	}
}

func TestKeyMatchesLikeIIS(t *testing.T) {
	for _, c := range []struct {
		a, b string
		same bool
	}{{"Orders", "oRDERS", true}, {"ŞUBE", "şube", true}, {"İade", "iade", false}, {"ı", "i", false}} {
		if (Key(c.a) == Key(c.b)) != c.same || strings.EqualFold(c.a, c.b) != c.same {
			t.Errorf("%q / %q", c.a, c.b)
		}
	}
}

func TestDefaultsAndRefusal(t *testing.T) {
	src := strings.Replace(strings.Replace(sample, ` managedRuntimeVersion="v4.0"`, "", 1),
		`logEventOnRecycle="Time"`, `disallowRotationOnConfigChange="False"`, 1)
	ps, _, err := Pools([]byte(src))
	if err != nil || ps[0].Runtime == "v4.0" || !ps[2].KeepRefused || ps[0].KeepRefused {
		t.Fatalf("%v %+v", err, ps)
	}
}

func TestAddRefuses(t *testing.T) {
	if _, _, err := Add([]byte(sample), "nope", vars, false); !errors.Is(err, ErrNoPool) {
		t.Errorf("missing pool: %v", err)
	}
	if _, _, err := Add([]byte(sample), "legacy", []Var{{"region", "x"}}, false); !errors.Is(err, ErrTaken) {
		t.Errorf("a variable that is there: %v", err)
	}
	no := strings.Replace(sample, `logEventOnRecycle="Time"`, `disallowRotationOnConfigChange="false"`, 1)
	if _, _, err := Add([]byte(no), "legacy", vars, true); !errors.Is(err, ErrTaken) {
		t.Errorf("an explicit false: %v", err)
	}
	if _, _, err := Guard([]byte(no), Change{Pool: "legacy"}); !errors.Is(err, ErrTaken) {
		t.Errorf("guard over an explicit false: %v", err)
	}
}

// Somebody edited the pool after us: their part stays, ours goes.
func TestRemoveAfterAnEdit(t *testing.T) {
	out, c, err := Add([]byte(sample), "orders", vars, true)
	if err != nil {
		t.Fatal(err)
	}
	const open = "\n            <add name=\"orders\">" // not the one in the comment
	if !strings.Contains(string(out), open) {
		t.Fatalf("got %s", out)
	}
	edited := strings.Replace(string(out), open, "\n            <add name=\"orders\" autoStart=\"true\">", 1)
	back, err := Remove([]byte(edited), c)
	if err != nil {
		t.Fatal(err)
	}
	if s := string(back); strings.Contains(s, "COR_ENABLE") || strings.Contains(s, "OTEL_") ||
		strings.Contains(s, "disallow") || !strings.Contains(s, `<add name="orders" autoStart="true">`) {
		t.Fatalf("got %s", s)
	}
	// their own variable, and our variable with their value
	edited = strings.Replace(string(out), `<add name="COR_ENABLE_PROFILING" value="1" />`,
		`<add name="COR_ENABLE_PROFILING" value="0" /><add name="MINE" value="x" />`, 1)
	if back, err = Remove([]byte(edited), c); err != nil {
		t.Fatal(err)
	}
	ps, _, err := Pools(back)
	if err != nil || !reflect.DeepEqual(ps[0].Env, map[string]string{"COR_ENABLE_PROFILING": "0", "MINE": "x"}) {
		t.Fatalf("env = %v (%v)", ps[0].Env, err)
	}
	if _, err := Remove([]byte(strings.Replace(string(out), open, "\n            <add name=\"gone\">", 1)), c); !errors.Is(err, ErrNoPool) {
		t.Errorf("a deleted pool: %v", err)
	}
}
