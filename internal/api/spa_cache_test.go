package api

// v0.10.2633 — operator-reported: after a version change the Trace page
// stayed on "Failed to fetch dynamically imported module" and reloading did
// not help. A missing assets/ file was answered 404 WITH the one-year
// immutable cache header, so the browser kept the 404. Pins: only a file
// that is really served is immutable; a missing asset is never stored.

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func TestSpaCacheControl(t *testing.T) {
	cases := []struct {
		p      string
		isFile bool
		want   string
	}{
		{"assets/Trace-abc123.js", true, spaCacheImmutable},
		{"assets/Trace-abc123.js", false, spaCacheNever},
		{"assets/index-abc123.css", false, spaCacheNever},
		{"index.html", true, spaCacheRevalidate},
		{"favicon.svg", false, spaCacheRevalidate},
		{"services", false, spaCacheRevalidate},
	}
	for _, c := range cases {
		if got := spaCacheControl(c.p, c.isFile); got != c.want {
			t.Errorf("spaCacheControl(%q, %v) = %q, want %q", c.p, c.isFile, got, c.want)
		}
	}
}

func TestSpaHandlerMissingAssetIsNotCached(t *testing.T) {
	root := fstest.MapFS{
		"index.html":             {Data: []byte("<html></html>")},
		"assets/Trace-abc123.js": {Data: []byte("export {}")},
	}
	h := spaHandler(root)
	cases := []struct {
		path      string
		code      int
		cache     string
		immutable bool
	}{
		{"/assets/Trace-abc123.js", http.StatusOK, spaCacheImmutable, true},
		{"/assets/Trace-zzz999.js", http.StatusNotFound, spaCacheNever, false},
		{"/", http.StatusOK, spaCacheRevalidate, false},
		{"/services", http.StatusOK, spaCacheRevalidate, false},
		{"/favicon.png", http.StatusNotFound, spaCacheRevalidate, false},
	}
	for _, c := range cases {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, c.path, nil))
		cc := rec.Header().Get("Cache-Control")
		if rec.Code != c.code || cc != c.cache || strings.Contains(cc, "immutable") != c.immutable {
			t.Errorf("GET %s = %d %q, want %d %q", c.path, rec.Code, cc, c.code, c.cache)
		}
	}
}
