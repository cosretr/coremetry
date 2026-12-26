package opampclient

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/hostagent/internal/config"
)

func TestProfileSender(t *testing.T) {
	const uid = "0190a5c0-0000-7000-8000-000000000001"
	status, answer := 200, `{"profileId":"abc"}`
	var got *http.Request
	var body []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r
		body, _ = io.ReadAll(r.Body)
		if status == 302 {
			w.Header().Set("Location", "/elsewhere")
		}
		w.WriteHeader(status)
		_, _ = io.WriteString(w, answer)
	}))
	defer srv.Close()
	dir := t.TempDir()
	write := func(name, s string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	write(uidFile, uid+"\nhost-1\nWEB01\n")
	cfg := &config.Config{StateDir: dir, OpAMP: &config.OpAMP{Endpoint: srv.URL, Insecure: true, Proxy: config.ProxyNone, TokenFile: write("token", "cma_abc")}}

	s, err := NewProfileSender(cfg, "host-1", "WEB01")
	if err != nil {
		t.Fatal(err)
	}
	m := ProfileMeta{Service: "orders", Pool: "Sipariş Havuzu", Start: time.Unix(5, 7), Duration: 10 * time.Second}
	if err := s.Send(t.Context(), m, []byte("pprof")); err != nil {
		t.Fatal(err)
	}
	for k, v := range map[string]string{"Authorization": "Bearer cma_abc", headerUID: uid, headerProfileService: "orders",
		headerProfilePool: "Sipari%C5%9F+Havuzu", headerProfileStart: "5000000007", headerProfileDuration: "10000000000"} {
		if got.Header.Get(k) != v {
			t.Errorf("%s = %q, want %q", k, got.Header.Get(k), v)
		}
	}
	if got.URL.Path != "/v1/opamp/profiles" || string(body) != "pprof" {
		t.Errorf("%s %q", got.URL.Path, body)
	}
	for _, c := range []struct {
		status       int
		answer, want string
	}{
		{403, `{"error":"agent"}`, "tanımıyor"},
		{404, "404 page not found", "sürümü profil almıyor"},
		{502, "<html>", "502"},
		{200, "<html>a login page</html>", "200"},
		{302, "", "redirect"},
	} {
		status, answer = c.status, c.answer
		if err := s.Send(t.Context(), m, nil); err == nil || !strings.Contains(err.Error(), c.want) || strings.Contains(err.Error(), "cma_") {
			t.Errorf("%d: %v, want %q", c.status, err, c.want)
		}
	}

	if _, err := NewProfileSender(&config.Config{StateDir: dir}, "host-1", "WEB01"); err == nil || !strings.Contains(err.Error(), "bağlı değil") {
		t.Errorf("no connection configured: %v", err)
	}
	if _, err := NewProfileSender(cfg, "host-2", "WEB02"); err == nil {
		t.Error("the uid of another machine was used")
	}
	_ = os.Remove(filepath.Join(dir, uidFile))
	if _, err := NewProfileSender(cfg, "host-1", "WEB01"); err == nil {
		t.Error("no uid: refused, never made up")
	}
}
