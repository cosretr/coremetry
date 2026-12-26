package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/cilcenk/coremetry/hostagent/internal/app"
	"github.com/cilcenk/coremetry/hostagent/internal/config"
	"github.com/cilcenk/coremetry/hostagent/internal/cpuprof"
	"github.com/cilcenk/coremetry/hostagent/internal/etwprof"
	"github.com/cilcenk/coremetry/hostagent/internal/opampclient"
	"github.com/cilcenk/coremetry/hostagent/internal/tracing"
)

// "profile" writes a CPU profile of one IIS application pool to a file on
// this server (docs/agent/iis-profiling-plan.md, slice 1). Somebody runs it
// by hand; the agent never does. Only with -send it also goes to Coremetry.
// It writes nothing to IIS and restarts no pool.

// profileArgs is what was asked for. An empty out is a new file in the
// agent's log folder.
type profileArgs struct {
	pool, out string
	window    time.Duration
	send      bool
}

const profileUsage = `usage: coremetry-agent profile -pool <IIS havuzu> [-out <dosya>] [-duration 10s] [-send]
  Havuzun CPU profilini pprof olarak dosyaya yazar. -out yazmazsanız dosya ajanın log klasörüne yazılır. Varsayılan süre 10 sn, en çok 60 sn.
  -send: profili Coremetry'ye de gönderir (Profiling sayfası). Yazmazsanız hiçbir yere gitmez.
  IIS'e bir şey yazmaz, havuzu yeniden başlatmaz.`

// errUsage — the command line itself is wrong.
var errUsage = errors.New("usage")

// parseProfile reads the arguments of "profile".
func parseProfile(args []string) (profileArgs, error) {
	var a profileArgs
	var dur string
	fs := flag.NewFlagSet("profile", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.StringVar(&a.pool, "pool", "", "")
	fs.StringVar(&a.out, "out", "", "")
	fs.StringVar(&dur, "duration", "", "")
	fs.BoolVar(&a.send, "send", false, "")
	if err := fs.Parse(args); err != nil {
		return a, fmt.Errorf("%w: %w", errUsage, err)
	}
	a.pool, a.out = strings.TrimSpace(a.pool), strings.TrimSpace(a.out)
	switch {
	case fs.NArg() > 0:
		return a, fmt.Errorf("%w: fazladan sözcük: %s (boşluklu havuz adı tırnak içinde yazılır)", errUsage, strings.Join(fs.Args(), " "))
	case a.pool == "":
		return a, fmt.Errorf("%w: -pool gerekli: hangi IIS havuzu? (liste: coremetry-agent pools)", errUsage)
	}
	a.window = cpuprof.DefaultWindow
	if dur != "" {
		d, err := parseSeconds(dur)
		if err != nil {
			return a, fmt.Errorf("%w: -duration: %w", errUsage, err)
		}
		a.window = d
	}
	if err := cpuprof.CheckWindow(a.window); err != nil {
		return a, fmt.Errorf("-duration: %w", err)
	}
	return a, nil
}

// parseSeconds takes "10s", "1m" or a plain number of seconds.
func parseSeconds(s string) (time.Duration, error) {
	if n, err := strconv.Atoi(s); err == nil {
		// Far over the limit either way; never an overflow.
		return time.Duration(min(max(n, -1), 1<<20)) * time.Second, nil
	}
	d, err := time.ParseDuration(s)
	if err != nil {
		return 0, fmt.Errorf("süre okunamadı: %q (örnek: 10s ya da 10)", s)
	}
	return d, nil
}

// profiler is the server as "profile" uses it.
type profiler struct {
	// look finds the pool and what stands against a profile of it.
	look func(pool string) (tracing.ProfileTarget, error)
	// allowed — may this account sample at all?
	allowed func() error
	run     func(context.Context, etwprof.Request) (*etwprof.Result, error)
	host    string
	// logDir is the agent's log folder, for a profile without -out.
	logDir func() (string, error)
	// sender is ready to send, or says why it cannot.
	sender func() (sendProfile, error)
}

type sendProfile func(context.Context, opampclient.ProfileMeta, []byte) error

// profileName is the file of a profile without -out: the pool and the second.
func profileName(pool string, at time.Time) string {
	safe := strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_' || r == '.' {
			return r
		}
		return '_'
	}, pool)
	return "profile-" + safe + "-" + at.Format("20060102-150405") + ".pb.gz"
}

// outFile checks where the profile goes before anything is sampled: an
// existing file is never written over.
func outFile(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	if fi, err := os.Stat(abs); err == nil {
		if fi.IsDir() {
			return "", fmt.Errorf("-out bir klasör: %s (dosya adı yazın)", abs)
		}
		return "", fmt.Errorf("dosya zaten var, üzerine yazılmaz: %s", abs)
	}
	if fi, err := os.Stat(filepath.Dir(abs)); err != nil || !fi.IsDir() {
		return "", fmt.Errorf("klasör yok: %s", filepath.Dir(abs))
	}
	return abs, nil
}

// profilePool is the command.
func profilePool(ctx context.Context, p profiler, a profileArgs, out io.Writer) error {
	began := time.Now()
	if a.out == "" {
		dir, err := p.logDir()
		if err != nil {
			return fmt.Errorf("ajanın log klasörü okunamadı, dosyayı -out ile yazın: %w", err)
		}
		a.out = filepath.Join(dir, profileName(a.pool, began))
	}
	file, err := outFile(a.out)
	if err != nil {
		return err
	}
	// The account first: without the right nothing else matters, and nothing
	// of the server is read.
	if err := p.allowed(); err != nil {
		return fmt.Errorf("CPU profili alınamaz: %w", err)
	}
	t, err := p.look(a.pool)
	switch {
	case errors.Is(err, tracing.ErrUnsupported):
		return etwprof.ErrUnsupported
	case errors.Is(err, tracing.ErrNoIIS):
		return errors.New("bu sunucuda IIS yok")
	case err != nil:
		return err
	case !t.Against.None():
		name := t.Pool.Name
		if name == "" {
			name = a.pool
		}
		return fmt.Errorf("%s havuzunun CPU profili alınmaz: %s", name, t.Against.Text)
	}
	var send sendProfile
	if a.send { // before anything is sampled
		if send, err = p.sender(); err != nil {
			return fmt.Errorf("-send kullanılamaz, profil alınmadı: %w (-send olmadan profil dosyaya yazılır)", err)
		}
	}
	var pids []uint32
	for _, w := range t.Workers {
		pids = append(pids, w.PID)
	}
	var notes []string
	if n := len(pids); n > cpuprof.MaxProcesses {
		// Windows filters the CLR's events for eight processes.
		pids = pids[:cpuprof.MaxProcesses]
		notes = append(notes, fmt.Sprintf("havuzun %d süreci var; bir pencerede en çok %d süreç örneklenir, en eski %d süreç örneklendi", n, cpuprof.MaxProcesses, cpuprof.MaxProcesses))
	}
	fmt.Fprintf(out, "CPU profili: %s havuzu, %d süreç (PID %s), %s.\n", t.Pool.Name, len(pids), joinPIDs(pids), seconds(a.window))
	where := "hiçbir yere gönderilmez"
	if a.send {
		where = "bitince Coremetry'ye gönderilir"
	}
	fmt.Fprintf(out, "Havuz yeniden başlatılmaz, IIS'e bir şey yazılmaz, %s. Kesmek için Ctrl+C.\n", where)
	res, err := p.run(ctx, etwprof.Request{PIDs: pids, Window: a.window})
	if err != nil {
		return fmt.Errorf("CPU profili alınamadı: %w", err)
	}
	if res.Before != "" {
		fmt.Fprintf(out, "Başlarken: %s.\n", res.Before)
	}
	notes = append(notes, res.Profile.Notes...)
	if res.Profile.Samples == 0 {
		notes = append(notes, "hiç örnek yok: havuz bu sürede CPU kullanmadı")
	}
	bits := map[int]bool{}
	for _, ps := range res.Processes {
		bits[ps.Bits] = true
	}
	head := fmt.Sprintf("coremetry-agent %s: IIS havuzu %s, sunucu %s, %s, %d süreç, %s; yalnız CPU'da geçen süre, bekleme görünmez; derleyicinin çağıranın içine gömdüğü küçük metotlar çağıranında görünür",
		app.Version, t.Pool.Name, p.host, bitsText(bits), len(res.Processes), seconds(res.Window))
	b := res.Profile.Stacks.Pprof(res.Start, res.Window, res.Period, append([]string{head}, notes...))
	if err := writeNew(file, b); err != nil {
		return fmt.Errorf("profil yazılamadı: %w", err)
	}
	fmt.Fprintf(out, "Profil yazıldı: %s (%d bayt)\n", file, len(b))
	reportProfile(out, res, notes, time.Since(began))
	if send == nil {
		return nil
	}
	if err := send(ctx, opampclient.ProfileMeta{Service: t.Service, Pool: t.Pool.Name, Start: res.Start, Duration: res.Window}, b); err != nil {
		return fmt.Errorf("profil Coremetry'ye gönderilemedi: %w. Dosyada duruyor: %s", err, file)
	}
	fmt.Fprintf(out, "Coremetry'ye gönderildi: Profiling sayfasında %s servisi.\n", t.Service)
	return nil
}

// reportProfile is the summary on the screen.
func reportProfile(out io.Writer, res *etwprof.Result, notes []string, took time.Duration) {
	var cpu time.Duration
	var parts []string
	for _, ps := range res.Processes {
		cpu += ps.CPU
		s := fmt.Sprintf("PID %d (%d bit): %d (%s CPU)", ps.PID, ps.Bits, ps.Samples, seconds(ps.CPU))
		if ps.Exited {
			s += ", pencere içinde bitti"
		}
		parts = append(parts, s)
	}
	n := res.Profile.Samples
	fmt.Fprintf(out, "  örnek: %d (%s CPU; aynı sürede süreçlerin harcadığı CPU %s), pencere %s, örnekleme aralığı %s\n",
		n, seconds(time.Duration(n)*res.Period), seconds(cpu), seconds(res.Window), res.Period)
	if len(parts) > 1 {
		fmt.Fprintf(out, "  süreç başına örnek: %s\n", strings.Join(parts, "; "))
	}
	fmt.Fprintf(out, "  metot adı: %d olay, %.1f MB", res.Methods.Events, float64(res.Methods.Bytes)/(1<<20))
	if res.Methods.Dropped > 0 {
		fmt.Fprintf(out, "; sınırı aşan %d ad alınmadı", res.Methods.Dropped)
	}
	fmt.Fprintln(out)
	if top := res.Profile.Stacks.Top(5); len(top) > 0 {
		fmt.Fprintln(out, "  CPU'nun en çok harcandığı yerler (yığının ucu):")
		for _, s := range top {
			fmt.Fprintf(out, "    %%%4.1f  %s\n", 100*float64(s.Samples)/float64(max(n, 1)), s.Name)
		}
	}
	for _, note := range notes {
		fmt.Fprintf(out, "  not: %s\n", note)
	}
	fmt.Fprintf(out, "  komutun kendisi: %s CPU, en çok %d MB bellek; oturum %d ms'de açıldı, pencere sonundan %d ms sonra kapandı, komut %s sürdü; başka süreçlerin %d örneği bellekte atıldı\n",
		seconds(res.SelfCPU), res.PeakMemory>>20, res.Setup.Milliseconds(), res.StopLate.Milliseconds(), seconds(took.Round(10*time.Millisecond)), res.OtherStacks)
	fmt.Fprintln(out, "Dosya pprof biçimindedir; okumak için örneğin: go tool pprof -top <dosya>")
}

func joinPIDs(pids []uint32) string {
	s := make([]string, len(pids))
	for i, p := range pids {
		s[i] = strconv.FormatUint(uint64(p), 10)
	}
	return strings.Join(s, ", ")
}

func bitsText(bits map[int]bool) string {
	switch {
	case bits[32] && bits[64]:
		return "32 ve 64 bit"
	case bits[32]:
		return "32 bit"
	}
	return "64 bit"
}

// seconds — "10 sn", "9.87 sn".
func seconds(d time.Duration) string {
	if d%time.Second == 0 {
		return strconv.Itoa(int(d/time.Second)) + " sn"
	}
	return strconv.FormatFloat(d.Seconds(), 'f', 2, 64) + " sn"
}

// runProfile is "coremetry-agent profile …"; it returns the exit code.
func runProfile(args []string, stdout, stderr io.Writer) int {
	a, err := parseProfile(args)
	if err != nil {
		fmt.Fprintln(stderr, "error:", strings.TrimPrefix(err.Error(), errUsage.Error()+": "))
		if errors.Is(err, errUsage) {
			fmt.Fprintln(stderr, profileUsage)
			return 2
		}
		return 1
	}
	// The books of the installed agent say which variables in a pool are
	// its own; without an agent there are none.
	cfgPath := config.DefaultPath()
	if inst, err := installedAgent(); err == nil && inst != nil {
		cfgPath = inst.Config
	}
	eng := app.Tracing(cfgPath, installedDir(""), nil, nil)
	host, _ := os.Hostname()
	ctx, stop := interruptible()
	defer stop()
	p := profiler{look: eng.ForProfile, allowed: etwprof.Check, run: etwprof.Run, host: host, logDir: func() (string, error) {
		cfg, err := config.Load(cfgPath)
		if err != nil {
			return "", err
		}
		return cfg.LogDir, nil
	}, sender: func() (sendProfile, error) {
		cfg, err := config.Load(cfgPath)
		if err != nil {
			return nil, err
		}
		s, err := app.ProfileSender(cfg)
		if err != nil {
			return nil, err
		}
		return s.Send, nil
	}}
	if err := profilePool(ctx, p, a, stdout); err != nil {
		fmt.Fprintln(stderr, "error:", err)
		return 1
	}
	return 0
}

// sweepProfile closes a profile session that was left open and deletes what
// it left; "disable" and "uninstall" start with it. It says so only when
// there was something.
func sweepProfile(out io.Writer) {
	if s := etwprof.Sweep(true); !s.Nothing() {
		fmt.Fprintf(out, "CPU profili: %s.\n", s)
	}
}

// sweepAtStart is the same when the agent starts: a session that a profile
// command left open when it died has nobody else. A profile that is being
// taken right now is not touched. An account that may not look (the agent
// installed with least privilege) finds nothing and says nothing.
func sweepAtStart(logger *log.Logger) {
	if s := etwprof.Sweep(false); s.Session || s.File || s.Markers > 0 {
		logger.Printf("cpu-profile: cleaned up what a profile command left: session closed=%v, backup file removed=%v, markers removed=%d", s.Session, s.File, s.Markers)
	}
}
