package app

import (
	"context"
	"io"
	"log"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/cilcenk/coremetry/hostagent/internal/config"
	"github.com/cilcenk/coremetry/hostagent/internal/control"
	"github.com/cilcenk/coremetry/hostagent/internal/dotnetauto"
	"github.com/cilcenk/coremetry/hostagent/internal/evlog"
	"github.com/cilcenk/coremetry/hostagent/internal/intent"
	"github.com/cilcenk/coremetry/hostagent/internal/javaauto"
	"github.com/cilcenk/coremetry/hostagent/internal/opampclient"
	"github.com/cilcenk/coremetry/hostagent/internal/platform"
	"github.com/cilcenk/coremetry/hostagent/internal/svctrace"
	"github.com/cilcenk/coremetry/hostagent/internal/tracing"
)

// Tracing returns the pool engine for the console commands. installDir is
// the folder of the INSTALLED agent, not of the exe that happens to run: the
// .NET package is unpacked next to it. It works next to the running service
// (one lock for the machine). A config file that cannot be read is no error
// here: TakeBackAll must work without it, everything else reports it.
func Tracing(cfgPath, installDir string, logger *log.Logger, events *evlog.Log) *tracing.Engine {
	stateDir := stateDirOf(cfgPath)
	hostID, machine := thisHost(logger)
	return newTracing(tracing.NewSystem(), cfgPath, installDir, stateDir, hostID, machine, stored(cfgPath, stateDir, hostID, machine), logger, events)
}

// ServiceTracing is Tracing for the Windows services.
func ServiceTracing(cfgPath, installDir string, logger *log.Logger, events *evlog.Log) *svctrace.Engine {
	stateDir := stateDirOf(cfgPath)
	hostID, machine := thisHost(logger)
	return newServiceTracing(svctrace.NewSystem(), cfgPath, installDir, stateDir, hostID, machine, stored(cfgPath, stateDir, hostID, machine), logger, events)
}

func stateDirOf(cfgPath string) string {
	if cfg, err := config.Load(cfgPath); err == nil {
		return cfg.StateDir
	}
	return filepath.Join(config.DefaultBaseDir(), "state")
}

// stored — what Coremetry said last, as the agent service has saved it.
func stored(cfgPath, stateDir, hostID, machine string) func() (intent.Intent, bool) {
	return func() (intent.Intent, bool) {
		if cfg, err := config.Load(cfgPath); err != nil || !cfg.OpAMP.RemoteAllowed() {
			return intent.Intent{}, err == nil
		}
		return control.StoredIntent(stateDir, hostID, machine)
	}
}

// TracingWith is for a look at the pools before the agent, and its config
// file, are there.
func TracingWith(cfg *config.Config) *tracing.Engine {
	hostID, machine := thisHost(nil)
	return tracing.New(tracing.Options{
		System: tracing.NewSystem(), Package: dotnetauto.New(""),
		Load:     func() (*config.Config, error) { return cfg, nil },
		StateDir: cfg.StateDir, HostID: hostID, Machine: machine,
	})
}

func newTracing(sys tracing.System, cfgPath, installDir, stateDir, hostID, machine string, in func() (intent.Intent, bool), logger *log.Logger, events *evlog.Log) *tracing.Engine {
	return tracing.New(tracing.Options{
		System: sys, Package: dotnetauto.New(installDir),
		Load:   func() (*config.Config, error) { return config.Load(cfgPath) },
		Intent: in, StateDir: stateDir, HostID: hostID, Machine: machine, Log: logger, Events: events,
	})
}

func newServiceTracing(sys svctrace.System, cfgPath, installDir, stateDir, hostID, machine string, in func() (intent.Intent, bool), logger *log.Logger, events *evlog.Log) *svctrace.Engine {
	return svctrace.New(svctrace.Options{
		System: sys, Package: javaauto.New(installDir), Net: dotnetauto.New(installDir),
		Load:   func() (*config.Config, error) { return config.Load(cfgPath) },
		Intent: in, StateDir: stateDir, HostID: hostID, Machine: machine, Log: logger, Events: events,
	})
}

// ProfileSender sends a CPU profile over the agent's own connection.
func ProfileSender(cfg *config.Config) (*opampclient.ProfileSender, error) {
	hostID, machine := thisHost(nil)
	return opampclient.NewProfileSender(cfg, hostID, machine)
}

func thisHost(logger *log.Logger) (hostID, machine string) {
	if logger == nil {
		logger = log.New(io.Discard, "", 0)
	}
	hostID, err := platform.HostID()
	if err != nil {
		logger.Printf("host.id unknown: %v", err)
	}
	machine, _ = os.Hostname()
	return hostID, machine
}

// poolLoop runs the engines inside the agent: eng for the IIS application
// pools, svcs for the Windows services.
type poolLoop struct {
	eng  *tracing.Engine
	svcs *svctrace.Engine

	mu    sync.Mutex
	in    intent.Intent
	known bool
}

// tracingStopWait — a write that has begun is finished; well inside the
// service's stop budget.
const tracingStopWait = 5 * time.Second

// startTracing begins the loop; stop ends it. managed: until Coremetry's last
// word is known no pool or service is added. A config that does not come from a file has
// nothing to read anew, so there is no loop (both engines are nil).
func startTracing(ctx context.Context, sys tracing.System, scm svctrace.System, cfg *config.Config, managed bool, logger *log.Logger, events *evlog.Log) (l *poolLoop, stop func()) {
	l = &poolLoop{known: !managed}
	if cfg.File == "" {
		return l, func() {}
	}
	exe, err := os.Executable()
	if err != nil {
		logger.Printf("tracing: off: %v", err)
		return l, func() {}
	}
	hostID, machine := thisHost(logger)
	l.eng = newTracing(sys, cfg.File, filepath.Dir(exe), cfg.StateDir, hostID, machine, l.intent, logger, events)
	l.svcs = newServiceTracing(scm, cfg.File, filepath.Dir(exe), cfg.StateDir, hostID, machine, l.intent, logger, events)
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	var both sync.WaitGroup
	both.Go(func() { l.eng.Run(ctx) })
	both.Go(func() { l.svcs.Run(ctx) })
	go func() {
		defer close(done)
		both.Wait()
	}()
	return l, func() {
		cancel()
		select {
		case <-done:
		case <-time.After(tracingStopWait):
			logger.Printf("tracing: still busy after %s; stopping anyway, the next start finds out how far it got", tracingStopWait)
		}
	}
}

func (l *poolLoop) intent() (intent.Intent, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.in, l.known
}

// heard takes a new intent from the control engine.
func (l *poolLoop) heard(in intent.Intent, known bool) {
	l.mu.Lock()
	l.in, l.known = in, known
	l.mu.Unlock()
	if l.eng != nil {
		l.eng.Kick()
		l.svcs.Kick()
	}
}

// component is the health entry of the pools and that of the services; none
// while nothing is selected.
func (l *poolLoop) component() map[string]control.Component {
	if l.eng == nil {
		return nil
	}
	out := map[string]control.Component{}
	add := func(name string, s tracing.Summary, ok bool) {
		if ok {
			out[name] = control.Component{Healthy: s.Healthy, Status: s.Text, LastError: s.Error}
		}
	}
	s, ok := l.eng.Summary()
	add(control.ComponentTracing, s, ok)
	s, ok = l.svcs.Summary()
	add(control.ComponentServices, s, ok)
	if len(out) == 0 {
		return nil
	}
	return out
}
