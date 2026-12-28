package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/cilcenk/coremetry/hostagent/internal/app"
	"github.com/cilcenk/coremetry/hostagent/internal/config"
	"github.com/cilcenk/coremetry/hostagent/internal/evlog"
	"github.com/cilcenk/coremetry/hostagent/internal/svctrace"
	"github.com/cilcenk/coremetry/hostagent/internal/tracing"
)

// errNoService — the agent is not installed.
var errNoService = errors.New("not installed")

// interruptible — Ctrl+C ends what runs in an orderly way.
func interruptible() (context.Context, func()) {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	return ctx, stop
}

func eventLog() *evlog.Log {
	sink, _ := evlog.OpenSink()
	return evlog.New(sink, nil)
}

// installedDir — the folder of the installed agent; without one the folder
// install would choose now.
func installedDir(dirFlag string) string {
	if a, err := installedAgent(); err == nil && a != nil {
		return filepath.Dir(a.Exe)
	}
	lay, err := chooseLayout(LayoutInput{Fixed: fixedDrive, ProgramFiles: programFilesDir(), DataDir: config.DefaultBaseDir(), DirFlag: dirFlag})
	if err != nil {
		return dirFlag
	}
	return lay.InstallDir
}

// poolTarget finds the engine and the config file for "pools": the ones the
// service uses.
func poolTarget(cfgFlag string, cfgGiven bool, dirFlag string, change bool) (*tracing.Engine, string, error) {
	a, err := installedAgent()
	if err != nil {
		return nil, "", err
	}
	self, _ := os.Executable()
	file, err := poolConfig(a, cfgFlag, cfgGiven, self, change)
	if err != nil {
		return nil, "", err
	}
	return app.Tracing(file, installedDir(dirFlag), nil, eventLog()), file, nil
}

// poolConfig — which agent.yaml, and may the pools be changed at all? a is
// nil when the agent is not installed; self is the running program.
func poolConfig(a *agentInfo, cfgFlag string, cfgGiven bool, self string, change bool) (string, error) {
	if a == nil {
		if change {
			return "", errors.New("ajan kurulu değil: havuzlar kurulumda (coremetry-agent install) ya da kurulumdan sonra seçilir")
		}
		return cfgFlag, nil
	}
	if cfgGiven && !samePath(cfgFlag, a.Config) {
		return "", fmt.Errorf("servis başka bir ayar dosyası kullanıyor: %s (-config yazmayın)", a.Config)
	}
	if !change {
		return a.Config, nil
	}
	if a.Disabled {
		return "", errors.New("ajan kapalı (disable): önce coremetry-agent enable çalıştırın")
	}
	// Another build may carry another .NET or Java package; it and the service
	// would rewrite the pools and services in turn.
	if !samePath(self, a.Exe) {
		return "", fmt.Errorf("bu komutu kurulu ajanla çalıştırın: %s", a.Exe)
	}
	return a.Config, nil
}

// serviceTarget is poolTarget for "services".
func serviceTarget(cfgFlag string, cfgGiven bool, dirFlag string, change bool) (*svctrace.Engine, error) {
	a, err := installedAgent()
	if err != nil {
		return nil, err
	}
	if a == nil && change {
		return nil, errors.New("ajan kurulu değil")
	}
	self, _ := os.Executable()
	file, err := poolConfig(a, cfgFlag, cfgGiven, self, change)
	if err != nil {
		return nil, err
	}
	return app.ServiceTracing(file, installedDir(dirFlag), nil, eventLog()), nil
}

// undoPools takes every pool and every service back for disable and uninstall. The error says
// that a pool is still set up for tracing, or that nobody can tell.
func undoPools(dirFlag, cmd string, out io.Writer) error {
	file := config.DefaultPath()
	if a, err := installedAgent(); err == nil && a != nil {
		file = a.Config
	}
	_, err := undo(file, dirFlag, cmd, out)
	return err
}

// finishPools is uninstall without a service.
func finishPools(cfgFlag, dirFlag string, out io.Writer) (found bool, err error) {
	file, err := filepath.Abs(cfgFlag)
	if err != nil {
		return false, err
	}
	return undo(file, dirFlag, "uninstall", out)
}

// againText is the command that finishes what is left. Without the service
// nobody else knows where the config file is.
func againText(cmd, file string) string {
	if cmd == "uninstall" && !samePath(file, config.DefaultPath()) {
		cmd += ` -config "` + file + `"`
	}
	return "coremetry-agent " + cmd
}

func undo(file, dirFlag, cmd string, out io.Writer) (found bool, err error) {
	events := eventLog()
	defer events.Close()
	ctx, stop := interruptible()
	defer stop()
	// The services first: that needs no waiting.
	found, serr := takeBackServices(ctx, app.ServiceTracing(file, installedDir(dirFlag), nil, events), out, func(left string) {
		events.Warning("service-tracing-left", evlog.IDTracing, "coremetry-agent "+cmd+" could not bring the variables of these Windows services back: "+left)
	})
	still, pools, err := takeBackPools(ctx, app.Tracing(file, installedDir(dirFlag), nil, events), againText(cmd, file), out, func(left string) {
		events.Warning("tracing-left", evlog.IDTracing, "coremetry-agent "+cmd+" could not bring these IIS application pools back completely: "+left)
	})
	switch {
	case err != nil:
		err = fmt.Errorf("IIS havuzlarındaki izleme geri alınamadı: %w", err)
	case len(still) > 0:
		err = fmt.Errorf("izleme değişkenleri şu havuzlarda kaldı: %s", strings.Join(still, ", "))
	}
	return found || pools, errors.Join(serr, err)
}
