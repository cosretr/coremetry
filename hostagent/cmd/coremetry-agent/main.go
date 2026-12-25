// Command coremetry-agent collects a Windows server's telemetry with its
// built-in OpenTelemetry Collector, run as a child process, and sends it to
// the central Collector (docs/agent/windows-agent-design.md, Faz 1).
//
//	coremetry-agent run       [-config <file>]   console or (under SCM) service
//	coremetry-agent check     [-config <file>]   validate the agent config; warn on writable paths
//	coremetry-agent render    [-config <file>]   print the Collector config
//	coremetry-agent install   [-config <file>] [-account <name>] [-dir <path>] [-log-dir <path>]
//	                          (Windows, admin; copies itself to D:\Coremetry\Agent or Program Files)
//	coremetry-agent install                      (from an unpacked Coremetry package: installs or upgrades)
//	coremetry-agent uninstall (Windows, admin; stops first; leaves the folders, prints them)
//	coremetry-agent disable | enable                                 (Windows, admin; local kill switch)
//	coremetry-agent version
//	coremetry-agent collector …                                      (internal: the built-in Collector)
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/cilcenk/coremetry/hostagent/internal/app"
	"github.com/cilcenk/coremetry/hostagent/internal/config"
	"github.com/cilcenk/coremetry/hostagent/internal/embedcol"
	"github.com/cilcenk/coremetry/hostagent/internal/evlog"
	"github.com/cilcenk/coremetry/hostagent/internal/opampclient"
	"github.com/cilcenk/coremetry/hostagent/internal/setup"
)

// ServiceName — the SCM name and Event Log source.
const ServiceName = evlog.Source

func main() {
	// The agent's own child process; before the SCM check, which it never is.
	if len(os.Args) > 1 && os.Args[1] == embedcol.Subcommand {
		os.Exit(embedcol.Main(os.Args[2:]))
	}
	// Under the SCM there are no useful args to parse first: detect it.
	if isService() {
		runService(configFromArgs(os.Args[1:]))
		return
	}
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	cmd, args := os.Args[1], os.Args[2:]
	fs := flag.NewFlagSet(cmd, flag.ExitOnError)
	cfgPath := fs.String("config", config.DefaultPath(), "agent config file")
	dir := fs.String("dir", "", "install dir (install only); default D:\\Coremetry\\Agent when D: is a fixed disk, else %ProgramFiles%\\Coremetry\\Agent")
	logDir := fs.String("log-dir", "", "log dir (install only; written into the config when it sets none); default E:\\Logs\\Coremetry\\Agent when E: is a fixed disk, else <config dir>\\logs")
	account := fs.String("account", DefaultAccount, "service account (install only); default LocalSystem like OneAgent, or \"NT SERVICE\\coremetry-agent\" for least privilege")
	_ = fs.Parse(args)

	switch cmd {
	case "version":
		fmt.Println(app.Version)
	case "check":
		abs, err := filepath.Abs(*cfgPath)
		if err != nil {
			fatal(err)
		}
		cfg, err := config.Load(abs)
		if err != nil {
			fatal(err)
		}
		fmt.Println("config ok:", abs)
		// Warn-only (operator 2026-12-16): a writable config / data dir /
		// Collector is reported, never a reason to fail the check.
		for _, f := range app.AuditPermissions(abs, cfg, log.New(io.Discard, "", 0), nil) {
			fmt.Println("warning:", f.String())
		}
		// Not an error either: the agent runs without Coremetry.
		if cfg.OpAMP != nil {
			if err := opampclient.Check(cfg.OpAMP); err != nil {
				fmt.Println("warning: opamp:", err)
			}
			if s := app.DescribeRemote(cfg); s != "" {
				fmt.Println("settings from Coremetry:", s)
			}
		}
	case "render":
		cfg, err := config.Load(*cfgPath)
		if err != nil {
			fatal(err)
		}
		b, sum, err := app.RenderFor(cfg, nil)
		if err != nil {
			fatal(err)
		}
		fmt.Printf("# sha256 %s\n%s", sum, b)
	case "run":
		os.Exit(runConsole(*cfgPath))
	case "install":
		if done := installPackage(fs, *account, *dir, *logDir); done {
			return
		}
		abs, err := filepath.Abs(*cfgPath)
		if err != nil {
			fatal(err)
		}
		if _, err := config.Load(abs); err != nil {
			fatal(err)
		}
		lay, err := serviceLayout(abs, *dir, *logDir)
		if err != nil {
			fatal(err)
		}
		if err := installService(abs, *account, lay); err != nil {
			fatal(err)
		}
		fmt.Println("service installed:", ServiceName)
		fmt.Println("binary:", installedExePath(lay.InstallDir))
		fmt.Println("logs:", lay.LogDir)
	case "uninstall":
		kept, err := uninstallService()
		if err != nil {
			fatal(err)
		}
		fmt.Println("service removed:", ServiceName)
		for _, k := range kept {
			fmt.Println("left in place (delete by hand if not needed):", k)
		}
	case "disable":
		if err := disableService(); err != nil {
			fatal(err)
		}
		fmt.Println("service stopped and disabled:", ServiceName)
	case "enable":
		if err := enableService(); err != nil {
			fatal(err)
		}
		fmt.Println("service enabled and started:", ServiceName)
	default:
		usage()
		os.Exit(2)
	}
}

// installPackage — "install" without -config, started from an unpacked
// Coremetry package (internal/setup). false = there is none.
func installPackage(fs *flag.FlagSet, account, dir, logDir string) bool {
	explicit := false
	fs.Visit(func(f *flag.Flag) { explicit = explicit || f.Name == "config" })
	exe, err := os.Executable()
	if err != nil || explicit || !setup.Present(filepath.Dir(exe)) {
		return false
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	err = setup.Run(ctx, setup.Options{Dir: filepath.Dir(exe), Exe: exe, Version: app.Version, DataDir: config.DefaultBaseDir(),
		Host: newSetupHost(account, dir, logDir), Out: os.Stdout, Now: time.Now})
	if err != nil {
		if !errors.Is(err, setup.ErrReported) {
			fatal(err)
		}
		stop()
		os.Exit(1)
	}
	return true
}

// serviceLayout decides where the binary and the logs go for a config file.
func serviceLayout(cfgPath, dir, logDir string) (Layout, error) {
	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		return Layout{}, err
	}
	cfgLog, err := configLogDir(raw)
	if err != nil {
		return Layout{}, err
	}
	return chooseLayout(LayoutInput{
		Fixed: fixedDrive, ProgramFiles: programFilesDir(), DataDir: filepath.Dir(cfgPath),
		DirFlag: dir, LogDirFlag: logDir, ConfigLogDir: cfgLog,
	})
}

func runConsole(cfgPath string) int {
	cfg, err := config.Load(cfgPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	logger, closer, err := app.OpenLogger(cfg.LogDir, os.Stderr)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer closer.Close()
	app.AuditPermissions(cfgPath, cfg, logger, nil)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := app.Run(ctx, cfg, logger, evlog.New(nil, nil)); err != nil {
		logger.Printf("fatal: %v", err)
		return 1
	}
	return 0
}

// configFromArgs picks -config from the service's ImagePath args.
func configFromArgs(args []string) string {
	fs := flag.NewFlagSet("service", flag.ContinueOnError)
	p := fs.String("config", config.DefaultPath(), "")
	if len(args) > 0 && args[0] == "run" {
		args = args[1:]
	}
	_ = fs.Parse(args)
	return *p
}

func usage() {
	fmt.Fprintln(os.Stderr, "usage: coremetry-agent run|check|render|install|uninstall|disable|enable|version [-config file] [-account name] [-dir path] [-log-dir path]")
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "error:", err)
	os.Exit(1)
}
