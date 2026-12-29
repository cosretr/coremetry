package svctrace

import (
	"fmt"
	"os"

	"github.com/cilcenk/coremetry/hostagent/internal/netasm"
	"github.com/cilcenk/coremetry/hostagent/internal/tracing"
)

// addNet notes the process when there is a .NET in it. release is that of the
// .NET Framework of this server. trouble: its variables cannot be read.
func (x *Service) addNet(pid uint32, p tracing.Process, release uint32) (trouble string) {
	rt, dll, version := netRuntime(p.Modules)
	if rt == "" {
		return ""
	}
	n := NetProcess{PID: pid, Started: p.Started, Exe: p.Exe, Modules: p.Modules, Runtime: rt, Version: version}
	switch rt {
	case NetFramework:
		n.Version = frameworkVersion(release)
	case NetBundled:
		n.Version = fileVersion(dll)
	}
	if f, err := os.Open(p.Exe); err == nil {
		if name, err := netasm.Read(f); err == nil {
			n.Assembly = name.Name
		}
		_ = f.Close()
	}
	var err error
	if n.Env, err = environment(pid); err != nil && alive(pid) {
		trouble = fmt.Sprintf(".NET %d: %v", pid, err)
	}
	x.Net = append(x.Net, n)
	return trouble
}

// Program — see System.
func (s *server) Program(exe string, ours func(string) bool) (tracing.AppFiles, error) {
	return tracing.InspectProgram(exe, ours)
}
