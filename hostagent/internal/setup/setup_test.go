package setup

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/hostagent/internal/config"
	"github.com/cilcenk/coremetry/hostagent/internal/control"
	"github.com/cilcenk/coremetry/hostagent/internal/delivery"
	"github.com/cilcenk/coremetry/hostagent/internal/probe"
)

const token = "cma_00000000000000000000000000000000000000000000000000000000000000aa"

var day = time.Date(2026, 12, 25, 9, 0, 0, 0, time.UTC)

// fake is a server: files in a temp dir, the service in memory.
type fake struct {
	t         *testing.T
	notAdmin  bool
	inst      *Installed
	running   bool
	badExe    string // content that does not run
	noData    bool
	log       []string
	installed string
}

func (f *fake) Admin() bool                    { return !f.notAdmin }
func (f *fake) Installed() (*Installed, error) { return f.inst, nil }
func (f *fake) Name() string                   { return "app-win-01" }
func (f *fake) Protect(string) error           { f.log = append(f.log, "protect"); return nil }
func (f *fake) Install(cfg string) (string, error) {
	f.log = append(f.log, "install")
	f.installed = cfg
	return `D:\Coremetry\Agent`, nil
}
func (f *fake) Remove() error { f.log = append(f.log, "remove"); return nil }
func (f *fake) Stop() error   { f.log, f.running = append(f.log, "stop"), false; return nil }
func (f *fake) Running() bool { return f.running }
func (f *fake) Start() error {
	f.log = append(f.log, "start")
	cfgPath, exe := f.installed, ""
	if f.inst != nil {
		b, _ := os.ReadFile(f.inst.Exe)
		cfgPath, exe = f.inst.Config, string(b)
	}
	if f.running = f.badExe == "" || exe != f.badExe; !f.running || f.noData {
		return nil
	}
	if _, err := config.Load(cfgPath); err != nil {
		f.t.Fatal(err)
	}
	// What the Collector notes, on this test's clock.
	path := delivery.Path(filepath.Join(filepath.Dir(cfgPath), "state"))
	_ = os.MkdirAll(filepath.Dir(path), 0o750)
	return control.WriteAtomic(path, []byte(`{"started":"2026-12-25T09:00:01Z","ok":"2026-12-25T09:00:02Z"}`), 0o600)
}
func (f *fake) Swap(src, exe string) (func() error, func(), error) {
	f.log = append(f.log, "swap")
	old, err := os.ReadFile(exe)
	if err != nil {
		return nil, nil, err
	}
	b, err := os.ReadFile(src)
	if err != nil {
		return nil, nil, err
	}
	return func() error { f.log = append(f.log, "swap back"); return os.WriteFile(exe, old, 0o600) }, func() {}, os.WriteFile(exe, b, 0o600)
}

type world struct {
	*fake
	o         Options
	out       strings.Builder
	collector error
	coremetry error
}

func write(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func newWorld(t *testing.T) *world {
	root := t.TempDir()
	w := &world{fake: &fake{t: t}}
	pkg, data := filepath.Join(root, "pkg"), filepath.Join(root, "data")
	b, err := os.ReadFile("testdata/" + PackageFile)
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(pkg, PackageFile), string(b))
	write(t, filepath.Join(pkg, TokenFile), token)
	write(t, filepath.Join(pkg, CAFile), "PEM")
	write(t, filepath.Join(pkg, "new.exe"), "new")
	w.o = Options{Dir: pkg, Exe: filepath.Join(pkg, "new.exe"), Version: "0.10.2708", DataDir: data, Host: w.fake, Out: &w.out,
		Now: func() time.Time { return day }, Steady: 5 * time.Millisecond, Begin: 50 * time.Millisecond, Deliver: 100 * time.Millisecond, Tick: time.Millisecond,
		Probe: Probes{
			Collector: func(context.Context, *config.Config) error { return w.collector },
			Coremetry: func(_ context.Context, _ *config.OpAMP, tok string) error {
				if tok != token {
					t.Errorf("token %q", tok)
				}
				return w.coremetry
			}}}
	return w
}

// upgradeFrom puts an agent on the server; opamp adds its connection.
func (w *world) upgradeFrom(cfg string) {
	cfg = "state_dir: " + filepath.Join(w.o.DataDir, "state") + "\n" + cfg
	write(w.t, filepath.Join(w.o.DataDir, "agent.yaml"), cfg)
	write(w.t, filepath.Join(w.o.DataDir, "agent.exe"), "old")
	w.inst = &Installed{Exe: filepath.Join(w.o.DataDir, "agent.exe"), Config: filepath.Join(w.o.DataDir, "agent.yaml"), Version: "0.10.2707"}
	w.running = true
}

func (w *world) run(wantErr bool, want ...string) {
	w.t.Helper()
	w.out.Reset()
	if err := Run(context.Background(), w.o); (err != nil) != wantErr {
		w.t.Fatalf("err %v\n%s", err, w.out.String())
	}
	for _, s := range want {
		if !strings.Contains(w.out.String(), s) {
			w.t.Fatalf("no %q in\n%s", s, w.out.String())
		}
	}
	if strings.Contains(w.out.String(), "cma_") {
		w.t.Fatal("the token is on the screen")
	}
}

func (w *world) file(name string) string {
	b, _ := os.ReadFile(filepath.Join(w.o.DataDir, name))
	return string(b)
}

func (w *world) untouched() {
	w.t.Helper()
	if len(w.log) > 0 {
		w.t.Fatalf("changed something: %v", w.log)
	}
	if _, err := os.Stat(w.o.DataDir); w.inst == nil && !os.IsNotExist(err) {
		w.t.Fatal("data dir left behind")
	}
}

func TestInstall(t *testing.T) {
	w := newWorld(t)
	w.noData = true // the default state dir is not the fake's
	w.run(true, "Coremetry ajanı kuruluyor · prep / web", "✓ Collector'a ulaşıldı", "otel-collector.example.internal:4317",
		"✓ Coremetry'ye ulaşıldı", "coremetry-opamp.example.internal:443", "✓ Servis kuruldu", "✗ Veri henüz gitmedi", "Ajan kuruldu ve çalışıyor")
	if got := strings.Join(w.log, " "); got != "protect install start" {
		t.Fatal(got)
	}
	cfg, err := config.Load(filepath.Join(w.o.DataDir, "agent.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Environment != "prep" || cfg.OpAMP.Fleet != "web" || cfg.Gateway.CAFile != filepath.Join(w.o.DataDir, CAFile) ||
		cfg.Gateway.AllowedDomains[0] != "example.internal" || cfg.Gateway.Proxy == "" || cfg.OpAMP.Proxy != "" || !cfg.Collector.Embedded() {
		t.Fatalf("%+v", cfg)
	}
	if strings.TrimSpace(w.file(TokenFile)) != token || w.file(CAFile) != "PEM" {
		t.Fatal("files")
	}
}

func TestInstallRefusals(t *testing.T) {
	for name, c := range map[string]struct {
		set  func(*world)
		want []string
	}{
		"admin":     {func(w *world) { w.notAdmin = true }, []string{"Yönetici hakkı gerekiyor"}},
		"expired":   {func(w *world) { w.o.Now = func() time.Time { return day.AddDate(0, 1, 0) } }, []string{"süresi 1 Ocak 2027 tarihinde doldu", "yeni paket"}},
		"collector": {func(w *world) { w.collector = context.DeadlineExceeded }, []string{"✗ Collector'a ulaşılamadı", "hiçbir şey değişmedi", "güvenlik duvarı", "4317 portuna"}},
		"coremetry": {func(w *world) { w.coremetry = probe.StatusError{Code: 503} }, []string{"✗ Coremetry'ye ulaşılamadı", "çalışmıyor (503)"}},
		"canceled":  {func(w *world) { w.coremetry = probe.StatusError{Code: 403} }, []string{"iptal edilmiş", "yeni paket"}},
		"token":     {func(w *world) { _ = os.Remove(filepath.Join(w.o.Dir, TokenFile)) }, []string{"ZIP'in tamamını"}},
		"format":    {func(w *world) { write(w.t, filepath.Join(w.o.Dir, PackageFile), "format: 2\nnew: 1\n") }, []string{"yeni bir klasöre"}},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			c.set(w)
			w.run(true, append(c.want, "Kurulmadı")...)
			w.untouched()
		})
	}
}

func TestServiceDoesNotStart(t *testing.T) {
	w := newWorld(t)
	w.o.Host = &neverUp{w.fake}
	w.run(true, "Yapılan değişiklikler geri alındı")
	if _, err := os.Stat(w.o.DataDir); !os.IsNotExist(err) || w.log[len(w.log)-1] != "remove" {
		t.Fatal("not taken back", w.log)
	}
}

type neverUp struct{ *fake }

func (n *neverUp) Start() error  { return errors.New("exit 1") }
func (n *neverUp) Running() bool { return false }

const connected = "environment: prep\ngateway:\n  endpoint: old.example.internal:4317\n" +
	"opamp:\n  endpoint: https://c.example.internal\n  token_file: /old-token\n"

func TestUpgrade(t *testing.T) {
	w := newWorld(t)
	w.upgradeFrom(connected)
	before := w.file("agent.yaml")
	w.o.Now = func() time.Time { return day.AddDate(-1, 0, 0) } // begun before the record
	w.run(false, "0.10.2707 → 0.10.2708", "✓ Mevcut ayarlar korunuyor", "✓ Yeni sürüm çalışıyor", "✓ Veri gidiyor", "aynı sunucu olarak kalır")
	if w.file("agent.exe") != "new" || w.file("agent.yaml") != before || w.file(TokenFile) != "" {
		t.Fatal("files")
	}
	w.log = nil
	w.run(false, "zaten kurulu ve güncel")
	w.untouched()
}

// An expired package upgrades: nothing new is registered.
func TestUpgradeWithExpiredPackage(t *testing.T) {
	w := newWorld(t)
	w.upgradeFrom(connected)
	w.noData = true
	w.o.Now = func() time.Time { return day.AddDate(1, 0, 0) }
	w.run(true, "✓ Yeni sürüm çalışıyor")
}

func TestUpgradeJoinsHandWrittenInstall(t *testing.T) {
	w := newWorld(t)
	w.upgradeFrom("environment: prep\ngateway:\n  endpoint: old.example.internal:4317 # mine")
	w.o.Now = func() time.Time { return day.AddDate(-1, 0, 0) }
	w.run(false, "✓ Coremetry bağlantısı eklendi", "Agents'ta görünür")
	cfg, err := config.Load(filepath.Join(w.o.DataDir, "agent.yaml"))
	if err != nil || cfg.Gateway.Endpoint != "old.example.internal:4317" || cfg.OpAMP == nil || cfg.OpAMP.Fleet != "web" ||
		cfg.OpAMP.CAFile != filepath.Join(w.o.DataDir, "opamp-ca.pem") || !strings.Contains(w.file("agent.yaml"), "# mine") {
		t.Fatalf("%v\n%s", err, w.file("agent.yaml"))
	}
	if strings.TrimSpace(w.file(TokenFile)) != token {
		t.Fatal("token")
	}
}

func TestUpgradeGoesBack(t *testing.T) {
	w := newWorld(t)
	w.upgradeFrom("environment: prep\ngateway:\n  endpoint: old.example.internal:4317\n")
	before := w.file("agent.yaml")
	w.badExe = "new"
	w.run(true, "Yükseltilemedi", "Eski sürüm ve ayarları geri kondu")
	if w.file("agent.exe") != "old" || w.file("agent.yaml") != before || !w.running || w.file(TokenFile) != "" {
		t.Fatalf("exe %q running %v log %v", w.file("agent.exe"), w.running, w.log)
	}
}

func TestUpgradeRefusals(t *testing.T) {
	w := newWorld(t)
	w.upgradeFrom(connected)
	w.collector = errors.New("connection refused")
	w.run(true, "✗ Collector'a ulaşılamadı", "hiçbir şey değişmedi")
	w.untouched()

	w = newWorld(t)
	w.upgradeFrom(connected)
	w.inst.Disabled, w.running = true, false
	w.run(false, "kapalı bırakıldı")
	if w.running || w.file("agent.exe") != "new" {
		t.Fatal("started a switched-off agent, or did not upgrade it")
	}
}

// fakePools writes down when it is asked and what the server had by then.
type fakePools struct {
	f            *fake
	plan, choose error
	disabled     bool
	at           [2]string
}

func (p *fakePools) Plan(_ context.Context, cfg *config.Config, disabled bool) error {
	if cfg.Environment != "prep" {
		p.f.t.Errorf("plan with %+v", cfg)
	}
	p.f.log, p.disabled = append(p.f.log, "plan"), disabled
	return p.plan
}

func (p *fakePools) Choose(cfgPath, installDir string) error {
	p.f.log, p.at = append(p.f.log, "choose"), [2]string{cfgPath, installDir}
	if !p.f.running {
		p.f.t.Error("asked before the agent runs")
	}
	return p.choose
}

func (w *world) pools() *fakePools {
	p := &fakePools{f: w.fake}
	w.o.Pools = p
	return p
}

func (w *world) did(want string) {
	w.t.Helper()
	if got := strings.Join(w.log, " "); got != want {
		w.t.Fatalf("did %q, want %q\n%s", got, want, w.out.String())
	}
}

// The pools come last, also when no data has arrived yet.
func TestInstallAsksForPoolsLast(t *testing.T) {
	w := newWorld(t)
	p := w.pools()
	w.noData = true
	w.run(true, "Ajan kuruldu ve çalışıyor ama veri gitmiyor")
	w.did("plan protect install start choose")
	if p.at != [2]string{filepath.Join(w.o.DataDir, "agent.yaml"), `D:\Coremetry\Agent`} {
		t.Errorf("asked with %q", p.at)
	}
}

// What the command line asks for does not fit the server: nothing changes.
// Without a connection nobody even looks at the pools.
func TestPoolsPlanRefuses(t *testing.T) {
	w := newWorld(t)
	w.pools().plan = errors.New("bu sunucuda olmayan havuz")
	w.run(true, "✓ Coremetry'ye ulaşıldı", "Kurulmadı. Sunucuda hiçbir şey değişmedi.\nNeden: bu sunucuda olmayan havuz.")
	w.did("plan")
	if _, err := os.Stat(w.o.DataDir); !os.IsNotExist(err) {
		t.Error("data dir left behind")
	}

	w = newWorld(t)
	w.pools()
	w.collector = context.DeadlineExceeded
	w.run(true, "Kurulmadı")
	w.untouched()

	w = newWorld(t)
	w.upgradeFrom(connected)
	w.pools().plan = errors.New("bu sunucuda olmayan havuz")
	w.run(true, "hiçbir şey değişmedi")
	w.did("plan")
	if w.file("agent.exe") != "old" || !w.running {
		t.Error("the old agent was touched")
	}
}

// A failure with the pools takes nothing back and is said after the good news.
func TestPoolsFailureKeepsTheAgent(t *testing.T) {
	w := newWorld(t)
	w.upgradeFrom(connected + "tracing:\n  iis_pools: [OrdersPool]\n  service_names: {OrdersPool: orders}\n")
	before := w.file("agent.yaml")
	w.o.Now = func() time.Time { return day.AddDate(-1, 0, 0) }
	p := w.pools()
	p.choose = errors.New("boom")
	w.run(true, "Yükseltme tamam", "Ajan kurulu ve çalışıyor, ama IIS havuzları için istenen tamamlanmadı.\nNeden: boom")
	w.did("plan stop swap start choose")
	if !w.running || w.file("agent.exe") != "new" || w.file("agent.yaml") != before {
		t.Errorf("running %v, exe %q\n%s", w.running, w.file("agent.exe"), w.file("agent.yaml"))
	}
	if p.at != [2]string{w.inst.Config, w.o.DataDir} {
		t.Errorf("asked with %q", p.at)
	}

	// The same command again: up to date, and the step is offered once more.
	w.log, p.choose = nil, nil
	w.run(false, "zaten kurulu ve güncel")
	w.did("choose")
}

func TestDisabledAgentIsNotAskedForPools(t *testing.T) {
	w := newWorld(t)
	w.upgradeFrom(connected)
	w.inst.Disabled, w.running = true, false
	p := w.pools()
	w.run(false, "kapalı bırakıldı")
	w.did("plan stop swap")
	w.log = nil
	w.run(false, "zaten kurulu ve güncel")
	w.did("plan")
	if !p.disabled {
		t.Error("the plan does not know that the agent is off")
	}
}

// Ctrl+C while the first delivery is awaited: the agent stays.
func TestInterruptedWait(t *testing.T) {
	w := newWorld(t)
	w.pools()
	w.noData = true
	w.o.Deliver = time.Minute
	ctx, cancel := context.WithCancel(context.Background())
	w.o.Out = writerFunc(func(b []byte) (int, error) {
		if strings.Contains(string(b), "Servis kuruldu") {
			cancel()
		}
		return w.out.Write(b)
	})
	if err := Run(ctx, w.o); !errors.Is(err, ErrReported) {
		t.Fatal(err)
	}
	w.did("plan protect install start")
	if !w.running || !strings.Contains(w.out.String(), "Ajan kurulu ve çalışıyor") || !strings.Contains(w.out.String(), "aynı komutu yeniden") {
		t.Errorf("%s", w.out.String())
	}
}

type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(b []byte) (int, error) { return f(b) }
