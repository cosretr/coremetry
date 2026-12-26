package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/hostagent/internal/collectorcfg"
	"github.com/cilcenk/coremetry/hostagent/internal/config"
	"github.com/cilcenk/coremetry/hostagent/internal/embedcol"
	"github.com/cilcenk/coremetry/hostagent/internal/setup"
	"github.com/cilcenk/coremetry/hostagent/internal/tracing"
)

// packageStep is the step of a package install on the server of f.
func packageStep(f *fakeEngine, pf poolFlags, interactive bool, typed string) (*packagePools, *bytes.Buffer) {
	c, out := newPrompt(typed)
	return &packagePools{flags: pf, interactive: interactive, talk: c, release: func() {},
		look: func(*config.Config) poolEngine { return f }, engine: func(string, string) poolEngine { return f }}, out
}

const chosen = "tracing:\n  iis_pools: [OrdersPool]\n  service_names: { OrdersPool: orders }\n"

func TestPackagePlan(t *testing.T) {
	flag := func(s string) poolFlags { return poolFlags{given: true, spec: s} }
	for _, c := range []struct {
		name, block string
		flags       poolFlags
		console     bool
		disabled    bool
		noIIS       bool
		want        string // "" = goes on
	}{
		{name: "nobody to ask"},
		{name: "console", console: true},
		{name: "named", flags: flag("OrdersPool")},
		{name: "all", flags: flag("all"), noIIS: true},
		{name: "none", flags: flag("none"), noIIS: true},
		{name: "unknown name", flags: flag("Nope"), want: `"Nope"`},
		{name: "name without IIS", flags: flag("OrdersPool"), noIIS: true, want: "IIS yok"},
		{name: "empty flag", flags: flag(""), want: "-iis-pools"},
		{name: "only restart", flags: poolFlags{recycle: true}, want: "-recycle-pools"},
		{name: "chosen before", block: chosen, console: true},
		{name: "chosen before, flag", block: chosen, flags: flag("all")},
		{name: "chosen before, empty flag", block: chosen, flags: flag(" "), want: "-iis-pools"},
		{name: "switched off", disabled: true, console: true},
		{name: "switched off, flag", disabled: true, flags: flag("all"), want: "ajanı açın"},
	} {
		f := poolsAt(t, c.block)
		if c.noIIS {
			f.lookErr = tracing.ErrNoIIS
		}
		cfg, err := config.Load(f.file)
		if err != nil {
			t.Fatal(err)
		}
		p, out := packageStep(f, c.flags, c.console, "")
		if err := p.Plan(context.Background(), cfg, c.disabled); (err == nil) != (c.want == "") || err != nil && !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v", c.name, err)
		}
		if out.Len() > 0 || f.config(t) != agentYAML+c.block || slices.ContainsFunc(f.calls, func(s string) bool { return s != "look" }) {
			t.Errorf("%s: something happened: %q\n%s", c.name, f.calls, out)
		}
	}
}

func TestPackageChoose(t *testing.T) {
	const dir = `D:\Coremetry\Agent`
	const later = `D:\Coremetry\Agent\coremetry-agent.exe pools select`
	for _, c := range []struct {
		name, block string
		flags       poolFlags
		console     bool
		typed       string
		set         func(*fakeEngine)
		file        string // what agent.yaml gets behind agentYAML + block
		restarted   []string
		err         string
		says        []string
	}{
		{name: "asked", console: true, typed: "1,2\n\n\n", file: "iis_pools:\n    - OrdersPool\n    - Payments Api\n",
			says: []string{"Ctrl+C ile bırakırsanız ajan kurulu kalır", "Hangileri izlensin?", "kendi yeniden başlamasıyla devreye girer: OrdersPool, Payments Api"}},
		{name: "asked, another name, now", console: true, typed: "1\nh\norders\n\n2\n", file: "orders\n", restarted: []string{"OrdersPool"}},
		{name: "asked, none", console: true, typed: "hiçbiri\n", file: "iis_pools: []\n"},
		{name: "no answer", console: true, err: "soruya cevap gelmedi", says: []string{"Hangileri izlensin?"}},
		{name: "nobody to ask", says: []string{"hiçbiri izlenmeyecek", later}},
		{name: "flag asks nothing", console: true, flags: poolFlags{given: true, spec: "all"}, file: "iis_pools: all\n"},
		{name: "flag names", flags: poolFlags{given: true, spec: "ReportsPool"}, file: "- ReportsPool\n"},
		{name: "flag none", flags: poolFlags{given: true, spec: "none"}, file: "iis_pools: []\n", says: []string{"Hiçbir havuz izlenmiyor"}},
		{name: "no IIS", console: true, set: func(f *fakeEngine) { f.lookErr = tracing.ErrNoIIS }},
		{name: "not readable", console: true, set: func(f *fakeEngine) { f.lookErr = errors.New("boom") }, says: []string{"boom", later}},
		{name: "engine fails", flags: poolFlags{given: true, spec: "all"}, file: "iis_pools: all\n", err: "boom",
			set: func(f *fakeEngine) {
				f.selected = func(*config.Config) (tracing.Report, error) { return tracing.Report{}, errors.New("boom") }
			}},
		{name: "restart fails", flags: poolFlags{given: true, spec: "OrdersPool", recycle: true}, file: "- OrdersPool\n", restarted: []string{"OrdersPool"},
			err: "OrdersPool", set: func(f *fakeEngine) { f.each["OrdersPool"] = errors.New("boom") }},

		{name: "chosen before", block: chosen, console: true, says: []string{"seçim korunuyor (OrdersPool)", "hiçbir havuz yeniden başlatılmadı"}},
		{name: "chosen before, same flag", block: chosen, flags: poolFlags{given: true, spec: "orderspool"}},
		{name: "chosen before, another flag", block: chosen, flags: poolFlags{given: true, spec: "all"}, err: "seçim korundu (OrdersPool)"},
		{name: "chosen before, only restart", block: chosen, flags: poolFlags{recycle: true}, err: "uygulanmadı"},
	} {
		f := poolsAt(t, c.block)
		if c.set != nil {
			c.set(f)
		}
		p, out := packageStep(f, c.flags, c.console, c.typed)
		err := p.Choose(f.file, dir)
		if (err == nil) != (c.err == "") || err != nil && (!strings.Contains(err.Error(), c.err) || !strings.Contains(err.Error(), later)) {
			t.Errorf("%s: err %v", c.name, err)
		}
		got, ok := strings.CutPrefix(f.config(t), agentYAML+c.block)
		if !ok || (got == "") != (c.file == "") || !strings.HasSuffix(got, c.file) {
			t.Errorf("%s: agent.yaml:\n%s", c.name, f.config(t))
		}
		if !slices.Equal(f.recycled, c.restarted) {
			t.Errorf("%s: restarted %q", c.name, f.recycled)
		}
		if c.block != "" && f.calls != nil {
			t.Errorf("%s: touched IIS: %q", c.name, f.calls)
		}
		for _, s := range c.says {
			if !strings.Contains(out.String(), s) {
				t.Errorf("%s: does not say %q:\n%s", c.name, s, out)
			}
		}
		if !c.console && strings.Contains(out.String(), "?") {
			t.Errorf("%s: asks:\n%s", c.name, out)
		}
	}
}

func TestFillInNamesThePackage(t *testing.T) {
	if s := fillIn(`C:\x\agent.yaml`); !strings.Contains(s, "ZIP'in tamamını") || !strings.Contains(s, `C:\x\agent.yaml`) {
		t.Error(s)
	}
}

func TestPoolsCommand(t *testing.T) {
	for exe, want := range map[string]string{
		`D:\Coremetry\Agent\coremetry-agent.exe`:               `D:\Coremetry\Agent\coremetry-agent.exe pools select`,
		`C:\Program Files\Coremetry\Agent\coremetry-agent.exe`: `& 'C:\Program Files\Coremetry\Agent\coremetry-agent.exe' pools select`,
		`D:\it's\coremetry-agent.exe`:                          `& 'D:\it''s\coremetry-agent.exe' pools select`,
	} {
		if got := poolsCommand(exe); got != want {
			t.Errorf("%s: %s", exe, got)
		}
	}
}

// memHost is a server without Windows: the service is a flag.
type memHost struct{ running bool }

func (h *memHost) Admin() bool                          { return true }
func (h *memHost) Installed() (*setup.Installed, error) { return nil, nil }
func (h *memHost) Name() string                         { return "app-win-01" }
func (h *memHost) InstallDir() (string, error)          { return `D:\Coremetry\Agent`, nil }
func (h *memHost) Protect(string) error                 { return nil }
func (h *memHost) Install(string) (string, error)       { return `D:\Coremetry\Agent`, nil }
func (h *memHost) Remove() error                        { return nil }
func (h *memHost) Start() error                         { h.running = true; return nil }
func (h *memHost) Stop() error                          { h.running = false; return nil }
func (h *memHost) Running() bool                        { return h.running }
func (h *memHost) Swap(string, string) (func() error, func(), error) {
	return nil, nil, errors.ErrUnsupported
}

// The one command as a whole, with the package Coremetry writes: the file it
// leaves behind has the pools, and the built-in Collector takes the settings
// made from it, with logs off (default) and on.
func TestPackageInstallGivesAValidConfig(t *testing.T) {
	root := t.TempDir()
	pkg, data := filepath.Join(root, "pkg"), filepath.Join(root, "data")
	doc, err := os.ReadFile(filepath.Join("..", "..", "internal", "setup", "testdata", setup.PackageFile))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(pkg, 0o750); err != nil {
		t.Fatal(err)
	}
	for name, b := range map[string][]byte{setup.PackageFile: doc, setup.TokenFile: []byte("cma_" + strings.Repeat("0", 62) + "aa"), ExeName: []byte("x")} {
		if err := os.WriteFile(filepath.Join(pkg, name), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	file := filepath.Join(data, "agent.yaml")
	f := poolsAt(t, "")
	f.file = file
	pools, out := packageStep(f, poolFlags{}, true, "1,2\nh\norders\n\n\n\n")
	host := &memHost{}
	pools.release = func() {
		if !host.running {
			t.Error("asked before the agent runs")
		}
	}
	err = setup.Run(context.Background(), setup.Options{Dir: pkg, Exe: filepath.Join(pkg, ExeName), Version: "1", DataDir: data, Host: host, Pools: pools, Out: out,
		Now:    func() time.Time { return time.Date(2026, 12, 25, 9, 0, 0, 0, time.UTC) },
		Steady: time.Millisecond, Begin: time.Second, Deliver: time.Millisecond, Tick: time.Millisecond,
		Probe: setup.Probes{Collector: func(context.Context, *config.Config) error { return nil },
			Coremetry: func(context.Context, *config.OpAMP, string) error { return nil }}})
	if !errors.Is(err, setup.ErrReported) { // nothing collects here, so no data arrives
		t.Fatalf("%v\n%s", err, out)
	}
	last := -1
	for _, s := range []string{"✓ Collector'a ulaşıldı", "✓ Servis kuruldu", "Ajan çalışıyor. Son adım IIS havuzları", "Hangileri izlensin?", "Seçim " + file, "veri gitmiyor"} {
		at := strings.Index(out.String(), s)
		if at <= last {
			t.Fatalf("%q is missing or out of order:\n%s", s, out)
		}
		last = at
	}

	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	for _, logs := range []string{config.LogsOff, config.LogsOn} {
		dir := t.TempDir()
		y := string(withLogDir(b, filepath.Join(dir, "logs"))) + "state_dir: '" + filepath.Join(dir, "state") + "'\nreceivers: {logs: \"" + logs + "\"}\n"
		cfg, err := config.Parse([]byte(y), data)
		if err != nil {
			t.Fatalf("logs %s: %v\n%s", logs, err, y)
		}
		if !cfg.Tracing.Selects("OrdersPool") || !cfg.Tracing.Selects("Payments Api") || cfg.Tracing.ServiceName("OrdersPool") != "orders" || cfg.OpAMP == nil || cfg.Receivers.Logs != logs {
			t.Errorf("logs %s: %+v", logs, cfg)
		}
		if err := os.MkdirAll(cfg.StateDir, 0o750); err != nil {
			t.Fatal(err)
		}
		// Without the Windows receivers, which exist only there; the test on
		// a real Windows covers them.
		c, _, err := collectorcfg.Render(collectorcfg.Input{Cfg: cfg, PerfCountersOff: true, Channels: []string{},
			Host: collectorcfg.Host{Name: "app-win-01", ID: "guid-1", OSType: "windows"}})
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Contains(string(c), "coremetry.agent.kind"); got != (logs == config.LogsOn) {
			t.Errorf("logs %s: log marker = %v\n%s", logs, got, c)
		}
		rendered := filepath.Join(dir, "collector.yaml")
		if err := os.WriteFile(rendered, c, 0o600); err != nil {
			t.Fatal(err)
		}
		if code := embedcol.Main([]string{"validate", "--config=" + rendered}); code != 0 {
			t.Errorf("logs %s: the Collector refuses\n%s", logs, c)
		}
	}
}
