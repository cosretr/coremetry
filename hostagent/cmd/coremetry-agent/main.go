// Command coremetry-agent collects a Windows server's telemetry with its
// built-in OpenTelemetry Collector, run as a child process, and sends it to
// the central Collector (docs/agent/windows-agent-design.md, Faz 1).
//
//	coremetry-agent run       [-config <file>]   console or (under SCM) service
//	coremetry-agent check     [-config <file>]   validate the agent config; warn on writable paths
//	coremetry-agent render    [-config <file>]   print the Collector config
//	coremetry-agent install   [-config <file>] [-account <name>] [-dir <path>] [-log-dir <path>]
//	                          (Windows, admin; copies itself to D:\Coremetry\Agent or Program Files)
//	                          no config file yet: [-endpoint <host:port> -env <name>] [-service-name <name>]
//	                          [-ca-file <pem>] writes it; without them a file to fill in is created
//	                          IIS application pools to trace: asked on a console when the config file has no
//	                          tracing block; without questions: -iis-pools all|none|"A,B" [-recycle-pools]
//	coremetry-agent install   [-dir <path>] [-log-dir <path>] [-account <name>] [-iis-pools …] [-recycle-pools]
//	                          (from an unpacked Coremetry package: checks the connection, installs or upgrades,
//	                          starts the service, then the same step about the IIS application pools)
//	coremetry-agent pools                        (Windows, admin) list the IIS application pools and their state
//	coremetry-agent pools select [-iis-pools all|none|"A,B"] [-recycle-pools]
//	                          (Windows, admin) choose them again; a pool is restarted only when asked for here
//	coremetry-agent services                     (Windows, admin) list the Windows services that run Java or .NET and their state
//	coremetry-agent services retry <name>        (Windows, admin) trace one again that was taken back after a failure;
//	                          the services are chosen in agent.yaml (service_tracing); none is ever restarted
//	coremetry-agent uninstall (Windows, admin; stops, takes the IIS pools and services back, removes the service; leaves the
//	                          folders, prints them; once more finishes pools that had not restarted yet)
//	coremetry-agent disable | enable             (Windows, admin; local kill switch; disable takes the pools and services back)
//	coremetry-agent profile -pool <name> [-out <file>] [-duration 10s] [-send]
//	                          (Windows, admin) write a CPU profile (pprof) of one IIS application pool to a
//	                          file on this server; by hand only, restarts nothing; -send: also to Coremetry (profile.go)
//	coremetry-agent gac                          (Windows) list the OpenTelemetry assemblies in the global assembly cache
//	coremetry-agent gac -remove [-yes]           (Windows, admin) take out those of another product that stand in the way of
//	                          tracing: backup, question, removal; by hand only, restarts nothing (gac.go)
//	coremetry-agent gac restore [-backup <name>] [-yes]   (Windows, admin) put them back
//	coremetry-agent version
//	coremetry-agent collector …                                      (internal: the built-in Collector)
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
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
	if cmd == "profile" {
		os.Exit(runProfile(args, screen(os.Stdout), screen(os.Stderr)))
	}
	if cmd == "gac" {
		os.Exit(runGAC(args))
	}
	sub := ""
	if cmd == "pools" && len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		if sub, args = args[0], args[1:]; sub != "select" {
			usage()
			os.Exit(2)
		}
	}
	if cmd == "services" && len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		if args[0] != "retry" || len(args) < 2 || strings.HasPrefix(args[1], "-") {
			usage()
			os.Exit(2)
		}
		sub, args = args[1], args[2:]
	}
	fs := flag.NewFlagSet(cmd, flag.ExitOnError)
	cfgPath := fs.String("config", config.DefaultPath(), "agent config file")
	dir := fs.String("dir", "", "install dir (install only); default D:\\Coremetry\\Agent when D: is a fixed disk, else %ProgramFiles%\\Coremetry\\Agent")
	logDir := fs.String("log-dir", "", "log dir (install only; written into the config when it sets none); default E:\\Logs\\Coremetry\\Agent when E: is a fixed disk, else <config dir>\\logs")
	account := fs.String("account", DefaultAccount, "service account (install only); default LocalSystem like OneAgent, or \"NT SERVICE\\coremetry-agent\" for least privilege")
	var fresh NewConfig
	fs.StringVar(&fresh.Endpoint, "endpoint", "", "central Collector address, host:port or https://host:port (install only; writes a new config file)")
	fs.StringVar(&fresh.Environment, "env", "", "environment, e.g. prep or prod (install only; with -endpoint)")
	fs.StringVar(&fresh.ServiceName, "service-name", "", "service name of this server's own data (install only; with -endpoint); default: the computer's name")
	fs.StringVar(&fresh.CAFile, "ca-file", "", "organisation CA certificate, PEM; copied next to the config file (install only; with -endpoint)")
	var pf poolFlags
	fs.StringVar(&pf.spec, "iis-pools", "", "IIS application pools to trace: all, none or names separated by commas (install, pools select); no question is asked then")
	fs.BoolVar(&pf.recycle, "recycle-pools", false, "restart the chosen pools that run, so that tracing starts now (install, pools select); default: wait for their own next restart")
	_ = fs.Parse(args)
	cfgGiven := false
	fs.Visit(func(f *flag.Flag) {
		pf.given = pf.given || f.Name == "iis-pools"
		cfgGiven = cfgGiven || f.Name == "config"
	})
	talk := &prompt{in: bufio.NewReader(os.Stdin), out: screen(os.Stdout)}
	interactive := isConsole(os.Stdin) && isConsole(os.Stdout)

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
		if s := app.DescribeEvents(cfg); s != "" {
			fmt.Fprintln(talk.out, "Windows olayları:", s)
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
		if cfg.Tracing != nil {
			ctx, stop := interruptible()
			defer stop()
			checkPools(ctx, app.Tracing(abs, installedDir(*dir), nil, nil), cfg.Tracing, talk.out)
		}
		if cfg.ServiceTracing != nil {
			ctx, stop := interruptible()
			defer stop()
			checkSelectedServices(ctx, app.ServiceTracing(abs, installedDir(*dir), nil, nil), cfg.ServiceTracing, talk.out)
		}
	case "services":
		eng, err := serviceTarget(*cfgPath, cfgGiven, *dir, sub != "")
		if err != nil {
			fatal(err)
		}
		ctx, stop := interruptible()
		defer stop()
		if sub != "" {
			err = retryService(ctx, eng, sub, talk.out)
		} else {
			err = listServices(ctx, eng, talk.out)
		}
		if err != nil {
			fatal(err)
		}
	case "pools":
		eng, file, err := poolTarget(*cfgPath, cfgGiven, *dir, sub == "select")
		if err != nil {
			fatal(err)
		}
		if sub == "select" {
			err = selectPools(interruptible, eng, file, pf, interactive, talk)
		} else {
			ctx, stop := interruptible()
			defer stop()
			err = listPools(ctx, eng, talk.out)
		}
		if err != nil {
			fatal(err)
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
		if self, err := os.Executable(); err == nil && !cfgGiven && setup.Present(filepath.Dir(self)) {
			if !fresh.empty() {
				fatal(errors.New("bu klasörde Coremetry paketi var, adresler ondan gelir: -endpoint, -env, -service-name ve -ca-file yazmayın"))
			}
			installPackage(self, newSetupHost(*account, *dir, *logDir), &packagePools{flags: pf, interactive: interactive, talk: talk})
			return
		}
		abs, err := filepath.Abs(*cfgPath)
		if err != nil {
			fatal(err)
		}
		undo, err := createConfig(abs, fresh)
		if errors.Is(err, errFillIn) {
			talk.say("%s", fillIn(abs))
			os.Exit(1)
		}
		if err != nil {
			fatal(err)
		}
		fatal := func(err error) { undo(); fatal(err) }
		cfg, err := config.Load(abs)
		if err != nil {
			fatal(err)
		}
		step, err := planPools(cfg.Tracing != nil, pf, interactive)
		if err != nil {
			fatal(err)
		}
		lay, err := serviceLayout(abs, *dir, *logDir)
		if err != nil {
			fatal(err)
		}
		eng := app.Tracing(abs, lay.InstallDir, nil, eventLog())
		if step == stepFlag {
			ctx, stop := interruptible()
			err := checkFlag(ctx, eng, pf)
			stop()
			if err != nil {
				fatal(err)
			}
		}
		if err := installService(abs, *account, lay); err != nil {
			fatal(err)
		}
		fmt.Println("service installed:", ServiceName)
		fmt.Println("config:", abs)
		fmt.Println("binary:", installedExePath(lay.InstallDir))
		fmt.Println("logs:", lay.LogDir)
		talk.later = poolsCommand(installedExePath(lay.InstallDir))
		// The service does not run yet, and from here on it stays installed:
		// what goes wrong with the pools is no reason to take the agent away.
		if err := installPools(interruptible, eng, abs, step, pf, talk); err != nil {
			fmt.Fprintln(screen(os.Stderr), "error: ajan kuruldu, IIS havuzları için istenen tamamlanmadı:", err)
			os.Exit(1)
		}
		talk.say("Servisi başlatmak için: Start-Service %s\n", ServiceName)
	case "uninstall":
		sweepProfile(talk.out)
		var poolErr error
		kept, err := uninstallService(func() error {
			poolErr = undoPools(*dir, "uninstall", talk.out)
			if errors.Is(poolErr, context.Canceled) {
				return poolErr // told to stop before anything was taken back
			}
			return nil
		})
		if errors.Is(err, errNoService) {
			// Removed before, while pools were still waiting for their restart.
			if found, perr := finishPools(*cfgPath, *dir, talk.out); found {
				if perr != nil {
					fatal(perr)
				}
				return
			}
		}
		if err != nil {
			fatal(err)
		}
		fmt.Println("service removed:", ServiceName)
		for _, k := range kept {
			fmt.Println("left in place (delete by hand if not needed):", k)
		}
		if poolErr != nil {
			fatal(poolErr)
		}
	case "disable":
		sweepProfile(talk.out)
		if err := disableService(func() error { return undoPools(*dir, "disable", talk.out) }); err != nil {
			fatal(err)
		}
		fmt.Println("service stopped and disabled:", ServiceName)
	case "enable":
		if err := enableService(); err != nil {
			fatal(err)
		}
		fmt.Println("service enabled and started:", ServiceName)
		if a, err := installedAgent(); err == nil && a != nil {
			cfg, err := config.Load(a.Config)
			if err == nil && cfg.Tracing.Any() {
				talk.say("Seçili IIS havuzlarına izleme yeniden yazılır (%s); havuz yeniden başlayınca devreye girer.\n", choiceText(cfg.Tracing))
			}
			if err == nil && cfg.ServiceTracing.Any() {
				talk.say("Seçili servislere izleme yeniden yazılır (%s); servis yeniden başlayınca devreye girer.\n", strings.Join(cfg.ServiceTracing.Services, ", "))
			}
		}
	default:
		usage()
		os.Exit(2)
	}
}

// fillIn — the last lines when a config file was made to be filled in. Whoever
// has a package and took only the exe out of the ZIP ends up here too.
func fillIn(cfgPath string) string {
	return "config file created: " + cfgPath + "\n" +
		"not installed yet: set gateway.endpoint in that file, then run the same command again\n\n" +
		"Coremetry'den indirdiğiniz paketi kullanıyorsanız bu dosyayı doldurmayın: ZIP'in tamamını bir klasöre açıp\nkomutu orada çalıştırın.\n"
}

// installPackage — "install" without -config, started from an unpacked
// Coremetry package (internal/setup).
func installPackage(exe string, host setup.Host, pools *packagePools) {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	pools.release = stop
	pools.look = func(cfg *config.Config) poolEngine { return app.TracingWith(cfg) }
	pools.engine = func(cfgPath, dir string) poolEngine { return app.Tracing(cfgPath, dir, nil, eventLog()) }
	err := setup.Run(ctx, setup.Options{Dir: filepath.Dir(exe), Exe: exe, Version: app.Version, DataDir: config.DefaultBaseDir(),
		Host: host, Pools: pools, Out: pools.talk.out, Now: time.Now})
	if err != nil {
		if !errors.Is(err, setup.ErrReported) {
			fatal(err)
		}
		stop()
		os.Exit(1)
	}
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
	sweepAtStart(logger)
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
	fmt.Fprintln(os.Stderr, `usage: coremetry-agent run|check|render|install|pools|pools select|services|services retry|gac|gac restore|profile|uninstall|disable|enable|version [-config file]
  install       [-account name] [-dir path] [-log-dir path] [-endpoint host:port -env name [-service-name name] [-ca-file pem]]
                [-iis-pools all|none|"A,B" [-recycle-pools]]
                in the folder of an unpacked Coremetry package: installs or upgrades and starts; the addresses come from the package
  pools         list the IIS application pools and whether they are traced
  pools select  [-iis-pools all|none|"A,B"] [-recycle-pools]
  services      list the Windows services that run Java or .NET and whether they are traced (chosen in agent.yaml: service_tracing)
  services retry name   trace a service again that was taken back after a failure
  gac           [-remove [-yes]]   list the OpenTelemetry assemblies in the global assembly cache; -remove: take out those of others that stand in the way of tracing, after a backup and a question
  gac restore   [-backup name] [-yes]   put them back
  profile       -pool name [-out file] [-duration 10s] [-send]   CPU profile (pprof) of one IIS application pool, to a file (default: in the log dir); -send: also to Coremetry
  disable, uninstall   also take the IIS application pools and Windows services back; none is restarted`)
}

func fatal(err error) {
	fmt.Fprintln(screen(os.Stderr), "error:", err)
	os.Exit(1)
}
