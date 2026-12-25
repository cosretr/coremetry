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
                <application path="/" applicationPool="orders" />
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
		{Name: "orders", Runtime: "v4.0", Sites: []string{"Shop"}, Env: map[string]string{}},
		{Name: "Payments Api", Runtime: "", Sites: []string{"Shop"}, Env: map[string]string{}},
		{Name: "legacy", Runtime: "v4.0", X86: true, Sites: []string{"Old"}, Env: map[string]string{"REGION": "a & b"}},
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
