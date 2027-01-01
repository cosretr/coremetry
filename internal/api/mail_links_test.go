package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/cilcenk/coremetry/internal/notify"
)

func TestStatusConfirmLinkUsesPublicURL(t *testing.T) {
	if got := statusConfirmLink("https://apm.example.test/", "a+b"); got != "https://apm.example.test/api/public-status/confirm?token=a%2Bb" {
		t.Errorf("link = %q", got)
	}
	if got := statusConfirmLink(" ", "t"); got != "" {
		t.Errorf("genel adres yokken link = %q", got)
	}
}

func TestMailLinksIgnoreForwardedHost(t *testing.T) {
	n := &notify.Notifier{}
	s := &Server{notify: n}
	r := httptest.NewRequest(http.MethodPost, "/x", nil)
	r.Header.Set("X-Forwarded-Host", "evil.example.test")
	if err := s.sendStatusConfirmation(r, "a@example.test", "t"); err != errNoPublicURL {
		t.Errorf("genel adres yokken hata = %v, beklenen %v", err, errNoPublicURL)
	}
	n.SetPublicURL("https://apm.example.test")
	if got := s.problemLink(r, "p 1"); got != "https://apm.example.test/problems?problem=p+1" {
		t.Errorf("problemLink = %q", got)
	}
}

func TestPhotoContentType(t *testing.T) {
	for in, want := range map[string]string{
		"\xff\xd8\xff\xe0":                   "image/jpeg",
		"\x89PNG\r\n\x1a\n":                  "image/png",
		"<html><script>1</script></html>":    "",
		"<?xml version=\"1.0\"?><svg></svg>": "",
	} {
		if got := photoContentType([]byte(in)); got != want {
			t.Errorf("%q = %q, want %q", strings.TrimSpace(in), got, want)
		}
	}
}
