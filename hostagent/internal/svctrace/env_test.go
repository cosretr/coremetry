package svctrace

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

const (
	testRoot = `D:\Coremetry\Agent\java`
	testJar  = testRoot + `\2.34.0\opentelemetry-javaagent.jar`
)

var ours = []Var{{varService, "orders"}, {varEndpoint, "http://127.0.0.1:4318"}, {varProtocol, protocol}, {varLogs, "none"}, {varResource, serviceAttr + "Orders"}}

func list(t *testing.T, v Value) []string {
	t.Helper()
	es, err := v.entries()
	if err != nil {
		t.Fatal(err)
	}
	return es
}

// What was there comes back byte for byte, whatever its form.
func TestAddAndRemove(t *testing.T) {
	opt := javaOption(testJar)
	loose := encode([]string{"A=1"})
	loose.Data = loose.Data[:len(loose.Data)-2] // one NUL short: Windows takes it
	for name, c := range map[string]struct {
		before        Value
		machine, java string // JAVA_TOOL_OPTIONS afterwards
		own           bool
	}{
		"no value":                {Value{}, "", opt, false},
		"empty value":             {Value{Exists: true, Type: regMultiSZ, Data: []byte{0, 0}}, "", opt, false},
		"no data at all":          {Value{Exists: true, Type: regMultiSZ}, "", opt, false},
		"other variables":         {encode([]string{"REGION=tr", "=C:=C:\\x", "EMPTY=", "Ünlü=ğüş"}), "", opt, false},
		"one NUL short":           {loose, "", opt, false},
		"options of its own":      {encode([]string{"JAVA_TOOL_OPTIONS=-Xmx512m", "Z=1"}), "", "-Xmx512m " + opt, true},
		"other case, quoted path": {encode([]string{`Java_Tool_Options=-Dx="C:\Program Files\x y" `}), "-Dserver", `-Dx="C:\Program Files\x y"  ` + opt, true},
		"empty options":           {encode([]string{"JAVA_TOOL_OPTIONS="}), "-Dserver", opt, true},
		"options of the server":   {encode([]string{"A=1"}), "-Dserver=1", "-Dserver=1 " + opt, false},
	} {
		t.Run(name, func(t *testing.T) {
			ch, err := add(c.before, opt, c.machine, ours)
			if err != nil {
				t.Fatal(err)
			}
			es := list(t, ch.After)
			if got, _ := find(es, varJava); got != c.java || ch.Own != c.own {
				t.Errorf("options %q own %v", got, ch.Own)
			}
			for _, e := range list(t, c.before) {
				if n, _ := split(e); !strings.EqualFold(n, varJava) && !slices.Contains(es, e) {
					t.Errorf("lost %q", e)
				}
			}
			for _, v := range ours {
				if got, _ := find(es, v.Name); got != v.Value {
					t.Errorf("%s = %q", v.Name, got)
				}
			}
			if back, err := remove(ch.After, ch); err != nil || !back.equal(c.before) {
				t.Errorf("taken back: %+v %v, want %+v", back, err, c.before)
			}
			// Somebody adds a variable meanwhile: theirs stays, all of ours goes.
			back, err := remove(encode(append(slices.Clone(es), "NEW=1")), ch)
			if want := append(slices.Clone(list(t, c.before)), "NEW=1"); err != nil || !slices.Equal(list(t, back), want) {
				t.Errorf("after a change of theirs: %q %v, want %q", list(t, back), err, want)
			}
		})
	}
}

func TestRemoveKeepsTheirChanges(t *testing.T) {
	opt := javaOption(testJar)
	own, _ := add(encode([]string{"JAVA_TOOL_OPTIONS=-Xmx1g", "A=1"}), opt, "", ours)
	none, _ := add(Value{}, opt, "", ours)
	server, _ := add(Value{}, opt, "-Dserver", nil)
	for name, c := range map[string]struct {
		ch   Change
		now  []string
		want []string
	}{
		"options changed around ours":  {own, []string{"JAVA_TOOL_OPTIONS=-Xmx2g " + opt + " -Dnew", "A=1"}, []string{"JAVA_TOOL_OPTIONS=-Xmx2g -Dnew", "A=1"}},
		"their options before ours":    {none, []string{"JAVA_TOOL_OPTIONS=" + opt + " -Dnew"}, []string{"JAVA_TOOL_OPTIONS=-Dnew"}},
		"another service name":         {none, []string{"JAVA_TOOL_OPTIONS=" + opt, "OTEL_SERVICE_NAME=shop", "OTEL_LOGS_EXPORTER=none"}, []string{"OTEL_SERVICE_NAME=shop"}},
		"ours cut out by hand":         {own, []string{"JAVA_TOOL_OPTIONS=-Xmx1g", "A=1", "OTEL_LOGS_EXPORTER=none"}, []string{"JAVA_TOOL_OPTIONS=-Xmx1g", "A=1"}},
		"what came from the server":    {server, []string{"JAVA_TOOL_OPTIONS=-Dserver " + opt, "B=2"}, []string{"B=2"}},
		"theirs, not what we had read": {server, []string{"JAVA_TOOL_OPTIONS=-Dother " + opt}, []string{"JAVA_TOOL_OPTIONS=-Dother"}},
	} {
		got, err := remove(encode(c.now), c.ch)
		if err != nil || !slices.Equal(list(t, got), c.want) {
			t.Errorf("%s: %q %v, want %q", name, list(t, got), err, c.want)
		}
	}
	// Only ours was left, and the service had no value: none again.
	if got, err := remove(encode([]string{"JAVA_TOOL_OPTIONS=" + opt}), none); err != nil || got.Exists {
		t.Errorf("%+v %v", got, err)
	}
}

func TestUnreadableForms(t *testing.T) {
	gap := encode([]string{"A=1"})
	gap.Data = append(gap.Data, encode([]string{"B=2"}).Data...)
	for name, v := range map[string]Value{
		"REG_SZ":              {Exists: true, Type: 1, Data: encode([]string{"A=1"}).Data},
		"odd length":          {Exists: true, Type: regMultiSZ, Data: []byte{65, 0, 61}},
		"something after end": gap,
		"broken UTF-16":       {Exists: true, Type: regMultiSZ, Data: []byte{0, 0xd8, 65, 0, 0, 0, 0, 0}},
	} {
		if _, err := add(v, "x", "", nil); !errors.Is(err, errForm) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := add(encode([]string{"JAVA_TOOL_OPTIONS=a", "java_tool_options=b"}), "x", "", nil); err == nil {
		t.Error("two entries of the same name")
	}
}

func TestOurOption(t *testing.T) {
	old := `"-javaagent:d:\coremetry\agent\JAVA\1.0.0\opentelemetry-javaagent.jar"`
	for value, want := range map[string]string{
		"":                                     "",
		"-Xmx1g " + old + " -Dx":               old,
		`"-javaagent:C:\other.jar"`:            "",
		`"-javaagent:C:\o.jar" ` + old:         old,
		`"-javaagent:` + testRoot + `2\x.jar"`: "",
		`"-javaagent:` + testRoot + `\x.jar`:   "",
	} {
		if got := ourOption(value, testRoot); got != want {
			t.Errorf("%s: %q", value, got)
		}
	}
}

func TestClosed(t *testing.T) {
	for s, want := range map[string]bool{"": true, `-Da="x y"`: true, `-Da="it's"`: true, `-Da="x`: false, `-Da='x"y"`: false, `don't`: false} {
		if closed(s) != want {
			t.Errorf("%q", s)
		}
	}
}
