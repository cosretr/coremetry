package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/cilcenk/coremetry/hostagent/internal/control"
)

// Install layout (operator 2026-12-16): on the organisation's Windows
// servers applications live on D:\ and logs on E:\. install therefore
// defaults to D:\Coremetry\Agent for the binary and E:\Logs\Coremetry\Agent
// for the logs when those drives are fixed local disks, and falls back to
// %ProgramFiles%\Coremetry\Agent and <data dir>\logs otherwise. -dir and
// -log-dir override. Every dir used is hardened (service_windows.go):
// D: / E: roots are usually less protected than C:\Program Files.

// ExeName — the agent binary's file name.
const ExeName = "coremetry-agent.exe"

// Defaults on the organisation's drive layout.
const (
	DefaultInstallDirD = `D:\Coremetry\Agent`
	DefaultLogDirE     = `E:\Logs\Coremetry\Agent`
)

// programFilesDir — %ProgramFiles% (a 64-bit process sees the native one).
func programFilesDir() string {
	if p := os.Getenv("ProgramFiles"); p != "" {
		return p
	}
	return `C:\Program Files`
}

// winJoin joins Windows path parts with `\` on any OS (pure tests run on
// macOS / Linux too).
func winJoin(parts ...string) string {
	out := ""
	for _, p := range parts {
		if p == "" {
			continue
		}
		if out == "" {
			out = strings.TrimRight(p, `\/`)
			continue
		}
		out += `\` + strings.Trim(p, `\/`)
	}
	return out
}

// installedExePath — <install dir>\coremetry-agent.exe.
func installedExePath(installDir string) string { return winJoin(installDir, ExeName) }

// samePath — case-insensitive, cleaned comparison (NTFS paths).
func samePath(a, b string) bool {
	clean := func(p string) string {
		return strings.TrimRight(filepath.Clean(strings.ReplaceAll(p, `/`, `\`)), `\`)
	}
	return strings.EqualFold(clean(a), clean(b))
}

// localAbsRE — a local drive path (X:\…); UNC and relative paths are not
// install / log targets.
var localAbsRE = regexp.MustCompile(`^[A-Za-z]:\\`)

// validLocalDir — SAF: absolute local-drive path without "." / ".."
// segments.
func validLocalDir(flag, p string) error {
	if !localAbsRE.MatchString(p) {
		return fmt.Errorf("%s %q: want an absolute local path like D:\\Coremetry\\Agent", flag, p)
	}
	for _, seg := range strings.Split(p[3:], `\`) {
		if seg == "." || seg == ".." {
			return fmt.Errorf("%s %q: no . or .. segments", flag, p)
		}
	}
	return nil
}

// LayoutInput — what the layout decision depends on.
type LayoutInput struct {
	Fixed        func(drive byte) bool // fixed local disk (DRIVE_FIXED)?
	ProgramFiles string
	DataDir      string // the config file's folder
	DirFlag      string // -dir
	LogDirFlag   string // -log-dir
	ConfigLogDir string // log_dir set in the config file ("" = not set)
}

// Layout — where install puts the binary and the logs.
type Layout struct {
	InstallDir  string
	LogDir      string
	WriteLogDir bool // the config sets no log_dir: install writes LogDir into it
}

// chooseLayout — SAF: flags first, then D: / E: when they are fixed
// disks, then Program Files / <data dir>\logs. An operator's log_dir in
// the config is never overwritten; a -log-dir that contradicts it is an
// error rather than a silent pick.
func chooseLayout(in LayoutInput) (Layout, error) {
	var l Layout
	fixed := func(d byte) bool { return in.Fixed != nil && in.Fixed(d) }
	switch {
	case in.DirFlag != "":
		if err := validLocalDir("-dir", in.DirFlag); err != nil {
			return l, err
		}
		l.InstallDir = in.DirFlag
	case fixed('D'):
		l.InstallDir = DefaultInstallDirD
	default:
		l.InstallDir = winJoin(in.ProgramFiles, "Coremetry", "Agent")
	}
	if in.LogDirFlag != "" {
		if err := validLocalDir("-log-dir", in.LogDirFlag); err != nil {
			return l, err
		}
	}
	switch {
	case in.ConfigLogDir != "":
		if in.LogDirFlag != "" && !samePath(in.LogDirFlag, in.ConfigLogDir) {
			return l, fmt.Errorf("-log-dir %s contradicts log_dir %s in the config: drop the flag or edit the config", in.LogDirFlag, in.ConfigLogDir)
		}
		l.LogDir = in.ConfigLogDir
	case in.LogDirFlag != "":
		l.LogDir, l.WriteLogDir = in.LogDirFlag, true
	case fixed('E'):
		l.LogDir, l.WriteLogDir = DefaultLogDirE, true
	default:
		l.LogDir, l.WriteLogDir = winJoin(in.DataDir, "logs"), true
	}
	return l, nil
}

// configLogDir — the log_dir the file sets explicitly ("" when unset).
// config.Load cannot tell: it fills in the default.
func configLogDir(b []byte) (string, error) {
	var v struct {
		LogDir string `yaml:"log_dir"`
	}
	if err := yaml.Unmarshal(b, &v); err != nil {
		return "", fmt.Errorf("config: %w", err)
	}
	return strings.TrimSpace(v.LogDir), nil
}

// withLogDir — the file with a top-level log_dir appended (single-quoted:
// backslashes stay literal). Comments and key order are untouched.
func withLogDir(b []byte, dir string) []byte {
	out := append([]byte{}, b...)
	if len(out) > 0 && out[len(out)-1] != '\n' {
		out = append(out, '\n')
	}
	line := "# written by coremetry-agent install\nlog_dir: '" + strings.ReplaceAll(dir, "'", "''") + "'\n"
	return append(out, line...)
}

// writeLogDir appends log_dir to the config file.
func writeLogDir(cfgPath, dir string) error {
	b, err := os.ReadFile(cfgPath)
	if err != nil {
		return err
	}
	return replaceConfig(cfgPath, withLogDir(b, dir))
}

// replaceConfig puts new content into a config file that is there (temp file
// + rename; the running service may read it at any moment).
func replaceConfig(cfgPath string, b []byte) error {
	st, err := os.Stat(cfgPath)
	if err != nil {
		return err
	}
	return control.WriteAtomic(cfgPath, b, st.Mode().Perm())
}

// hardenDirs — SAF: the dirs that get the data-dir DACL, in order, without
// duplicates or dirs nested in one already listed (they inherit).
func hardenDirs(dirs ...string) []string {
	var out []string
next:
	for _, d := range dirs {
		if d == "" {
			continue
		}
		for _, o := range out {
			if samePath(d, o) || strings.HasPrefix(strings.ToLower(winJoin(d, "")+`\`), strings.ToLower(winJoin(o, "")+`\`)) {
				continue next
			}
		}
		out = append(out, d)
	}
	return out
}
