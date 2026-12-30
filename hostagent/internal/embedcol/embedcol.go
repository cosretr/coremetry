// Package embedcol is the OpenTelemetry Collector built into the agent: the
// components collectorcfg renders and nothing else. Servers need no separate
// Collector (operator 2026-12-25).
//
// It runs as a child process ("coremetry-agent collector …"), exactly like an
// external otelcol-contrib would: a crash, a memory limit or "agent: off"
// takes down the child, never the agent.
package embedcol

import (
	"runtime/debug"
	"strings"

	"github.com/open-telemetry/opentelemetry-collector-contrib/processor/resourceprocessor"
	"github.com/open-telemetry/opentelemetry-collector-contrib/receiver/hostmetricsreceiver"
	"github.com/open-telemetry/opentelemetry-collector-contrib/receiver/iisreceiver"
	"github.com/open-telemetry/opentelemetry-collector-contrib/receiver/windowseventlogreceiver"
	"github.com/open-telemetry/opentelemetry-collector-contrib/receiver/windowsperfcountersreceiver"
	"go.opentelemetry.io/collector/component"
	"go.opentelemetry.io/collector/confmap"
	"go.opentelemetry.io/collector/confmap/provider/fileprovider"
	"go.opentelemetry.io/collector/exporter"
	"go.opentelemetry.io/collector/exporter/otlpexporter"
	"go.opentelemetry.io/collector/exporter/otlphttpexporter"
	"go.opentelemetry.io/collector/extension"
	"go.opentelemetry.io/collector/otelcol"
	"go.opentelemetry.io/collector/processor"
	"go.opentelemetry.io/collector/processor/batchprocessor"
	"go.opentelemetry.io/collector/processor/memorylimiterprocessor"
	"go.opentelemetry.io/collector/receiver"
	"go.opentelemetry.io/collector/receiver/otlpreceiver"
	"go.opentelemetry.io/collector/service/telemetry/otelconftelemetry"

	"github.com/cilcenk/coremetry/hostagent/internal/delivery"
	"github.com/cilcenk/coremetry/hostagent/internal/netconn"
	"github.com/cilcenk/coremetry/hostagent/internal/winsvc"
)

// Subcommand — the agent's argument that starts the Collector. What follows
// is the upstream command line: --config=<file> | validate --config=<file> |
// --version.
const Subcommand = "collector"

// Main runs the Collector's command line and returns the exit code; cobra
// prints the error itself.
func Main(args []string) int {
	cmd := otelcol.NewCommand(otelcol.CollectorSettings{
		BuildInfo: component.BuildInfo{Command: "otelcol", Description: "Collector built into coremetry-agent", Version: Version()},
		Factories: factories,
		// Only files: the rendered config is the one input (design doc K3), so
		// no env / http / yaml providers are linked in.
		ConfigProviderSettings: otelcol.ConfigProviderSettings{ResolverSettings: confmap.ResolverSettings{
			ProviderFactories: []confmap.ProviderFactory{fileprovider.NewFactory()},
			DefaultScheme:     "file",
		}},
	})
	cmd.SetArgs(args)
	if err := cmd.Execute(); err != nil {
		return 1
	}
	return 0
}

// Version of the Collector modules linked into this binary, without the v.
func Version() string {
	if bi, ok := debug.ReadBuildInfo(); ok {
		for _, d := range bi.Deps {
			if d.Path == "go.opentelemetry.io/collector/otelcol" {
				return strings.TrimPrefix(d.Version, "v")
			}
		}
	}
	return "0.0.0"
}

func factories() (otelcol.Factories, error) {
	f := otelcol.Factories{Telemetry: otelconftelemetry.NewFactory()}
	var err error
	if f.Receivers, err = otelcol.MakeFactoryMap[receiver.Factory](
		patient(otlpreceiver.NewFactory()), patient(hostmetricsreceiver.NewFactory()), patient(iisreceiver.NewFactory()),
		patient(windowsperfcountersreceiver.NewFactory()), patient(winsvc.NewFactory()), patient(netconn.NewFactory()),
		patientEvents(windowseventlogreceiver.NewFactory()), // see receivers.go
	); err != nil {
		return f, err
	}
	if f.Processors, err = otelcol.MakeFactoryMap[processor.Factory](
		batchprocessor.NewFactory(), memorylimiterprocessor.NewFactory(), resourceprocessor.NewFactory(),
	); err != nil {
		return f, err
	}
	if f.Extensions, err = otelcol.MakeFactoryMap[extension.Factory](newPositionsFactory(), delivery.NewFactory()); err != nil {
		return f, err
	}
	f.Exporters, err = otelcol.MakeFactoryMap[exporter.Factory](otlpexporter.NewFactory(), otlphttpexporter.NewFactory())
	return f, err
}
