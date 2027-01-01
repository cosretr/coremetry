package auth

import (
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRequestIsHTTPS(t *testing.T) {
	for proto, want := range map[string]bool{"": false, "http": false, "https": true, "HTTPS": true, "https, http": true, "http,https": false} {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.Header.Set("X-Forwarded-Proto", proto)
		if got := RequestIsHTTPS(r); got != want {
			t.Errorf("%q = %v, want %v", proto, got, want)
		}
	}
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.TLS = &tls.ConnectionState{}
	if !RequestIsHTTPS(r) {
		t.Error("TLS isteği https sayılmadı")
	}
}

func TestStatusConfirmOpensWithoutSession(t *testing.T) {
	if !SkipPath(http.MethodGet, "/api/public-status/confirm") {
		t.Error("onay bağlantısı oturum istiyor")
	}
}
