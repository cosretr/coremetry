package embedcol

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"go.opentelemetry.io/collector/component"
	"go.opentelemetry.io/collector/component/componenttest"
	"go.opentelemetry.io/collector/consumer"
	"go.opentelemetry.io/collector/receiver"
	"go.uber.org/zap"

	"github.com/cilcenk/coremetry/hostagent/internal/collectorcfg"
	"github.com/cilcenk/coremetry/hostagent/internal/delivery"
)

// The gRPC port of the local OTLP receiver belongs to another program: host
// metrics are sent all the same and the reason is noted; once the port is
// free, applications can send too, without a restart.
func TestTakenPortStopsOnlyItsReceiver(t *testing.T) {
	var host, app atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if strings.Contains(string(b), "system.memory.utilization") {
			host.Store(true)
		}
		if strings.Contains(string(b), "app.metric") {
			app.Store(true)
		}
	}))
	defer srv.Close()
	listen := func() (net.Listener, string) {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		_, port, _ := net.SplitHostPort(l.Addr().String())
		return l, port
	}
	other, taken := listen()
	defer other.Close()
	l, free := listen()
	_ = l.Close()
	file := render(t, "  endpoint: "+srv.URL+"\n  protocol: http\n  insecure: true\n  compress: false\n",
		collectorcfg.Input{PerfCountersOff: true, Channels: []string{}}, "otlp: \"on\"\n  otlp_http_port: "+free+"\n  otlp_grpc_port: "+taken)
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	rec := regexp.MustCompile(`file: (\S+delivery\.json)`).FindStringSubmatch(string(b))[1]

	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	log, err := os.Create(filepath.Join(t.TempDir(), "log"))
	if err != nil {
		t.Fatal(err)
	}
	defer log.Close()
	cmd := child(ctx, "--config="+file)
	cmd.Stdout, cmd.Stderr = log, log
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { cancel(); _ = cmd.Wait() }()
	until := func(what string, ok func() bool) {
		t.Helper()
		for !ok() {
			if ctx.Err() != nil {
				b, _ := os.ReadFile(log.Name())
				t.Fatalf("not seen: %s\n%s", what, b)
			}
			time.Sleep(50 * time.Millisecond)
		}
	}
	until("the note about otlp", func() bool { r, _ := delivery.Read(rec); return strings.Contains(r.Receivers["otlp"], taken) })
	until("host metrics", host.Load)

	_ = other.Close()
	until("otlp runs", func() bool { r, ok := delivery.Read(rec); return ok && len(r.Receivers) == 0 })
	resp, err := http.Post("http://127.0.0.1:"+free+"/v1/metrics", "application/json",
		strings.NewReader(`{"resourceMetrics":[{"scopeMetrics":[{"metrics":[{"name":"app.metric","gauge":{"dataPoints":[{"asInt":"1","timeUnixNano":"1"}]}}]}]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	until("the application's metric", app.Load)
}

// Of the event log only the selected events do not end the Collector; a channel
// from Coremetry that cannot be opened must (it is how it is refused).
func TestPatientEvents(t *testing.T) {
	for id, want := range map[string]bool{collectorcfg.EventsReceiver: true, "windowseventlog/system": false,
		"windowseventlog/coremetry_events-2": false} {
		var c component.ID
		if err := c.UnmarshalText([]byte(id)); err != nil {
			t.Fatal(err)
		}
		if isEvents(c) != want {
			t.Errorf("%s: %v", id, !want)
		}
	}
	f := &flaky{failures: 1}
	typ := component.MustNewType("flaky")
	p := patientEvents(receiver.NewFactory(typ, func() component.Config { return &struct{}{} },
		receiver.WithLogs(func(context.Context, receiver.Settings, component.Config, consumer.Logs) (receiver.Logs, error) {
			return flakyPart{f}, nil
		}, component.StabilityLevelStable)))
	set := receiver.Settings{ID: component.NewIDWithName(typ, "system"), TelemetrySettings: componenttest.NewNopTelemetrySettings()}
	r, err := p.CreateLogs(context.Background(), set, p.CreateDefaultConfig(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if r.Start(context.Background(), noteHost{}) == nil {
		t.Error("a channel that cannot be opened was let through")
	}
}

// flaky is a receiver whose first starts fail.
type flaky struct {
	failures int // of the starts to come
	created  int
	started  int
	stopped  int
	noCreate error
}

type flakyPart struct{ *flaky }

func (f flakyPart) Start(context.Context, component.Host) error {
	if f.failures > 0 {
		f.failures--
		return errors.New("port is taken")
	}
	f.started++
	return nil
}
func (f flakyPart) Shutdown(context.Context) error { f.stopped++; return nil }

type notes struct {
	component.Component
	got chan string
}

func (n notes) NoteReceiver(id string, err error) {
	if err != nil {
		id += ": " + err.Error()
	}
	n.got <- id
}

type noteHost struct{ n notes }

func (h noteHost) GetExtensions() map[component.ID]component.Component {
	return map[component.ID]component.Component{component.MustNewID("notes"): h.n}
}

func TestPatientReceiver(t *testing.T) {
	typ := component.MustNewType("flaky")
	build := func(f *flaky, first time.Duration) (parts []component.Component, err error) {
		up := receiver.NewFactory(typ, func() component.Config { return &struct{}{} },
			receiver.WithMetrics(func(context.Context, receiver.Settings, component.Config, consumer.Metrics) (receiver.Metrics, error) {
				f.created++
				return flakyPart{f}, f.noCreate
			}, component.StabilityLevelStable),
			receiver.WithLogs(func(context.Context, receiver.Settings, component.Config, consumer.Logs) (receiver.Logs, error) {
				f.created++
				return flakyPart{f}, f.noCreate
			}, component.StabilityLevelStable))
		p := patientEvery(up, first, func(component.ID) bool { return true })
		cfg := p.CreateDefaultConfig()
		set := receiver.Settings{ID: component.NewID(typ), TelemetrySettings: componenttest.NewNopTelemetrySettings()}
		set.Logger = zap.NewNop()
		m, err := p.CreateMetrics(context.Background(), set, cfg, nil)
		if err != nil {
			return nil, err
		}
		l, err := p.CreateLogs(context.Background(), set, cfg, nil)
		return []component.Component{m, l}, err
	}
	run := func(f *flaky, first time.Duration, meanwhile func(<-chan string)) {
		t.Helper()
		parts, err := build(f, first)
		if err != nil {
			t.Fatal(err)
		}
		h := noteHost{notes{got: make(chan string, 10)}}
		ctx, cancel := context.WithCancel(context.Background())
		for _, p := range parts {
			if err := p.Start(ctx, h); err != nil {
				t.Fatal(err)
			}
		}
		cancel() // the start is over
		meanwhile(h.n.got)
		for _, p := range parts {
			if err := p.Shutdown(context.Background()); err != nil {
				t.Fatal(err)
			}
		}
	}
	next := func(got <-chan string, want string) {
		t.Helper()
		select {
		case s := <-got:
			if s != want {
				t.Fatalf("noted %q, want %q", s, want)
			}
		case <-time.After(20 * time.Second):
			t.Fatalf("not noted: %q", want)
		}
	}

	// Two pipelines, one receiver: one attempt after the other for both.
	f := &flaky{failures: 2}
	run(f, time.Millisecond, func(got <-chan string) {
		next(got, "flaky: port is taken")
		next(got, "flaky: port is taken")
		next(got, "flaky")
	})
	if f.created != 6 || f.started != 2 || f.stopped != 6 {
		t.Errorf("after two failures: %+v", f)
	}
	// Nothing to note.
	f = &flaky{}
	run(f, time.Millisecond, func(got <-chan string) {
		if len(got) > 0 {
			t.Errorf("noted %q", <-got)
		}
	})
	if f.created != 2 || f.started != 2 || f.stopped != 2 {
		t.Errorf("no failure: %+v", f)
	}
	// The Collector stops while it waits for the next attempt.
	f = &flaky{failures: 1}
	run(f, time.Hour, func(got <-chan string) { next(got, "flaky: port is taken") })
	if f.started != 0 {
		t.Errorf("started after the stop: %+v", f)
	}
	// A bad config is not hidden.
	if _, err := build(&flaky{noCreate: errors.New("bad config")}, time.Hour); err == nil {
		t.Error("the error of the config is lost")
	}
}
