//go:build dotnetauto

package dotnetauto

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// The real release: right archive, and everything the plan relies on is in it.
func TestIncludedArchive(t *testing.T) {
	p := New(t.TempDir())
	n := map[string]int{}
	fx := ""
	p.system = system{trusted: func(string) error { return nil }, protect: func(string) error { return nil }, own: func(string) error { return nil },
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
	t.Logf("assemblies: %v", n)
	if n["net472"] < 50 || n["net462"] <= n["net472"] || n["net47"] <= n["net472"] || n["net471"] <= n["net472"] {
		t.Errorf("assemblies: %v", n)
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
