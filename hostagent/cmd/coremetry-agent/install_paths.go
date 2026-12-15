package main

import (
	"os"
	"path/filepath"
	"strings"
)

// The service binary lives under Program Files (operator 2026-12-16): the
// folder is Administrators / SYSTEM writable only, so the exe the SCM
// starts as LocalSystem cannot be swapped by a regular user — wherever the
// installer happened to run it from (Downloads, a share, a temp folder).

// ExeName — the agent binary's file name.
const ExeName = "coremetry-agent.exe"

// programFilesDir — %ProgramFiles% (a 64-bit process sees the native one).
func programFilesDir() string {
	if p := os.Getenv("ProgramFiles"); p != "" {
		return p
	}
	return `C:\Program Files`
}

// installedExePath — SAF: <ProgramFiles>\Coremetry\Agent\coremetry-agent.exe.
func installedExePath(programFiles string) string {
	return filepath.Join(programFiles, "Coremetry", "Agent", ExeName)
}

// samePath — case-insensitive, cleaned comparison (NTFS paths).
func samePath(a, b string) bool {
	return strings.EqualFold(filepath.Clean(a), filepath.Clean(b))
}
