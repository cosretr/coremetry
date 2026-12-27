package setup

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/cilcenk/coremetry/hostagent/internal/config"
	"github.com/cilcenk/coremetry/hostagent/internal/control"
	"github.com/cilcenk/coremetry/hostagent/internal/delivery"
	"github.com/cilcenk/coremetry/hostagent/internal/opampclient"
	"github.com/cilcenk/coremetry/hostagent/internal/probe"
)

// Installed is the agent that is on the server already.
type Installed struct {
	Exe, Config string
	Version     string // "" = could not be asked
	Disabled    bool   // switched off with "coremetry-agent disable"
}

// Host is what only Windows can do.
type Host interface {
	Admin() bool
	Installed() (*Installed, error) // nil = none
	Name() string
	// InstallDir is where Install will put the executable.
	InstallDir() (string, error)
	// Protect makes dir readable by Administrators and SYSTEM only.
	Protect(dir string) error
	// Install registers the service for the file; all or nothing.
	Install(cfgPath string) (dir string, err error)
	Remove() error // undoes Install
	Start() error
	Stop() error
	Running() bool
	// Swap replaces the stopped service's executable with src; undo puts the
	// old one back, done drops it.
	Swap(src, exe string) (undo func() error, done func(), err error)
}

// Pools is the step about the IIS application pools, the one "install"
// without a package has too.
type Pools interface {
	// Plan runs before anything is changed: does what the command line asks
	// for fit this server? cfg is what the agent has, or is about to get.
	Plan(ctx context.Context, cfg *config.Config, disabled bool) error
	// Choose asks, or does what the command line says. The agent runs by
	// now, and it stays whatever happens here; the error says in Turkish what
	// went wrong and what to do. It ends the context of Run.
	Choose(cfgPath, installDir string) error
}

// Options of one run.
type Options struct {
	Dir     string // of the package
	Exe     string // this executable
	Version string
	DataDir string
	Host    Host
	Pools   Pools // nil = not a word about them
	Out     io.Writer
	Now     func() time.Time

	// For tests; zero = the real ones.
	Probe   Probes
	Steady  time.Duration // the service has to stay up this long (15 s)
	Begin   time.Duration // and has to be up after this long (30 s)
	Deliver time.Duration // wait for the first delivery (2 min)
	Tick    time.Duration
}

// Probes are the two connection checks.
type Probes struct {
	Collector func(context.Context, *config.Config) error
	Coremetry func(context.Context, *config.OpAMP, string) error
}

// ErrReported — the run failed and Out says why.
var ErrReported = errors.New("install failed")

type run struct {
	Options
	pkg  *Package
	kept string // copy of an agent.yaml found without an agent
}

// Run installs or upgrades.
func Run(ctx context.Context, o Options) error {
	if o.Probe.Collector == nil {
		o.Probe = Probes{probe.Collector, probe.Coremetry}
	}
	def := func(d *time.Duration, v time.Duration) {
		if *d == 0 {
			*d = v
		}
	}
	def(&o.Steady, 15*time.Second)
	def(&o.Begin, 30*time.Second)
	def(&o.Deliver, 2*time.Minute)
	def(&o.Tick, 500*time.Millisecond)
	r := &run{Options: o}
	if !o.Host.Admin() {
		return r.refuse("Yönetici hakkı gerekiyor.", "Komut penceresini \"Yönetici olarak çalıştır\" ile açıp aynı komutu yeniden çalıştırın.")
	}
	var err error
	if r.pkg, err = Load(o.Dir); err != nil {
		return r.refuse("Paket kullanılamıyor: "+err.Error()+".", newPackage)
	}
	old, err := o.Host.Installed()
	if err != nil {
		return r.refuse("Kurulu servis okunamadı: "+err.Error()+".", again)
	}
	if old != nil {
		if err := r.apart(filepath.Dir(old.Exe), filepath.Dir(old.Config)); err != nil {
			return err
		}
		return r.upgrade(ctx, old)
	}
	dir, err := o.Host.InstallDir()
	if err != nil {
		return r.refuse("Kurulum klasörü belirlenemedi: "+err.Error()+".", otherFlags)
	}
	if err := r.apart(dir, o.DataDir); err != nil {
		return err
	}
	return r.install(ctx)
}

// apart refuses a package that was unpacked into, or above, the agent's own
// folders: the last line says that the folder can be deleted, and in the
// install dir every user of the server could read the token.
func (r *run) apart(own ...string) error {
	for _, d := range own {
		if within(r.Dir, d) || within(d, r.Dir) {
			return r.refuse("Paket, ajanın kendi klasörüne ("+d+") açılmış.",
				`Paketin dosyalarını oradan silin, ZIP'i başka bir klasöre (ör. C:\Temp\coremetry) açıp komutu orada çalıştırın.`)
		}
	}
	return nil
}

// within — is p dir, or below it? Windows paths compare without case.
func within(p, dir string) bool {
	clean := func(s string) string {
		return strings.TrimRight(strings.ToLower(strings.ReplaceAll(resolve(filepath.Clean(s)), `\`, "/")), "/") + "/"
	}
	return strings.HasPrefix(clean(p), clean(dir))
}

// resolve follows links as far as the path exists.
func resolve(p string) string {
	if real, err := filepath.EvalSymlinks(p); err == nil {
		return real
	}
	if up := filepath.Dir(p); up != p {
		return filepath.Join(resolve(up), filepath.Base(p))
	}
	return p
}

// Command is what to type to run the installed exe: its folder is not in
// PATH. A path without a space works in cmd as it does in PowerShell, which
// needs the & for a quoted one.
func Command(exe, args string) string {
	if strings.ContainsAny(exe, " ()&'") {
		exe = "& '" + strings.ReplaceAll(exe, "'", "''") + "'"
	}
	return exe + " " + args
}

const (
	newPackage = "Ayarlar › Agents › Sunucu ekle ekranından yeni paket indirin."
	again      = "Sorun giderildikten sonra aynı komutu yeniden çalıştırın."
	otherFlags = "Komutu düzeltip yeniden çalıştırın."
	cutShort   = "Kurulum kesildi"
)

func (r *run) say(format string, a ...any) { fmt.Fprintf(r.Out, format+"\n", a...) }

func (r *run) step(ok bool, what, detail string) {
	mark := "✓"
	if !ok {
		mark = "✗"
	}
	if detail == "" {
		r.say("%s %s", mark, what)
		return
	}
	r.say("%s %-24s %s", mark, what, detail)
}

// refuse ends a run that changed nothing.
func (r *run) refuse(why, next string) error {
	r.say("\nKurulmadı. Sunucuda hiçbir şey değişmedi.\nNeden: %s\n%s", why, next)
	return ErrReported
}

// or is why a step failed: the person may have ended it with Ctrl+C.
func or(ctx context.Context, why string) string {
	if ctx.Err() != nil {
		return cutShort
	}
	return why
}

// undone ends a run that took its changes back.
func (r *run) undone(why string) error {
	r.say("\nKurulmadı. Yapılan değişiklikler geri alındı.\nNeden: %s\n%s", why, again)
	return ErrReported
}

func (r *run) install(ctx context.Context) error {
	p := r.pkg
	if !r.Now().Before(p.Expires) {
		r.say("Kurulmadı. Bu paketin süresi %s tarihinde doldu.\n%s", date(p.Expires), newPackage)
		return ErrReported
	}
	cfg, err := p.config(p.dir) // the certificate still stands in the package
	if err != nil {
		return r.refuse("Paketteki ayarlar geçersiz: "+err.Error()+".", newPackage)
	}
	r.say("Coremetry ajanı kuruluyor · %s\n", p.Label())
	if err := r.reach(ctx, cfg, true); err != nil {
		return err
	}
	if err := r.planPools(ctx, cfg, nil); err != nil {
		return err
	}
	undo, path, err := r.write()
	if err != nil {
		undo()
		return r.undone("Ayar dosyaları yazılamadı: " + err.Error() + ".")
	}
	begun := r.Now()
	dir, err := r.Host.Install(path)
	if err != nil {
		undo()
		return r.undone("Servis kurulamadı: " + err.Error() + ".")
	}
	if err := r.up(ctx); err != nil {
		rerr := r.Host.Remove()
		undo()
		if rerr != nil {
			r.say("\nKurulmadı: %s ve servis kaldırılamadı (%v).\nKaldırmak için: %s", lower(or(ctx, "Servis başlamadı ("+err.Error()+")")), rerr,
				Command(strings.TrimRight(dir, `\/`)+`\coremetry-agent.exe`, "uninstall"))
			return ErrReported
		}
		return r.undone(or(ctx, "Servis başlamadı: "+err.Error()) + ".")
	}
	r.step(true, "Servis kuruldu", dir)
	if r.kept != "" {
		r.say("  Önceki kurulumdan kalan ayar dosyası saklandı, yeni kurulumda kullanılmıyor: %s", r.kept)
	}
	late, err := r.delivered(ctx, path, begun)
	if err != nil {
		return err
	}
	return r.finish(late, "Kurulum tamam. "+r.Host.Name()+" bir dakika içinde Ayarlar › Agents'ta görünür.\nBu klasörü silebilirsiniz.", path, dir)
}

// planPools — off is the installed agent when it is switched off.
func (r *run) planPools(ctx context.Context, cfg *config.Config, off *Installed) error {
	if r.Pools == nil {
		return nil
	}
	if err := r.Pools.Plan(ctx, cfg, off != nil); err != nil {
		next := otherFlags
		if off != nil {
			next = enable(off) + "\n" + next
		}
		return r.refuse(or(ctx, err.Error())+".", next)
	}
	return nil
}

// finish is the step about the pools and the last lines. The agent runs: what
// goes wrong with the pools is said and takes nothing back. late says why no
// data has arrived; done is said when it has.
func (r *run) finish(late, done, cfgPath, installDir string) error {
	var err error
	if r.Pools != nil {
		err = r.Pools.Choose(cfgPath, installDir)
	}
	if last := cmp.Or(late, done); last != "" {
		r.say("\n%s", last)
	}
	if err != nil {
		r.say("\nAjan kurulu ve çalışıyor, ama IIS havuzları için istenen tamamlanmadı.\nNeden: %v", err)
	}
	if err != nil || late != "" {
		return ErrReported
	}
	return nil
}

// reach proves both addresses before anything is changed. For an upgrade
// Coremetry is not needed (must = false): the settings are already there.
func (r *run) reach(ctx context.Context, cfg *config.Config, must bool) error {
	addr := hostPort(cfg.Gateway.Endpoint)
	if err := r.Probe.Collector(ctx, cfg); err != nil {
		if ctx.Err() != nil {
			return r.refuse(cutShort+".", again)
		}
		r.step(false, "Collector'a ulaşılamadı", addr)
		why, next := probe.Explain(err, addr)
		if !must && probe.Untrusted(err) && r.ownCA(cfg) == "" {
			next = "Kurum sertifikasını sunucuda " + cmp.Or(cfg.Gateway.CAFile, "agent.yaml'daki gateway.ca_file ayarının gösterdiği") + " dosyasına ekleyip aynı komutu yeniden çalıştırın."
		}
		return r.refuse(why, next)
	}
	r.step(true, "Collector'a ulaşıldı", addr)
	if !must {
		return nil
	}
	addr = hostPort(cfg.OpAMP.Endpoint)
	if err := r.Probe.Coremetry(ctx, cfg.OpAMP, r.pkg.token); err != nil {
		if ctx.Err() != nil {
			return r.refuse(cutShort+".", again)
		}
		if closed(err) {
			r.step(false, "Coremetry paketi kabul etmedi", addr)
			return r.refuse("Paket iptal edilmiş ya da süresi dolmuş.", newPackage)
		}
		r.step(false, "Coremetry'ye ulaşılamadı", addr)
		return r.refuse(r.noCoremetry(err, addr))
	}
	r.step(true, "Coremetry'ye ulaşıldı", addr)
	return nil
}

// noCoremetry explains err; the package's proxy is not used for Coremetry.
func (r *run) noCoremetry(err error, addr string) (why, next string) {
	why, next = probe.Explain(err, addr)
	if r.pkg.Gateway.Proxy != "" && !errors.As(err, new(probe.StatusError)) && !probe.Untrusted(err) {
		next += "\nPaketteki vekil sunucu yalnız Collector içindir. Coremetry'ye de vekil sunucuyla çıkılıyorsa makinenin HTTPS_PROXY ve NO_PROXY\n" +
			"değişkenlerini tanımlayın, yeni bir yönetici penceresinde aynı komutu çalıştırın."
	}
	return why, next
}

// closed — Coremetry knows the package no more.
func closed(err error) bool {
	var ans probe.StatusError
	return errors.As(err, &ans) && (ans.Code == http.StatusUnauthorized || ans.Code == http.StatusForbidden)
}

// write puts the configuration, the token and the certificate into the data
// dir. undo restores what was there, also after an error.
func (r *run) write() (undo func(), cfgPath string, err error) {
	undoFiles, put := r.files()
	undo = undoFiles
	if _, serr := os.Stat(r.DataDir); os.IsNotExist(serr) {
		undo = func() { undoFiles(); _ = os.Remove(r.DataDir) } // only when empty
	}
	if err = os.MkdirAll(r.DataDir, 0o755); err != nil {
		return undo, "", err
	}
	if err = r.Host.Protect(r.DataDir); err != nil { // before the token is in it
		return undo, "", err
	}
	b, err := r.pkg.agentYAML(r.DataDir)
	if err != nil {
		return undo, "", err
	}
	cfgPath = filepath.Join(r.DataDir, filepath.Base(config.DefaultPath()))
	if len(r.pkg.ca) > 0 {
		err = put(filepath.Join(r.DataDir, CAFile), r.pkg.ca)
	}
	if err == nil {
		err = put(filepath.Join(r.DataDir, TokenFile), []byte(r.pkg.token+"\n"))
	}
	if err == nil {
		err = r.keepOld(cfgPath, b, put)
	}
	if err == nil {
		err = put(cfgPath, b)
	}
	return undo, cfgPath, err
}

// keepOld copies an agent.yaml left by an earlier, removed agent before the
// package writes its own: hand-made settings must not be lost.
func (r *run) keepOld(cfgPath string, b []byte, put func(string, []byte) error) error {
	old, err := os.ReadFile(cfgPath)
	if os.IsNotExist(err) || (err == nil && bytes.Equal(old, b)) {
		return nil
	}
	if err != nil {
		return err
	}
	kept := cfgPath + ".onceki-" + r.Now().Format("20060102-150405")
	if err := put(kept, old); err != nil {
		return err
	}
	r.kept = kept
	return nil
}

// files returns put, which writes a file, and undo, which takes it back.
func (r *run) files() (undo func(), put func(string, []byte) error) {
	var back []func()
	undo = func() {
		for i := len(back) - 1; i >= 0; i-- {
			back[i]()
		}
	}
	return undo, func(path string, b []byte) error {
		old, err := os.ReadFile(path)
		switch {
		case err == nil:
			back = append(back, func() { _ = control.WriteAtomic(path, old, 0o640) })
		case os.IsNotExist(err):
			back = append(back, func() { _ = os.Remove(path) })
		default:
			return err
		}
		return control.WriteAtomic(path, b, 0o640)
	}
}

// up starts the service and watches it for a moment: a bad binary or an
// unreadable configuration ends it at once.
func (r *run) up(ctx context.Context) error {
	if err := r.Host.Start(); err != nil {
		return err
	}
	var since time.Time
	for end := time.Now().Add(r.Begin + r.Steady); time.Now().Before(end); {
		switch {
		case !r.Host.Running():
			if !since.IsZero() {
				return errors.New("başladıktan hemen sonra durdu")
			}
		case since.IsZero():
			since = time.Now()
		case time.Since(since) >= r.Steady:
			return nil
		}
		if err := r.wait(ctx); err != nil {
			return err
		}
	}
	return errors.New("zamanında başlamadı")
}

func (r *run) wait(ctx context.Context) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(r.Tick):
		return nil
	}
}

// delivered waits until the central Collector took data from the new
// process. Not in time: late says why. The agent stays, it keeps trying on
// its own.
func (r *run) delivered(ctx context.Context, cfgPath string, begun time.Time) (late string, err error) {
	cfg, err := config.Load(cfgPath)
	if err != nil {
		return "", err
	}
	if !cfg.Collector.Embedded() { // it keeps no record
		return "", nil
	}
	path := delivery.Path(cfg.StateDir)
	var rec delivery.Record
	for end := time.Now().Add(r.Deliver); time.Now().Before(end); {
		if rec, _ = delivery.Read(path); rec.OK.After(begun) {
			r.step(true, "Veri gidiyor", "")
			for _, id := range slices.Sorted(maps.Keys(rec.Receivers)) {
				r.step(false, "Alıcı çalışmıyor: "+id, rec.Receivers[id])
			}
			if len(rec.Receivers) > 0 {
				r.say("  Diğer veriler gidiyor. Ajan bu alıcıyı kendiliğinden yeniden dener.")
			}
			return "", nil
		}
		if r.wait(ctx) != nil { // Ctrl+C
			r.say("\nBeklemek kesildi. Ajan kurulu ve çalışıyor; verinin gittiği henüz görülmedi.")
			if r.Pools != nil {
				r.say("IIS havuzları adımına gelinmedi. Devam etmek için aynı komutu yeniden çalıştırın.")
			}
			return "", ErrReported
		}
	}
	r.step(false, "Veri henüz gitmedi", "")
	why, next := "Collector henüz veri kabul etmedi.", "Ajan kendiliğinden yeniden dener."
	if rec.Error != "" && !rec.Started.Before(begun) {
		w, n := probe.ExplainRecorded(rec.Error, hostPort(cfg.Gateway.Endpoint))
		why, next = w, n+" Ajan kendiliğinden yeniden dener."
	}
	return fmt.Sprintf("Ajan kuruldu ve çalışıyor ama veri gitmiyor.\nNeden: %s\n%s\nGünlük: %s", why, next, filepath.Join(cfg.LogDir, "otelcol.log")), nil
}

func (r *run) upgrade(ctx context.Context, old *Installed) error {
	if newer(old.Version, r.Version) { // before its settings are read: they may be newer too
		r.say("Kurulu sürüm daha yeni · %s (paketteki %s)\nSunucuda hiçbir şey değişmedi.", old.Version, r.Version)
		return r.running(old)
	}
	cfg, err := config.Load(old.Config)
	if err != nil {
		return r.refuse("Kurulu ajanın ayarları bu sürümle açılamıyor ("+old.Config+"): "+err.Error()+".", "Dosyayı düzeltip aynı komutu yeniden çalıştırın.")
	}
	// A server installed by hand has no connection to Coremetry; the package
	// brings one. What is there is never changed, except a package's
	// certificate that is not trusted any more.
	unseen := "" // why the server is not in the list
	switch {
	case cfg.OpAMP != nil:
	case cfg.Environment != r.pkg.Environment:
		unseen = fmt.Sprintf("sunucunun ortamı %s, paketinki %s.\nAyarlar › Agents ekranından %s için paket indirip aynı komutu çalıştırın.",
			cfg.Environment, r.pkg.Environment, cfg.Environment)
	case !r.Now().Before(r.pkg.Expires):
		unseen = "paketin süresi " + date(r.pkg.Expires) + " tarihinde doldu.\n" + newPackage
	}
	join := cfg.OpAMP == nil && unseen == ""
	same := sameFile(r.Exe, old.Exe)
	ca := r.renewal(ctx, cfg)
	if ctx.Err() != nil {
		return r.refuse(cutShort+".", again)
	}
	if same && !join && ca == nil {
		r.say("Coremetry ajanı zaten kurulu ve güncel · %s\nSunucuda hiçbir şey değişmedi.", r.Version)
		r.differs(cfg, old.Config)
		r.unseen(unseen)
		if err := r.running(old); err != nil {
			return err
		}
		if old.Disabled {
			return r.planPools(ctx, cfg, old)
		}
		return r.finish("", "", old.Config, filepath.Dir(old.Exe))
	}
	done := "Yükseltme tamam."
	if same {
		done = "Güncelleme tamam."
		r.say("Coremetry ajanının ayarları güncelleniyor · %s\n", r.Version)
	} else {
		r.say("Coremetry ajanı yükseltiliyor · %s → %s\n", cmp.Or(old.Version, "?"), r.Version)
	}
	if ca != nil {
		cfg = ca.cfg // reached with the package's certificate
	}
	if err := r.reach(ctx, cfg, false); err != nil {
		r.differs(cfg, old.Config)
		return err
	}
	var off *Installed
	if old.Disabled {
		off = old
	}
	if err := r.planPools(ctx, cfg, off); err != nil {
		return err
	}
	undoFiles, put := r.files()
	if join {
		if unseen, err = r.join(ctx, old.Config, put); err != nil {
			undoFiles()
			return r.refuse("Coremetry bağlantısı eklenemedi: "+err.Error()+".", again)
		}
		join = unseen == ""
	}
	if ca != nil {
		if err := ca.write(old.Config, r.pkg.ca, put); err != nil {
			undoFiles()
			return r.refuse("Kurum sertifikası yenilenemedi: "+err.Error()+".", again)
		}
		r.step(true, "Kurum sertifikası yenilendi", "")
	}
	if ctx.Err() != nil {
		undoFiles()
		return r.refuse(cutShort+".", again)
	}
	if same && !join && ca == nil {
		undoFiles()
		r.say("\nSunucuda hiçbir şey değişmedi.")
		r.unseen(unseen)
		return ErrReported
	}
	// From here on the agent stands still for a few seconds.
	if err := r.Host.Stop(); err != nil {
		undoFiles()
		_ = r.Host.Start()
		return r.refuse("Çalışan ajan durdurulamadı: "+err.Error()+".", again)
	}
	undo, drop := func() error { return nil }, func() {}
	if !same {
		if undo, drop, err = r.Host.Swap(r.Exe, old.Exe); err != nil {
			undoFiles()
			return r.back(ctx, old, "yeni dosya yerine konamadı: "+err.Error())
		}
	}
	r.step(true, "Mevcut ayarlar korunuyor", "")
	if old.Disabled {
		drop()
		r.say("\n%s Ajan kapalıydı, kapalı bırakıldı.\n%s", done, enable(old))
		r.differs(cfg, old.Config)
		r.unseen(unseen)
		return nil
	}
	begun := r.Now()
	if err := r.up(ctx); err != nil {
		_ = r.Host.Stop()
		undoFiles()
		if uerr := undo(); uerr != nil {
			r.say("\nYükseltilemedi (%v) ve eski sürüm geri konamadı: %v", err, uerr)
			return ErrReported
		}
		return r.back(ctx, old, lower(or(ctx, "yeni sürüm çalışmadı: "+err.Error())))
	}
	drop()
	r.step(true, "Yeni sürüm çalışıyor", "")
	late, err := r.delivered(ctx, old.Config, begun)
	if err != nil {
		return err
	}
	r.differs(cfg, old.Config)
	switch {
	case unseen != "":
		done += " " + r.notInList(unseen)
		if late != "" {
			late += "\n" + r.notInList(unseen)
		}
	case join:
		done += " " + r.Host.Name() + " bir dakika içinde Ayarlar › Agents'ta görünür."
	default:
		done += " " + r.Host.Name() + " listede aynı sunucu olarak kalır."
	}
	return r.finish(late, done, old.Config, filepath.Dir(old.Exe))
}

// running — the last lines of a run that changed nothing: does the agent work?
func (r *run) running(old *Installed) error {
	if old.Disabled {
		r.say("\nAjan kapalı, veri göndermiyor.\n%s", enable(old))
		return nil
	}
	if !r.Host.Running() {
		r.say("Servis çalışmıyor. Başlatmak için: net start coremetry-agent")
		return ErrReported
	}
	return nil
}

func enable(old *Installed) string { return "Açmak için: " + Command(old.Exe, "enable") }

func (r *run) notInList(why string) string {
	return r.Host.Name() + " Coremetry listesinde görünmez: " + why
}

func (r *run) unseen(why string) {
	if why != "" {
		r.say("\n%s", r.notInList(why))
	}
}

// differs names what the package has and the server does not take over.
func (r *run) differs(cfg *config.Config, cfgPath string) {
	if cfg.Environment != r.pkg.Environment {
		return // a package for other servers
	}
	var l []string
	add := func(what, here, there string) {
		if here != there {
			l = append(l, fmt.Sprintf("  %s: sunucuda %s, pakette %s", what, cmp.Or(here, "yok"), cmp.Or(there, "yok")))
		}
	}
	add("Collector adresi", cfg.Gateway.Endpoint, r.pkg.Gateway.Endpoint)
	if cfg.OpAMP != nil {
		add("Coremetry adresi", cfg.OpAMP.Endpoint, r.pkg.Coremetry.Endpoint)
	}
	add("Vekil sunucu", cfg.Gateway.Proxy, r.pkg.Gateway.Proxy)
	if f := r.ownCA(cfg); f != "" && len(r.pkg.ca) > 0 {
		if b, err := os.ReadFile(f); err != nil || string(b) != string(r.pkg.ca) {
			l = append(l, "  Kurum sertifikası: sunucudaki korundu")
		}
	}
	if len(l) > 0 {
		r.say("\nPaketteki şu ayarlar farklı ve uygulanmadı:\n%s\nDeğiştirmek için %s dosyasını düzeltip servisi yeniden başlatın: Restart-Service coremetry-agent",
			strings.Join(l, "\n"), cfgPath)
	}
}

// joinedCA is the package's certificate next to a hand-written configuration.
// Not ca.pem: that one may be the file the configuration names.
const joinedCA = "opamp-ca.pem"

// ownCA is the certificate file that belongs to a package on this server;
// "" = the configuration is hand-written, its certificate is not ours.
func (r *run) ownCA(cfg *config.Config) string {
	dir := filepath.Dir(cfg.File)
	if cfg.OpAMP == nil || cfg.OpAMP.TokenFile != filepath.Join(dir, TokenFile) || cfg.Environment != r.pkg.Environment {
		return ""
	}
	ca, joined := filepath.Join(dir, CAFile), filepath.Join(dir, joinedCA)
	mine := func(s string) bool { return s == "" || s == ca }
	switch {
	case cfg.OpAMP.CAFile == joined:
		return joined
	case mine(cfg.OpAMP.CAFile) && mine(cfg.Gateway.CAFile) && !cfg.Gateway.Insecure && !cfg.OpAMP.Insecure:
		return ca
	}
	return ""
}

// renewed is the installed configuration with the package's certificate.
type renewed struct {
	cfg  *config.Config // names the file in the package
	file string         // on the server
}

// renewal — a server a package installed takes the certificate of a later
// one, but only when it does not trust the other side any more and the new
// certificate helps: an older package never replaces one that works.
func (r *run) renewal(ctx context.Context, cfg *config.Config) *renewed {
	file := r.ownCA(cfg)
	if file == "" || len(r.pkg.ca) == 0 {
		return nil
	}
	if b, err := os.ReadFile(file); err == nil && string(b) == string(r.pkg.ca) {
		return nil
	}
	tok, err := opampclient.ReadToken(cfg.OpAMP.TokenFile)
	if err != nil {
		tok = r.pkg.token
	}
	joined := filepath.Base(file) == joinedCA
	untrusted := func(c *config.Config) bool {
		return !joined && probe.Untrusted(r.Probe.Collector(ctx, c)) || probe.Untrusted(r.Probe.Coremetry(ctx, c.OpAMP, tok))
	}
	if !untrusted(cfg) {
		return nil
	}
	next, o := *cfg, *cfg.OpAMP
	o.CAFile = filepath.Join(r.pkg.dir, CAFile)
	if next.OpAMP = &o; !joined {
		next.Gateway.CAFile = o.CAFile
	}
	if untrusted(&next) {
		return nil
	}
	return &renewed{&next, file}
}

func (n *renewed) write(cfgPath string, ca []byte, put func(string, []byte) error) error {
	b, err := os.ReadFile(cfgPath)
	if err != nil {
		return err
	}
	out := b
	if filepath.Base(n.file) != joinedCA {
		if out, err = config.AddCAFile(b, n.file); err != nil {
			return err
		}
	}
	if err := put(n.file, ca); err != nil || string(out) == string(b) {
		return err
	}
	return put(cfgPath, out)
}

// back starts the version that was there again, also after Ctrl+C.
func (r *run) back(ctx context.Context, old *Installed, why string) error {
	if !old.Disabled {
		if err := r.up(context.WithoutCancel(ctx)); err != nil {
			r.say("\nYükseltilemedi: %s.\nEski sürüm geri kondu ama başlamadı: %v.\nBaşlatmak için: net start coremetry-agent", why, err)
			return ErrReported
		}
	}
	r.say("\nYükseltilemedi: %s.\nEski sürüm ve ayarları geri kondu.", why)
	return ErrReported
}

// join adds the package's connection to a hand-written configuration.
// unseen says why Coremetry did not take it; the upgrade goes on without.
func (r *run) join(ctx context.Context, cfgPath string, put func(string, []byte) error) (unseen string, err error) {
	pkg, err := r.pkg.config(r.pkg.dir)
	if err != nil {
		return "", err
	}
	addr := hostPort(pkg.OpAMP.Endpoint)
	if err := r.Probe.Coremetry(ctx, pkg.OpAMP, r.pkg.token); err != nil {
		if ctx.Err() != nil {
			return cutShort, nil // the caller ends the run
		}
		r.step(false, "Coremetry bağlantısı yok", addr)
		if closed(err) {
			return "paket iptal edilmiş ya da süresi dolmuş.\n" + newPackage, nil
		}
		why, next := r.noCoremetry(err, addr)
		return "Coremetry'ye ulaşılamadı. " + why + "\n" + next, nil
	}
	dir := filepath.Dir(cfgPath)
	b, err := os.ReadFile(cfgPath)
	if err != nil {
		return "", err
	}
	o := r.pkg.opamp(dir)
	if len(r.pkg.ca) > 0 {
		ca := filepath.Join(dir, joinedCA)
		o["ca_file"] = ca
		if err := put(ca, r.pkg.ca); err != nil {
			return "", err
		}
	}
	block, err := yaml.Marshal(m{"opamp": o})
	if err != nil {
		return "", err
	}
	b = append(append(b, "\n# Added by \"coremetry-agent install\" from a Coremetry package.\n"...), block...)
	if _, err := config.Parse(b, dir); err != nil {
		return "", err
	}
	if err := put(filepath.Join(dir, TokenFile), []byte(r.pkg.token+"\n")); err != nil {
		return "", err
	}
	if err := put(cfgPath, b); err != nil {
		return "", err
	}
	r.step(true, "Coremetry bağlantısı eklendi", addr)
	return "", nil
}

// newer — is version a later than b? An unknown one is not.
func newer(a, b string) bool {
	x, okA := numbers(a)
	y, okB := numbers(b)
	return okA && okB && slices.Compare(x, y) > 0
}

// numbers of "0.10.2708"; a development build has none.
func numbers(v string) ([]int, bool) {
	var out []int
	for _, p := range strings.Split(strings.TrimPrefix(v, "v"), ".") {
		n, err := strconv.Atoi(p)
		if err != nil {
			return nil, false
		}
		out = append(out, n)
	}
	return out, len(out) == 3
}

// lower — a sentence that goes on after a colon.
func lower(s string) string {
	return strings.NewReplacer("Kurulum", "kurulum", "Servis", "servis").Replace(s)
}

func sameFile(a, b string) bool {
	x, err := sum(a)
	if err != nil {
		return false
	}
	y, err := sum(b)
	return err == nil && x == y
}

func sum(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	_, err = io.Copy(h, f)
	return string(h.Sum(nil)), err
}

// hostPort of an endpoint, with or without scheme.
func hostPort(e string) string {
	u, err := url.Parse(e)
	if err != nil || u.Host == "" {
		return e
	}
	if u.Port() != "" {
		return u.Host
	}
	return net.JoinHostPort(u.Hostname(), map[string]string{"http": "80", "ws": "80"}[u.Scheme]+map[string]string{"https": "443", "wss": "443"}[u.Scheme])
}

var months = [...]string{"Ocak", "Şubat", "Mart", "Nisan", "Mayıs", "Haziran", "Temmuz", "Ağustos", "Eylül", "Ekim", "Kasım", "Aralık"}

func date(t time.Time) string {
	t = t.Local()
	return fmt.Sprintf("%d %s %d", t.Day(), months[t.Month()-1], t.Year())
}
