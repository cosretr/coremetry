// Package collectorcfg renders the Collector configuration from a fixed
// allow-list template (design doc K3: the agent never runs free-form
// Collector YAML). Only the switches in config.Config reach the output;
// every other value is a constant here.
package collectorcfg

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"

	"gopkg.in/yaml.v3"

	"github.com/cilcenk/coremetry/hostagent/internal/config"
)

// Input is everything the template needs. IIS is the resolved decision
// (config "auto" + detection already applied by the caller).
type Input struct {
	Cfg *config.Config
	IIS bool
}

// Event log channels read in Faz 1 (doc: Application, System). Security
// needs extra privileges (doc K8, not verified) and is out of scope.
var EventLogChannels = []string{"Application", "System"}

// perfCounter — the minimal windowsperfcounters set: signals hostmetrics
// does not already carry on Windows.
type perfCounter struct {
	object, instance, counter, metric, unit, desc string
}

var perfCounters = []perfCounter{
	{"System", "", "Processor Queue Length", "windows.system.processor_queue_length", "{threads}", "Threads waiting for a processor."},
	{"Memory", "", "Committed Bytes", "windows.memory.committed", "By", "Committed virtual memory."},
	{"Paging File", "_Total", "% Usage", "windows.paging_file.usage", "%", "Page file in use."},
}

type m = map[string]any

// Render returns the Collector YAML and its sha256 (hex).
func Render(in Input) ([]byte, string, error) {
	c := in.Cfg
	if c == nil {
		return nil, "", fmt.Errorf("collectorcfg: nil config")
	}
	interval := c.Receivers.CollectionInterval

	receivers := m{
		"hostmetrics": m{
			"collection_interval": interval,
			"scrapers": m{
				// utilization metrics are off by default upstream; Coremetry's
				// /hosts reads system.cpu.utilization + system.memory.utilization.
				"cpu":        m{"metrics": m{"system.cpu.utilization": m{"enabled": true}}},
				"memory":     m{"metrics": m{"system.memory.utilization": m{"enabled": true}}},
				"disk":       m{},
				"filesystem": m{},
				"network":    m{},
				"paging":     m{},
			},
		},
		"windowsperfcounters": perfReceiver(interval),
	}
	metricRecv := []string{"hostmetrics", "windowsperfcounters"}
	if in.IIS {
		receivers["iis"] = m{"collection_interval": interval}
		metricRecv = append(metricRecv, "iis")
	}
	var logRecv []string
	pipelines := m{}
	if c.Receivers.OTLP == config.OTLPOn {
		// Application telemetry from this host only (127.0.0.1). Traces get
		// their own pipeline; app metrics and logs join the host pipelines
		// so they get the same resource attributes and the same exporter.
		receivers["otlp"] = m{"protocols": m{
			"grpc": m{"endpoint": fmt.Sprintf("127.0.0.1:%d", c.Receivers.OTLPGRPCPort)},
			"http": m{"endpoint": fmt.Sprintf("127.0.0.1:%d", c.Receivers.OTLPHTTPPort)},
		}}
	}
	for _, ch := range EventLogChannels {
		id := "windowseventlog/" + lower(ch)
		receivers[id] = m{"channel": ch, "start_at": "end"}
		logRecv = append(logRecv, id)
	}
	if c.Receivers.OTLP == config.OTLPOn {
		metricRecv = append(metricRecv, "otlp")
		logRecv = append(logRecv, "otlp")
	}

	resAttrs := []m{{"key": "deployment.environment.name", "value": c.Environment, "action": "upsert"}}
	if c.ServiceNamespace != "" {
		resAttrs = append(resAttrs, m{"key": "service.namespace", "value": c.ServiceNamespace, "action": "upsert"})
	}
	if c.HostName != "" {
		resAttrs = append(resAttrs, m{"key": "host.name", "value": c.HostName, "action": "upsert"})
	}

	processors := m{
		"memory_limiter": m{
			"check_interval":  "1s",
			"limit_mib":       c.Collector.MemoryLimitMiB,
			"spike_limit_mib": c.Collector.MemoryLimitMiB / 4,
		},
		"resourcedetection": m{
			"detectors": []string{"system"},
			"system": m{
				"hostname_sources": []string{"os"},
				"resource_attributes": m{
					"host.name": m{"enabled": true},
					"host.id":   m{"enabled": true},
				},
			},
		},
		"resource": m{"attributes": resAttrs},
		"batch":    m{"send_batch_size": 1024, "timeout": "10s"},
	}
	procOrder := []string{"memory_limiter", "resourcedetection", "resource", "batch"}

	exporterID, exporter := renderExporter(c)

	pipelines["metrics"] = m{"receivers": metricRecv, "processors": procOrder, "exporters": []string{exporterID}}
	pipelines["logs"] = m{"receivers": logRecv, "processors": procOrder, "exporters": []string{exporterID}}
	if c.Receivers.OTLP == config.OTLPOn {
		pipelines["traces"] = m{"receivers": []string{"otlp"}, "processors": procOrder, "exporters": []string{exporterID}}
	}

	out := m{
		"receivers":  receivers,
		"processors": processors,
		"exporters":  m{exporterID: exporter},
		"service": m{
			"telemetry": m{
				// stderr is captured by the agent into its own rotating
				// otelcol.log (K2/K9); sampling keeps an unreachable gateway
				// from flooding it.
				"logs": m{
					"level":              "info",
					"output_paths":       []string{"stderr"},
					"error_output_paths": []string{"stderr"},
					"sampling":           m{"enabled": true, "tick": "10s", "initial": 5, "thereafter": 200},
				},
				// no :8888 listener on application servers.
				"metrics": m{"level": "none"},
			},
			"pipelines": pipelines,
		},
	}
	b, err := yaml.Marshal(out)
	if err != nil {
		return nil, "", err
	}
	b = append([]byte("# Generated by coremetry-agent from a fixed template. Do not edit:\n# the agent overwrites this file on every start.\n"), b...)
	sum := sha256.Sum256(b)
	return b, hex.EncodeToString(sum[:]), nil
}

func renderExporter(c *config.Config) (string, m) {
	tls := m{"insecure": c.Gateway.Insecure}
	if c.Gateway.CAFile != "" {
		tls["ca_file"] = c.Gateway.CAFile
	}
	comp := "none"
	if c.Gateway.Compress != nil && *c.Gateway.Compress {
		comp = "gzip"
	}
	e := m{
		"endpoint":    c.Gateway.Endpoint,
		"tls":         tls,
		"compression": comp,
		"timeout":     "10s",
		// bounded in-memory queue: an unreachable gateway costs at most
		// queue_size batches of memory, then data is dropped (no disk spill).
		"sending_queue":    m{"enabled": true, "num_consumers": 2, "queue_size": 500},
		"retry_on_failure": m{"enabled": true, "initial_interval": "5s", "max_interval": "60s", "max_elapsed_time": "300s"},
	}
	if c.Gateway.Protocol == config.ProtocolHTTP {
		return "otlphttp/gateway", e
	}
	return "otlp/gateway", e
}

func perfReceiver(interval string) m {
	metrics := m{}
	var objs []m
	for _, p := range perfCounters {
		metrics[p.metric] = m{"description": p.desc, "unit": p.unit, "gauge": m{}}
		o := m{"object": p.object, "counters": []m{{"name": p.counter, "metric": p.metric}}}
		if p.instance != "" {
			o["instances"] = []string{p.instance}
		}
		objs = append(objs, o)
	}
	return m{"collection_interval": interval, "metrics": metrics, "perfcounters": objs}
}

func lower(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + 32
		}
	}
	return string(b)
}
