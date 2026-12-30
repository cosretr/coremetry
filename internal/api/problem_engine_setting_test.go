package api

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/cilcenk/coremetry/internal/chstore"
)

func TestDecodeProblemEnginePut(t *testing.T) {
	for _, m := range []string{"off", "shadow"} {
		if c, err := decodeProblemEnginePut([]byte(`{"mode":"` + m + `"}`)); err != nil || c.Mode != m {
			t.Errorf("%s: %+v, %v", m, c, err)
		}
	}
	for _, body := range []string{`{"mode":"on"}`, `{"mode":""}`, `{}`, `[]`} {
		if _, err := decodeProblemEnginePut([]byte(body)); err == nil {
			t.Errorf("%s kabul edildi", body)
		}
	}
	if _, err := decodeProblemEnginePut([]byte(`{"mode":"on"}`)); !errors.Is(err, chstore.ErrProblemEngineMode) {
		t.Errorf("on: %v", err)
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
	for _, body := range []string{`{"mode":"on"}`, `{`, `{"mode":"shadow","detect":"both"}`} {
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
		in, stored chstore.ProblemEngineSetting
		readErr    error
		want       string
		fail       bool
	}{
		{chstore.ProblemEngineSetting{Mode: "off"}, own, nil, "own", false},
		{old, old, nil, "", false},
		{chstore.ProblemEngineSetting{Mode: "shadow", Detect: "legacy"}, own, nil, "legacy", false},
		{old, chstore.ProblemEngineSetting{}, gone, "", true},
		{chstore.ProblemEngineSetting{Mode: "off"}, chstore.ProblemEngineSetting{}, gone, "", false},
		{own, chstore.ProblemEngineSetting{}, gone, "own", false},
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
	if got := problemEngineAudit(own, old, nil); got != `{"mode":"shadow","previous":"shadow","detect":"own","previousDetect":"legacy"}` {
		t.Errorf("audit %s", got)
	}
	if got := problemEngineAudit(own, old, gone); !strings.Contains(got, `"previousDetect":"okunamadı"`) {
		t.Errorf("audit %s", got)
	}
}
