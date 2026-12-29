package svctrace

import (
	"cmp"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/sys/windows/registry"

	"github.com/cilcenk/coremetry/hostagent/internal/tracing"
)

// procrun — the Java options that Apache Commons Daemon (Tomcat) keeps for a
// service; it is a 32-bit view also on 64-bit Windows.
func procrun(service string) []string {
	var out []string
	for _, sub := range []string{`Java`, ``} {
		k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SOFTWARE\Apache Software Foundation\Procrun 2.0\`+service+`\Parameters\`+sub, registry.QUERY_VALUE|registry.WOW64_32KEY)
		if err != nil {
			continue
		}
		for _, v := range []string{"Options", "Options9", "Environment"} {
			if texts, _, err := k.GetStringsValue(v); err == nil {
				out = append(out, texts...)
			}
		}
		_ = k.Close()
	}
	return out
}

// add notes the process when there is a Java in it.
func (x *Service) add(pid uint32, p tracing.Process) {
	i := slices.IndexFunc(p.Modules, func(m string) bool { return strings.EqualFold(filepath.Base(m), "jvm.dll") })
	if i < 0 {
		return
	}
	j := JVM{PID: pid, Started: p.Started, Line: p.Line, Modules: p.Modules, Version: javaVersion(p.Modules[i])}
	var err error
	if j.Env, err = environment(pid); err != nil && alive(pid) {
		x.Err = cmp.Or(x.Err, fmt.Sprintf("Java %d: %v", pid, err))
	}
	x.Java = append(x.Java, j)
}

// javaVersion reads the file "release" above jvm.dll: <java>\bin\server or
// <jdk 8>\jre\bin\server.
func javaVersion(dll string) string {
	for dir, n := filepath.Dir(dll), 0; n < 5; dir, n = filepath.Dir(dir), n+1 {
		if b, err := os.ReadFile(filepath.Join(dir, "release")); err == nil {
			if v := releaseVersion(b); v != "" {
				return v
			}
		}
	}
	return fileVersion(dll)
}
