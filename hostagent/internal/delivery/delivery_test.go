package delivery

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/cilcenk/coremetry/hostagent/internal/control"
)

func TestRecord(t *testing.T) {
	now := time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)
	path := filepath.Join(t.TempDir(), "delivery.json")
	d := &recorder{path: path, now: func() time.Time { return now }}
	state := func() string { r, _ := Read(path); return r.Component(now).Status }
	if _, ok := Read(path); ok {
		t.Fatal("a record out of nothing")
	}
	if err := d.start(); err != nil || state() != control.DeliveryWaiting {
		t.Fatal(err, state())
	}
	d.note(nil)
	if state() != control.DeliveryOK {
		t.Fatal(state())
	}
	ok := now
	now = now.Add(time.Minute)
	d.note(errors.New("connection refused"))
	if state() != control.DeliveryOK { // a restart over there is not a problem yet
		t.Fatal(state())
	}
	now = now.Add(Patience)
	d.note(errors.New("connection refused"))
	r, _ := Read(path)
	if c := r.Component(now); c.Healthy || c.Status != control.DeliveryFailing || c.LastError != "connection refused" || !r.OK.Equal(ok) {
		t.Fatalf("%+v %+v", c, r)
	}
	d.note(nil)
	if r, _ = Read(path); r.Component(now).Status != control.DeliveryOK || r.Error != "" {
		t.Fatalf("%+v", r)
	}
	_ = d.start() // a new process knows nothing about the old one's success
	if state() != control.DeliveryWaiting {
		t.Fatal(state())
	}
}

func TestHTTPAnswers(t *testing.T) {
	for name, c := range map[string]struct {
		code int
		typ  string
		ok   bool
	}{
		"collector": {200, "application/x-protobuf", true},
		"empty":     {200, "", true},
		"page":      {200, "text/html; charset=utf-8", false},
		"router":    {503, "text/html", false},
		"denied":    {401, "application/json", false},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header()["Content-Type"] = []string{c.typ}
			w.WriteHeader(c.code)
		}))
		e := &ext{rec: recorder{path: filepath.Join(t.TempDir(), "d.json"), now: time.Now}}
		_ = e.Start(context.Background(), nil)
		wrap, _ := e.GetHTTPRoundTripper(context.Background())
		rt, _ := wrap(context.Background(), http.DefaultTransport)
		req, _ := http.NewRequest(http.MethodPost, srv.URL, nil)
		if resp, err := rt.RoundTrip(req); err != nil {
			t.Fatal(name, err)
		} else {
			_ = resp.Body.Close()
		}
		if r, _ := Read(e.rec.path); r.OK.IsZero() == c.ok || r.Since.IsZero() != c.ok {
			t.Errorf("%s: %+v", name, r)
		}
		srv.Close()
	}
}

func TestReceiversDown(t *testing.T) {
	d := &recorder{path: filepath.Join(t.TempDir(), "delivery.json"), now: time.Now}
	down := func() (control.Component, bool) { r, _ := Read(d.path); return r.Down() }
	_ = d.start()
	d.receiver("iis", nil)
	if c, ok := down(); ok {
		t.Fatalf("%+v", c)
	}
	d.receiver("otlp", errors.New("port is taken"))
	d.receiver("iis", errors.New("no such counter"))
	if c, ok := down(); !ok || c.Healthy || c.Status != "not running: iis, otlp" || c.LastError != "iis: no such counter; otlp: port is taken" {
		t.Fatalf("%v %+v", ok, c)
	}
	d.note(nil) // what does run delivers
	if r, _ := Read(d.path); r.Component(time.Now()).Status != control.DeliveryOK || len(r.Receivers) != 2 {
		t.Fatalf("%+v", r)
	}
	d.receiver("iis", nil)
	d.receiver("otlp", nil)
	if c, ok := down(); ok {
		t.Fatalf("%+v", c)
	}
}

// A central Collector without a logs pipeline: the Windows events are noted
// apart, the exporter hears "taken", and the metrics' own note stays as it is.
// With logs somebody asked for, nothing changes.
func TestOptionalLogs(t *testing.T) {
	code := http.StatusNotFound
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/logs" {
			w.WriteHeader(code)
		}
	}))
	defer srv.Close()
	for _, optional := range []bool{true, false} {
		e := &ext{rec: recorder{path: filepath.Join(t.TempDir(), "d.json"), now: time.Now}, logsOptional: optional}
		_ = e.Start(context.Background(), nil)
		wrap, _ := e.GetHTTPRoundTripper(context.Background())
		rt, _ := wrap(context.Background(), http.DefaultTransport)
		post := func(path string) int {
			t.Helper()
			req, _ := http.NewRequest(http.MethodPost, srv.URL+path, nil)
			resp, err := rt.RoundTrip(req)
			if err != nil {
				t.Fatal(err)
			}
			_ = resp.Body.Close()
			return resp.StatusCode
		}
		code = http.StatusNotFound
		post("/v1/metrics")
		got := post("/v1/logs")
		r, _ := Read(e.rec.path)
		c, refused := r.Events()
		if !optional {
			if got != code || refused || r.Error == "" {
				t.Errorf("logs asked for: %d %+v", got, r)
			}
			continue
		}
		if got != http.StatusOK || !refused || !c.Healthy || c.Status != control.EventsRefused+"answered 404 Not Found" ||
			r.OK.IsZero() || !r.Since.IsZero() || r.Error != "" {
			t.Errorf("%d %+v %+v", got, c, r)
		}
		code = http.StatusServiceUnavailable // the exporter tries again
		if got := post("/v1/logs"); got != code {
			t.Errorf("busy: %d", got)
		}
		code = http.StatusOK
		post("/v1/logs")
		if r, _ = Read(e.rec.path); r.NoLogs != "" {
			t.Errorf("taken again: %+v", r)
		}
	}
}

func TestOptionalLogsGRPC(t *testing.T) {
	e := &ext{rec: recorder{path: filepath.Join(t.TempDir(), "d.json"), now: time.Now}, logsOptional: true}
	_ = e.Start(context.Background(), nil)
	for _, c := range []struct {
		code codes.Code
		pass bool // reaches the exporter
		note string
	}{
		{codes.Unimplemented, false, "no"}, {codes.Unavailable, true, "no"}, {codes.OK, false, ""}, {codes.PermissionDenied, false, "no"},
	} {
		if err := e.optionalGRPC(status.Error(c.code, "no")); (err != nil) != c.pass {
			t.Errorf("%s: %v", c.code, err)
		}
		if r, _ := Read(e.rec.path); r.NoLogs != c.note || !r.Since.IsZero() {
			t.Errorf("%s: %+v", c.code, r)
		}
	}
}
