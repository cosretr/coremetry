package main

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/hostagent/internal/config"
	"github.com/cilcenk/coremetry/hostagent/internal/tracing"
)

// theServer is the one of the plan's screen.
func theServer() tracing.Report {
	return tracing.Report{Pools: []tracing.PoolStatus{
		{Name: "OrdersPool", Sites: []string{"Orders", "OrdersApi"}, Service: "orderspool", State: tracing.NotTraced, Workers: 1, Run: tracing.Started},
		{Name: "LegacyPool", Service: "legacypool", State: tracing.Blocked, Reason: tracing.Reason{Code: "başka-profiler", Text: "başka bir izleme aracı var (OneAgent)"}, Workers: 1, Run: tracing.Started},
		{Name: "Payments Api", Sites: []string{"Payments"}, Service: "payments-api", State: tracing.NotTraced, Workers: 2, Run: tracing.Started},
		{Name: "ReportsPool", Sites: []string{"Reports"}, Service: "reportspool", State: tracing.NotTraced, Run: tracing.Stopped},
	}}
}

func with(rep tracing.Report, pool string, f func(*tracing.PoolStatus)) tracing.Report {
	rep.Pools = slices.Clone(rep.Pools)
	for i := range rep.Pools {
		if rep.Pools[i].Name == pool {
			f(&rep.Pools[i])
		}
	}
	return rep
}

func active(p *tracing.PoolStatus) {
	p.Selected, p.Written, p.State = true, true, tracing.Active
}

func newPrompt(typed string) (*prompt, *bytes.Buffer) {
	out := &bytes.Buffer{}
	return &prompt{in: bufio.NewReader(strings.NewReader(typed)), out: out}, out
}

// The screen of docs/agent/iis-tracing-plan.md, letter for letter.
func TestScreen(t *testing.T) {
	c, out := newPrompt("1,2\n\n\n")
	pick, err := c.choose(theServer(), false)
	if err != nil {
		t.Fatal(err)
	}
	want := `Bu sunucudaki IIS havuzları:

  No  Havuz         Durum      Site               Coremetry'deki adı
   1  OrdersPool    çalışıyor  Orders, OrdersApi  orderspool
   2  Payments Api  çalışıyor  Payments           payments-api
   3  ReportsPool   durmuş     Reports            reportspool
   -  LegacyPool    izlenemez: başka bir izleme aracı var (OneAgent)

Hangileri izlensin? (Enter = hepsi; seçmek için: 1,3 ya da 1-3; hiçbiri): 
  OrdersPool    -> orderspool
  Payments Api  -> payments-api
Adlar doğru mu? (Enter = evet, h = değiştir): 
İzleme, havuz yeniden başlayınca devreye girer.
  1) Bekle: havuzun kendi yeniden başlamasında devreye girsin
  2) Şimdi yeniden başlat: OrdersPool, Payments Api
     (ilk istekler yavaşlar, bellekte tutulan oturumlar düşer)
Seçiminiz [1]: `
	if out.String() != want {
		t.Errorf("screen:\n%s\nwant:\n%s", out, want)
	}
	if !reflect.DeepEqual(pick, poolPick{pools: []string{"OrdersPool", "Payments Api"}}) {
		t.Errorf("%+v", pick)
	}
}

func TestChoose(t *testing.T) {
	plain := theServer()
	names := func(n ...string) []string { return n }
	cases := []struct {
		name, typed string
		rep         tracing.Report
		now         bool
		want        poolPick
		says        []string
		silent      []string // must not appear
	}{
		{"nothing", "HİÇBİRİ\n", plain, false, poolPick{}, nil, []string{"Adlar", "Seçiminiz"}},
		{"Enter is all, and restarts nothing", "\n\n\n", plain, false, poolPick{all: true, pools: names("OrdersPool", "Payments Api", "ReportsPool")},
			[]string{"(Enter = hepsi; ", "Bundan sonra açılan havuzlar da izlenir."}, nil},
		{"now", "1-2\n\n2\n", plain, false, poolPick{pools: names("OrdersPool", "Payments Api"), restart: names("OrdersPool", "Payments Api")}, nil, nil},
		{"-recycle-pools answers the last question", "1\n\n", plain, true, poolPick{pools: names("OrdersPool"), restart: names("OrdersPool")}, nil, []string{"Seçiminiz"}},
		{"a stopped pool has nothing to restart", "3\n\n", plain, false, poolPick{pools: names("ReportsPool")}, nil, []string{"Seçiminiz"}},
		{"all", "HEPSİ\n\n1\n", plain, false, poolPick{all: true, pools: names("OrdersPool", "Payments Api", "ReportsPool")},
			[]string{"Bundan sonra açılan havuzlar da izlenir.", "2) Şimdi yeniden başlat: OrdersPool, Payments Api\n"}, nil},
		{"wrong numbers first", "x\n4\n3-1\n1,,\n\n\n", plain, false, poolPick{pools: names("OrdersPool")},
			[]string{`"x" anlaşılmadı`, "4 listede yok", "küçük numaradan"}, nil},
		{"wrong letters", "1\nq\nEVET\n3\n1\n", plain, false, poolPick{pools: names("OrdersPool")}, []string{"e ya da h yazın", "1 ya da 2 yazın"}, nil},
		{"other names", "1,2\nh\norders\nöde me\n-x\norders\ne\n\n", plain, false,
			poolPick{pools: names("OrdersPool", "Payments Api"), names: map[string]string{"OrdersPool": "orders", "Payments Api": "orders"}},
			[]string{"OrdersPool için ad [orderspool]: ", "Ad harf ya da rakamla başlar", "Payments Api  -> orders\n", "Uyarı: OrdersPool ve Payments Api Coremetry'de tek servis görünür (orders)."}, nil},
		{"names kept on second thought", "1\nh\n\n\n\n", plain, false, poolPick{pools: names("OrdersPool")}, nil, []string{"Ad harf"}},
		{"last line without Enter", "1\n\n2", plain, false, poolPick{pools: names("OrdersPool"), restart: names("OrdersPool")}, nil, nil},

		{"an active pool is not offered a restart", "1,2\n\n2\n", with(plain, "OrdersPool", active), false,
			poolPick{pools: names("OrdersPool", "Payments Api"), restart: names("Payments Api")},
			[]string{"Şu an seçili: 1.", "başlat: Payments Api\n"}, []string{"başlat: OrdersPool"}},
		{"unless its name changes", "1\nh\norders\n\n2\n", with(plain, "OrdersPool", active), false,
			poolPick{pools: names("OrdersPool"), names: map[string]string{"OrdersPool": "orders"}, restart: names("OrdersPool")}, nil, nil},
		{"taking one out is confirmed", "2\n\n2\ne\n\n\n", with(plain, "OrdersPool", active), false, poolPick{pools: names("Payments Api")},
			[]string{"İzlemeden çıkacak: OrdersPool. Devam edilsin mi?"}, nil},
		{"Enter keeps an earlier choice", "\n\n", with(plain, "OrdersPool", active), false, poolPick{pools: names("OrdersPool")},
			[]string{"(Enter = 1; ", "; hepsi; hiçbiri)"}, []string{"İzlemeden çıkacak", "Seçiminiz"}},
		{"none after an earlier choice is confirmed", "hiçbiri\n\n1\n\n", with(plain, "OrdersPool", active), false, poolPick{pools: names("OrdersPool")},
			[]string{"İzlemeden çıkacak: OrdersPool."}, []string{"Seçiminiz"}},
		{"after crashes", "hiçbiri\nh\n1\n\n\n", with(plain, "OrdersPool", func(p *tracing.PoolStatus) {
			p.Selected, p.State, p.Reason = true, tracing.TakenBack, tracing.Reason{Code: "çöktü", Text: "havuz 3 kez çöktü"}
		}), false, poolPick{pools: names("OrdersPool")}, []string{"OrdersPool: havuz 3 kez çöktü. Seçerseniz izleme yeniden denenir."}, nil},
		{"chosen earlier, blocked now", "4\n\n", with(with(plain, "LegacyPool", func(p *tracing.PoolStatus) { p.Selected = true }), "x", nil), false,
			poolPick{pools: names("LegacyPool")}, []string{"   4  LegacyPool    izlenemez: başka", "legacypool (şu an izlenemez)"}, []string{"Seçiminiz"}},
		{"switched off from Coremetry", "1\n\n", with(plain, "OrdersPool", func(p *tracing.PoolStatus) {
			p.Reason = tracing.Reason{Code: tracing.CodeRemoteOff, Text: "izleme Coremetry'den kapatıldı"}
		}), false, poolPick{pools: names("OrdersPool")}, []string{"Seçseniz de oradan açılana kadar izlenmez"}, []string{"Seçiminiz"}},
	}
	for _, c := range cases {
		p, out := newPrompt(c.typed)
		got, err := p.choose(c.rep, c.now)
		if err != nil {
			t.Errorf("%s: %v\n%s", c.name, err, out)
			continue
		}
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %+v, want %+v\n%s", c.name, got, c.want, out)
		}
		for _, s := range c.says {
			if !strings.Contains(out.String(), s) {
				t.Errorf("%s: does not say %q:\n%s", c.name, s, out)
			}
		}
		for _, s := range c.silent {
			if strings.Contains(out.String(), s) {
				t.Errorf("%s: says %q:\n%s", c.name, s, out)
			}
		}
	}
}

// The input ends in the middle: no choice, whatever was typed before.
func TestChooseNeedsEveryAnswer(t *testing.T) {
	for _, typed := range []string{"", "1\n", "1\nh\n", "1\nh\norders\n", "1\n\n", "1\n\n7\n", "9\n"} {
		p, _ := newPrompt(typed)
		if got, err := p.choose(theServer(), false); !errors.Is(err, errNoAnswer) || !reflect.DeepEqual(got, poolPick{}) {
			t.Errorf("%q: %+v %v", typed, got, err)
		}
	}
}

func TestParseNumbers(t *testing.T) {
	for in, want := range map[string][]int{
		"hiçbiri": nil, " HİÇBİRİ ": nil, "Hicbiri": nil, "2": {2}, "1,3": {1, 3}, "3, 1 ,1": {1, 3}, "1-3": {1, 2, 3}, "1 - 2, 5": {1, 2, 5}, "2 4": {2, 4}, "1;2": {1, 2}, "2–3": {2, 3}, "3-3": {3}, "1-3,2-4": {1, 2, 3, 4},
	} {
		if got, all, err := parseNumbers(in, 5); err != nil || all || !slices.Equal(got, want) {
			t.Errorf("%q: %v %v %v", in, got, all, err)
		}
	}
	for _, in := range []string{"hepsi", " Hepsi ", "HEPSI", "HEPSİ"} {
		if got, all, err := parseNumbers(in, 5); err != nil || !all || got != nil {
			t.Errorf("%q: %v %v %v", in, got, all, err)
		}
	}
	for _, in := range []string{"", "  ", "0", "6", "1-6", "-1", "1-", "3-1", "1-2-3", "a", "1,a", "hepsi,1", ",", "1.5", "99999999999999999999", "OrdersPool"} {
		if got, all, err := parseNumbers(in, 5); err == nil {
			t.Errorf("%q accepted: %v %v", in, got, all)
		}
	}
}

func TestPickFlag(t *testing.T) {
	for spec, want := range map[string]poolPick{
		"all":                       {all: true, pools: []string{"OrdersPool", "LegacyPool", "Payments Api", "ReportsPool"}},
		" None ":                    {},
		"payments api, OrdersPool,": {pools: []string{"Payments Api", "OrdersPool"}},
		"OrdersPool,orderspool":     {pools: []string{"OrdersPool"}},
		"LegacyPool":                {pools: []string{"LegacyPool"}}, // named by the operator; the engine says why it waits
	} {
		if got, err := pickFlag(spec, theServer()); err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("%q: %+v %v", spec, got, err)
		}
	}
	if _, err := pickFlag("OrdersPool,Nope", theServer()); err == nil || !strings.Contains(err.Error(), `"Nope" (sunucudaki havuzlar: OrdersPool, `) {
		t.Errorf("unknown pool: %v", err)
	}
	if _, err := pickFlag("Nope", tracing.Report{Server: tracing.Reason{Code: "x", Text: "paylaşılan ayar"}}); err == nil || !strings.Contains(err.Error(), "paylaşılan ayar") {
		t.Errorf("closed server: %v", err)
	}
	for _, spec := range []string{"", " ", ",", " , "} {
		if _, err := pickFlag(spec, theServer()); err == nil {
			t.Errorf("%q accepted", spec)
		}
	}
}

func TestPickKeepsOtherNames(t *testing.T) {
	old := &config.Tracing{ServiceNames: map[string]string{"orderspool": "a", "Gone": "b"}}
	got := poolPick{pools: []string{"OrdersPool"}, names: map[string]string{"OrdersPool": "c"}}.tracing(old)
	if !reflect.DeepEqual(got.ServiceNames, map[string]string{"OrdersPool": "c", "Gone": "b"}) || len(old.ServiceNames) != 2 || old.ServiceNames["orderspool"] != "a" {
		t.Errorf("%+v, old %+v", got, old)
	}
	if got := (poolPick{all: true, pools: []string{"A"}}).tracing(nil); !got.Pools.All || got.Pools.Names != nil {
		t.Errorf("%+v", got)
	}
}

func TestPlanPools(t *testing.T) {
	flagA, none := poolFlags{given: true, spec: "A"}, poolFlags{}
	for _, c := range []struct {
		block, interactive bool
		f                  poolFlags
		want               poolStep
		bad                bool
	}{
		{true, true, none, stepKeep, false}, // never asked twice
		{true, false, none, stepKeep, false},
		{true, true, flagA, 0, true},
		{true, false, poolFlags{recycle: true}, 0, true},
		{false, true, none, stepAsk, false},
		{false, true, poolFlags{recycle: true}, stepAsk, false},
		{false, true, flagA, stepFlag, false}, // the flag answers everything
		{false, false, flagA, stepFlag, false},
		{false, false, none, stepSilent, false},
		{false, false, poolFlags{recycle: true}, 0, true},
		{false, true, poolFlags{given: true}, 0, true},
	} {
		if got, err := planPools(c.block, c.f, c.interactive); (err != nil) != c.bad || got != c.want {
			t.Errorf("%+v: %v %v", c, got, err)
		}
	}
}

func TestPoolConfig(t *testing.T) {
	a := agentInfo{Exe: `D:\Coremetry\Agent\coremetry-agent.exe`, Config: `C:\data\agent.yaml`}
	off := a
	off.Disabled = true
	for _, c := range []struct {
		name   string
		a      *agentInfo
		flag   string
		given  bool
		self   string
		change bool
		want   string // "" = refused
	}{
		{"service's file", &a, `C:\default\agent.yaml`, false, `C:\tmp\coremetry-agent.exe`, false, a.Config},
		{"same file named", &a, `c:/data/agent.yaml`, true, a.Exe, true, a.Config},
		{"another file named", &a, `C:\other.yaml`, true, a.Exe, false, ""},
		{"change from the installed exe", &a, "", false, `d:\coremetry\agent\COREMETRY-AGENT.EXE`, true, a.Config},
		{"change from a downloaded exe", &a, "", false, `C:\tmp\coremetry-agent.exe`, true, ""},
		{"change while disabled", &off, "", false, a.Exe, true, ""},
		{"list while disabled", &off, "", false, a.Exe, false, a.Config},
		{"list without the agent", nil, `C:\x.yaml`, false, "", false, `C:\x.yaml`},
		{"change without the agent", nil, `C:\x.yaml`, false, "", true, ""},
	} {
		if got, err := poolConfig(c.a, c.flag, c.given, c.self, c.change); got != c.want || (err != nil) != (c.want == "") {
			t.Errorf("%s: %q %v", c.name, got, err)
		}
	}
}

// fakeEngine records what the commands ask for.
type fakeEngine struct {
	look     []tracing.Report // one per call, the last one stays
	lookErr  error
	selected func(cfg *config.Config) (tracing.Report, error)
	file     string
	calls    []string
	recycled []string
	each     map[string]error
	done     []string
	left     []tracing.Left
	backErr  error
	wait     bool // for the guard
}

func (f *fakeEngine) Look(context.Context) (tracing.Report, error) {
	f.calls = append(f.calls, "look")
	if f.lookErr != nil || len(f.look) == 0 {
		return tracing.Report{}, f.lookErr
	}
	r := f.look[0]
	if len(f.look) > 1 {
		f.look = f.look[1:]
	}
	return r, nil
}

func (f *fakeEngine) Selected(_ context.Context, pools []string) (tracing.Report, error) {
	f.calls = append(f.calls, "selected "+strings.Join(pools, ","))
	cfg, err := config.Load(f.file) // the choice must be there by now
	if err != nil {
		return tracing.Report{}, err
	}
	return f.selected(cfg)
}

func (f *fakeEngine) Recycle(_ context.Context, pools []string, each func(tracing.PoolStatus, error)) error {
	f.recycled = append(f.recycled, pools...)
	for _, p := range pools {
		each(tracing.PoolStatus{Name: p, Selected: true, Written: true, State: tracing.Active, Service: "s"}, f.each[p])
	}
	return nil
}

func (f *fakeEngine) TakeBackAll(ctx context.Context, waiting func(time.Time, []string)) ([]string, []tracing.Left, error) {
	if f.wait {
		waiting(time.Now().Add(time.Minute), f.done)
	}
	return f.done, f.left, f.backErr
}

const agentYAML = "gateway:\n  endpoint: gw.example.internal:4317 # ours\nenvironment: prep\n"

func background() (context.Context, func()) { return context.Background(), func() {} }

// poolsAt writes an agent.yaml and an engine that does what it says there.
func poolsAt(t *testing.T, more string) *fakeEngine {
	t.Helper()
	f := &fakeEngine{file: filepath.Join(t.TempDir(), "agent.yaml"), look: []tracing.Report{theServer()}, each: map[string]error{}}
	if err := os.WriteFile(f.file, []byte(agentYAML+more), 0o600); err != nil {
		t.Fatal(err)
	}
	f.selected = func(cfg *config.Config) (tracing.Report, error) {
		rep := theServer()
		for i := range rep.Pools {
			p := &rep.Pools[i]
			if p.Selected = cfg.Tracing.Selects(p.Name); p.Selected && p.State != tracing.Blocked {
				p.Written, p.State, p.Restart = true, tracing.Waiting, p.Workers > 0
				p.Reason = tracing.Reason{Code: "x", Text: "havuz henüz yeniden başlamadı"}
			}
		}
		f.look = []tracing.Report{rep}
		return rep, nil
	}
	return f
}

func (f *fakeEngine) config(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(f.file)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestInstallAsksAndApplies(t *testing.T) {
	f := poolsAt(t, "")
	c, out := newPrompt("1,3\n\n1\n")
	if err := installPools(background, f, f.file, stepAsk, poolFlags{}, c); err != nil {
		t.Fatal(err)
	}
	if got := f.config(t); !strings.HasPrefix(got, agentYAML) || !strings.HasSuffix(got, "tracing:\n  iis_pools:\n    - OrdersPool\n    - ReportsPool\n") {
		t.Errorf("agent.yaml:\n%s", got)
	}
	if strings.Join(f.calls, "|") != "look|selected OrdersPool,ReportsPool" || f.recycled != nil {
		t.Errorf("%q, restarted %q", f.calls, f.recycled)
	}
	for _, s := range []string{"OrdersPool: bekleyen-restart: havuz henüz yeniden başlamadı (orderspool)", "kendi yeniden başlamasıyla devreye girer: OrdersPool\n"} {
		if !strings.Contains(out.String(), s) {
			t.Errorf("does not say %q:\n%s", s, out)
		}
	}
	if strings.Contains(out.String(), "LegacyPool: ") {
		t.Errorf("talks about a pool nobody chose:\n%s", out)
	}

	// Restart now: exactly the chosen ones that run.
	f = poolsAt(t, "")
	c, out = newPrompt("hepsi\n\n2\n")
	if err := installPools(background, f, f.file, stepAsk, poolFlags{}, c); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(f.recycled, []string{"OrdersPool", "Payments Api"}) || !strings.Contains(f.config(t), "iis_pools: all") {
		t.Errorf("restarted %q\n%s\n%s", f.recycled, f.config(t), out)
	}

	// None: written down, so that the next install does not ask again.
	f = poolsAt(t, "")
	c, _ = newPrompt("hiçbiri\n")
	if err := installPools(background, f, f.file, stepAsk, poolFlags{}, c); err != nil || !strings.Contains(f.config(t), "iis_pools: []") {
		t.Errorf("%v\n%s", err, f.config(t))
	}

	// Enter all the way: every pool, also later ones, and nothing restarts.
	f = poolsAt(t, "")
	c, _ = newPrompt("\n\n\n")
	if err := installPools(background, f, f.file, stepAsk, poolFlags{}, c); err != nil || !strings.Contains(f.config(t), "iis_pools: all") || f.recycled != nil {
		t.Errorf("%v %q\n%s", err, f.recycled, f.config(t))
	}
}

// Whatever goes wrong before the answers are complete: the file is untouched
// and the engine was only asked to look.
func TestNothingWrittenWithoutAChoice(t *testing.T) {
	run := func(name string, f *fakeEngine, wantErr bool, says string, do func(c *prompt) error) {
		t.Helper()
		c, out := newPrompt("1\n")
		err := do(c)
		if (err != nil) != wantErr {
			t.Errorf("%s: err %v", name, err)
		}
		if err != nil {
			out.WriteString(err.Error())
		}
		if f.config(t) != agentYAML || f.recycled != nil || slices.ContainsFunc(f.calls, func(s string) bool { return s != "look" }) {
			t.Errorf("%s: something happened: %q\n%s", name, f.calls, f.config(t))
		}
		if !strings.Contains(out.String(), says) {
			t.Errorf("%s: does not say %q:\n%s", name, says, out)
		}
	}
	install := func(f *fakeEngine, step poolStep, pf poolFlags) func(*prompt) error {
		return func(c *prompt) error { return installPools(background, f, f.file, step, pf, c) }
	}
	f := poolsAt(t, "")
	run("input ends", f, true, "soruya cevap gelmedi", install(f, stepAsk, poolFlags{}))
	f = poolsAt(t, "")
	run("silent", f, false, "hiçbiri seçilmedi", install(f, stepSilent, poolFlags{}))
	f = poolsAt(t, "")
	f.lookErr = tracing.ErrNoIIS
	run("no IIS, silent", f, false, "", install(f, stepSilent, poolFlags{}))
	run("no IIS, console", f, false, "", install(f, stepAsk, poolFlags{}))
	run("no IIS, all", f, false, "IIS yok", install(f, stepFlag, poolFlags{given: true, spec: "all"}))
	run("no IIS, a name", f, true, "IIS yok", install(f, stepFlag, poolFlags{given: true, spec: "A"}))
	f = poolsAt(t, "")
	f.lookErr = errors.New("boom")
	run("not readable, console", f, false, "boom", install(f, stepAsk, poolFlags{}))
	run("not readable, flag", f, true, "boom", install(f, stepFlag, poolFlags{given: true, spec: "all"}))
	f = poolsAt(t, "")
	run("unknown pool", f, true, `"Nope"`, install(f, stepFlag, poolFlags{given: true, spec: "OrdersPool,Nope"}))
	f = poolsAt(t, "")
	f.look = []tracing.Report{{Server: tracing.Reason{Code: "x", Text: "IIS paylaşılan ayar kullanıyor"}}}
	run("closed server", f, false, "paylaşılan ayar", install(f, stepAsk, poolFlags{}))
	f = poolsAt(t, "")
	run("select without a console", f, true, "-iis-pools", func(c *prompt) error {
		return selectPools(background, f, f.file, poolFlags{recycle: true}, false, c)
	})
}

func TestSelectPools(t *testing.T) {
	const block = "tracing: # ours\n  iis_pools: [OrdersPool]\n"
	f := poolsAt(t, block)
	c, out := newPrompt("")
	// The flag asks nothing, also on a console, and restarts nothing by itself.
	if err := selectPools(background, f, f.file, poolFlags{given: true, spec: "Payments Api,LegacyPool"}, true, c); err != nil {
		t.Fatal(err)
	}
	if got := f.config(t); got != agentYAML+"tracing: # ours\n  iis_pools: [Payments Api, LegacyPool]\n" {
		t.Errorf("%s", got)
	}
	if f.recycled != nil || !strings.Contains(out.String(), "LegacyPool: izlenemez: başka bir izleme aracı var (OneAgent)") {
		t.Errorf("%q\n%s", f.recycled, out)
	}
	// With -recycle-pools: only what is chosen, runs and waits for it.
	c, _ = newPrompt("")
	if err := selectPools(background, f, f.file, poolFlags{given: true, spec: "all", recycle: true}, false, c); err != nil || !slices.Equal(f.recycled, []string{"OrdersPool", "Payments Api"}) {
		t.Errorf("%v, restarted %q", err, f.recycled)
	}
	// A pool that was taken out is never restarted.
	f = poolsAt(t, block)
	f.selected = func(*config.Config) (tracing.Report, error) {
		rep := with(theServer(), "OrdersPool", func(p *tracing.PoolStatus) {
			p.State, p.Reason, p.Guarded, p.Restart = tracing.Waiting, tracing.Reason{Code: "geri-alındı", Text: "geri alındı"}, true, true
		})
		f.look = []tracing.Report{rep}
		return rep, nil
	}
	c, out = newPrompt("")
	if err := selectPools(background, f, f.file, poolFlags{given: true, spec: "none", recycle: true}, false, c); err != nil || f.recycled != nil {
		t.Errorf("%v, restarted %q", err, f.recycled)
	}
	if !strings.Contains(out.String(), "OrdersPool: bekleyen-restart: geri alındı; geçici disallowRotationOnConfigChange ayarı duruyor") {
		t.Errorf("%s", out)
	}
	// Failures are errors: the engine, one pool.
	f = poolsAt(t, block)
	f.selected = func(*config.Config) (tracing.Report, error) { return tracing.Report{}, errors.New("boom") }
	c, _ = newPrompt("")
	if err := selectPools(background, f, f.file, poolFlags{given: true, spec: "all", recycle: true}, false, c); err == nil || f.recycled != nil {
		t.Errorf("%v, restarted %q", err, f.recycled)
	}
	f = poolsAt(t, block)
	f.each["OrdersPool"] = errors.New("boom")
	c, out = newPrompt("")
	if err := selectPools(background, f, f.file, poolFlags{given: true, spec: "all", recycle: true}, false, c); err == nil || !strings.Contains(err.Error(), "OrdersPool") || !strings.Contains(out.String(), "Payments Api: aktif (s)") {
		t.Errorf("%v\n%s", err, out)
	}
}

func TestCheckFlagBeforeInstall(t *testing.T) {
	f := poolsAt(t, "")
	for spec, ok := range map[string]bool{"all": true, "none": true, "OrdersPool": true, "Nope": false} {
		if err := checkFlag(context.Background(), f, poolFlags{given: true, spec: spec}); (err == nil) != ok {
			t.Errorf("%s: %v", spec, err)
		}
	}
	f.lookErr = tracing.ErrNoIIS
	for spec, ok := range map[string]bool{"all": true, "none": true, "OrdersPool": false} {
		if err := checkFlag(context.Background(), f, poolFlags{given: true, spec: spec}); (err == nil) != ok {
			t.Errorf("no IIS, %s: %v", spec, err)
		}
	}
}

func TestListAndCheck(t *testing.T) {
	f := poolsAt(t, "")
	rep := with(theServer(), "OrdersPool", active)
	rep.Missing, rep.Unread = []string{"Gone"}, true
	f.look = []tracing.Report{rep}
	var out bytes.Buffer
	if err := listPools(context.Background(), f, &out); err != nil {
		t.Fatal(err)
	}
	want := `  Havuz         Durum       Site               Coremetry'deki adı  İzleme
  OrdersPool    çalışıyor   Orders, OrdersApi  orderspool          aktif (orderspool)
  LegacyPool    çalışıyor   -                  -                   izlenemez: başka bir izleme aracı var (OneAgent)
  Payments Api  çalışıyor   Payments           payments-api        seçilmedi
  ReportsPool   durmuş      Reports            reportspool         seçilmedi
Seçili ama bu sunucuda olmayan havuz: Gone
IIS'in son ayar değişikliğini okuduğu doğrulanamadı; doğrulanana kadar hiçbir havuz yeniden başlatılmaz.
`
	if strings.ReplaceAll(out.String(), " ", "") != strings.ReplaceAll(want, " ", "") {
		t.Errorf("list:\n%s\nwant:\n%s", &out, want)
	}
	// What the look at the applications found, and what an earlier agent left.
	rep = with(theServer(), "Payments Api", func(p *tracing.PoolStatus) { p.Notes = []string{"Payments/ uygulaması X 8 → 11", "ikinci"} })
	rep.Shadowed = []string{"OrdersPool"}
	f.look = []tracing.Report{rep}
	out.Reset()
	if err := listPools(context.Background(), f, &out); err != nil {
		t.Fatal(err)
	}
	if s := out.String(); !strings.Contains(s, "seçilmedi\nÖn kontrolün notları:\n  Payments Api: Payments/ uygulaması X 8 → 11\n  Payments Api: ikinci\nEski ajan sürümünün") || !strings.Contains(s, "OrdersPool bugün onlarla çalışıyor") {
		t.Errorf("notes:\n%s", s)
	}
	f.look = []tracing.Report{with(theServer(), "OrdersPool", active)}
	f.look[0].Missing, f.look[0].Unread = []string{"Gone"}, true
	out.Reset()
	checkPools(context.Background(), f, &config.Tracing{Pools: config.PoolChoice{Names: []string{"OrdersPool", "Gone"}}}, &out)
	if s := out.String(); !strings.HasPrefix(s, "IIS havuzları, seçili: OrdersPool, Gone\n  OrdersPool: aktif") || strings.Contains(s, "Payments") || !strings.Contains(s, "Gone\nIIS'in") {
		t.Errorf("check:\n%s", s)
	}
	f.calls = nil
	out.Reset()
	checkPools(context.Background(), f, &config.Tracing{}, &out)
	if out.String() != "IIS havuzları, seçili: hiçbiri\n" || f.calls != nil {
		t.Errorf("%s %q", &out, f.calls)
	}
	f.lookErr = tracing.ErrNoIIS
	out.Reset()
	if err := listPools(context.Background(), f, &out); err != nil || out.String() != "Bu sunucuda IIS yok.\n" {
		t.Errorf("%v %s", err, &out)
	}
}

func TestTakeBackPools(t *testing.T) {
	guard := tracing.Left{Pool: "OrdersPool", Reason: "koruma duruyor", Restart: true}
	stuck := tracing.Left{Pool: "ReportsPool", Reason: "yazılamadı", Variables: true}
	whose := tracing.Left{Pool: "Calm", Reason: "kimin yazdığı bilinmiyor", Hand: true}
	for _, c := range []struct {
		name  string
		f     fakeEngine
		still []string
		found bool
		bad   bool
		warns bool
		says  []string
	}{
		{"nothing there", fakeEngine{}, nil, false, false, false, nil},
		{"all clean", fakeEngine{done: []string{"OrdersPool"}}, nil, true, false, false, []string{"İzleme geri alındı: OrdersPool\n"}},
		{"guard stays", fakeEngine{done: []string{"OrdersPool", "Calm"}, left: []tracing.Left{guard}}, nil, true, false, true,
			[]string{"İzleme geri alındı: Calm\n", "OrdersPool: koruma duruyor", "yeniden başlatılmadı", "coremetry-agent disable"}},
		{"variables stay", fakeEngine{left: []tracing.Left{stuck}}, []string{"ReportsPool"}, true, false, true, []string{"ReportsPool: yazılamadı"}},
		{"nobody knows whose", fakeEngine{done: []string{"Calm"}, left: []tracing.Left{whose}}, nil, true, false, true, []string{"  Calm: kimin yazdığı bilinmiyor\n"}},
		{"not readable", fakeEngine{backErr: errors.New("boom")}, nil, true, true, false, nil},
		{"Ctrl+C while waiting", fakeEngine{done: []string{"OrdersPool"}, left: []tracing.Left{guard}, wait: true, backErr: context.Canceled}, nil, true, false, true, []string{"Ctrl+C", "koruma duruyor"}},
		{"Ctrl+C before anything", fakeEngine{backErr: context.Canceled}, nil, true, true, false, nil},
	} {
		var out bytes.Buffer
		warned := ""
		still, found, err := takeBackPools(context.Background(), &c.f, "coremetry-agent disable", &out, func(s string) { warned = s })
		if !slices.Equal(still, c.still) || found != c.found || (err != nil) != c.bad || (warned != "") != c.warns {
			t.Errorf("%s: still %q found %v err %v warned %q", c.name, still, found, err, warned)
		}
		for _, s := range c.says {
			if !strings.Contains(out.String(), s) {
				t.Errorf("%s: does not say %q:\n%s", c.name, s, &out)
			}
		}
		if again := slices.Contains(c.f.left, guard); strings.Contains(out.String(), "bir kez daha çalıştırın") != again {
			t.Errorf("%s: run it again = %v\n%s", c.name, !again, &out)
		}
		if !c.found && out.Len() > 0 {
			t.Errorf("%s: says %s", c.name, &out)
		}
	}
}

func TestEncodedKeepsLettersWhole(t *testing.T) {
	var out bytes.Buffer
	var parts []string
	w := &encoded{w: &out, enc: func(s string) ([]byte, error) { parts = append(parts, s); return []byte(strings.ToUpper(s)), nil }}
	for _, b := range []byte("aşı…b") {
		if n, err := w.Write([]byte{b}); n != 1 || err != nil {
			t.Fatal(n, err)
		}
	}
	if out.String() != strings.ToUpper("aşı…b") || strings.Join(parts, "|") != "a|ş|ı|…|b" {
		t.Errorf("%q %q", out.String(), parts)
	}
	if _, err := w.Write([]byte{'x', 0xff, 'y'}); err != nil || !strings.HasSuffix(out.String(), "Y") {
		t.Errorf("%q", out.String())
	}
}

func TestReplaceConfigKeepsMode(t *testing.T) {
	p := filepath.Join(t.TempDir(), "agent.yaml")
	if err := os.WriteFile(p, []byte("a"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := replaceConfig(p, []byte("b")); err != nil {
		t.Fatal(err)
	}
	if st, err := os.Stat(p); err != nil || st.Mode().Perm() != 0o600 && st.Mode().Perm() != 0o666 {
		t.Errorf("%v %v", st, err)
	}
	if err := replaceConfig(filepath.Join(t.TempDir(), "none.yaml"), nil); err == nil {
		t.Error("made a file")
	}
}
