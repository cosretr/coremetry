package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/cilcenk/coremetry/hostagent/internal/config"
)

func TestInstalledExePath(t *testing.T) {
	if got := installedExePath(`D:\Coremetry\Agent\`); got != `D:\Coremetry\Agent\coremetry-agent.exe` {
		t.Fatalf("installedExePath = %q", got)
	}
	t.Setenv("ProgramFiles", `C:\PF`)
	if programFilesDir() != `C:\PF` {
		t.Fatalf("programFilesDir = %q", programFilesDir())
	}
	t.Setenv("ProgramFiles", "")
	if programFilesDir() != `C:\Program Files` {
		t.Fatalf("fallback = %q", programFilesDir())
	}
	if !samePath(`D:\Coremetry\Agent\coremetry-agent.exe`, `d:\coremetry\AGENT\Coremetry-Agent.exe`) {
		t.Error("samePath is case sensitive")
	}
	if samePath(`D:\Coremetry\Agent\coremetry-agent.exe`, `D:\Coremetry\Agent\other.exe`) {
		t.Error("samePath matched a different file")
	}
}

// Operator 2026-12-16: apps on D:, logs on E: — only when they are fixed
// local disks; Program Files / <data dir>\logs otherwise.
func TestChooseLayoutDefaults(t *testing.T) {
	drives := func(fixed ...byte) func(byte) bool {
		return func(d byte) bool { return strings.IndexByte(string(fixed), d) >= 0 }
	}
	base := LayoutInput{ProgramFiles: `C:\Program Files`, DataDir: `C:\ProgramData\Coremetry\Agent`}
	cases := []struct {
		name  string
		fixed func(byte) bool
		want  Layout
	}{
		{"D and E fixed", drives('C', 'D', 'E'), Layout{DefaultInstallDirD, DefaultLogDirE, true}},
		{"only D", drives('C', 'D'), Layout{DefaultInstallDirD, `C:\ProgramData\Coremetry\Agent\logs`, true}},
		{"only E", drives('C', 'E'), Layout{`C:\Program Files\Coremetry\Agent`, DefaultLogDirE, true}},
		// D: a CD-ROM, E: a network share: the probe says not fixed.
		{"D/E not fixed", drives('C'), Layout{`C:\Program Files\Coremetry\Agent`, `C:\ProgramData\Coremetry\Agent\logs`, true}},
		{"no probe", nil, Layout{`C:\Program Files\Coremetry\Agent`, `C:\ProgramData\Coremetry\Agent\logs`, true}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			in := base
			in.Fixed = c.fixed
			got, err := chooseLayout(in)
			if err != nil || got != c.want {
				t.Fatalf("got %+v (%v), want %+v", got, err, c.want)
			}
		})
	}
}

func TestChooseLayoutOverrides(t *testing.T) {
	all := func(byte) bool { return true }
	base := LayoutInput{Fixed: all, ProgramFiles: `C:\Program Files`, DataDir: `C:\ProgramData\Coremetry\Agent`}

	in := base
	in.DirFlag, in.LogDirFlag = `F:\Apps\Agent`, `G:\Logs\Agent`
	if got, err := chooseLayout(in); err != nil || got != (Layout{`F:\Apps\Agent`, `G:\Logs\Agent`, true}) {
		t.Fatalf("flags: %+v %v", got, err)
	}
	// The config's own log_dir wins and is never rewritten.
	in = base
	in.ConfigLogDir = `C:\Ops\Logs`
	if got, err := chooseLayout(in); err != nil || got != (Layout{DefaultInstallDirD, `C:\Ops\Logs`, false}) {
		t.Fatalf("config log_dir: %+v %v", got, err)
	}
	in.LogDirFlag = `c:\ops\logs\`
	if _, err := chooseLayout(in); err != nil {
		t.Fatalf("same dir via flag rejected: %v", err)
	}
	in.LogDirFlag = `E:\Other`
	if _, err := chooseLayout(in); err == nil || !strings.Contains(err.Error(), "contradicts") {
		t.Fatalf("contradicting -log-dir: %v", err)
	}
	for _, bad := range []string{`Coremetry`, `\\server\share\x`, `D:relative`, `/opt/agent`, `D:\a\..\Windows`} {
		in = base
		in.DirFlag = bad
		if _, err := chooseLayout(in); err == nil || !strings.Contains(err.Error(), "-dir") {
			t.Errorf("-dir %q accepted: %v", bad, err)
		}
		in = base
		in.LogDirFlag = bad
		if _, err := chooseLayout(in); err == nil || !strings.Contains(err.Error(), "-log-dir") {
			t.Errorf("-log-dir %q accepted: %v", bad, err)
		}
	}
}

func TestWriteLogDir(t *testing.T) {
	p := filepath.Join(t.TempDir(), "agent.yaml")
	orig := "# operator comment\ngateway:\n  endpoint: otel-gateway.example.internal:4317\nenvironment: prep\ncollector:\n  path: C:\\otel\\otelcol-contrib.exe" // no trailing newline
	if err := os.WriteFile(p, []byte(orig), 0o600); err != nil {
		t.Fatal(err)
	}
	if d, err := configLogDir([]byte(orig)); err != nil || d != "" {
		t.Fatalf("unset log_dir read as %q (%v)", d, err)
	}
	if err := writeLogDir(p, `E:\Logs\Coremetry\Agent`); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p)
	if !strings.HasPrefix(string(b), orig+"\n") {
		t.Fatalf("original content changed:\n%s", b)
	}
	if d, err := configLogDir(b); err != nil || d != `E:\Logs\Coremetry\Agent` {
		t.Fatalf("log_dir after write = %q (%v)", d, err)
	}
	// The agent's own strict loader accepts the result.
	// Base must be absolute on the running OS ("/base" is not on Windows).
	cfg, err := config.Parse(b, filepath.Dir(p))
	if err != nil || cfg.LogDir != `E:\Logs\Coremetry\Agent` {
		t.Fatalf("config.Parse: %v / %+v", err, cfg)
	}
	if d, _ := configLogDir(withLogDir(nil, `D:\it's`)); d != `D:\it's` {
		t.Fatalf("quote escaping: %q", d)
	}
}

func TestHardenDirs(t *testing.T) {
	got := hardenDirs(`C:\ProgramData\Coremetry\Agent`, `E:\Logs\Coremetry\Agent`,
		`C:\ProgramData\Coremetry\Agent\state`, `e:\logs\coremetry\agent\`, `C:\ProgramData\Coremetry\AgentX`, "")
	want := []string{`C:\ProgramData\Coremetry\Agent`, `E:\Logs\Coremetry\Agent`, `C:\ProgramData\Coremetry\AgentX`}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("hardenDirs = %q, want %q", got, want)
	}
}
