package api

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// Dönem yalnız 1/7/14/30; oturumsuz istek giremez; ikinci dışa aktarma beklemez.
func TestProblemEngineExportGuards(t *testing.T) {
	for raw, want := range map[string]int{"": 7, "1": 1, "7": 7, "14": 14, "30": 30, "2": 0, "31": 0, "-1": 0, "x": 0} {
		if got, err := problemEngineExportDays(raw); got != want || (err != nil) != (want == 0) {
			t.Errorf("%q → %d, %v", raw, got, err)
		}
	}
	s := &Server{}
	get := func(h http.Handler, q string) int {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/admin/problem-engine/export"+q, nil))
		return w.Code
	}
	mux := http.NewServeMux()
	extraRouteRegistrars["problem-engine-export"](s, mux)
	if c := get(mux, ""); c != http.StatusUnauthorized && c != http.StatusForbidden {
		t.Errorf("oturumsuz: %d", c)
	}
	if c := get(http.HandlerFunc(s.exportProblemEngine), "?days=3"); c != http.StatusBadRequest {
		t.Errorf("days=3: %d", c)
	}
	problemEngineExporting.Lock()
	defer problemEngineExporting.Unlock()
	if c := get(http.HandlerFunc(s.exportProblemEngine), "?days=1"); c != http.StatusConflict {
		t.Errorf("aynı anda ikinci: %d", c)
	}
}
