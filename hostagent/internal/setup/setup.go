package setup

import (
	"cmp"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/cilcenk/coremetry/hostagent/internal/config"
	"github.com/cilcenk/coremetry/hostagent/internal/control"
	"github.com/cilcenk/coremetry/hostagent/internal/delivery"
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
	pkg *Package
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
		return r.upgrade(ctx, old)
	}
	return r.install(ctx)
}

const (
	newPackage = "Ayarlar › Agents › Sunucu ekle ekranından yeni paket indirin."
	again      = "Sorun giderildikten sonra aynı komutu yeniden çalıştırın."
	otherFlags = "Komutu düzeltip yeniden çalıştırın."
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
	if err := r.planPools(ctx, cfg, false); err != nil {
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
			r.say("\nKurulmadı: servis başlamadı (%v) ve kaldırılamadı (%v).\nKaldırmak için: coremetry-agent.exe uninstall", err, rerr)
			return ErrReported
		}
		return r.undone("Servis başlamadı: " + err.Error() + ".")
	}
	r.step(true, "Servis kuruldu", dir)
	late, err := r.delivered(ctx, path, begun)
	if err != nil {
		return err
	}
	return r.finish(late, "Kurulum tamam. "+r.Host.Name()+" bir dakika içinde Ayarlar › Agents'ta görünür.\nBu klasörü silebilirsiniz.", path, dir)
}

func (r *run) planPools(ctx context.Context, cfg *config.Config, disabled bool) error {
	if r.Pools == nil {
		return nil
	}
	if err := r.Pools.Plan(ctx, cfg, disabled); err != nil {
		return r.refuse(err.Error()+".", otherFlags)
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
		r.step(false, "Collector'a ulaşılamadı", addr)
		return r.refuse(probe.Explain(err, addr))
	}
	r.step(true, "Collector'a ulaşıldı", addr)
	if !must {
		return nil
	}
	addr = hostPort(cfg.OpAMP.Endpoint)
	if err := r.Probe.Coremetry(ctx, cfg.OpAMP, r.pkg.token); err != nil {
		var ans probe.StatusError
		if errors.As(err, &ans) && (ans.Code == http.StatusUnauthorized || ans.Code == http.StatusForbidden) {
			r.step(false, "Coremetry paketi kabul etmedi", addr)
			return r.refuse("Paket iptal edilmiş ya da süresi dolmuş.", newPackage)
		}
		r.step(false, "Coremetry'ye ulaşılamadı", addr)
		return r.refuse(probe.Explain(err, addr))
	}
	r.step(true, "Coremetry'ye ulaşıldı", addr)
	return nil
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
		err = put(cfgPath, b)
	}
	return undo, cfgPath, err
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
		w, n := probe.Explain(errors.New(rec.Error), hostPort(cfg.Gateway.Endpoint))
		why, next = w, n+" Ajan kendiliğinden yeniden dener."
	}
	return fmt.Sprintf("Ajan kuruldu ve çalışıyor ama veri gitmiyor.\nNeden: %s\n%s\nGünlük: %s", why, next, filepath.Join(cfg.LogDir, "otelcol.log")), nil
}

func (r *run) upgrade(ctx context.Context, old *Installed) error {
	cfg, err := config.Load(old.Config)
	if err != nil {
		return r.refuse("Kurulu ajanın ayarları bu sürümle açılamıyor ("+old.Config+"): "+err.Error()+".", "Dosyayı düzeltip aynı komutu yeniden çalıştırın.")
	}
	// A server installed by hand has no connection to Coremetry; the package
	// brings one. What is there is never changed.
	join := cfg.OpAMP == nil && cfg.Environment == r.pkg.Environment && r.Now().Before(r.pkg.Expires)
	same := sameFile(r.Exe, old.Exe)
	if same && !join {
		r.say("Coremetry ajanı zaten kurulu ve güncel · %s\nSunucuda hiçbir şey değişmedi.", r.Version)
		if old.Disabled {
			return r.planPools(ctx, cfg, true)
		}
		if !r.Host.Running() {
			r.say("Servis çalışmıyor. Başlatmak için: net start coremetry-agent")
			return ErrReported
		}
		return r.finish("", "", old.Config, filepath.Dir(old.Exe))
	}
	from := old.Version
	if from == "" {
		from = "?"
	}
	r.say("Coremetry ajanı yükseltiliyor · %s → %s\n", from, r.Version)
	if err := r.reach(ctx, cfg, false); err != nil {
		return err
	}
	if err := r.planPools(ctx, cfg, old.Disabled); err != nil {
		return err
	}
	undoFiles, put := r.files()
	if join {
		if joined, err := r.join(ctx, old.Config, put); err != nil {
			undoFiles()
			return r.refuse("Coremetry bağlantısı eklenemedi: "+err.Error()+".", again)
		} else if !joined {
			join = false
		}
	}
	if same && !join {
		undoFiles()
		r.say("\nSunucuda hiçbir şey değişmedi.")
		return ErrReported
	}
	// From here on the agent stands still for a few seconds.
	if err := r.Host.Stop(); err != nil {
		undoFiles()
		_ = r.Host.Start()
		return r.refuse("Çalışan ajan durdurulamadı: "+err.Error()+".", again)
	}
	undo, done := func() error { return nil }, func() {}
	if !same {
		if undo, done, err = r.Host.Swap(r.Exe, old.Exe); err != nil {
			undoFiles()
			return r.back(ctx, old, "yeni dosya yerine konamadı: "+err.Error())
		}
	}
	r.step(true, "Mevcut ayarlar korunuyor", "")
	if old.Disabled {
		done()
		r.say("\nYükseltme tamam. Ajan kapalıydı, kapalı bırakıldı.\nAçmak için: coremetry-agent.exe enable")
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
		return r.back(ctx, old, "yeni sürüm çalışmadı: "+err.Error())
	}
	done()
	r.step(true, "Yeni sürüm çalışıyor", "")
	late, err := r.delivered(ctx, old.Config, begun)
	if err != nil {
		return err
	}
	end := "Yükseltme tamam. " + r.Host.Name() + " listede aynı sunucu olarak kalır."
	if join {
		end = "Yükseltme tamam. " + r.Host.Name() + " bir dakika içinde Ayarlar › Agents'ta görünür."
	}
	return r.finish(late, end, old.Config, filepath.Dir(old.Exe))
}

// back starts the version that was there again.
func (r *run) back(ctx context.Context, old *Installed, why string) error {
	if !old.Disabled {
		if err := r.up(ctx); err != nil {
			r.say("\nYükseltilemedi: %s.\nEski sürüm geri kondu ama başlamadı: %v.\nBaşlatmak için: net start coremetry-agent", why, err)
			return ErrReported
		}
	}
	r.say("\nYükseltilemedi: %s.\nEski sürüm ve ayarları geri kondu.", why)
	return ErrReported
}

// join adds the package's connection to a hand-written configuration.
// false = Coremetry did not take it; the upgrade goes on without.
func (r *run) join(ctx context.Context, cfgPath string, put func(string, []byte) error) (bool, error) {
	pkg, err := r.pkg.config(r.pkg.dir)
	if err != nil {
		return false, err
	}
	addr := hostPort(pkg.OpAMP.Endpoint)
	if err := r.Probe.Coremetry(ctx, pkg.OpAMP, r.pkg.token); err != nil {
		why, _ := probe.Explain(err, addr)
		r.step(false, "Coremetry bağlantısı yok", addr)
		r.say("  %s Ajan veri göndermeye devam eder ama listede görünmez.", why)
		return false, nil
	}
	dir := filepath.Dir(cfgPath)
	b, err := os.ReadFile(cfgPath)
	if err != nil {
		return false, err
	}
	o := r.pkg.opamp(dir)
	if len(r.pkg.ca) > 0 {
		// Not ca.pem: that one may be the file the configuration names.
		ca := filepath.Join(dir, "opamp-ca.pem")
		o["ca_file"] = ca
		if err := put(ca, r.pkg.ca); err != nil {
			return false, err
		}
	}
	block, err := yaml.Marshal(m{"opamp": o})
	if err != nil {
		return false, err
	}
	b = append(append(b, "\n# Added by \"coremetry-agent install\" from a Coremetry package.\n"...), block...)
	if _, err := config.Parse(b, dir); err != nil {
		return false, err
	}
	if err := put(filepath.Join(dir, TokenFile), []byte(r.pkg.token+"\n")); err != nil {
		return false, err
	}
	if err := put(cfgPath, b); err != nil {
		return false, err
	}
	r.step(true, "Coremetry bağlantısı eklendi", addr)
	return true, nil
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
