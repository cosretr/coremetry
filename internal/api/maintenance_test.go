package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/cilcenk/coremetry/internal/chstore"
)

type fakeMaintenanceDeleter struct{ err error }

func (f fakeMaintenanceDeleter) DeleteMaintenanceWindow(_ context.Context, id string) (chstore.MaintenanceWindow, error) {
	return chstore.MaintenanceWindow{ID: id, Service: "svc-a", Severity: "*"}, f.err
}

// Bulunamayan pencere 404 olur (eskiden 204 dönüp denetime "silindi"
// yazıyordu); başka bir hata 404'e ÇEVRİLMEZ.
func TestCloseMaintenanceWindowStatus(t *testing.T) {
	for _, c := range []struct {
		name string
		err  error
		code int
	}{
		{"kapandı", nil, 0},
		{"yok", chstore.ErrMaintenanceWindowNotFound, http.StatusNotFound},
		{"okuma hatası", errors.New("i/o timeout"), http.StatusInternalServerError},
	} {
		_, err := closeMaintenanceWindow(context.Background(), fakeMaintenanceDeleter{c.err}, "w1")
		if c.code == 0 {
			if err != nil {
				t.Errorf("%s: %v", c.name, err)
			}
			continue
		}
		rec := httptest.NewRecorder()
		writeErr(rec, err)
		if rec.Code != c.code {
			t.Errorf("%s: %d, want %d", c.name, rec.Code, c.code)
		}
	}
}

// Uçlar defterden çözülür; kimliksiz istek hiçbirine giremez (admin kapısı).
func TestMaintenanceRoutesRegistered(t *testing.T) {
	mux := (&Server{}).buildMux()
	for _, c := range []struct{ method, path, pattern string }{
		{http.MethodGet, "/api/maintenance-windows", "GET /api/maintenance-windows"},
		{http.MethodPost, "/api/maintenance-windows", "POST /api/maintenance-windows"},
		{http.MethodDelete, "/api/maintenance-windows/x", "DELETE /api/maintenance-windows/{id}"},
	} {
		req := httptest.NewRequest(c.method, c.path, strings.NewReader("{}"))
		if _, got := mux.Handler(req); got != c.pattern {
			t.Errorf("%s %s → %q", c.method, c.path, got)
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden && rec.Code != http.StatusUnauthorized {
			t.Errorf("%s %s kimliksiz %d döndü", c.method, c.path, rec.Code)
		}
	}
}
