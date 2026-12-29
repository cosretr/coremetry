package tracing

import (
	"fmt"
	"strings"
	"unicode"

	"github.com/cilcenk/coremetry/hostagent/internal/config"
	"github.com/cilcenk/coremetry/hostagent/internal/iispool"
	"github.com/cilcenk/coremetry/hostagent/internal/intent"
)

// ownPools ship with IIS: their name says nothing about the application.
var ownPools = map[string]bool{
	iispool.Key("DefaultAppPool"):       true,
	iispool.Key(".NET v4.5"):            true,
	iispool.Key(".NET v4.5 Classic"):    true,
	iispool.Key("Classic .NET AppPool"): true,
}

// givenName — a name somebody chose: Coremetry's, then agent.yaml's.
func givenName(pool string, t *config.Tracing, in intent.Intent) string {
	if n := in.PoolServiceName(pool); n != "" {
		return n
	}
	return t.ServiceName(pool)
}

// ownName is the service.name made from the pool. Pools that ship with IIS
// take the name of their only site, else server and pool.
func ownName(p iispool.Pool, server string) string {
	name := plain(p.Name)
	if ownPools[iispool.Key(p.Name)] {
		if len(p.Sites) == 1 && plain(p.Sites[0]) != "" {
			return clip(plain(p.Sites[0]))
		}
		name = plain(server) + "-" + name
	}
	if name = clip(strings.TrimLeft(name, "-._")); config.ValidServiceName(name) {
		return name
	}
	return clip(strings.TrimLeft(plain(server)+"-iis", "-._")) // nothing readable is left of the name
}

func clip(s string) string {
	if len(s) > 128 { // ASCII by now
		s = strings.TrimRight(s[:128], "-")
	}
	return s
}

var ascii = map[rune]rune{'ç': 'c', 'ğ': 'g', 'ı': 'i', 'ö': 'o', 'ş': 's', 'ü': 'u', 'â': 'a', 'î': 'i', 'û': 'u'}

// plain — lower case [a-z0-9._-], everything else one dash.
func plain(s string) string {
	var b strings.Builder
	dash := false
	for _, r := range s {
		r = unicode.ToLower(r) // İ and I both become i
		if a, ok := ascii[r]; ok {
			r = a
		}
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '.', r == '_':
			b.WriteRune(r)
			dash = false
		case !dash:
			b.WriteByte('-')
			dash = true
		}
	}
	return strings.Trim(b.String(), "-")
}

const (
	profilerCLSID = "{918728DD-259F-4A6A-AC2B-B85E1B658318}" // OpenTelemetry .NET Automatic Instrumentation
	nativeDLL     = "OpenTelemetry.AutoInstrumentation.Native.dll"
	varProfiler   = "COR_PROFILER"
	varResource   = "OTEL_RESOURCE_ATTRIBUTES"
	varService    = "OTEL_SERVICE_NAME"
	// varPrecompiled lets the package run with .NET Framework's precompiled
	// code. It then does not find its own libraries, and the application
	// answers 500 (measured, docs/agent/iis-tracing-plan.md).
	varPrecompiled = "OTEL_DOTNET_AUTO_CLR_ENABLE_NGEN"
	// varSQLText makes .NET Framework's own SqlClient tell the text of every
	// query, not only the names of stored procedures (measured,
	// docs/agent/iis-tracing-plan.md, "SQL adımları"). It is a refinement: a
	// pool is traced without it too, and somebody else's value stands.
	varSQLText = "OTEL_DOTNET_AUTO_SQLCLIENT_NETFX_ILREWRITE_ENABLED"
	sqlTextOn  = "true"
	// poolAttr names the pool on every span; it also marks our entries in
	// applicationHost.config (see adopt).
	poolAttr = "iis.application_pool="
)

// variables is what a traced pool gets; home is the unpacked package, port
// the agent's own OTLP/HTTP receiver.
func variables(pool, service, home string, port int) []iispool.Var {
	return append(profiler(home), []iispool.Var{
		{Name: varService, Value: service},
		{Name: "OTEL_EXPORTER_OTLP_ENDPOINT", Value: fmt.Sprintf("http://127.0.0.1:%d", port)},
		{Name: "OTEL_EXPORTER_OTLP_PROTOCOL", Value: "http/protobuf"},
		{Name: "OTEL_LOGS_EXPORTER", Value: "none"},
		{Name: varResource, Value: poolAttr + percent(pool)},
		{Name: varSQLText, Value: sqlTextOn},
	}...)
}

// profiler — what makes .NET Framework load the package in home.
func profiler(home string) []iispool.Var {
	return []iispool.Var{
		{Name: "COR_ENABLE_PROFILING", Value: "1"},
		{Name: varProfiler, Value: profilerCLSID},
		{Name: "COR_PROFILER_PATH_32", Value: home + `\win-x86\` + nativeDLL},
		{Name: "COR_PROFILER_PATH_64", Value: home + `\win-x64\` + nativeDLL},
		{Name: "OTEL_DOTNET_AUTO_HOME", Value: home},
	}
}

// percent — as OTEL_RESOURCE_ATTRIBUTES wants its values.
func percent(s string) string {
	var b strings.Builder
	for _, c := range []byte(s) {
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.IndexByte("-._~", c) >= 0 {
			b.WriteByte(c)
		} else {
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}
