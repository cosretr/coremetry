package intent

import (
	"bufio"
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
)

// contractDoc — the shared contract; the server tests read the same block,
// so both sides accept and reject exactly the same documents.
const contractDoc = "../../../docs/agent/opamp-server-design.md"

type docCase struct {
	Name string `json:"name"`
	OK   bool   `json:"ok"`
	Body string `json:"body"`
}

func contractCases(t *testing.T) []docCase {
	t.Helper()
	f, err := os.Open(contractDoc)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var out []docCase
	in := false
	sc := bufio.NewScanner(f)
	sc.Buffer(nil, 1<<20)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		switch {
		case line == "```intent-cases":
			in = true
		case in && line == "```":
			return out
		case in && line != "":
			var c docCase
			if err := json.Unmarshal([]byte(line), &c); err != nil {
				t.Fatalf("intent-cases line %q: %v", line, err)
			}
			out = append(out, c)
		}
	}
	t.Fatal("intent-cases block not found or not closed")
	return nil
}

func TestContractCases(t *testing.T) {
	cases := contractCases(t)
	if len(cases) < 30 {
		t.Fatalf("only %d contract cases", len(cases))
	}
	for _, c := range cases {
		t.Run(c.Name, func(t *testing.T) {
			_, err := Parse([]byte(c.Body))
			if (err == nil) != c.OK {
				t.Fatalf("ok = %v (%v), contract says %v\n%s", err == nil, err, c.OK, c.Body)
			}
		})
	}
}

// Agent-side hostile cases the shared block does not carry.
func TestParseHostile(t *testing.T) {
	many := func(n int, f string) string { return strings.Repeat(f, n) }
	for name, body := range map[string]string{
		"not utf-8":        "agent: \"\xff\"\n",
		"too big":          "agent: on\n# " + many(MaxDocBytes, "x"),
		"merge key":        "<<: {agent: on}\n",
		"custom tag":       "agent: !x on\n",
		"33 channels":      "receivers:\n  windowseventlog: [" + many(33, "C,") + "]\n",
		"501 excludes":     "exclude:\n" + many(501, "  - 'svc:a'\n"),
		"service name num": "service_names:\n  'svc:A': 5\n",
		"exclude null":     "exclude:\n",
		"receivers list":   "receivers: [iis]\n",
		"broken yaml":      "agent: [on\n",
		"proxy":            "agent: on\nproxy: http://x\n",
		"ca":               "agent: on\nca_file: /x\n",
		"opamp":            "opamp:\n  endpoint: wss://x/v1/opamp\n",
	} {
		if _, err := Parse([]byte(body)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func file(s string) File { return File{ContentType: ContentType, Body: []byte(s)} }

func TestParseMapMergesInKeyOrder(t *testing.T) {
	got, err := ParseMap(map[string]File{
		"80-host-x.yaml":  file("receivers:\n  windowseventlog: [Setup]\nexclude: ['svc:b']\n"),
		"10-base-a.yaml":  file("agent: off\ncollection_interval: 30s\nreceivers:\n  iis: on\n  hostmetrics: off\n  windowseventlog: [Application, System]\nexclude: ['svc:a', 'svc:c']\nservice_names: {'svc:a': one, 'svc:b': two}\n"),
		"40-fleet-w.yaml": file("agent: on\nreceivers:\n  iis: off\nservice_names: {'svc:b': three}\n"),
	})
	if err != nil {
		t.Fatal(err)
	}
	want := Intent{
		Agent: On, CollectionInterval: "30s",
		Receivers:    Receivers{HostMetrics: Off, IIS: Off, EventLogSet: true, EventLog: []string{"Setup"}},
		Exclude:      []string{"svc:b"},
		ServiceNames: map[string]string{"svc:a": "one", "svc:b": "three"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("merged\n %+v\nwant\n %+v", got, want)
	}
}

// One bad layer rejects everything; nothing is applied in part.
func TestParseMapRejects(t *testing.T) {
	good := file("agent: on\n")
	cases := map[string]struct {
		files map[string]File
		want  string
	}{
		"empty map":    {map[string]File{}, "empty"},
		"empty key":    {map[string]File{"": good}, "key"},
		"key shape":    {map[string]File{"base.yaml": good}, "key"},
		"key path":     {map[string]File{"10-../../x.yaml": good}, "key"},
		"content type": {map[string]File{"10-base-a.yaml": {ContentType: "text/yaml", Body: []byte("agent: on\n")}}, "content_type"},
		"one bad layer": {map[string]File{"10-base-a.yaml": good, "80-host-b.yaml": file("exporters: {}\n")},
			"80-host-b.yaml"},
	}
	for name, c := range cases {
		if _, err := ParseMap(c.files); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err = %v, want containing %q", name, err, c.want)
		}
	}
}

func TestInactive(t *testing.T) {
	in, err := Parse([]byte("agent: on\ninstrumentation: off\nexclude: ['iis:A']\nservice_names: {'proc:a': x, 'svc:a': x, 'iis:b': y}\n"))
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(in.Inactive(), ","); got != "service_names (proc:)" {
		t.Fatalf("inactive = %s", got)
	}
	if got := (Intent{Agent: Off, Instrumentation: Auto, Exclude: []string{"iis:A"}}).Inactive(); len(got) != 0 {
		t.Fatalf("inactive = %v", got)
	}
}

func TestPools(t *testing.T) {
	in := Intent{Exclude: []string{"iis:Orders", "iis:Team*", "svc:Billing"},
		ServiceNames: map[string]string{"iis:Shop": "exact", "iis:SHOP": "upper", "svc:Api": "no"}}
	for pool, off := range map[string]bool{"orders": true, "Orders2": false, "TEAM-a": true, "Billing": false} {
		if in.PoolOff(pool) != off {
			t.Errorf("%s: off = %v", pool, !off)
		}
	}
	for pool, want := range map[string]string{"Shop": "exact", "shop": "upper", "Api": ""} {
		if got := in.PoolServiceName(pool); got != want {
			t.Errorf("%s: %q, want %q", pool, got, want)
		}
	}
	if !(Intent{Instrumentation: Off}).PoolOff("x") || (Intent{Instrumentation: Auto}).PoolOff("x") {
		t.Error("instrumentation switch")
	}
	if !(Intent{Agent: Off, Instrumentation: Auto}).PoolOff("x") || (Intent{Agent: On}).PoolOff("x") {
		t.Error("agent switch")
	}
}

func TestNarrowed(t *testing.T) {
	in := Intent{Instrumentation: Auto, Exclude: []string{"iis:A"}, ServiceNames: map[string]string{"iis:C": "c"}}
	next := Intent{Exclude: []string{"iis:B"}, ServiceNames: map[string]string{"iis:C": "new"}, CollectionInterval: "1m"}
	got := in.Narrowed(next)
	if !got.PoolOff("a") || !got.PoolOff("b") || got.PoolOff("c") || got.PoolServiceName("C") != "c" || got.CollectionInterval != "" || in.PoolOff("b") {
		t.Errorf("%+v", got)
	}
	for _, off := range []Intent{{Instrumentation: Off}, {Agent: Off}} {
		if !in.Narrowed(off).PoolOff("c") {
			t.Errorf("%+v does not switch off", off)
		}
	}
	if off := (Intent{Instrumentation: Off}); !off.Narrowed(Intent{Agent: On, Instrumentation: Auto}).PoolOff("c") {
		t.Error("switched on")
	}
}

// The golden values were produced by the server's ConfigMapHash
// (internal/opamp/config_hash.go). They are the contract; do not regenerate
// them from this package.
func TestHashMatchesServerGolden(t *testing.T) {
	b, err := os.ReadFile("testdata/config-hash.golden.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name  string `json:"name"`
		Files map[string]struct {
			ContentType string `json:"content_type"`
			Body        string `json:"body"`
		} `json:"files"`
		Hash string `json:"hash"`
	}
	if err := json.Unmarshal(b, &cases); err != nil || len(cases) == 0 {
		t.Fatalf("golden: %v (%d cases)", err, len(cases))
	}
	for _, c := range cases {
		m := map[string]File{}
		for k, f := range c.Files {
			m[k] = File{ContentType: f.ContentType, Body: []byte(f.Body)}
		}
		if got := Hash(m); got != c.Hash {
			t.Errorf("%s: %s, want %s", c.Name, got, c.Hash)
		}
	}
}
