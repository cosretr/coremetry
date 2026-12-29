package collectorcfg

import (
	"errors"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/cilcenk/coremetry/hostagent/internal/config"
)

func baseCfg(otlp string) *config.Config {
	t := true
	return &config.Config{
		Gateway:     config.Gateway{Endpoint: "otel-gateway.example.internal:4317", Protocol: config.ProtocolGRPC, Compress: &t},
		Environment: "prep",
		Collector:   config.Collector{Path: "/x", MemoryLimitMiB: 256},
		Receivers:   config.Receivers{IIS: config.IISOff, CollectionInterval: "60s", OTLP: otlp, Logs: config.LogsOn, OTLPGRPCPort: 4317, OTLPHTTPPort: 4318},
	}
}

func render(t *testing.T, in Input) map[string]any {
	t.Helper()
	b, _, err := Render(in)
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	if err := yaml.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func keys(v any) string {
	mm, _ := v.(map[string]any)
	var ks []string
	for _, k := range []string{"hostmetrics", "windowsperfcounters", "iis", "otlp", "metrics", "logs", "traces", EventsReceiver,
		"windowseventlog/application", "windowseventlog/system", "windowseventlog/windows_powershell", "windowseventlog/a_b", "windowseventlog/a_b-2"} {
		if _, ok := mm[k]; ok {
			ks = append(ks, k)
		}
	}
	return strings.Join(ks, " ")
}

func pipelines(c map[string]any) any { return c["service"].(map[string]any)["pipelines"] }

func TestIntentSwitches(t *testing.T) {
	c := render(t, Input{Cfg: baseCfg(config.OTLPOff)})
	if got := keys(c["receivers"]); got != "hostmetrics windowsperfcounters windowseventlog/application windowseventlog/system" {
		t.Fatalf("defaults: %s", got)
	}
	c = render(t, Input{Cfg: baseCfg(config.OTLPOff), HostMetricsOff: true, PerfCountersOff: true, Channels: []string{"Windows PowerShell", "A B", "a_b"}})
	if got := keys(c["receivers"]); got != "windowseventlog/windows_powershell windowseventlog/a_b windowseventlog/a_b-2" {
		t.Fatalf("receivers: %s", got)
	}
	if got := keys(pipelines(c)); got != "logs" {
		t.Fatalf("pipelines without a metrics receiver: %s", got)
	}
	c = render(t, Input{Cfg: baseCfg(config.OTLPOff), Channels: []string{}})
	if got := keys(pipelines(c)); got != "metrics" {
		t.Fatalf("pipelines without a channel: %s", got)
	}
	_, _, err := Render(Input{Cfg: baseCfg(config.OTLPOff), HostMetricsOff: true, PerfCountersOff: true, Channels: []string{}})
	if !errors.Is(err, ErrNothingToCollect) {
		t.Fatalf("all off: %v", err)
	}
}

func TestRedact(t *testing.T) {
	b, _, err := Render(Input{Cfg: baseCfg(config.OTLPOn)})
	if err != nil {
		t.Fatal(err)
	}
	if string(Redact(b)) != string(b) {
		t.Fatal("a config without secrets must be reported byte for byte")
	}
	cfg := baseCfg(config.OTLPOn)
	cfg.Gateway.Endpoint, cfg.Gateway.Protocol = "https://svc:hunter2@gw.example.internal:4318", config.ProtocolHTTP
	b, _, _ = Render(Input{Cfg: cfg})
	got := string(Redact(b))
	if strings.Contains(got, "hunter2") || !strings.Contains(got, "gw.example.internal:4318") {
		t.Fatalf("redacted:\n%s", got)
	}
	got = string(Redact([]byte("exporters:\n  otlp:\n    headers: {Authorization: 'Basic abc'}\n    api_key: xyz\n    endpoint: a:1\n")))
	if strings.Contains(got, "abc") || strings.Contains(got, "xyz") || !strings.Contains(got, "a:1") {
		t.Fatalf("redacted:\n%s", got)
	}
	if s := RedactText("proxy http://u:p@h:1 Bearer abc.def cma_0123"); strings.Contains(s, "u:p") || strings.Contains(s, "abc") || strings.Contains(s, "0123") {
		t.Fatal(s)
	}
}
