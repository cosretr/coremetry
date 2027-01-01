package api

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/cilcenk/coremetry/internal/chstore"
)

func TestDecodeProblemEnginePut(t *testing.T) {
	for _, m := range []string{"off", "shadow", "on"} {
		if c, err := decodeProblemEnginePut([]byte(`{"mode":"` + m + `"}`)); err != nil || c.Mode != m {
			t.Errorf("%s: %+v, %v", m, c, err)
		}
	}
	for _, body := range []string{`{"mode":"live"}`, `{"mode":""}`, `{}`, `[]`} {
		if _, err := decodeProblemEnginePut([]byte(body)); err == nil {
			t.Errorf("%s kabul edildi", body)
		}
	}
	if _, err := decodeProblemEnginePut([]byte(`{"mode":"live"}`)); !errors.Is(err, chstore.ErrProblemEngineMode) {
		t.Errorf("live: %v", err)
	}
}

// Rotalar kayıtlı ve oturumsuz istek içeri giremez; geçersiz gövde depoya varmaz.
func TestProblemEngineRoutes(t *testing.T) {
	s := &Server{}
	mux := http.NewServeMux()
	s.registerProblemEngineRoutes(mux)
	for _, m := range []string{http.MethodGet, http.MethodPut} {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(m, "/api/admin/problem-engine", strings.NewReader(`{"mode":"shadow"}`)))
		if w.Code != http.StatusUnauthorized && w.Code != http.StatusForbidden {
			t.Errorf("%s oturumsuz: %d", m, w.Code)
		}
	}
	for _, body := range []string{`{"mode":"live"}`, `{`, `{"mode":"shadow","detect":"both"}`} {
		w := httptest.NewRecorder()
		s.putProblemEngine(w, httptest.NewRequest(http.MethodPut, "/api/admin/problem-engine", strings.NewReader(body)))
		if w.Code != http.StatusBadRequest {
			t.Errorf("%s: %d", body, w.Code)
		}
	}
}

// Gövdede detect yoksa kayıtlı değer korunur; kayıtlı değer bilinmiyorsa yalnız
// kapatma yazılır.
func TestProblemEnginePutKeepsDetect(t *testing.T) {
	own := chstore.ProblemEngineSetting{Mode: "shadow", Detect: "own"}
	old := chstore.ProblemEngineSetting{Mode: "shadow"}
	gone := errors.New("depo kapalı")
	for _, c := range []struct {
		in      problemEnginePut
		stored  chstore.ProblemEngineSetting
		readErr error
		want    string
		fail    bool
	}{
		{problemEnginePut{Mode: "off"}, own, nil, "own", false},
		{problemEnginePut{Mode: "shadow"}, old, nil, "", false},
		{problemEnginePut{Mode: "shadow", Detect: "legacy"}, own, nil, "legacy", false},
		{problemEnginePut{Mode: "shadow"}, chstore.ProblemEngineSetting{}, gone, "", true},
		{problemEnginePut{Mode: "off"}, chstore.ProblemEngineSetting{}, gone, "", false},
		{problemEnginePut{Mode: "shadow", Detect: "own"}, chstore.ProblemEngineSetting{}, gone, "own", false},
		{problemEnginePut{Mode: "on"}, own, nil, "own", false},
		{problemEnginePut{Mode: "on", Detect: "own"}, chstore.ProblemEngineSetting{}, gone, "", true}, // önceki kip bilinmeden açılmaz
	} {
		got, err := mergeProblemEnginePut(c.in, c.stored, c.readErr)
		if (err != nil) != c.fail || (!c.fail && (got.Detect != c.want || got.Mode != c.in.Mode)) {
			t.Errorf("%+v → %+v, %v", c, got, err)
		}
		if c.fail && !errors.Is(err, gone) {
			t.Errorf("neden kayboldu: %v", err)
		}
	}
	if _, err := decodeProblemEnginePut([]byte(`{"mode":"shadow","detect":"both"}`)); !errors.Is(err, chstore.ErrProblemEngineDetect) {
		t.Errorf("geçersiz detect: %v", err)
	}
	if got := problemEngineAudit(own, old, nil); got != `{"mode":"shadow","previous":"shadow","detect":"own","previousDetect":"own","notify":false,"previousNotify":false}` {
		t.Errorf("audit %s", got)
	}
	if got := problemEngineAudit(own, old, gone); !strings.Contains(got, `"previousDetect":"okunamadı"`) {
		t.Errorf("audit %s", got)
	}
}

func TestProblemEngineBlocked(t *testing.T) {
	for raw, blocked := range map[string]bool{"": false, "null": false, `{"indexDropped":0}`: false, `{"indexDropped":3}`: true} {
		if err := problemEngineBlocked([]byte(raw)); (err != nil) != blocked {
			t.Errorf("%q: %v", raw, err)
		}
	}
}

// Rol: okuma da yazma da yalnız admin; `on` editöre de kapalıdır.
func TestProblemEngineAdminOnly(t *testing.T) {
	src, err := os.ReadFile("problem_engine_setting.go")
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(src), "auth.RequireRole(auth.RoleAdmin, "); n != strings.Count(string(src), "mux.HandleFunc(") || n != 3 {
		t.Errorf("admin kapısı %d rotada", n)
	}
}

// Bildirim anahtarı yalnız açıkça açılır, `on` sürerken korunur, kipten inince kapanır.
func TestProblemEnginePutNotify(t *testing.T) {
	yes, no := true, false
	loud := chstore.ProblemEngineSetting{Mode: "on", Notify: true}
	quiet := chstore.ProblemEngineSetting{Mode: "on"}
	for _, c := range []struct {
		mode   string
		notify *bool
		stored chstore.ProblemEngineSetting
		want   bool
	}{
		{"on", nil, chstore.ProblemEngineSetting{Mode: "shadow"}, false},
		{"on", nil, quiet, false},
		{"on", nil, loud, true},
		{"on", &yes, quiet, true},
		{"on", &no, loud, false},
		{"shadow", nil, loud, false},
		{"shadow", &yes, loud, false},
		{"off", nil, loud, false},
	} {
		got, err := mergeProblemEnginePut(problemEnginePut{Mode: c.mode, Notify: c.notify}, c.stored, nil)
		if err != nil || got.Notify != c.want {
			t.Errorf("%+v → %+v, %v", c, got, err)
		}
	}
	if a := problemEngineAudit(loud, quiet, nil); !strings.Contains(a, `"notify":true,"previousNotify":false`) {
		t.Errorf("audit %s", a)
	}
}
