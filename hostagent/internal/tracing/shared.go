package tracing

import (
	"strings"
	"time"

	"github.com/cilcenk/coremetry/hostagent/internal/config"
)

// What package svctrace, the same for Windows services, uses of this one.

// EventQuery — an XPath for the Windows event log.
func EventQuery(provider string, since time.Time, ids ...int) string {
	return eventQuery(provider, since, ids...)
}

// ForeignTool names another tracing tool among the loaded modules, "" = none.
func ForeignTool(modules []string) string {
	for _, m := range modules {
		b := strings.ToLower(base(m))
		for _, t := range tools {
			if strings.HasPrefix(b, t.prefix) {
				return t.name
			}
		}
	}
	return ""
}

// PlainName makes a service.name of the name of something on the server. shared
// names say nothing about the application: they get the server's in front.
func PlainName(name, server string, shared bool) string {
	n := plain(name)
	if shared {
		n = plain(server) + "-" + n
	}
	if n = clip(strings.TrimLeft(n, "-._")); config.ValidServiceName(n) {
		return n
	}
	return clip(strings.TrimLeft(plain(server)+"-service", "-._"))
}

// Percent — as OTEL_RESOURCE_ATTRIBUTES wants its values.
func Percent(s string) string { return percent(s) }
