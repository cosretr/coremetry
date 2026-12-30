package netconn

import (
	"context"
	"errors"
	"maps"
	"net/netip"
	"strings"
	"testing"
	"time"

	"go.opentelemetry.io/collector/component"
	"go.opentelemetry.io/collector/component/componenttest"
	"go.opentelemetry.io/collector/consumer"
	"go.opentelemetry.io/collector/pdata/pmetric"
	"go.opentelemetry.io/collector/receiver"
	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"

	"github.com/cilcenk/coremetry/hostagent/internal/collectorcfg"
	"github.com/cilcenk/coremetry/hostagent/internal/config"
)

type fakeReader struct {
	got    Reading
	err    error
	closed bool
}

func (f *fakeReader) Read() (Reading, error) { return f.got, f.err }
func (f *fakeReader) Close() error           { f.closed = true; return nil }

// points: "metric direction process peer port" → value.
func points(md pmetric.Metrics) map[string]int64 {
	out := map[string]int64{}
	for _, rm := range md.ResourceMetrics().All() {
		for _, sm := range rm.ScopeMetrics().All() {
			for _, m := range sm.Metrics().All() {
				for _, p := range m.Gauge().DataPoints().All() {
					k := m.Name()
					for _, a := range []string{"direction", "process", "peer", "port"} {
						if v, ok := p.Attributes().Get(a); ok {
							k += " " + v.Str()
						}
					}
					out[k] = p.IntValue()
				}
			}
		}
	}
	return out
}

func TestReceiver(t *testing.T) {
	now := t0
	src := &fakeReader{got: Reading{Conns: []Conn{listening("0.0.0.0:80", 4), conn("10.0.0.7:50001", "10.0.0.12:1521", 10)},
		Names: map[uint32]string{4: procSystem, 10: "iis:orders"}}}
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
	core, logs := observer.New(zap.InfoLevel)
	r := &recv{cfg: ReceiverConfig{CollectionInterval: time.Minute}, log: zap.New(core), next: next, now: func() time.Time { return now }, src: src, book: book{}}
	tick := func() map[string]int64 {
		got = nil
		r.tick(context.Background())
		now = now.Add(time.Minute)
		return got
	}
	want := map[string]int64{"host.process.connections out iis:orders 10.0.0.12 1521": 1, "host.process.connections in sys:http.sys  80": 0}
	refuse = true
	tick()
	refuse = false
	if g := tick(); !maps.Equal(g, want) {
		t.Errorf("first: %v", g)
	}
	sentTimes := 0
	for range 20 {
		if len(tick()) == 2 {
			sentTimes++
		}
	}
	if sentTimes != 4 {
		t.Errorf("sent %d times in 20 minutes, want 4", sentTimes)
	}

	// More than fits is told while it is so, and once more when it is over.
	few := src.got.Conns
	for i := range 160 {
		c := conn("10.0.0.7:50001", "10.0.0.12:1", 10)
		c.Remote = netip.AddrPortFrom(c.Remote.Addr(), uint16(i+1))
		src.got.Conns = append(src.got.Conns, c)
	}
	const leftOut = "host.process.connections.left_out out"
	if g := tick(); g[leftOut] != 11 || len(g) != 149+1 {
		t.Errorf("full: %d points, left out %d", len(g), g[leftOut])
	}
	src.got.Conns = few
	refuse = true
	tick()
	refuse = false
	if n, ok := tick()[leftOut]; !ok || n != 0 {
		t.Errorf("room again: %d, sent %v", n, ok)
	}
	if _, ok := tick()[leftOut]; ok {
		t.Error("told twice")
	}

	// A part that is missing is said once; without anything there is no point.
	src.got.Missing = errors.New("the IPv6 table: not supported")
	tick()
	tick()
	if n := logs.FilterMessageSnippet("a part of the connections").Len(); n != 1 {
		t.Errorf("said %d times", n)
	}
	src.err = errors.New("access denied")
	if g := tick(); g != nil {
		t.Errorf("unreadable: %v", g)
	}
	src.err = nil
	for range 60 {
		tick()
	}
	lines := logs.FilterMessage("connections read").All()
	if len(lines) != 2 { // the first reading, and an hour later
		t.Errorf("%d lines in 90 minutes", len(lines))
	}
	for _, l := range lines {
		for _, f := range l.Context {
			if f.String != "" {
				t.Errorf("more than numbers in the log: %+v", l)
			}
		}
	}
	if m := lines[0].ContextMap(); m["rows"] != int64(2) || m["targets"] != int64(2) || m["series"] != int64(2) {
		t.Errorf("first line %v", m)
	}
}

// The hourly line is about the whole hour, not about the reading that writes it.
func TestHourlyLine(t *testing.T) {
	now := t0
	src := &fakeReader{got: Reading{Names: map[uint32]string{10: "proc:a"}}}
	next, _ := consumer.NewMetrics(func(context.Context, pmetric.Metrics) error { return nil })
	core, logs := observer.New(zap.InfoLevel)
	r := &recv{cfg: ReceiverConfig{CollectionInterval: time.Minute}, log: zap.New(core), next: next, now: func() time.Time { return now }, src: src, book: book{}}
	few := []Conn{conn("10.0.0.7:50001", "10.0.0.12:1521", 10)}
	many := few
	for i := range 160 {
		many = append(many, conn("10.0.0.7:50001", netip.AddrPortFrom(netip.MustParseAddr("10.0.0.13"), uint16(i+1)).String(), 10))
	}
	for m := range 181 {
		if src.got.Conns = few; m == 30 {
			src.got.Conns = many
		}
		r.tick(context.Background())
		now = now.Add(time.Minute)
	}
	lines := logs.FilterMessage("connections read").All()
	if len(lines) != 4 {
		t.Fatalf("%d lines in 3 hours", len(lines))
	}
	for i, want := range []map[string]int64{
		{"targets": 1, "new_series": 1, "left_out_out": 0, "left_out_in": 0},
		{"targets": 161, "new_series": 149, "left_out_out": 11, "left_out_in": 0},
		{"targets": 1, "new_series": 0, "left_out_out": 0, "left_out_in": 0},
		{"targets": 1, "new_series": 0, "left_out_out": 0, "left_out_in": 0},
	} {
		m := lines[i].ContextMap()
		for k, v := range want {
			if m[k] != v {
				t.Errorf("line %d: %s = %v, want %d", i, k, m[k], v)
			}
		}
	}
}

func TestReceiverLifecycle(t *testing.T) {
	src := &fakeReader{got: Reading{Conns: []Conn{listening("0.0.0.0:80", 4)}}}
	src.got.Names = map[uint32]string{4: procSystem}
	first := true
	f := newFactory(func() (reader, error) {
		if first {
			first = false
			return nil, errors.New("not there")
		}
		return src, nil
	})
	cfg := f.CreateDefaultConfig().(*ReceiverConfig)
	if err := cfg.Validate(); err != nil {
		t.Error(err)
	}
	if (&ReceiverConfig{CollectionInterval: 10 * time.Second}).Validate() == nil {
		t.Error("more than once a minute passed")
	}
	got := make(chan struct{}, 10)
	next, _ := consumer.NewMetrics(func(context.Context, pmetric.Metrics) error { got <- struct{}{}; return nil })
	set := receiver.Settings{ID: component.NewID(f.Type()), TelemetrySettings: componenttest.NewNopTelemetrySettings()}
	r, err := f.CreateMetrics(context.Background(), set, cfg, next)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Start(context.Background(), componenttest.NewNopHost()); err == nil {
		t.Fatal("start without a table")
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
	c, err := config.Parse([]byte("environment: prep\ngateway:\n  endpoint: gw:4317\nreceivers:\n  connections: on\n"), t.TempDir())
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
