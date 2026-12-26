package api

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCheckSplitKeys(t *testing.T) {
	four := []string{"a", "b", "c", "d"}
	if err := checkSplitKeys(four[:3], false); err != nil {
		t.Errorf("3 anahtar reddedildi: %v", err)
	}
	if err := checkSplitKeys(four, false); !errors.Is(err, errBadRequest) {
		t.Errorf("4 anahtar 400 olmalı: %v", err)
	}
	if err := checkSplitKeys(four, true); err != nil {
		t.Errorf("kayıtlı geniş sorgu kırılmamalı: %v", err)
	}
}

func TestSpanMetricRejectsFourSplitKeys(t *testing.T) {
	w := httptest.NewRecorder()
	(&Server{}).spanMetric(w, httptest.NewRequest(http.MethodGet, "/api/spans/metric?agg=count&groupBy=a,b,c,d", nil))
	if w.Code != http.StatusBadRequest {
		t.Errorf("kod = %d, 400 bekleniyordu", w.Code)
	}
}
