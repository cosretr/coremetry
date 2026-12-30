// Package collectorcfg renders the Collector configuration from a fixed
// allow-list template (design doc K3: the agent never runs free-form
// Collector YAML). Only the switches in config.Config reach the output;
// every other value is a constant here.
package collectorcfg

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/cilcenk/coremetry/hostagent/internal/config"
)

// Input is everything the template needs. IIS is the resolved decision
// (config "auto" + detection already applied by the caller).
type Input struct {
	Cfg *config.Config
	IIS bool
	// Remote intent switches (docs/agent/opamp-server-design.md §S4). The
	// zero values render exactly what the local configuration alone gives.
	HostMetricsOff  bool
	PerfCountersOff bool
	Channels        []string // nil = EventLogChannels when receivers.logs is on, else none; empty = no event log
	// Host is written into the config when the Collector is the built-in one,
	// which has no resourcedetection processor (it drags in every cloud SDK
	// and more than doubles the binary).
	Host Host
}

// Host — the resource attributes resourcedetection (system) would set.
type Host struct {
	Name, ID, OSType string
}

// The built-in Collector's note on whether its data arrives (internal/delivery).
const (
	DeliveryExtension = "coremetry_delivery"
	DeliveryFile      = "delivery.json" // under state_dir
)

// ErrNothingToCollect — every receiver is off; the Collector refuses a
// config without pipelines.
var ErrNothingToCollect = errors.New("every receiver is off: nothing left to collect (to stop the Collector use agent: off)")

// Event log channels read when receivers.logs is on (doc: Application, System). Security
// needs extra privileges (doc K8, not verified) and is out of scope.
var EventLogChannels = []string{"Application", "System"}

// PositionsDir — under state_dir (whose ACL it inherits): how far each event
// log channel was read.
const PositionsDir = "eventlog"

const positionsID = "file_storage"

// ServicesReceiver reads the state of the Windows services (internal/winsvc);
// ServicesFile, under state_dir, is what it remembers of them.
const (
	ServicesReceiver = "coremetry_services"
	ServicesFile     = "services.json"
)

// ConnectionsReceiver reads which process talks to which address (internal/netconn).
const ConnectionsReceiver = "coremetry_connections"

// atMostEvery — for the two above more often only costs: a state seldom
// changes, and the whole TCP table is read each time.
const atMostEvery = time.Minute

func slowed(interval string) string {
	if d, err := time.ParseDuration(interval); err == nil && d < atMostEvery {
		return atMostEvery.String()
	}
	return interval
}

// serverLogID marks what leaves through the logs pipeline as sent by this
// agent, so Coremetry can keep it in its own table. Logs only: on metrics
// the extra attribute would give every existing series a new identity.
const serverLogID = "resource/serverlog"

// EventsReceiver reads the selected Windows events (events.go).
const EventsReceiver = "windowseventlog/coremetry_events"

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

	receivers := m{}
	var metricRecv []string
	if !in.HostMetricsOff {
		receivers["hostmetrics"] = m{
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
		}
		metricRecv = append(metricRecv, "hostmetrics")
	}
	if !in.PerfCountersOff {
		receivers["windowsperfcounters"] = perfReceiver(interval)
		metricRecv = append(metricRecv, "windowsperfcounters")
	}
	// With the counters: Coremetry has one switch for what is only Windows'
	// own, and an agent from before this one refuses a setting it does not know.
	// An installed otelcol-contrib does not have this receiver.
	if !in.PerfCountersOff && c.Collector.Embedded() && c.Receivers.Services == config.ServicesOn {
		receivers[ServicesReceiver] = m{"collection_interval": slowed(interval), "file": filepath.Join(c.StateDir, ServicesFile)}
		metricRecv = append(metricRecv, ServicesReceiver)
	}
	if !in.PerfCountersOff && c.Collector.Embedded() && c.Receivers.Connections == config.ConnectionsOn { // same rule
		receivers[ConnectionsReceiver] = m{"collection_interval": slowed(interval)}
		metricRecv = append(metricRecv, ConnectionsReceiver)
	}
	if in.IIS {
		receivers["iis"] = m{"collection_interval": interval}
		metricRecv = append(metricRecv, "iis")
	}
	var logRecv []string
	pipelines := m{}
	if c.Receivers.OTLP == config.OTLPOn {
		// Application telemetry from this host only (127.0.0.1). Traces get
		// their own pipeline; app metrics (and logs, when on) join the host pipelines
		// so they get the same resource attributes and the same exporter.
		receivers["otlp"] = m{"protocols": m{
			"grpc": m{"endpoint": fmt.Sprintf("127.0.0.1:%d", c.Receivers.OTLPGRPCPort)},
			"http": m{"endpoint": fmt.Sprintf("127.0.0.1:%d", c.Receivers.OTLPHTTPPort)},
		}}
	}
	channels := in.Channels
	if channels == nil && c.Receivers.Logs == config.LogsOn {
		channels = EventLogChannels
	}
	// "No event log" from Coremetry (empty, not nil) covers the events too: it
	// is the only remote switch, a new key would make an older agent refuse
	// the whole document.
	events := ""
	if c.Collector.Embedded() && c.Receivers.Events == config.EventsOn && (channels == nil || len(channels) > 0) {
		if events = eventsQuery(channels); events != "" {
			receivers[EventsReceiver] = eventLogReceiver(m{"query": events}, true)
		}
	}
	for _, ch := range channels {
		id := channelID(ch, receivers)
		receivers[id] = eventLogReceiver(m{"channel": ch}, c.Collector.Embedded())
		logRecv = append(logRecv, id)
	}
	if c.Receivers.OTLP == config.OTLPOn {
		metricRecv = append(metricRecv, "otlp")
		if c.Receivers.Logs == config.LogsOn {
			logRecv = append(logRecv, "otlp")
		}
	}
	// Nobody asked for logs here: a central Collector that takes none is not
	// a fault of this server (internal/delivery).
	onlyEvents := events != "" && len(logRecv) == 0
	if events != "" {
		logRecv = append(logRecv, EventsReceiver)
	}

	resAttrs := []m{{"key": "deployment.environment.name", "value": c.Environment, "action": "upsert"}}
	if c.Collector.Embedded() {
		for _, a := range [][2]string{{"host.name", in.Host.Name}, {"host.id", in.Host.ID}, {"os.type", in.Host.OSType}} {
			if a[1] != "" && (a[0] != "host.name" || c.HostName == "") {
				resAttrs = append(resAttrs, m{"key": a[0], "value": a[1], "action": "upsert"})
			}
		}
	}
	// What the host itself reports carries service_name, or the server's name
	// when it is not set (operator 2026-12-25); an application's own name
	// stays: insert only fills a missing one.
	if name := cmp.Or(c.ServiceName, c.HostName, in.Host.Name); name != "" {
		resAttrs = append(resAttrs, m{"key": "service.name", "value": name, "action": "insert"})
	}
	if c.ServiceNamespace != "" {
		resAttrs = append(resAttrs, m{"key": "service.namespace", "value": c.ServiceNamespace, "action": "upsert"})
	}
	// Insert: an application that names its own teams keeps them. With an
	// underscore, as metric labels cannot carry a hyphen; Coremetry reads both.
	for _, t := range [][2]string{{"ug_team", c.UGTeam}, {"sy_team", c.SYTeam}} {
		if t[1] != "" {
			resAttrs = append(resAttrs, m{"key": t[0], "value": t[1], "action": "insert"})
		}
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
		"resource": m{"attributes": resAttrs},
		"batch":    m{"send_batch_size": 1024, "timeout": "10s"},
	}
	procOrder := []string{"memory_limiter", "resource", "batch"}
	if !c.Collector.Embedded() {
		processors["resourcedetection"] = m{
			"detectors": []string{"system"},
			"system": m{
				"hostname_sources": []string{"os"},
				"resource_attributes": m{
					"host.name": m{"enabled": true},
					"host.id":   m{"enabled": true},
				},
			},
		}
		procOrder = []string{"memory_limiter", "resourcedetection", "resource", "batch"}
	}

	exporterID, exporter := renderExporter(c)
	extensions := m{}
	if c.Collector.Embedded() {
		note := m{"file": filepath.Join(c.StateDir, DeliveryFile)}
		if onlyEvents {
			note["logs_optional"] = true
		}
		extensions[DeliveryExtension] = note
		exporter["middlewares"] = []m{{"id": DeliveryExtension}}
	}

	if len(metricRecv) > 0 {
		pipelines["metrics"] = m{"receivers": metricRecv, "processors": procOrder, "exporters": []string{exporterID}}
	}
	if len(logRecv) > 0 {
		// Same key and value as in the OpAMP identity (opampclient.describe).
		processors[serverLogID] = m{"attributes": []m{{"key": "coremetry.agent.kind", "value": "windows-agent", "action": "upsert"}}}
		pipelines["logs"] = m{"receivers": logRecv,
			"processors": slices.Insert(slices.Clone(procOrder), len(procOrder)-1, serverLogID), // before batch
			"exporters":  []string{exporterID}}
	}
	if c.Receivers.OTLP == config.OTLPOn {
		pipelines["traces"] = m{"receivers": []string{"otlp"}, "processors": procOrder, "exporters": []string{exporterID}}
	}

	if len(pipelines) == 0 {
		return nil, "", ErrNothingToCollect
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
	// Only the built-in Collector: an installed otelcol-contrib may be too old
	// for these keys, and its file_storage does not start with a damaged,
	// locked or unwritable file, which would take the metrics down too.
	if c.Collector.Embedded() && (len(channels) > 0 || events != "") {
		extensions[positionsID] = m{"directory": filepath.Join(c.StateDir, PositionsDir),
			"host_id": in.Host.ID, "machine": in.Host.Name}
	}
	if len(extensions) > 0 {
		out["extensions"] = extensions
		out["service"].(m)["extensions"] = slices.Sorted(maps.Keys(extensions))
	}
	b, err := yaml.Marshal(out)
	if err != nil {
		return nil, "", err
	}
	b = append([]byte("# Generated by coremetry-agent from a fixed template. Do not edit:\n# the agent overwrites this file on every start.\n"), b...)
	sum := sha256.Sum256(b)
	return b, hex.EncodeToString(sum[:]), nil
}

// eventLogReceiver — source is the channel or the query.
func eventLogReceiver(source m, embedded bool) m {
	r := source
	r["start_at"] = "end"
	if embedded {
		// Go on after the last event read before the stop; start_at counts
		// only while no position is saved. What the memory limiter refuses
		// waits here, and the rest of the backlog in the Windows log; the
		// default gives up and drops it after 5 minutes.
		r["storage"] = positionsID
		r["retry_on_failure"] = m{"enabled": true, "max_elapsed_time": "0s"}
	}
	return r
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

// channelID — the receiver's component ID. IDs take no spaces, so anything
// outside [a-z0-9._-] becomes "_"; a number keeps two channels that end up
// the same apart.
func channelID(ch string, taken m) string {
	b := []byte(strings.ToLower(ch))
	for i, c := range b {
		if (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '.' && c != '-' && c != '_' {
			b[i] = '_'
		}
	}
	id := "windowseventlog/" + string(b)
	for n, base := 2, id; taken[id] != nil; n++ {
		id = fmt.Sprintf("%s-%d", base, n)
	}
	return id
}
