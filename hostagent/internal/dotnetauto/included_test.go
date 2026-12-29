//go:build dotnetauto

package dotnetauto

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/cilcenk/coremetry/hostagent/internal/netasm"
)

// The real release: right archive, and everything the plan relies on is in it.
func TestIncludedArchive(t *testing.T) {
	p := New(t.TempDir())
	n := map[string]int{}
	fx := ""
	p.system = system{trusted: func(string) error { return nil }, protect: func(string) error { return nil }, own: func(string) error { return nil },
		lock:     func(context.Context, string) (func(), error) { return func() {}, nil },
		register: func(_ context.Context, _ string, dlls []string) error { n[fx] = len(dlls); return nil }}
	for _, r := range []struct {
		release uint32
		fx      string
	}{{394802, "net462"}, {460798, "net47"}, {461308, "net471"}, {533320, "net472"}} {
		fx = r.fx
		if err := p.Ensure(context.Background(), r.release); err != nil {
			t.Fatalf("%s: %v", r.fx, err)
		}
	}
	if !p.There() {
		t.Error("the profilers are not where There looks")
	}
	t.Logf("assemblies: %v", n)
	if n["net472"] < 40 || n["net462"] <= n["net472"] || n["net47"] <= n["net472"] || n["net471"] <= n["net472"] {
		t.Errorf("assemblies: %v", n)
	}
	// What the look at an application measures it against, and what must stay
	// out of the cache: OpenTelemetry's 1.0.0.0.
	libs, err := p.Libs(533320)
	if err != nil {
		t.Fatal(err)
	}
	core := 0
	for _, l := range libs {
		if netasm.OpenTelemetryCore(l) {
			core++
		}
	}
	if d := libs["system.diagnostics.diagnosticsource"]; core != 8 || d.Version.Compare(netasm.Version{11}) < 0 || len(libs) != n["net472"]+core {
		t.Errorf("%d assemblies, %d of the core, %+v; registered %d", len(libs), core, d, n["net472"])
	}
	for _, f := range []string{
		"win-x64/OpenTelemetry.AutoInstrumentation.Native.dll", "win-x86/OpenTelemetry.AutoInstrumentation.Native.dll",
		"netfx/OpenTelemetry.AutoInstrumentation.dll", "LICENSE",
	} {
		if _, err := os.Stat(filepath.Join(p.Home(), f)); err != nil {
			t.Error(err)
		}
	}
}
