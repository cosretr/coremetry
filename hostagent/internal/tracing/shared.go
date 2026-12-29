package tracing

import (
	"strings"
	"time"

	"github.com/cilcenk/coremetry/hostagent/internal/config"
	"github.com/cilcenk/coremetry/hostagent/internal/iispool"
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

// The .NET Framework part: the same package, variables and rules as in a pool.
const (
	ProfilerCLSID  = profilerCLSID
	NativeDLL      = nativeDLL
	VarProfiler    = varProfiler
	VarPrecompiled = varPrecompiled
	VarSQLText     = varSQLText
	SQLTextOn      = sqlTextOn
	// MinNetRelease — .NET Framework 4.6.2.
	MinNetRelease = minNet
)

// ProfilerVars make .NET Framework load the package in home.
func ProfilerVars(home string) []iispool.Var { return profiler(home) }

// ForeignProfiler is ForeignTool, and also names our own kind of tool when it
// does not come from root.
func ForeignProfiler(modules []string, root string) string { return foreignTool(modules, root, nil) }

// Under — is path below the folder root?
func Under(path, root string) bool { return under(path, root) }

// Verdict — why the application cannot run with ours, and if it can, what
// there is to know about it.
func (a AppFiles) Verdict(ours Libs) (why Reason, notes []string) {
	why, note := a.verdict(ours)
	if !why.None() {
		return why, nil
	}
	for _, n := range []string{note, a.unseenSQL()} {
		if n != "" {
			notes = append(notes, n)
		}
	}
	return why, notes
}

// Has — is an assembly of that file name (without .dll) in the package?
func (l Libs) Has(name string) bool { return l.has(name) }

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
