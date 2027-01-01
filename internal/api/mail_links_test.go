package api

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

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
	if s.canMailStatusLink() {
		t.Error("genel adres yokken posta kurulabilir sayıldı")
	}
	n.SetPublicURL("https://apm.example.test")
	if !s.canMailStatusLink() {
		t.Error("genel adres varken posta kurulamaz sayıldı")
	}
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

// Ortak pay yalnız geçerli istekten düşer: geçersiz istekler başkasını kilitlemez.
func TestSubscribeInvalidRequestsDoNotSpendSharedLimit(t *testing.T) {
	old := subscribeHostRate
	t.Cleanup(func() { subscribeHostRate = old })
	subscribeHostRate = newIPWindowLimiter(1, time.Hour, nil)
	s := &Server{subRateBy: map[string]int64{}}
	for i := range 5 {
		r := httptest.NewRequest(http.MethodPost, "/api/public-status/subscribe", strings.NewReader(`{"email":"x"}`))
		r.Header.Set("X-Forwarded-For", fmt.Sprintf("10.0.0.%d", i))
		w := httptest.NewRecorder()
		s.publicStatusSubscribe(w, r)
		if w.Code != http.StatusBadRequest {
			t.Fatalf("istek %d = %d", i, w.Code)
		}
	}
	if !subscribeHostRate.allow("192.0.2.1") {
		t.Error("geçersiz istekler ortak payı harcadı")
	}
}
