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
	for _, body := range []string{`{"mode":"on"}`, `{`} {
		w := httptest.NewRecorder()
		s.putProblemEngine(w, httptest.NewRequest(http.MethodPut, "/api/admin/problem-engine", strings.NewReader(body)))
		if w.Code != http.StatusBadRequest {
			t.Errorf("%s: %d", body, w.Code)
		}
	}
}
