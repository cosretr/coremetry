package collectorcfg

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/cilcenk/coremetry/hostagent/internal/config"
)

var update = flag.Bool("update", false, "rewrite golden files")

const sample = `
gateway:
  endpoint: otel-gateway.example.internal:4317
  ca_file: C:\ProgramData\Coremetry\Agent\ca.pem
  proxy: http://proxy.example.internal:8080
environment: prep
service_namespace: payments
collector:
  path: C:\Program Files\OpenTelemetry Collector\otelcol-contrib.exe
log_dir: C:\ProgramData\Coremetry\Agent\logs
state_dir: C:\ProgramData\Coremetry\Agent\state
`

func mustCfg(t *testing.T, y string) *config.Config {
	t.Helper()
	c, err := config.Parse([]byte(y), "/base")
	if err != nil {
		t.Fatal(err)
	}
	c.Receivers.Logs = config.LogsOn // the default is off: TestRenderLogsOff
	return c
}

// receivers.logs is off unless the file says so (operator 2026-12-25): no
// event log, no application logs, everything else unchanged. A channel list
// set in Coremetry still counts. The selected events (receivers.events) are on
// by default, for the channels that are not read as a whole; "no event log"
// from Coremetry takes them away too.
func TestRenderLogsOff(t *testing.T) {
	embedded := strings.Replace(sample, "collector:\n  path: C:\\Program Files\\OpenTelemetry Collector\\otelcol-contrib.exe\n", "", 1)
	for _, c := range []struct {
		name, add string
		channels  []string
		receivers string // keys() order
		logs      string // receivers of the logs pipeline, "" = no pipeline
	}{
		{"default", "", nil, "hostmetrics windowsperfcounters otlp windowseventlog/coremetry_events", "windowseventlog/coremetry_events"},
		{"off", "receivers:\n  logs: off\n", nil, "hostmetrics windowsperfcounters otlp windowseventlog/coremetry_events", "windowseventlog/coremetry_events"},
		{"events off", "receivers:\n  events: off\n", nil, "hostmetrics windowsperfcounters otlp", ""},
		{"no event log from Coremetry", "", []string{}, "hostmetrics windowsperfcounters otlp", ""},
		{"on", "receivers:\n  logs: on\n", nil, "hostmetrics windowsperfcounters otlp windowseventlog/application windowseventlog/system",
			"windowseventlog/application windowseventlog/system otlp"},
		{"channel from Coremetry", "", []string{"System"}, "hostmetrics windowsperfcounters otlp windowseventlog/coremetry_events windowseventlog/system",
			"windowseventlog/system windowseventlog/coremetry_events"},
		{"both channels from Coremetry", "", []string{"system", "APPLICATION"}, "hostmetrics windowsperfcounters otlp windowseventlog/application windowseventlog/system",
			"windowseventlog/system windowseventlog/application"},
	} {
		t.Run(c.name, func(t *testing.T) {
			cfg, err := config.Parse([]byte(embedded+c.add), "/base")
			if err != nil {
				t.Fatal(err)
			}
			doc := render(t, Input{Cfg: cfg, Channels: c.channels})
			if got := keys(doc["receivers"]); got != c.receivers {
				t.Errorf("receivers %q, want %q", got, c.receivers)
			}
			got := ""
			if v, ok := dig(doc, "service", "pipelines", "logs", "receivers"); ok {
				for _, r := range v.([]any) {
					got = strings.TrimSpace(got + " " + r.(string))
				}
			}
			if got != c.logs {
				t.Errorf("logs pipeline %q, want %q", got, c.logs)
			}
			for _, p := range []string{"metrics", "traces"} {
				if _, ok := dig(doc, "service", "pipelines", p); !ok {
					t.Errorf("no %s pipeline", p)
				}
			}
			if _, ok := dig(doc, "extensions", "file_storage"); ok != (c.logs != "") {
				t.Errorf("event log positions rendered = %v", ok)
			}
		})
	}
}

// The state of the Windows services comes with the built-in Collector, at most
// once a minute, and goes with the Windows counters when Coremetry switches
// those off.
func TestRenderServices(t *testing.T) {
	embedded := strings.Replace(sample, "collector:\n  path: C:\\Program Files\\OpenTelemetry Collector\\otelcol-contrib.exe\n", "", 1)
	for name, c := range map[string]struct {
		yaml string
		in   Input
		want string // collection_interval, "" = not collected
	}{
		"default":               {embedded, Input{}, "60s"},
		"every 10 s":            {embedded + "receivers:\n  collection_interval: 10s\n", Input{}, "1m0s"},
		"every 5 m":             {embedded + "receivers:\n  collection_interval: 5m\n", Input{}, "5m"},
		"off here":              {embedded + "receivers:\n  services: off\n", Input{}, ""},
		"counters off remotely": {embedded, Input{PerfCountersOff: true}, ""},
		"otelcol-contrib":       {sample, Input{}, ""},
	} {
		cfg, err := config.Parse([]byte(c.yaml), "/base")
		if err != nil {
			t.Fatal(name, err)
		}
		c.in.Cfg = cfg
		doc := render(t, c.in)
		got, _ := dig(doc, "receivers", ServicesReceiver, "collection_interval")
		if s, _ := got.(string); s != c.want {
			t.Errorf("%s: %q, want %q", name, s, c.want)
		}
		pipe, _ := dig(doc, "service", "pipelines", "metrics", "receivers")
		if in := strings.Contains(fmt.Sprint(pipe), ServicesReceiver); in != (c.want != "") {
			t.Errorf("%s: in the metrics pipeline %v", name, in)
		}
	}
	if _, err := config.Parse([]byte(embedded+"receivers:\n  services: maybe\n"), "/base"); err == nil {
		t.Error("services: maybe was accepted")
	}
}

// TestRenderGolden pins the full sample Collector config (with IIS) —
// testdata/collector-iis.golden.yaml is the reviewable example.
func TestRenderGolden(t *testing.T) {
	b, sum, err := Render(Input{Cfg: mustCfg(t, sample), IIS: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(sum) != 64 {
		t.Fatalf("hash %q", sum)
	}
	golden := filepath.Join("testdata", "collector-iis.golden.yaml")
	if *update {
		if err := os.WriteFile(golden, b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}
	if string(want) != string(b) {
		t.Fatalf("golden mismatch (go test ./internal/collectorcfg -update)\n%s", b)
	}
	// Deterministic: same input → same hash.
	_, sum2, _ := Render(Input{Cfg: mustCfg(t, sample), IIS: true})
	if sum != sum2 {
		t.Fatal("render is not deterministic")
	}
}

// The connections (receivers.connections) are off by default, and the config is
// then byte for byte the one from before they existed: the golden file was
// written by that version. On, they are read at most once a minute, and only
// where the Windows services are.
func TestRenderConnections(t *testing.T) {
	embedded := strings.Replace(sample, "collector:\n  path: C:\\Program Files\\OpenTelemetry Collector\\otelcol-contrib.exe\n", "", 1)
	out := func(y string, in Input) string {
		t.Helper()
		cfg, err := config.Parse([]byte(y), "/base")
		if err != nil {
			t.Fatal(err)
		}
		in.Cfg, in.IIS, in.Host = cfg, true, Host{Name: "APP-01", ID: "guid-1", OSType: "windows"}
		b, _, err := Render(in)
		if err != nil {
			t.Fatal(err)
		}
		return strings.ReplaceAll(string(b), `\state/`, `\state\`) // filepath.Join differs between systems
	}
	golden := filepath.Join("testdata", "collector-builtin.golden.yaml")
	if *update {
		if err := os.WriteFile(golden, []byte(out(embedded, Input{})), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}
	if got := out(embedded, Input{}); got != string(want) {
		t.Errorf("not what it was before:\n%s", got)
	}
	const on = "receivers:\n  connections: on\n"
	for name, c := range map[string]struct {
		off, yaml string
		in        Input
	}{
		"off here":              {embedded, embedded + "receivers:\n  connections: off\n", Input{}},
		"counters off remotely": {embedded, embedded + on, Input{PerfCountersOff: true}},
		"otelcol-contrib":       {sample, sample + on, Input{}},
	} {
		if out(c.off, c.in) != out(c.yaml, c.in) {
			t.Errorf("%s: the config is another one", name)
		}
	}
	for interval, want := range map[string]string{"60s": "60s", "10s": "1m0s", "5m": "5m"} {
		var doc map[string]any
		if err := yaml.Unmarshal([]byte(out(embedded+on+"  collection_interval: "+interval+"\n", Input{})), &doc); err != nil {
			t.Fatal(err)
		}
		if got, _ := dig(doc, "receivers", ConnectionsReceiver, "collection_interval"); got != want {
			t.Errorf("every %s: %v, want %s", interval, got, want)
		}
		if pipe, _ := dig(doc, "service", "pipelines", "metrics", "receivers"); !strings.Contains(fmt.Sprint(pipe), ConnectionsReceiver) {
			t.Errorf("not in the metrics pipeline: %v", pipe)
		}
	}
	if _, err := config.Parse([]byte(embedded+"receivers:\n  connections: maybe\n"), "/base"); err == nil {
		t.Error("connections: maybe was accepted")
	}
}

// Without collector.path the built-in Collector runs: host attributes are
// written by the agent, nothing refers to a component it does not have.
func TestRenderEmbedded(t *testing.T) {
	y := strings.Replace(sample, "collector:\n  path: C:\\Program Files\\OpenTelemetry Collector\\otelcol-contrib.exe\n", "", 1)
	render := func(y string, h Host) (string, map[string]string) {
		b, _, err := Render(Input{Cfg: mustCfg(t, y), IIS: true, Host: h})
		if err != nil {
			t.Fatal(err)
		}
		var doc map[string]any
		if err := yaml.Unmarshal(b, &doc); err != nil {
			t.Fatal(err)
		}
		attrs, _ := dig(doc, "processors", "resource", "attributes")
		got := map[string]string{}
		for _, a := range attrs.([]any) {
			am := a.(map[string]any)
			if got[am["key"].(string)] != "" {
				t.Errorf("%v twice", am["key"])
			}
			got[am["key"].(string)] = am["value"].(string)
		}
		return string(b), got
	}
	h := Host{Name: "APP-01", ID: "guid-1", OSType: "windows"}
	out, got := render(y, h)
	if strings.Contains(out, "resourcedetection") {
		t.Error("resourcedetection rendered for the built-in Collector")
	}
	if got["service.name"] != "APP-01" {
		t.Errorf("service.name %q, want the server's name", got["service.name"])
	}
	if got["host.name"] != "APP-01" || got["host.id"] != "guid-1" || got["os.type"] != "windows" || got["deployment.environment.name"] != "prep" {
		t.Errorf("attrs %v", got)
	}
	if _, got = render(y+"host_name: web-01\n", Host{Name: "APP-01", OSType: "windows"}); got["host.name"] != "web-01" || got["service.name"] != "web-01" {
		t.Errorf("host_name ignored: %v", got)
	} else if _, ok := got["host.id"]; ok {
		t.Error("unknown host.id rendered")
	}
	if _, got = render(y+"host_name: web-01\nservice_name: orders-web\n", Host{Name: "APP-01"}); got["service.name"] != "orders-web" || got["host.name"] != "web-01" {
		t.Errorf("service_name: %v", got)
	}
}

func TestRenderShape(t *testing.T) {
	cases := []struct {
		name  string
		yaml  string
		iis   bool
		check func(t *testing.T, doc map[string]any)
	}{
		{"no iis", sample, false, func(t *testing.T, doc map[string]any) {
			if _, ok := dig(doc, "receivers", "iis"); ok {
				t.Error("iis receiver rendered without IIS")
			}
			recv, _ := dig(doc, "service", "pipelines", "metrics", "receivers")
			if len(recv.([]any)) != 3 { // hostmetrics, perf counters, otlp
				t.Errorf("metrics receivers %v", recv)
			}
		}},
		{"iis", sample, true, func(t *testing.T, doc map[string]any) {
			recv, _ := dig(doc, "service", "pipelines", "metrics", "receivers")
			if len(recv.([]any)) != 4 { // + iis
				t.Errorf("metrics receivers %v", recv)
			}
		}},
		{"http exporter", strings.Replace(strings.Replace(sample, "otel-gateway.example.internal:4317", "https://otel-gateway.example.internal:4318", 1), "gateway:\n", "gateway:\n  protocol: http\n", 1), false, func(t *testing.T, doc map[string]any) {
			if _, ok := dig(doc, "exporters", "otlphttp/gateway", "endpoint"); !ok {
				t.Error("otlphttp exporter missing")
			}
		}},
		{"host override + no namespace", strings.Replace(sample, "service_namespace: payments", "host_name: app-host-01", 1), false, func(t *testing.T, doc map[string]any) {
			attrs, _ := dig(doc, "processors", "resource", "attributes")
			got := map[string]string{}
			for _, a := range attrs.([]any) {
				am := a.(map[string]any)
				got[am["key"].(string)] = am["value"].(string)
			}
			if got["host.name"] != "app-host-01" || got["deployment.environment.name"] != "prep" {
				t.Errorf("attrs %v", got)
			}
			for _, k := range []string{"service.namespace", "ug_team", "sy_team"} {
				if _, ok := got[k]; ok {
					t.Errorf("empty %s rendered", k)
				}
			}
		}},
		{"teams", sample + "ug_team: Payments Dev\nsy_team: Web Ops\n", false, func(t *testing.T, doc map[string]any) {
			attrs, _ := dig(doc, "processors", "resource", "attributes")
			got := map[string]string{}
			for _, a := range attrs.([]any) {
				am := a.(map[string]any)
				got[am["key"].(string)] = am["value"].(string) + "/" + am["action"].(string)
			}
			// insert: an application's own team stays.
			if got["ug_team"] != "Payments Dev/insert" || got["sy_team"] != "Web Ops/insert" {
				t.Errorf("attrs %v", got)
			}
		}},
		{"otlp off", sample + "receivers:\n  otlp: \"off\"\n", false, func(t *testing.T, doc map[string]any) {
			if _, ok := dig(doc, "receivers", "otlp"); ok {
				t.Error("otlp receiver rendered while off")
			}
			if _, ok := dig(doc, "service", "pipelines", "traces"); ok {
				t.Error("traces pipeline rendered while otlp off")
			}
		}},
		{"otlp custom ports, localhost only", sample + "receivers:\n  otlp_grpc_port: 14317\n  otlp_http_port: 14318\n", false, func(t *testing.T, doc map[string]any) {
			g, _ := dig(doc, "receivers", "otlp", "protocols", "grpc", "endpoint")
			h, _ := dig(doc, "receivers", "otlp", "protocols", "http", "endpoint")
			if g != "127.0.0.1:14317" || h != "127.0.0.1:14318" {
				t.Errorf("otlp endpoints %v %v", g, h)
			}
			tr, ok := dig(doc, "service", "pipelines", "traces", "receivers")
			if !ok || len(tr.([]any)) != 1 || tr.([]any)[0] != "otlp" {
				t.Errorf("traces receivers %v", tr)
			}
		}},
		{"insecure lab", strings.Replace(sample, `  ca_file: C:\ProgramData\Coremetry\Agent\ca.pem`, "  insecure: true", 1), false, func(t *testing.T, doc map[string]any) {
			v, _ := dig(doc, "exporters", "otlp/gateway", "tls", "insecure")
			if v != true {
				t.Errorf("tls.insecure %v", v)
			}
			if _, ok := dig(doc, "exporters", "otlp/gateway", "tls", "ca_file"); ok {
				t.Error("ca_file rendered for insecure")
			}
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			b, _, err := Render(Input{Cfg: mustCfg(t, c.yaml), IIS: c.iis})
			if err != nil {
				t.Fatal(err)
			}
			var doc map[string]any
			if err := yaml.Unmarshal(b, &doc); err != nil {
				t.Fatal(err)
			}
			// Invariants for every render.
			for _, p := range []string{"metrics", "logs"} {
				procs, _ := dig(doc, "service", "pipelines", p, "processors")
				if ps := procs.([]any); len(ps) == 0 || ps[0] != "memory_limiter" {
					t.Errorf("%s: memory_limiter must be first: %v", p, procs)
				}
			}
			logs, _ := dig(doc, "service", "pipelines", "logs", "receivers")
			if ls := logs.([]any); ls[0] != "windowseventlog/application" || ls[1] != "windowseventlog/system" {
				t.Errorf("event log receivers %v", logs)
			}
			c.check(t, doc)
		})
	}
}

func dig(doc map[string]any, path ...string) (any, bool) {
	var cur any = doc
	for _, p := range path {
		mm, ok := cur.(map[string]any)
		if !ok {
			return nil, false
		}
		if cur, ok = mm[p]; !ok {
			return nil, false
		}
	}
	return cur, true
}

// Positions of the event log channels: the built-in Collector only. For an
// installed otelcol-contrib the golden file pins that nothing changed.
func TestRenderEventLogPositions(t *testing.T) {
	embedded := strings.Replace(sample, "collector:\n  path: C:\\Program Files\\OpenTelemetry Collector\\otelcol-contrib.exe\n", "", 1)
	for _, c := range []struct {
		name     string
		yaml     string
		channels []string
		want     []string // receivers that keep their position
	}{
		{"built-in", embedded, nil, []string{"windowseventlog/application", "windowseventlog/system"}},
		{"built-in, one channel", embedded, []string{"Setup"}, []string{"windowseventlog/setup"}},
		{"built-in, no event log", embedded, []string{}, nil},
		{"collector.path", sample, nil, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			cfg := mustCfg(t, c.yaml)
			b, _, err := Render(Input{Cfg: cfg, Channels: c.channels})
			if err != nil {
				t.Fatal(err)
			}
			var doc map[string]any
			if err := yaml.Unmarshal(b, &doc); err != nil {
				t.Fatal(err)
			}
			for _, id := range c.want {
				if v, _ := dig(doc, "receivers", id, "storage"); v != "file_storage" {
					t.Errorf("%s storage %v", id, v)
				}
				if v, _ := dig(doc, "receivers", id, "start_at"); v != "end" { // a new server starts at now
					t.Errorf("%s start_at %v", id, v)
				}
				if v, _ := dig(doc, "receivers", id, "retry_on_failure", "enabled"); v != true {
					t.Errorf("%s retry_on_failure %v", id, v)
				}
				if v, _ := dig(doc, "receivers", id, "retry_on_failure", "max_elapsed_time"); v != "0s" { // never gives up
					t.Errorf("%s max_elapsed_time %v", id, v)
				}
			}
			dir, _ := dig(doc, "extensions", "file_storage", "directory")
			on, _ := dig(doc, "service", "extensions")
			if len(c.want) == 0 {
				if strings.Contains(string(b), "storage") {
					t.Errorf("storage rendered:\n%s", b)
				}
				if _, ok := doc["extensions"]; ok != cfg.Collector.Embedded() { // the delivery note
					t.Errorf("extensions rendered = %v:\n%s", ok, b)
				}
				return
			}
			if want := filepath.Join(cfg.StateDir, "eventlog"); dir != want {
				t.Errorf("directory %v, want %s", dir, want)
			}
			if l, _ := on.([]any); len(l) != 2 || l[0] != "coremetry_delivery" || l[1] != "file_storage" {
				t.Errorf("service.extensions %v", on)
			}
		})
	}
}

// The marker Coremetry routes server logs by is on the logs pipeline only
// (docs/plans/server-logs-table-spec.md §2); without that pipeline it is not
// rendered at all, so an agent with logs off keeps its configuration.
func TestRenderServerLogMarker(t *testing.T) {
	embedded := strings.Replace(sample, "collector:\n  path: C:\\Program Files\\OpenTelemetry Collector\\otelcol-contrib.exe\n", "", 1)
	for name, y := range map[string]string{"built-in": embedded, "collector.path": sample} {
		for _, on := range []bool{true, false} {
			cfg := mustCfg(t, y)
			if !on {
				cfg.Receivers.Logs, cfg.Receivers.Events = config.LogsOff, config.EventsOff
			}
			b, _, err := Render(Input{Cfg: cfg, IIS: true, Host: Host{Name: "APP-01", OSType: "windows"}})
			if err != nil {
				t.Fatal(err)
			}
			var doc map[string]any
			if err := yaml.Unmarshal(b, &doc); err != nil {
				t.Fatal(err)
			}
			if !on {
				if strings.Contains(string(b), "coremetry.agent.kind") || strings.Contains(string(b), serverLogID) {
					t.Errorf("%s: marker rendered with logs off:\n%s", name, b)
				}
				continue
			}
			attrs, _ := dig(doc, "processors", serverLogID, "attributes")
			if l, _ := attrs.([]any); len(l) != 1 || !reflect.DeepEqual(l[0], map[string]any{
				"key": "coremetry.agent.kind", "value": "windows-agent", "action": "upsert"}) {
				t.Errorf("%s: marker %v", name, attrs)
			}
			for _, p := range []string{"logs", "metrics", "traces"} {
				procs, _ := dig(doc, "service", "pipelines", p, "processors")
				l := procs.([]any)
				if got := slices.Contains(l, any(serverLogID)); got != (p == "logs") {
					t.Errorf("%s: marker on %s = %v", name, p, got)
				}
				if l[len(l)-1] != "batch" {
					t.Errorf("%s: %s: batch must be last: %v", name, p, l)
				}
			}
			if strings.Count(string(b), "coremetry.agent.kind") != 1 {
				t.Errorf("%s: marker outside its own processor", name)
			}
		}
	}
}
