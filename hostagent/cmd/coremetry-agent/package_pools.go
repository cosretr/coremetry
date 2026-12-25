package main

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/cilcenk/coremetry/hostagent/internal/config"
	"github.com/cilcenk/coremetry/hostagent/internal/iispool"
)

// packagePools is the part of a package install about the IIS application
// pools (setup.Pools). The questions and what follows them are those of
// "install" and "pools select"; here the service runs already.
type packagePools struct {
	flags       poolFlags
	interactive bool
	talk        *prompt
	// release gives Ctrl+C back to the system before a question is asked.
	release func()
	// look is an engine for a configuration that may not be on the disk yet;
	// engine is the one of the installed agent.
	look   func(*config.Config) poolEngine
	engine func(cfgPath, installDir string) poolEngine
}

// Plan implements setup.Pools.
func (p *packagePools) Plan(ctx context.Context, cfg *config.Config, disabled bool) error {
	asked := p.flags.given || p.flags.recycle
	if cfg.Tracing != nil {
		if p.flags.given { // even when it will not be carried out
			_, _, err := splitPools(p.flags.spec)
			return err
		}
		return nil
	}
	if disabled {
		if asked {
			return errors.New("ajan kapalı (disable), havuz seçilemez: -iis-pools ve -recycle-pools yazmayın ya da önce coremetry-agent enable çalıştırın")
		}
		return nil
	}
	step, err := planPools(false, p.flags, p.interactive)
	if err != nil || step != stepFlag {
		return err
	}
	return checkFlag(ctx, p.look(cfg), p.flags)
}

// Choose implements setup.Pools.
func (p *packagePools) Choose(cfgPath, installDir string) error {
	p.release()
	p.talk.later = poolsCommand(installedExePath(installDir))
	if err := p.choose(cfgPath, installDir); err != nil {
		return fmt.Errorf("%w\nHavuzları yeniden seçmek için: %s", err, p.talk.later)
	}
	return nil
}

func (p *packagePools) choose(cfgPath, installDir string) error {
	cfg, err := config.Load(cfgPath)
	if err != nil {
		return err
	}
	if cfg.Tracing != nil {
		return p.keep(cfg.Tracing)
	}
	step, err := planPools(false, p.flags, p.interactive)
	if err != nil {
		return err
	}
	p.talk.intro = "Ajan çalışıyor. Son adım IIS havuzları; Ctrl+C ile bırakırsanız ajan kurulu kalır, hiçbir havuz izlenmez.\n\n"
	return installPools(interruptible, p.engine(cfgPath, installDir), cfgPath, step, p.flags, p.talk)
}

// keep — an earlier choice is never changed by an install. A deployment tool
// may repeat its command: the same choice again is no error.
func (p *packagePools) keep(t *config.Tracing) error {
	if (p.flags.given || p.flags.recycle) && !p.same(t) {
		return fmt.Errorf("agent.yaml'daki seçim korundu (%s), -iis-pools ve -recycle-pools uygulanmadı", choiceText(t))
	}
	if t.Any() {
		p.talk.say("IIS havuzları: agent.yaml'daki seçim korunuyor (%s); hiçbir havuz yeniden başlatılmadı.\n", choiceText(t))
	}
	return nil
}

func (p *packagePools) same(t *config.Tracing) bool {
	names, all, err := splitPools(p.flags.spec)
	if err != nil || all || t.Pools.All {
		return err == nil && all == t.Pools.All
	}
	keys := func(in []string) []string {
		var out []string
		for _, n := range in {
			out = append(out, iispool.Key(n))
		}
		slices.Sort(out)
		return slices.Compact(out)
	}
	return slices.Equal(keys(names), keys(t.Pools.Names))
}

// poolsCommand is what to type for the pools later. Only the installed exe
// may change them, and its folder is not in PATH. A path without a space works
// in cmd as it does in PowerShell, which needs the & for a quoted one.
func poolsCommand(exe string) string {
	if strings.ContainsAny(exe, " ()&'") {
		exe = "& '" + strings.ReplaceAll(exe, "'", "''") + "'"
	}
	return exe + " pools select"
}
