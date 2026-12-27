package winsvc

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"go.opentelemetry.io/collector/component"
	"go.opentelemetry.io/collector/component/componenttest"
	"go.opentelemetry.io/collector/consumer"
	"go.opentelemetry.io/collector/pdata/pmetric"
	"go.opentelemetry.io/collector/receiver"
	"go.uber.org/zap"

	"github.com/cilcenk/coremetry/hostagent/internal/collectorcfg"
	"github.com/cilcenk/coremetry/hostagent/internal/config"
)

func app(name string, state, code uint32) Service {
	return Service{Name: name, Display: name + " display", State: state, ExitCode: code, Config: Config{Start: StartAuto}}
}

func with(s Service, f func(*Config)) Service { f(&s.Config); return s }

func TestWatchedAndFailed(t *testing.T) {
	windows := func(c *Config) { c.Windows = true }
	manual := func(c *Config) { c.Start = StartManual }
	trigger := func(c *Config) { c.Trigger = true }
	disabled := func(c *Config) { c.Start = StartDisabled }
	for name, c := range map[string]struct {
		s               Service
		watched, failed bool
	}{
		"application runs":              {app("a", StateRunning, 0), true, false},
		"crashed":                       {app("a", StateStopped, 1067), true, true},
		"Windows' own crashed":          {with(app("a", StateStopped, 1053), windows), true, true},
		"stopped by hand":               {app("a", StateStopped, 0), true, false},
		"its turn has not come yet":     {app("a", StateStopped, 1077), true, false},
		"starting again":                {app("a", 2, 1067), true, false},
		"manual, crashed":               {with(app("a", StateStopped, 1067), manual), true, false},
		"started by a trigger, crashed": {with(app("a", StateStopped, 1067), trigger), true, false},
		"Windows' own, manual":          {with(with(app("a", StateRunning, 0), manual), windows), false, false},
		"Windows' own, trigger":         {with(with(app("a", StateStopped, 1067), trigger), windows), false, false},
		"disabled":                      {with(app("a", StateStopped, 1067), disabled), false, false},
	} {
		if c.s.watched() != c.watched || c.s.Failed() != c.failed {
			t.Errorf("%s: watched %v, failed %v", name, c.s.watched(), c.s.Failed())
		}
	}
}

func TestWatchedIsBounded(t *testing.T) {
	var all []Service
	for i := range maxServices + 20 {
		all = append(all, app(fmt.Sprintf("s%04d", i), StateRunning, 0))
	}
	all[len(all)-1] = app("zz-crashed", StateStopped, 1067)
	got, cut := Watched(all)
	if len(got) != maxServices || cut != 20 || got[len(got)-1].Name != "zz-crashed" {
		t.Errorf("%d services, %d cut, last %s", len(got), cut, got[len(got)-1].Name)
	}
	if !slices.IsSortedFunc(got, func(a, b Service) int { return strings.Compare(a.Name, b.Name) }) {
		t.Error("not in the order of the names")
	}
}

func TestInWindows(t *testing.T) {
	for path, want := range map[string]bool{
		`C:\Windows\system32\svchost.exe -k netsvcs`:           true,
		`"c:\windows\Microsoft.NET\Framework64\x.exe"`:         true,
		`%SystemRoot%\System32\lsass.exe`:                      true,
		`\SystemRoot\System32\x.exe`:                           true,
		`\??\C:\Windows\x.exe`:                                 true,
		`C:\WindowsApps\Orders\svc.exe`:                        false,
		`"D:\Apps\Orders\svc.exe" --run C:\Windows\system32\x`: false,
		`"C:\Program Files\Microsoft SQL Server\sqlservr.exe"`: false,
		``: false,
	} {
		if got := inWindows(path, `C:\Windows`); got != want {
			t.Errorf("%q: %v", path, got)
		}
	}
}

func TestMemory(t *testing.T) {
	t0 := time.Unix(1_800_000_000, 0)
	at := func(min int) time.Time { return t0.Add(time.Duration(min) * time.Minute) }
	note := func(m Memory, min int, s Service) Down {
		t.Helper()
		down, _ := m.Note([]Service{s}, at(min), time.Time{})
		if len(down) == 0 {
			return Down{For: -1}
		}
		return down[0]
	}

	m := Memory{}
	for i := range 11 {
		note(m, i, app("orders", StateRunning, 0))
	}
	if d := note(m, 11, app("orders", StateStopped, 1067)); d.For != 0 || !d.RanBefore {
		t.Errorf("just crashed: %+v", d)
	}
	if d := note(m, 23, app("orders", StateStopped, 1067)); d.For != 12*time.Minute {
		t.Errorf("12 minutes later: %v", d.For)
	}
	// A restart of the server: the file keeps both facts.
	file := filepath.Join(t.TempDir(), "services.json")
	if err := saveMemory(file, m); err != nil {
		t.Fatal(err)
	}
	if d := note(loadMemory(file), 40, app("orders", StateStopped, 1053)); d.For != 29*time.Minute || !d.RanBefore {
		t.Errorf("after the restart: %+v", d)
	}
	if d := note(m, 41, app("orders", StateRunning, 0)); d.For != -1 {
		t.Errorf("runs again: %+v", d)
	}
	if d := note(m, 42, app("orders", StateStopped, 1067)); d.For != 0 || !d.RanBefore {
		t.Errorf("a second crash counts from the start: %+v", d)
	}

	// An updater that runs for a minute and fails was never up.
	m = Memory{}
	for i := range 60 {
		s := app("updater", StateStopped, 0)
		if i%5 == 0 {
			s = app("updater", StateRunning, 0)
		}
		note(m, i, s)
	}
	if d := note(m, 61, app("updater", StateStopped, 1067)); d.RanBefore {
		t.Error("a service that never stays up counts as one that ran")
	}
	// Broken since before the agent came, and forgotten when it is uninstalled.
	m = Memory{}
	if d := note(m, 0, app("old", StateStopped, 1069)); d.RanBefore {
		t.Error("never seen running")
	}
	if _, changed := m.Note(nil, at(1), time.Time{}); !changed || len(m) != 0 {
		t.Errorf("uninstalled: changed %v, %v", changed, m)
	}
	// Ran, was stopped by hand for longer than a week, then failed to start.
	m = Memory{"x": {Steady: t0.Unix()}}
	if d := note(m, 8*24*60, app("x", StateStopped, 1053)); d.RanBefore {
		t.Error("ran more than a week ago")
	}
}

// Windows keeps no error for a start that timed out or found no program.
func TestMemoryWithoutAnError(t *testing.T) {
	t0 := time.Unix(1_800_000_000, 0)
	at := func(min int) time.Time { return t0.Add(time.Duration(min) * time.Minute) }
	ran := func(name string, windows bool, runs int) (Memory, Service) {
		s := app(name, StateRunning, 0)
		s.Config.Windows = windows
		m := Memory{}
		for i := range runs {
			m.Note([]Service{s}, at(i), t0.Add(-time.Hour))
		}
		s.State = StateStopped
		return m, s
	}

	// Crashed; the attempt to start it again leaves exit code 0.
	m, s := ran("orders", false, 15)
	s.ExitCode = 1067
	m.Note([]Service{s}, at(15), time.Time{})
	for i, state := range []uint32{2, StateStopped} {
		s.State, s.ExitCode = state, 0
		if down, _ := m.Note([]Service{s}, at(20+i), time.Time{}); len(down) != 1 || down[0].ExitCode != 1067 || down[0].For != time.Duration(5+i)*time.Minute {
			t.Errorf("start attempt, state %d: %+v", state, down)
		}
	}
	s.State = StateRunning
	if down, changed := m.Note([]Service{s}, at(30), time.Time{}); len(down) != 0 || !changed || m["orders"].Code != 0 {
		t.Errorf("runs again: %+v, %+v", down, m["orders"])
	}
	// The same service set to manual afterwards is no concern any more.
	m, s = ran("orders", false, 15)
	s.ExitCode = 1067
	m.Note([]Service{s}, at(15), time.Time{})
	s.Config.Start = StartManual
	if down, _ := m.Note([]Service{s}, at(16), time.Time{}); len(down) != 0 {
		t.Errorf("manual now: %+v", down)
	}

	boot := at(100)
	for name, c := range map[string]struct {
		windows bool
		runs    int
		at      int
		code    uint32
		since   bool // seen running after the server started
		want    bool
	}{
		"does not come up after a restart": {runs: 15, at: 111, want: true},
		"Windows did not try yet":          {runs: 15, at: 111, code: exitNeverStarted, want: true},
		"minutes after the restart":        {runs: 15, at: 109},
		"came up, then stopped by hand":    {runs: 15, at: 111, since: true},
		"never runs for long":              {runs: 5, at: 111},
		"Windows' own":                     {windows: true, runs: 15, at: 111},
		"ran more than a week before":      {runs: 15, at: 8 * 24 * 60},
	} {
		m, s := ran("x", c.windows, c.runs)
		if c.since {
			up := s
			up.State = StateRunning
			if _, changed := m.Note([]Service{up}, at(101), boot); !changed {
				t.Errorf("%s: not saved that it came up", name)
			}
		}
		s.ExitCode = c.code
		down, _ := m.Note([]Service{s}, at(c.at), boot)
		if (len(down) == 1) != c.want || c.want && (!down[0].RanBefore || down[0].ExitCode != c.code) {
			t.Errorf("%s: %+v", name, down)
		}
	}
}

type fakeReader struct {
	services []Service
	err      error
	closed   bool
}

func (f *fakeReader) Read() ([]Service, error) { return f.services, f.err }
func (f *fakeReader) Close() error             { f.closed = true; return nil }

// points: "metric name{exit}" → value.
func points(md pmetric.Metrics) map[string]int64 {
	out := map[string]int64{}
	for _, rm := range md.ResourceMetrics().All() {
		for _, sm := range rm.ScopeMetrics().All() {
			for _, m := range sm.Metrics().All() {
				for _, p := range m.Gauge().DataPoints().All() {
					a := p.Attributes().AsRaw()
					k := fmt.Sprintf("%s %s %s", m.Name(), a["name"], a["startup_mode"])
					if m.Name() == metricDown {
						k += fmt.Sprintf(" %s %s", a["exit_code"], a["ran_before"])
					}
					out[k] = p.IntValue()
				}
			}
		}
	}
	return out
}

func TestReceiverSendsChangesAtOnce(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	src := &fakeReader{services: []Service{app("orders", StateRunning, 0), app("pay", StateRunning, 0)}}
	var got map[string]int64
	refuse := false
	next, err := consumer.NewMetrics(func(_ context.Context, md pmetric.Metrics) error {
		if refuse {
			return errors.New("memory limit")
		}
		got = points(md)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	r := &recv{cfg: ReceiverConfig{CollectionInterval: time.Minute, File: filepath.Join(t.TempDir(), "s.json")}, log: zap.NewNop(),
		next: next, now: func() time.Time { return now }, boot: func() time.Time { return time.Time{} }, src: src, mem: Memory{}, sent: map[string]sent{}}
	tick := func() map[string]int64 {
		got = nil
		r.tick(context.Background())
		now = now.Add(time.Minute)
		return got
	}
	if g := tick(); len(g) != 2 || g["windows.service.status orders auto_start"] != 4 {
		t.Errorf("first: %v", g)
	}
	sentTimes := 0
	for range 20 { // unchanged: every fifth minute
		if len(tick()) == 2 {
			sentTimes++
		}
	}
	if sentTimes != 4 {
		t.Errorf("sent %d times in 20 minutes, want 4", sentTimes)
	}
	src.services[0] = app("orders", StateStopped, 1067)
	refuse = true
	tick()
	refuse = false // what was refused comes with the next reading
	g := tick()
	if g["windows.service.status orders auto_start"] != 1 || g["windows.service.down.time orders auto_start 1067 true"] != 60 {
		t.Errorf("crashed: %v", g)
	}
	src.err = errors.New("access denied")
	if g := tick(); g != nil {
		t.Errorf("unreadable: %v", g)
	}
	src.err, src.services[0] = nil, app("orders", StateRunning, 0)
	if g := tick(); g["windows.service.status orders auto_start"] != 4 || len(g) > 2 {
		t.Errorf("runs again: %v", g)
	}
	if m := loadMemory(r.cfg.File); m["orders"] == nil || m["orders"].Failed != 0 || m["orders"].Steady == 0 {
		t.Errorf("file: %+v", m["orders"])
	}
}

func TestReceiverLifecycle(t *testing.T) {
	src := &fakeReader{services: []Service{app("orders", StateRunning, 0)}}
	first := true
	f := newFactory(func() (reader, error) {
		if first {
			first = false
			return nil, errors.New("not reachable")
		}
		return src, nil
	})
	cfg := f.CreateDefaultConfig().(*ReceiverConfig)
	if cfg.Validate() == nil {
		t.Error("a config without a file passed")
	}
	cfg.File = filepath.Join(t.TempDir(), "s.json")
	got := make(chan struct{}, 10)
	next, _ := consumer.NewMetrics(func(context.Context, pmetric.Metrics) error { got <- struct{}{}; return nil })
	set := receiver.Settings{ID: component.NewID(f.Type()), TelemetrySettings: componenttest.NewNopTelemetrySettings()}
	r, err := f.CreateMetrics(context.Background(), set, cfg, next)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Start(context.Background(), componenttest.NewNopHost()); err == nil {
		t.Fatal("start without a service control manager")
	}
	if err := r.Shutdown(context.Background()); err != nil {
		t.Fatal(err)
	}
	r, _ = f.CreateMetrics(context.Background(), set, cfg, next)
	ctx, cancel := context.WithCancel(context.Background())
	if err := r.Start(ctx, componenttest.NewNopHost()); err != nil {
		t.Fatal(err)
	}
	cancel() // the context of the start says nothing about the time after it
	select {
	case <-got:
	case <-time.After(10 * time.Second):
		t.Fatal("nothing sent")
	}
	if err := r.Shutdown(context.Background()); err != nil || !src.closed {
		t.Errorf("shutdown: %v, closed %v", err, src.closed)
	}
}

// What collectorcfg renders is what the receiver takes.
func TestRenderedName(t *testing.T) {
	c, err := config.Parse([]byte("environment: prep\ngateway:\n  endpoint: gw:4317\n"), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	b, _, err := collectorcfg.Render(collectorcfg.Input{Cfg: c})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), NewFactory().Type().String()+":") {
		t.Errorf("the receiver is not in the config:\n%s", b)
	}
}
