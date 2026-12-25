package opamp

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
)

type intentCase struct {
	Name string `json:"name"`
	OK   bool   `json:"ok"`
	Body string `json:"body"`
}

// contractCases — S4'ün ortak vaka tablosu (ajan testi de aynı bloğu okur).
func contractCases(t *testing.T) []intentCase {
	t.Helper()
	b, err := os.ReadFile("../../docs/agent/opamp-server-design.md")
	if err != nil {
		t.Fatal(err)
	}
	_, rest, ok := strings.Cut(string(b), "```intent-cases\n")
	if !ok {
		t.Fatal("sözleşmede intent-cases bloğu yok")
	}
	block, _, _ := strings.Cut(rest, "```")
	var out []intentCase
	for _, l := range strings.Split(strings.TrimSpace(block), "\n") {
		var c intentCase
		if err := json.Unmarshal([]byte(l), &c); err != nil {
			t.Fatalf("%s: %v", l, err)
		}
		out = append(out, c)
	}
	if len(out) < 30 {
		t.Fatalf("yalnız %d vaka", len(out))
	}
	return out
}

func TestParseIntentContractCases(t *testing.T) {
	for _, c := range contractCases(t) {
		if _, err := ParseIntent([]byte(c.Body)); (err == nil) != c.OK {
			t.Errorf("%s: ok=%v beklenir, hata=%v", c.Name, c.OK, err)
		}
	}
}

func TestParseIntentLimits(t *testing.T) {
	if _, err := ParseIntent([]byte("agent: on\n#" + strings.Repeat("x", MaxIntentBytes))); err == nil {
		t.Error("64 KiB üstü geçti")
	}
	if _, err := ParseIntent([]byte("agent: on\xff\n")); err == nil {
		t.Error("UTF-8 olmayan geçti")
	}
	if _, err := ParseIntent([]byte("exclude: [" + strings.Repeat("'svc:a',", maxIntentProcesses+1) + "]\n")); err == nil {
		t.Error("500 üstü exclude geçti")
	}
}

// Yazılan belge okunanın aynısıdır, iki kez yazmak aynı baytı verir, on/off
// tırnaksız çıkar.
func TestRenderIntentRoundTrip(t *testing.T) {
	ch, ex, none := []string{"Application", "Microsoft-Windows-IIS/Operational"}, []string{"svc:Legacy*"}, []string{}
	for _, in := range []Intent{
		{Agent: "off"},
		{Agent: "on", Instrumentation: "auto", CollectionInterval: "30s",
			Receivers: &IntentReceivers{HostMetrics: "on", WindowsPerfCounters: "off", IIS: "on", WindowsEventLog: &ch},
			Exclude:   &ex, ServiceNames: map[string]string{"svc:B": "b", "iis:A": "a"}},
		{Receivers: &IntentReceivers{WindowsEventLog: &none}, Exclude: &none},
	} {
		b, err := RenderIntent(in)
		if err != nil {
			t.Fatal(err)
		}
		got, err := ParseIntent(b)
		if err != nil || !reflect.DeepEqual(got, in) {
			t.Fatalf("gidiş dönüş: %v\n%s\n%+v", err, b, got)
		}
		b2, _ := RenderIntent(in)
		if string(b) != string(b2) {
			t.Fatal("kanonik değil")
		}
		if strings.Contains(string(b), `"on"`) || strings.Contains(string(b), `"off"`) {
			t.Fatalf("on/off tırnaklı:\n%s", b)
		}
	}
	for _, in := range []Intent{{}, {Receivers: &IntentReceivers{}}, {Agent: "maybe"}, {CollectionInterval: "1s"}} {
		if b, err := RenderIntent(in); err == nil {
			t.Errorf("%+v geçti:\n%s", in, b)
		}
	}
	if b, err := RenderIntent(Intent{Agent: "on", Instrumentation: "auto"}); err != nil || string(b) != DefaultIntentBody {
		t.Errorf("varsayılan niyet: %v %q", err, b)
	}
}
