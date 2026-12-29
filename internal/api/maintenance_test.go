package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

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
		{"kural kolonu inmemiş", chstore.ErrMaintenanceRecurrenceUnavailable, http.StatusServiceUnavailable},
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
		writeMaintenanceErr(rec, err)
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
		{http.MethodPost, "/api/maintenance-windows/preview", "POST /api/maintenance-windows/preview"},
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

const maintenanceRule = `{"freq":"weekly","days":[1],"from":"23:00","to":"02:00","tz":"Europe/Istanbul","since":"2027-01-04"}`

func TestMaintenanceFromReq(t *testing.T) {
	now := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	parse := func(body string) (chstore.MaintenanceWindow, error) {
		var req maintenanceCreateReq
		if err := json.Unmarshal([]byte(body), &req); err != nil {
			t.Fatal(err)
		}
		return maintenanceFromReq(req, now)
	}
	for _, body := range []string{
		`{"service":" svc-a ","startAt":10,"endAt":20,"reason":"r"}`,
		`{"service":" svc-a ","startAt":10,"endAt":20,"reason":"r","recurrence":null}`,
	} {
		mw, err := parse(body)
		if err != nil || mw.Service != "svc-a" || mw.Severity != "*" || mw.StartAt != 10 || mw.EndAt != 20 || mw.Reason != "r" || mw.Recurrence != nil {
			t.Errorf("tek seferlik: %+v %v", mw, err)
		}
	}
	mw, err := parse(`{"service":"*","recurrence":` + maintenanceRule + `}`)
	if err != nil {
		t.Fatal(err)
	}
	if mw.Recurrence == nil || time.Unix(0, mw.StartAt).UTC().Format(time.RFC3339) != "2027-01-04T20:00:00Z" ||
		time.Unix(0, mw.EndAt).UTC().Format(time.RFC3339) != "2027-01-04T23:00:00Z" {
		t.Errorf("ilk açılış yazılmadı: %+v", mw)
	}
	if d := maintenanceAuditDetails(mw); d != `{"service":"*","severity":"*","recurrence":`+maintenanceRule+`}` {
		t.Errorf("denetim ayrıntısı %s", d)
	}
	if d := maintenanceAuditDetails(chstore.MaintenanceWindow{Service: "svc-a", Severity: "*"}); d != `{"service":"svc-a","severity":"*"}` {
		t.Errorf("tek seferlik denetim ayrıntısı değişti: %s", d)
	}
	for _, c := range []struct{ body, want string }{
		{`{"service":" ","startAt":1,"endAt":2}`, "service required"},
		{`{"service":"*","startAt":2,"endAt":2}`, "endAt must be after startAt"},
		{`{"service":"*"}`, "endAt must be after startAt"},
		{`{"service":"*","startAt":1,"endAt":2,"recurrence":` + maintenanceRule + `}`, "computed from recurrence"},
		{`{"service":"*","recurrence":{"freq":"hourly"}}`, "freq must be"},
		{`{"service":"*","recurrence":{}}`, "freq must be"},
		{`{"service":"*","recurrence":` + strings.Replace(maintenanceRule, `"2027-01-04"`, `"2020-01-04","until":"2020-02-01"`, 1) + `}`, "no upcoming opening"},
	} {
		if _, err := parse(c.body); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s → %v, want %q", c.body, err, c.want)
		}
	}
}

func TestMaintenanceView(t *testing.T) {
	rule, err := chstore.ParseRecurrence([]byte(maintenanceRule))
	if err != nil {
		t.Fatal(err)
	}
	first := time.Date(2027, 1, 4, 20, 0, 0, 0, time.UTC)
	rec := chstore.MaintenanceWindow{StartAt: first.UnixNano(), EndAt: first.Add(3 * time.Hour).UnixNano(), Recurrence: &rule}
	one := chstore.MaintenanceWindow{StartAt: rec.StartAt, EndAt: rec.EndAt}
	closed, broken := rec, rec
	closed.Disabled = true
	broken.Recurrence, broken.RecurrenceError = nil, "x"
	week := 7 * 24 * time.Hour
	for _, c := range []struct {
		name   string
		w      chstore.MaintenanceWindow
		at     time.Time
		active bool
		next   time.Time // sıfır = açılış yok
	}{
		{"tek, önce", one, first.Add(-time.Hour), false, first},
		{"tek, içinde", one, first.Add(time.Hour), true, first},
		{"tek, geçmiş", one, first.Add(4 * time.Hour), false, time.Time{}},
		{"tekrarlayan, içinde", rec, first.Add(week + time.Hour), true, first.Add(week)},
		{"tekrarlayan, arada", rec, first.Add(4 * time.Hour), false, first.Add(week)},
		{"kapalı", closed, first.Add(time.Hour), false, time.Time{}},
		{"okunamayan", broken, first.Add(time.Hour), false, time.Time{}},
	} {
		v := maintenanceView(c.w, c.at)
		var start, end int64
		if !c.next.IsZero() {
			start, end = c.next.UnixNano(), c.next.Add(3*time.Hour).UnixNano()
		}
		if v.Active != c.active || v.NextStart != start || v.NextEnd != end {
			t.Errorf("%s: %+v", c.name, v)
		}
	}
	b, _ := json.Marshal(maintenanceView(rec, first))
	for _, want := range []string{`"recurrence":` + maintenanceRule, `"active":true`, `"nextStart":`, `"startAt":`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("yanıtta %s yok: %s", want, b)
		}
	}
}

func TestPreviewMaintenanceWindow(t *testing.T) {
	call := func(body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		(&Server{}).previewMaintenanceWindow(rec, httptest.NewRequest(http.MethodPost, "/api/maintenance-windows/preview", strings.NewReader(body)))
		return rec
	}
	var got struct {
		Occurrences []maintenanceOccurrence `json:"occurrences"`
	}
	rec := call(`{"recurrence":` + strings.Replace(maintenanceRule, "2027-01-04", "2100-01-01", 1) + `}`)
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || rec.Code != http.StatusOK || len(got.Occurrences) != 3 {
		t.Fatalf("%d %s %v", rec.Code, rec.Body, err)
	}
	if o := got.Occurrences[0]; o.StartLocal != "2100-01-04T23:00:00+03:00" || o.EndLocal != "2100-01-05T02:00:00+03:00" || o.EndAt-o.StartAt != int64(3*time.Hour) {
		t.Errorf("ilk açılış %+v", o)
	}
	if rec := call(`{"recurrence":{"freq":"daily","from":"01:00","to":"02:00","tz":"UTC","since":"2020-01-01","until":"2020-01-02"}}`); rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != `{"occurrences":[]}` {
		t.Errorf("biten kural: %d %s", rec.Code, rec.Body)
	}
	for _, body := range []string{``, `{}`, `{"recurrence":null}`, `{"recurrence":{"freq":"daily"}}`, `{"recurrence":"x"}`} {
		if rec := call(body); rec.Code != http.StatusBadRequest {
			t.Errorf("%q → %d", body, rec.Code)
		}
	}
}

// Kolondan önce alınmış yedek: eksik kolon boş dolar, pencere tek seferlik kalır.
func TestConfigImportOldMaintenanceBackup(t *testing.T) {
	cols := []configColumn{{"id", "String"}, {"recurrence", "String"}}
	vals, err := importRowValues("maintenance_windows", cols, map[string]any{"id": "w1"}, false, 1)
	if err != nil || vals[0] != "w1" || vals[1] != "" {
		t.Fatalf("%v %v", vals, err)
	}
	if got := chSchemaColumns(t, readStoreDDL(t), "maintenance_windows")["recurrence"]; got != "String" {
		t.Errorf("gidiş dönüş testi recurrence kolonunu görmüyor: %q", got)
	}
}
