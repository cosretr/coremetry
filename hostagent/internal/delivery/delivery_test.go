package delivery

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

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
