package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/hostagent/internal/dotnetauto"
	"github.com/cilcenk/coremetry/hostagent/internal/evlog"
)

// "gac": the OpenTelemetry that another product, or somebody by hand, has put
// into the global assembly cache, and that stands in the way of tracing. By
// hand only: neither the service nor Coremetry can start it.

// gacPackage is what the command uses of *dotnetauto.Package.
type gacPackage interface {
	Cache(context.Context) (*dotnetauto.Cache, error)
	Save(context.Context, []dotnetauto.Copy, time.Time) (*dotnetauto.Backup, error)
	Discard(*dotnetauto.Backup) error
	Backups() (good []*dotnetauto.Backup, bad []string, err error)
	InPlace(*dotnetauto.Backup) int
	BackupRoot() string
	TakeOut(context.Context, *dotnetauto.Backup) ([]dotnetauto.Result, error)
	PutBack(context.Context, *dotnetauto.Backup) ([]dotnetauto.Result, error)
}

type gacFlags struct {
	restore, remove, yes bool
	backup, dir          string
}

const gacUsage = `kullanım:
  coremetry-agent gac                          GAC'taki OpenTelemetry kitaplıklarını listeler, hiçbir şeyi değiştirmez
  coremetry-agent gac -remove [-yes]           izlemeye engel olanları yedekler, sorar, kaldırır
  coremetry-agent gac restore [-backup ad] [-yes]   yedekten geri koyar
  -yes   soru sormadan (konsol yoksa zorunlu)
  -dir   ajanın kurulum klasörü (yalnız ajan kaldırıldıktan sonra gerekir)
`

func parseGAC(args []string) (f gacFlags, err error) {
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		if args[0] != "restore" {
			return f, fmt.Errorf("bilinmeyen alt komut: %s", args[0])
		}
		f.restore, args = true, args[1:]
	}
	fs := flag.NewFlagSet("gac", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	if f.restore {
		fs.StringVar(&f.backup, "backup", "", "")
	} else {
		fs.BoolVar(&f.remove, "remove", false, "")
	}
	fs.BoolVar(&f.yes, "yes", false, "")
	fs.StringVar(&f.dir, "dir", "", "")
	if err := fs.Parse(args); err != nil {
		return f, err
	}
	if fs.NArg() > 0 {
		return f, fmt.Errorf("fazla yazılan: %s", strings.Join(fs.Args(), " "))
	}
	if f.yes && !f.remove && !f.restore {
		return f, errors.New("-yes yalnız -remove ya da restore ile kullanılır")
	}
	return f, nil
}

// runGAC is the whole command; the result is the exit code.
func runGAC(args []string) int {
	out, bad := screen(os.Stdout), screen(os.Stderr)
	f, err := parseGAC(args)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			fmt.Fprint(out, gacUsage)
			return 0
		}
		fmt.Fprintf(bad, "error: %v\n%s", err, gacUsage)
		return 2
	}
	if f.remove {
		if a, err := installedAgent(); err != nil || a == nil {
			fmt.Fprintln(bad, "error:", errors.Join(errors.New("ajan kurulu değil: yedek onun klasörüne yazılır, hiçbir şey kaldırılmadı"), err))
			return 1
		}
	}
	events := eventLog()
	defer events.Close()
	g := gacCommand{
		pkg: dotnetauto.New(installedDir(f.dir)), ctx: interruptible, now: time.Now,
		interactive: isConsole(os.Stdin) && isConsole(os.Stdout),
		talk:        &prompt{in: bufio.NewReader(os.Stdin), out: out},
		record:      func(msg string) { events.Info(msg, evlog.IDCache, msg) },
	}
	if err := g.run(f); err != nil {
		fmt.Fprintln(bad, "error:", err)
		return 1
	}
	return 0
}

type gacCommand struct {
	pkg         gacPackage
	ctx         func() (context.Context, func())
	now         func() time.Time
	interactive bool
	talk        *prompt
	record      func(string) // for the event log
}

func (g gacCommand) run(f gacFlags) error {
	switch {
	case f.restore:
		return g.restore(f)
	case f.remove:
		return g.remove(f)
	}
	ctx, stop := g.ctx()
	defer stop()
	c, err := g.pkg.Cache(ctx)
	if err != nil {
		return fmt.Errorf("GAC okunamadı: %w", err)
	}
	g.list(c)
	if len(c.Removable()) > 0 {
		g.talk.say("\nKaldırmak için: coremetry-agent gac -remove (önce yedek alır, sonra sorar)\n")
	}
	good, bad, err := g.pkg.Backups()
	if err != nil {
		g.talk.say("\nYedekler okunamadı: %v\n", err)
	}
	if len(good) > 0 {
		g.talk.say("\nYedekler (geri koymak için: coremetry-agent gac restore):\n")
		g.backups(good, false)
	}
	for _, b := range bad {
		g.talk.say("  kullanılamaz yedek %s\n", b)
	}
	return nil
}

func (g gacCommand) backups(all []*dotnetauto.Backup, numbers bool) {
	for i, b := range all {
		no := ""
		if numbers {
			no = fmt.Sprintf("%2d  ", i+1)
		}
		state := "GAC'ta değil"
		if n := g.pkg.InPlace(b); n == len(b.Files) {
			state = "hepsi GAC'ta"
		} else if n > 0 {
			state = fmt.Sprintf("%d tanesi GAC'ta", n)
		}
		g.talk.say("  %s%s  %d dosya, %s\n", no, b.ID, len(b.Files), state)
	}
}

// userText names who runs with a copy, each once.
func userText(users []dotnetauto.User) string {
	var out []string
	for _, u := range users {
		s := ""
		switch {
		case u.Pool != "":
			s = "IIS havuzu " + u.Pool
		case u.Service != "":
			s = "servis " + u.Service
		default:
			s = fmt.Sprintf("program %s (%d)", u.Exe, u.PID)
		}
		if u.Traced {
			s += " (izleniyor)"
		} else {
			s += " (izlenmiyor)"
		}
		if !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	return strings.Join(out, ", ")
}

func (g gacCommand) list(c *dotnetauto.Cache) {
	ours, others := 0, 0
	for _, x := range c.Copies {
		if x.Ours {
			ours++
			continue
		}
		if others++; others == 1 {
			g.talk.say("GAC'ta ajanın koymadığı OpenTelemetry kitaplıkları:\n")
		}
		g.talk.say("\n  %s\n", x.Identity())
		g.talk.say("    Dosya: %s\n", x.Path)
		version := "yazmıyor"
		if x.FileVersion != "" {
			version = x.FileVersion
		}
		if !x.Modified.IsZero() {
			g.talk.say("    Dosya sürümü: %s, tarih %s, %s\n", version, x.Modified.Local().Format("2006-01-02 15:04"), x.For())
		}
		switch who := userText(x.Users); {
		case c.UserErr != nil:
			g.talk.say("    Şu an kullanan: bilinmiyor\n")
		case who == "":
			g.talk.say("    Şu an kullanan: görülmedi\n")
		default:
			g.talk.say("    Şu an kullanan: %s\n", who)
		}
		switch {
		case len(x.Refs) > 0:
			g.talk.say("    Kuran ürün: %s\n", strings.Join(x.Refs, ", "))
		case c.RefErr != nil:
			g.talk.say("    Kuran ürün: bilinmiyor\n")
		case x.Keep == "":
			g.talk.say("    Kuran ürün: GAC'ta kayıt yok\n")
		}
		if x.Keep != "" {
			g.talk.say("    Kaldırılmaz: %s\n", x.Keep)
		} else {
			g.talk.say("    İzlemeye engel, kaldırılabilir\n")
		}
	}
	if others == 0 {
		g.talk.say("GAC'ta ajanın koymadığı OpenTelemetry kitaplığı yok.\n")
	} else {
		g.talk.say("\n")
	}
	if ours > 0 {
		g.talk.say("Ajanın kendi kaydı: %d kitaplık, bu komut onlara dokunmaz.\n", ours)
	}
	if others > 0 && c.UserErr != nil {
		g.talk.say("Kimin kullandığı okunamadı: %v\n", c.UserErr)
	}
	if others > 0 && c.RefErr != nil {
		g.talk.say("Kuran ürün okunamadı: %v\n", c.RefErr)
	}
	if others > 0 && len(c.Unread) > 0 {
		g.talk.say("Belleği okunamayan programlar (kullanıp kullanmadıkları bilinmiyor): %s\n", strings.Join(c.Unread, ", "))
	}
	for _, o := range c.Outside {
		g.talk.say("Uyarı: %s OpenTelemetry'yi başka bir yerden yüklüyor: %s. Bu komut o dosyaya dokunmaz.\n", userText([]dotnetauto.User{o.User}), o.Path)
	}
	for _, f := range c.Framework {
		g.talk.say("Uyarı: .NET Framework klasöründe bir kopya var: %s. Bu komut o dosyaya dokunmaz.\n", f)
	}
}

var errNoOneToAsk = errors.New("soru sorulamıyor (konsol yok): onay için -yes yazın; hiçbir şey değişmedi")

func (g gacCommand) remove(f gacFlags) error {
	if !f.yes && !g.interactive {
		return errNoOneToAsk
	}
	ctx, stop := g.ctx()
	c, err := g.pkg.Cache(ctx)
	if err != nil {
		stop()
		return fmt.Errorf("GAC okunamadı, hiçbir şey değişmedi: %w", err)
	}
	g.list(c)
	out := c.Removable()
	if len(out) == 0 {
		stop()
		g.talk.say("\nKaldırılacak kitaplık yok.\n")
		return nil
	}
	b, err := g.pkg.Save(ctx, out, g.now())
	stop() // Ctrl+C at the question ends the program; nothing has changed yet
	if err != nil {
		return fmt.Errorf("yedek alınamadı, hiçbir şey kaldırılmadı: %w", err)
	}
	g.talk.say("\nYedek alındı ve doğrulandı: %s (%d dosya, %s)\n", b.ID, len(b.Files), g.pkg.BackupRoot())
	g.talk.say("Bu kitaplığı yalnız GAC'tan alan bir uygulama, kaldırıldıktan sonraki ilk yeniden başlamasında hata verir.\n")
	if !f.yes {
		yes, err := g.talk.yes(fmt.Sprintf("%d kitaplık GAC'tan kaldırılsın mı? [e/H]: ", len(out)), false)
		if err != nil || !yes {
			gone := g.pkg.Discard(b)
			if err != nil {
				return errors.Join(errors.New("soruya cevap gelmedi; hiçbir şey kaldırılmadı"), gone)
			}
			g.talk.say("Hiçbir şey kaldırılmadı, yedek silindi.\n")
			return gone
		}
	}
	ctx, stop = g.ctx()
	defer stop()
	res, err := g.pkg.TakeOut(ctx, b)
	if err != nil {
		return fmt.Errorf("hiçbir şey kaldırılmadı (yedek duruyor: %s): %w", b.ID, err)
	}
	back := "coremetry-agent gac restore -backup " + b.ID
	bad := g.results(res, "kaldırıldı", "zaten yoktu")
	g.record(fmt.Sprintf("coremetry-agent gac -remove: %d of %d OpenTelemetry assemblies taken out of the global assembly cache, backup %s", len(res)-bad, len(res), b.ID))
	g.restarts(c, res)
	g.talk.say("Geri almak için: %s\n", back)
	if bad > 0 {
		return fmt.Errorf("%d kitaplıktan %d tanesi kaldırılamadı; kaldırılanları geri koymak için: %s", len(res), bad, back)
	}
	return nil
}

// results says what became of each file and counts the failures.
func (g gacCommand) results(res []dotnetauto.Result, done, already string) (bad int) {
	for _, r := range res {
		switch {
		case r.Err != nil:
			bad++
			g.talk.say("  %s: %s\n", r.Path, strings.ReplaceAll(r.Err.Error(), "\n", ": "))
		case r.Already:
			g.talk.say("  %s: %s\n", r.Path, already)
		default:
			g.talk.say("  %s: %s\n", r.Path, done)
		}
	}
	return bad
}

// restarts — what the operator restarts, and when. This program never does.
func (g gacCommand) restarts(c *dotnetauto.Cache, res []dotnetauto.Result) {
	gone := map[string]bool{}
	for _, r := range res {
		if r.Err == nil {
			gone[r.Path] = true
		}
	}
	g.talk.say("\nHiçbir şey yeniden başlatılmadı.\n")
	if len(gone) == 0 {
		return
	}
	var lines []string
	for _, x := range c.Copies {
		if !gone[x.Path] {
			continue
		}
		for _, u := range x.Users {
			s := fmt.Sprintf("  program %s (%d): kapatıp açın\n", u.Exe, u.PID)
			switch {
			case u.Pool != "":
				s = fmt.Sprintf("  IIS havuzu %s: IIS Yöneticisi'nde Geri Dönüştür (Recycle)\n", u.Pool)
			case u.Service != "":
				s = fmt.Sprintf("  servis %s: Restart-Service \"%s\"\n", u.Service, u.Service)
			}
			if !slices.Contains(lines, s) {
				lines = append(lines, s)
			}
		}
	}
	g.talk.say("Seçili olup bu yüzden izlenemeyen havuz ve servislere ajan 5 dakika içinde izlemeyi yazar. Onları, listede\n(coremetry-agent pools, coremetry-agent services) bekleyen-restart görününce, sakin bir saatte yeniden başlatın.\n")
	switch {
	case c.UserErr != nil:
		g.talk.say("Eski kopyayı kimin yüklediği bilinmiyor; yüklemiş olan, yeniden başlayana kadar onunla çalışır.\n")
	case lines != nil:
		g.talk.say("Şunlar yeniden başlayana kadar eski kopyayla çalışır:\n%s", strings.Join(lines, ""))
	}
}

func (g gacCommand) restore(f gacFlags) error {
	if !f.yes && !g.interactive {
		return errNoOneToAsk
	}
	all, unusable, err := g.pkg.Backups()
	if err != nil {
		return fmt.Errorf("yedekler okunamadı: %w", err)
	}
	for _, b := range unusable {
		g.talk.say("Kullanılamaz yedek %s\n", b)
	}
	if len(all) == 0 {
		return fmt.Errorf("yedek yok: %s", g.pkg.BackupRoot())
	}
	b, err := g.which(all, f)
	if err != nil {
		return err
	}
	g.talk.say("Yedek %s, GAC'a konacak kitaplıklar:\n", b.ID)
	for _, x := range b.Files {
		version := ""
		if x.FileVersion != "" {
			version = ", dosya sürümü " + x.FileVersion
		}
		g.talk.say("  %s%s\n", x.Identity(), version)
	}
	g.talk.say("Bu kopyalar GAC'ta durdukça izlenen havuz ve servisler bir sonraki yeniden başlamada hata verebilir;\nönce onları seçimden çıkarın (coremetry-agent pools select, agent.yaml'da service_tracing).\n")
	if !f.yes {
		yes, err := g.talk.yes("Geri konsun mu? [e/H]: ", false)
		if err != nil {
			return errors.New("soruya cevap gelmedi; hiçbir şey değişmedi")
		}
		if !yes {
			g.talk.say("Hiçbir şey değişmedi.\n")
			return nil
		}
	}
	ctx, stop := g.ctx()
	defer stop()
	res, err := g.pkg.PutBack(ctx, b)
	if err != nil {
		return fmt.Errorf("hiçbir şey geri konmadı: %w", err)
	}
	bad := g.results(res, "geri kondu", "zaten yerinde")
	g.record(fmt.Sprintf("coremetry-agent gac restore: %d of %d OpenTelemetry assemblies are in the global assembly cache again, backup %s", len(res)-bad, len(res), b.ID))
	if bad > 0 {
		return fmt.Errorf("%d kitaplıktan %d tanesi geri konamadı; nedeni giderip aynı komutu yeniden çalıştırın", len(res), bad)
	}
	g.talk.say("Hepsi doğrulandı. Hiçbir şey yeniden başlatılmadı: çalışan uygulamalar bu kopyaları bir sonraki yeniden başlamada yükler.\nYedek duruyor.\n")
	return nil
}

// which backup is meant.
func (g gacCommand) which(all []*dotnetauto.Backup, f gacFlags) (*dotnetauto.Backup, error) {
	if f.backup != "" {
		for _, b := range all {
			if b.ID == f.backup {
				return b, nil
			}
		}
		return nil, fmt.Errorf("böyle bir yedek yok: %s", f.backup)
	}
	if len(all) == 1 {
		return all[0], nil
	}
	g.talk.say("Yedekler:\n")
	g.backups(all, true)
	if !g.interactive {
		return nil, errors.New("birden çok yedek var: hangisi olduğunu -backup ile yazın")
	}
	for {
		s, err := g.talk.ask("Hangisi? (numara): ")
		if err != nil {
			return nil, errors.New("soruya cevap gelmedi; hiçbir şey değişmedi")
		}
		if nums, every, err := parseNumbers(s, len(all)); err == nil && !every && len(nums) == 1 {
			return all[nums[0]-1], nil
		}
		g.talk.say("  Listeden bir numara yazın.\n")
	}
}
