package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

// v0.10.2635 — operator-reported: Grafana Tempo datasource sorguları 200 + HTML
// aldı ("invalid character '<'", "wiretype end group for non-group").
// Gerçek spaHandler: HTML istemeyen istek index.html ALMAZ; tarayıcı gezintisi
// ve Accept'siz istek almaya devam eder.
func TestSpaFallbackOnlyForHTMLClients(t *testing.T) {
	h := spaHandler(fstest.MapFS{"index.html": {Data: []byte("<!doctype html><html></html>")}})
	for _, c := range []struct {
		name, path, accept string
		wantHTML           bool
		wantCode           int
	}{
		{"tarayıcı gezintisi", "/services", "text/html,application/xhtml+xml,*/*;q=0.8", true, 200},
		{"Accept yok", "/services", "", true, 200},
		{"*/*", "/traces/abc", "*/*", true, 200},
		{"Grafana arama, önek yanlış harf", "/Tempo/api/search", "application/json", false, 404},
		{"Grafana trace, arayüz yolu", "/traces/api/v2/traces/abc", "application/protobuf", false, 404},
		{"Grafana echo, kök dışı yol", "/coremetry/api/echo", "application/json", false, 404},
		{"/api/ her Accept ile 404", "/api/yok", "text/html", false, 404},
		{"/v1/ her Accept ile 404", "/v1/yok", "*/*", false, 404},
	} {
		req := httptest.NewRequest(http.MethodGet, c.path, nil)
		if c.accept != "" {
			req.Header.Set("Accept", c.accept)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		isHTML := strings.HasPrefix(strings.TrimSpace(rec.Body.String()), "<")
		if rec.Code != c.wantCode || isHTML != c.wantHTML {
			t.Errorf("%s: %d html=%v (beklenen %d html=%v) gövde %.50q", c.name, rec.Code, isHTML, c.wantCode, c.wantHTML, rec.Body.String())
		}
	}
}

func TestSpaAcceptsHTML(t *testing.T) {
	for accept, want := range map[string]bool{
		"": true, "*/*": true, "text/html": true, "TEXT/HTML; q=0.9": true,
		"image/avif,image/webp,*/*;q=0.8": true, "application/xhtml+xml": true,
		"application/json": false, "application/protobuf": false, "application/json, text/plain": false,
	} {
		if got := spaAcceptsHTML(accept); got != want {
			t.Errorf("%q: %v, beklenen %v", accept, got, want)
		}
	}
}
