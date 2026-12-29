package chstore

// Bakım penceresi: IsMaintenanceActive'in tek seferlik pencerelerdeki
// davranışı BURADA sabitlenir (tekrar kuralı gelmeden önce yazıldı; o iş bu
// tablonun tek satırını değiştiremez). İki uç DAHİLDİR: tam başlangıç anı ve
// tam bitiş anı susturur.

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestIsMaintenanceActiveOneShot(t *testing.T) {
	start := time.Date(2027, 1, 4, 23, 0, 0, 0, time.UTC)
	end := start.Add(3 * time.Hour)
	win := func(service, severity string) MaintenanceWindow {
		return MaintenanceWindow{ID: "w", Service: service, Severity: severity,
			StartAt: start.UnixNano(), EndAt: end.UnixNano()}
	}
	closed := win("*", "*")
	closed.Disabled = true
	mid := start.Add(time.Hour)

	for _, c := range []struct {
		name              string
		w                 []MaintenanceWindow
		service, severity string
		at                time.Time
		want              bool
	}{
		{"liste boş", nil, "svc-a", "critical", mid, false},
		{"başlangıçtan 1 ns önce", []MaintenanceWindow{win("*", "*")}, "svc-a", "critical", start.Add(-1), false},
		{"tam başlangıç", []MaintenanceWindow{win("*", "*")}, "svc-a", "critical", start, true},
		{"ortası", []MaintenanceWindow{win("*", "*")}, "svc-a", "critical", mid, true},
		{"tam bitiş", []MaintenanceWindow{win("*", "*")}, "svc-a", "critical", end, true},
		{"bitişten 1 ns sonra", []MaintenanceWindow{win("*", "*")}, "svc-a", "critical", end.Add(1), false},
		{"kapalı satır", []MaintenanceWindow{closed}, "svc-a", "critical", mid, false},
		{"tam ad tutar", []MaintenanceWindow{win("svc-a", "*")}, "svc-a", "info", mid, true},
		{"tam ad tutmaz", []MaintenanceWindow{win("svc-a", "*")}, "svc-ab", "info", mid, false},
		{"tam ad harf duyarsız", []MaintenanceWindow{win("svc-a", "*")}, "SVC-A", "info", mid, true},
		{"önek tutar", []MaintenanceWindow{win("svc*", "*")}, "svc-b", "info", mid, true},
		{"önek tutmaz", []MaintenanceWindow{win("svc*", "*")}, "other-svc", "info", mid, false},
		{"boş servis her şey", []MaintenanceWindow{win("", "*")}, "svc-a", "info", mid, true},
		{"şiddet tutar, harf duyarsız", []MaintenanceWindow{win("*", "warning")}, "svc-a", "WARNING", mid, true},
		{"şiddet tutmaz", []MaintenanceWindow{win("*", "warning")}, "svc-a", "critical", mid, false},
		{"boş şiddet her şey", []MaintenanceWindow{win("*", "")}, "svc-a", "critical", mid, true},
		{"kapalı ilk satır ikincisini örtmez", []MaintenanceWindow{closed, win("svc-a", "*")}, "svc-a", "info", mid, true},
	} {
		if got := IsMaintenanceActive(c.w, c.service, c.severity, c.at); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

// maintenanceStored: SELECT kolon sırasıyla bir satır.
func maintenanceStored(id string, created time.Time) []any {
	return []any{id, "svc-a", "warning", int64(1000), int64(2000), "neden", "admin@example.com", created.UnixNano(), uint8(0)}
}

// 40 gün önce oluşturulmuş pencere gerçekten kapanır: satır kimlikle okunur
// (30 günlük listeden değil) ve bütün alanlar, created_at dahil, taşınır.
func TestDeleteMaintenanceWindowByID(t *testing.T) {
	created := time.Now().Add(-40 * 24 * time.Hour)
	var qs []string
	var app [][]any
	st := &Store{conn: episodeFakeConn{stored: [][]any{maintenanceStored("w-old", created)}, queries: &qs, appended: &app}}
	w, err := st.DeleteMaintenanceWindow(context.Background(), "w-old")
	if err != nil {
		t.Fatal(err)
	}
	if !w.Disabled || w.Service != "svc-a" {
		t.Errorf("dönen satır %+v", w)
	}
	if !strings.Contains(qs[0], "WHERE id = ?") || strings.Contains(qs[0], "INTERVAL") {
		t.Errorf("silme kimlikle okumuyor: %q", qs[0])
	}
	want := []any{"w-old", "svc-a", "warning", time.Unix(0, 1000).UTC(), time.Unix(0, 2000).UTC(),
		"neden", "admin@example.com", time.Unix(0, created.UnixNano()).UTC(), uint8(1)}
	if len(app) != 1 || !reflect.DeepEqual(app[0], want) {
		t.Errorf("yazılan satır\n %v\nwant\n %v", app, want)
	}
}

func TestDeleteMaintenanceWindowNotFound(t *testing.T) {
	var qs []string
	var app [][]any
	st := &Store{conn: episodeFakeConn{queries: &qs, appended: &app}}
	if _, err := st.DeleteMaintenanceWindow(context.Background(), "yok"); !errors.Is(err, ErrMaintenanceWindowNotFound) {
		t.Fatalf("err = %v", err)
	}
	if len(app) != 0 {
		t.Errorf("bulunamayan pencere için satır yazıldı: %v", app)
	}
}
