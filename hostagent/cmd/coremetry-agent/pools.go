package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/cilcenk/coremetry/hostagent/internal/config"
	"github.com/cilcenk/coremetry/hostagent/internal/iispool"
	"github.com/cilcenk/coremetry/hostagent/internal/tracing"
)

// poolEngine is what the commands use of *tracing.Engine.
type poolEngine interface {
	Look(context.Context) (tracing.Report, error)
	Selected(context.Context, []string) (tracing.Report, error)
	Recycle(context.Context, []string, func(tracing.PoolStatus, error)) error
	TakeBackAll(context.Context, func(time.Time, []string)) ([]string, []tracing.Left, error)
}

// poolFlags — how the pools are chosen without a question.
type poolFlags struct {
	given   bool // -iis-pools was there, whatever its value
	spec    string
	recycle bool
}

// agentInfo is the installed service.
type agentInfo struct {
	Exe, Config string
	Disabled    bool // by "disable"
	Running     bool
}

// poolStep is what install does about the pools.
type poolStep int

const (
	stepKeep   poolStep = iota // agent.yaml says it already
	stepFlag                   // -iis-pools
	stepAsk                    // a person is there
	stepSilent                 // nobody to ask: none is chosen
)

// planPools decides before install changes anything.
func planPools(hasBlock bool, f poolFlags, interactive bool) (poolStep, error) {
	if f.given {
		if _, _, err := splitPools(f.spec); err != nil {
			return 0, err
		}
	}
	switch {
	case hasBlock && (f.given || f.recycle):
		return 0, errors.New("agent.yaml havuz seçimini (tracing) zaten içeriyor: -iis-pools ve -recycle-pools olmadan kurun, seçimi kurulumdan sonra \"pools select\" ile değiştirin")
	case hasBlock:
		return stepKeep, nil
	case f.given:
		return stepFlag, nil
	case interactive:
		return stepAsk, nil
	case f.recycle:
		return 0, errors.New("-recycle-pools yalnız -iis-pools ile birlikte kullanılır")
	}
	return stepSilent, nil
}

// noIIS — there is nothing to choose on this server.
func noIIS(err error) bool {
	return errors.Is(err, tracing.ErrNoIIS) || errors.Is(err, tracing.ErrUnsupported)
}

// checkFlag looks whether -iis-pools can be meant for this server, before
// install does anything.
func checkFlag(ctx context.Context, eng poolEngine, f poolFlags) error {
	names, _, err := splitPools(f.spec)
	if err != nil || len(names) == 0 {
		return err
	}
	rep, err := eng.Look(ctx)
	if noIIS(err) {
		return fmt.Errorf("-iis-pools: bu sunucuda IIS yok: %s", strings.Join(names, ", "))
	}
	if err != nil {
		return fmt.Errorf("IIS havuzları okunamadı: %w", err)
	}
	_, err = pickFlag(f.spec, rep)
	return err
}

// hint — how to choose the pools another time.
func (c *prompt) hint() string {
	return "Sonradan seçmek için: " + cmp.Or(c.later, "coremetry-agent pools select") + "\n"
}

// installPools is the last step of install: the service exists (after a
// package install it runs, too). An error means that what was asked for did
// not happen; the agent itself is installed.
func installPools(ctx func() (context.Context, func()), eng poolEngine, cfgPath string, step poolStep, f poolFlags, c *prompt) error {
	switch step {
	case stepKeep:
		cfg, err := config.Load(cfgPath)
		if err != nil {
			return err
		}
		if cfg.Tracing.Any() {
			c.say("IIS havuzları: agent.yaml'daki seçim geçerli (%s); servis başlayınca uygulanır, havuzlar yeniden başlatılmaz.\n", choiceText(cfg.Tracing))
		}
		return nil
	case stepAsk, stepSilent:
		run, stop := ctx()
		rep, err := eng.Look(run)
		stop()
		if noIIS(err) {
			return nil
		}
		if err != nil {
			c.say("IIS havuzları okunamadı, hiçbiri izlenmeyecek: %v\n%s", err, c.hint())
			return nil
		}
		if step == stepSilent {
			c.say("IIS havuzları: hiçbiri seçilmedi, hiçbiri izlenmeyecek.\n%s", c.hint())
			return nil
		}
		c.say("\n")
		return askPools(ctx, eng, cfgPath, rep, f.recycle, c)
	}
	return flagPools(ctx, eng, cfgPath, f, c)
}

// selectPools is "pools select".
func selectPools(ctx func() (context.Context, func()), eng poolEngine, cfgPath string, f poolFlags, interactive bool, c *prompt) error {
	if f.given {
		return flagPools(ctx, eng, cfgPath, f, c)
	}
	if !interactive {
		return errors.New("soru sorulamıyor (konsol yok): havuzları -iis-pools ile verin")
	}
	run, stop := ctx()
	rep, err := eng.Look(run)
	stop()
	if noIIS(err) {
		return errors.New("bu sunucuda IIS yok")
	}
	if err != nil {
		return fmt.Errorf("IIS havuzları okunamadı: %w", err)
	}
	return askPools(ctx, eng, cfgPath, rep, f.recycle, c)
}

// askPools: Ctrl+C while a question is open ends the program, and nothing has
// been changed by then. That is why the context begins after the answers.
func askPools(ctx func() (context.Context, func()), eng poolEngine, cfgPath string, rep tracing.Report, recycle bool, c *prompt) error {
	list, rest := numbered(rep)
	if len(list) == 0 {
		switch {
		case !rep.Server.None():
			c.say("Bu sunucunun IIS havuzları izlenemez: %s\n", rep.Server.Text)
		case len(rest) == 0:
			c.say("Bu sunucuda IIS havuzu yok.\n")
		default:
			c.say("Bu sunucuda izlenebilecek IIS havuzu yok:\n\n")
			poolTable(c.out, nil, rest)
		}
		return nil
	}
	c.say("%s", c.intro)
	pick, err := c.choose(rep, recycle)
	if err != nil {
		return err
	}
	run, stop := ctx()
	defer stop()
	return applyPools(run, eng, cfgPath, pick, c)
}

func flagPools(ctx func() (context.Context, func()), eng poolEngine, cfgPath string, f poolFlags, c *prompt) error {
	run, stop := ctx()
	defer stop()
	rep, err := eng.Look(run)
	if noIIS(err) {
		if names, _, err := splitPools(f.spec); err != nil {
			return err
		} else if len(names) == 0 { // the same command may go to every server
			c.say("Bu sunucuda IIS yok; havuz seçimi yazılmadı.\n")
			return nil
		}
		return errors.New("bu sunucuda IIS yok")
	}
	if err != nil {
		return fmt.Errorf("IIS havuzları okunamadı: %w", err)
	}
	pick, err := pickFlag(f.spec, rep)
	if err != nil {
		return err
	}
	if f.recycle {
		pick.restart = pick.pools
	}
	return applyPools(run, eng, cfgPath, pick, c)
}

// applyPools writes the choice into agent.yaml, has the engine carry it out
// and restarts what the operator wanted restarted, nothing else.
func applyPools(ctx context.Context, eng poolEngine, cfgPath string, pick poolPick, c *prompt) error {
	src, err := os.ReadFile(cfgPath)
	if err != nil {
		return err
	}
	cfg, err := config.Load(cfgPath)
	if err != nil {
		return err
	}
	out, err := config.SetTracing(src, pick.tracing(cfg.Tracing))
	if err != nil {
		return fmt.Errorf("%s değişmedi, hiçbir havuza dokunulmadı: %w", cfgPath, err)
	}
	if err := replaceConfig(cfgPath, out); err != nil {
		return fmt.Errorf("%s yazılamadı, hiçbir havuza dokunulmadı: %w", cfgPath, err)
	}
	c.say("\nSeçim %s dosyasına yazıldı.\n", cfgPath)
	c.say("Uygulanıyor; IIS'in ayarı okuması 15 saniye kadar sürer, ilk seferde izleme paketi de kurulur...\n")
	rep, err := eng.Selected(ctx, pick.pools)
	if err != nil {
		return fmt.Errorf("seçim yazıldı ama uygulanamadı (servis çalışınca 5 dakikada bir yeniden dener): %w", err)
	}
	c.say("\n")
	lines := 0
	var wait []string
	for _, p := range rep.Pools {
		if !p.Selected && !p.Written && !p.Guarded && !p.Restart {
			continue
		}
		c.say("  %s: %s\n", p.Name, stateText(p))
		lines++
		if p.Selected && p.Written && p.Restart && !has(pick.restart, p.Name) {
			wait = append(wait, p.Name)
		}
	}
	if lines == 0 {
		c.say("  Hiçbir havuz izlenmiyor.\n")
	}
	poolNotes(c.out, rep.Pools)
	reportHints(c.out, rep)
	if wait != nil {
		c.say("İzleme şu havuzların kendi yeniden başlamasıyla devreye girer: %s\n", strings.Join(wait, ", "))
	}
	if len(pick.restart) == 0 {
		return nil
	}
	return restartPools(ctx, eng, pick.restart, c)
}

// restartPools restarts those of names that run and wait for it now.
func restartPools(ctx context.Context, eng poolEngine, names []string, c *prompt) error {
	rep, err := eng.Look(ctx)
	if err != nil {
		return fmt.Errorf("hiçbir havuz yeniden başlatılmadı: %w", err)
	}
	var now []string
	for _, p := range rep.Pools {
		if has(names, p.Name) && p.Selected && p.Written && p.Restart && p.Run != tracing.Stopped {
			now = append(now, p.Name)
		}
	}
	if now == nil {
		c.say("Yeniden başlatılacak havuz yok.\n")
		return nil
	}
	c.say("Yeniden başlatılıyor: %s\n", strings.Join(now, ", "))
	var bad []string
	err = eng.Recycle(ctx, now, func(p tracing.PoolStatus, err error) {
		switch {
		case errors.Is(err, tracing.ErrNotNeeded):
			c.say("  %s: %v\n", p.Name, err)
		case err != nil:
			bad = append(bad, p.Name)
			c.say("  %s: yeniden başlatılamadı: %v\n", p.Name, err)
		default:
			c.say("  %s: %s\n", p.Name, stateText(p))
		}
	})
	if err != nil {
		return err
	}
	if bad != nil {
		return fmt.Errorf("yeniden başlatılamayan havuz: %s", strings.Join(bad, ", "))
	}
	return nil
}

func choiceText(t *config.Tracing) string {
	switch {
	case !t.Any():
		return "hiçbiri"
	case t.Pools.All:
		return "hepsi, sonradan açılanlar dahil"
	}
	return strings.Join(t.Pools.Names, ", ")
}

// stateText is one pool's state for the screen.
func stateText(p tracing.PoolStatus) string {
	s := string(p.State)
	if p.State == tracing.NotTraced && p.Reason.None() && !p.Selected {
		s = "seçilmedi"
	}
	if p.State == tracing.Blocked {
		s = "izlenemez"
	}
	if !p.Reason.None() {
		s += ": " + p.Reason.Text
	}
	if p.Written {
		s += " (" + p.Service + ")"
	}
	if p.Guarded && !p.Written {
		s += "; geçici disallowRotationOnConfigChange ayarı duruyor"
	}
	return s
}

// poolNotes is what the look at the applications found and does not stand in
// the way of tracing. What does is the state of the pool.
func poolNotes(out io.Writer, pools []tracing.PoolStatus) {
	head := "Ön kontrolün notları:\n"
	for _, p := range pools {
		for _, n := range p.Notes {
			fmt.Fprintf(out, "%s  %s: %s\n", head, p.Name, n)
			head = ""
		}
	}
}

// reportHints — what concerns more than one pool.
func reportHints(out io.Writer, rep tracing.Report) {
	if !rep.Server.None() {
		fmt.Fprintf(out, "Bu sunucuda izleme yapılamıyor: %s\n", rep.Server.Text)
	}
	if len(rep.Missing) > 0 {
		fmt.Fprintf(out, "Seçili ama bu sunucuda olmayan havuz: %s\n", strings.Join(rep.Missing, ", "))
	}
	for _, g := range rep.SameName() {
		fmt.Fprintf(out, "Aynı adla görünen havuzlar: %s\n", strings.Join(g, ", "))
	}
	if len(rep.Shadowed) > 0 {
		fmt.Fprintf(out, "Eski ajan sürümünün sunucu geneline koyduğu OpenTelemetry kitaplıkları duruyor: %s bugün onlarla çalışıyor. Orası da, kendi OpenTelemetry'sini taşıyan öteki uygulamalar da bir sonraki yeniden başlamada hata verebilir; sakin bir saatte yapılacak adımlar: windows-agent-iis-izleme.md, \"Eski sürümden kalan ortak kitaplıklar\".\n", strings.Join(rep.Shadowed, ", "))
	}
	if rep.Unread {
		fmt.Fprintln(out, "IIS'in son ayar değişikliğini okuduğu doğrulanamadı; doğrulanana kadar hiçbir havuz yeniden başlatılmaz.")
	}
}

// listPools is "pools".
func listPools(ctx context.Context, eng poolEngine, out io.Writer) error {
	rep, err := eng.Look(ctx)
	if noIIS(err) {
		fmt.Fprintln(out, "Bu sunucuda IIS yok.")
		return nil
	}
	if err != nil {
		return fmt.Errorf("IIS havuzları okunamadı: %w", err)
	}
	if len(rep.Pools) > 0 {
		w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
		fmt.Fprintln(w, "  Havuz\tDurum\tSite\tCoremetry'deki adı\tİzleme")
		for _, p := range rep.Pools {
			name := p.Service
			if p.State == tracing.Blocked && !p.Written {
				name = "-"
			}
			fmt.Fprintf(w, "  %s\t%s\t%s\t%s\t%s\n", p.Name, runText(p), sitesText(p), name, stateText(p))
		}
		_ = w.Flush()
		poolNotes(out, rep.Pools)
	} else if rep.Server.None() {
		fmt.Fprintln(out, "Bu sunucuda IIS havuzu yok.")
	}
	reportHints(out, rep)
	return nil
}

// checkPools is the part of check about the pools: the chosen ones and what
// stands in the way. It never makes check fail.
func checkPools(ctx context.Context, eng poolEngine, t *config.Tracing, out io.Writer) {
	fmt.Fprintf(out, "IIS havuzları, seçili: %s\n", choiceText(t))
	if !t.Any() {
		return
	}
	rep, err := eng.Look(ctx)
	if noIIS(err) {
		fmt.Fprintln(out, "warning: bu sunucuda IIS yok")
		return
	}
	if err != nil {
		fmt.Fprintf(out, "warning: IIS havuzları okunamadı: %v\n", err)
		return
	}
	for _, p := range rep.Pools {
		if p.Selected {
			fmt.Fprintf(out, "  %s: %s\n", p.Name, stateText(p))
		}
	}
	reportHints(out, rep)
}

// takeBackPools is the part of disable and uninstall about the pools; the
// service is stopped by now. again is the command that finishes the job.
// It returns the pools that are still set up for tracing, or an error when
// that cannot be told; found is false when there was nothing at all. warn
// hears what is left, for the event log.
func takeBackPools(ctx context.Context, eng poolEngine, again string, out io.Writer, warn func(left string)) (still []string, found bool, err error) {
	waited := false
	done, left, err := eng.TakeBackAll(ctx, func(until time.Time, pools []string) {
		waited = true
		fmt.Fprintf(out, "IIS havuzları: değişkenler silindi. Geçici disallowRotationOnConfigChange ayarı saat %s'de kaldırılacak: %s\n",
			until.Local().Format("15:04:05"), strings.Join(pools, ", "))
		fmt.Fprintln(out, "Bekleniyor (Ctrl+C: beklemeden devam eder, ayar o havuzlarda kalır)...")
	})
	if waited && errors.Is(err, context.Canceled) {
		err = nil // only the waiting was cut short
	}
	if len(done) == 0 && len(left) == 0 {
		return nil, err != nil, err
	}
	var clean []string
	for _, p := range done {
		if !slices.ContainsFunc(left, func(l tracing.Left) bool { return iispool.Key(l.Pool) == iispool.Key(p) }) {
			clean = append(clean, p)
		}
	}
	if clean != nil {
		fmt.Fprintf(out, "İzleme geri alındı: %s\n", strings.Join(clean, ", "))
	}
	guard := false
	var all []string
	for _, l := range left {
		all = append(all, l.Pool+": "+l.Reason)
		fmt.Fprintf(out, "  %s: %s\n", l.Pool, l.Reason)
		switch {
		case l.Variables:
			still = append(still, l.Pool)
		case !l.Hand:
			guard = true
		}
	}
	if guard {
		fmt.Fprintf(out, "Havuzlar yeniden başlatılmadı. Kalan ayarı kaldırmak için, bu havuzlar kendi zamanında yeniden başladıktan sonra bir kez daha çalıştırın: %s\n", again)
	}
	if all != nil {
		warn(strings.Join(all, "; "))
	}
	return still, true, err
}
