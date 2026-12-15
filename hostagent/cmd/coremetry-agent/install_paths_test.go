package main

import (
	"path/filepath"
	"testing"
)

func TestInstalledExePath(t *testing.T) {
	pf := filepath.Join(string(filepath.Separator)+"pf", "Program Files")
	got := installedExePath(pf)
	if want := filepath.Join(pf, "Coremetry", "Agent", "coremetry-agent.exe"); got != want {
		t.Fatalf("installedExePath = %q, want %q", got, want)
	}
	t.Setenv("ProgramFiles", pf)
	if programFilesDir() != pf {
		t.Fatalf("programFilesDir = %q", programFilesDir())
	}
	t.Setenv("ProgramFiles", "")
	if programFilesDir() != `C:\Program Files` {
		t.Fatalf("fallback = %q", programFilesDir())
	}
	if !samePath(got, filepath.Join(pf, "coremetry", "AGENT", ".", "Coremetry-Agent.exe")) {
		t.Error("samePath is case sensitive")
	}
	if samePath(got, filepath.Join(pf, "other.exe")) {
		t.Error("samePath matched a different file")
	}
}
