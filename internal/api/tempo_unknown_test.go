package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// v0.10.2634 — operator-reported: Grafana Tempo datasource sorgusu "invalid
// character '<' looking for beginning of value" verdi. Kayıtlı olmayan
// /tempo/* yolu SPA'ya düşüp 200 + HTML dönüyordu. Test gerçek
// registerTempoRoutes'u, "/" kalıbında HTML dönen bir SPA taklidinin yanına
// kurar: eşleşmeyen hiçbir /tempo/* isteği o HTML'e ulaşmamalı.
func TestTempoUnknownPathNeverFallsToHTML(t *testing.T) {
	mux := http.NewServeMux()
	(&Server{}).registerTempoRoutes(mux)
	mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte("<!doctype html><html></html>"))
	})

	for _, c := range []struct{ method, path string }{
		{"GET", "/tempo/api/metrics/query_range?q=x"}, // Grafana: TraceQL metrik sorgusu
		{"GET", "/tempo/api/metrics/query?q=x"},
		{"GET", "/tempo/api/status/buildinfo"},
		{"GET", "/tempo/api/api/search?q=%7B%7D"}, // datasource URL'i bir düzey derin yazılmış
		{"GET", "/tempo/search"},
		{"GET", "/tempo/"},
		{"POST", "/tempo/api/search"},
	} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(c.method, c.path, nil))
		body := rec.Body.String()
		if rec.Code != http.StatusNotFound {
			t.Errorf("%s %s: durum %d, 404 bekleniyordu", c.method, c.path, rec.Code)
		}
		if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
			t.Errorf("%s %s: Content-Type %q, JSON bekleniyordu", c.method, c.path, ct)
		}
		if strings.HasPrefix(strings.TrimSpace(body), "<") {
			t.Errorf("%s %s: gövde HTML: %.40q", c.method, c.path, body)
		}
	}

	// Kayıtlı uç etkilenmez.
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/tempo/api/echo", nil))
	if rec.Code != http.StatusOK || rec.Body.String() != "echo" {
		t.Errorf("/tempo/api/echo: %d %q", rec.Code, rec.Body.String())
	}
	// Web arayüzünün kendi sayfaları SPA'da kalır.
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/services", nil))
	if !strings.HasPrefix(rec.Body.String(), "<!doctype") {
		t.Errorf("/services SPA'ya düşmedi: %q", rec.Body.String())
	}
}

func TestTempoUnknownMessage(t *testing.T) {
	for _, c := range []struct{ path, want string }{
		{"/tempo/api/metrics/query_range", "TraceQL metrics queries are not supported"},
		{"/tempo/api/api/search", "datasource URL must end with /tempo"},
	} {
		if got := tempoUnknownMessage("GET", c.path); !strings.Contains(got, c.want) || !strings.Contains(got, c.path) {
			t.Errorf("%s: %q", c.path, got)
		}
	}
}
