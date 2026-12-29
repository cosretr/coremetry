package chstore

// Bakım penceresi: IsMaintenanceActive'in tek seferlik pencerelerdeki
// davranışı BURADA sabitlenir (tekrar kuralı gelmeden önce yazıldı; o iş bu
// tablonun tek satırını değiştiremez). İki uç DAHİLDİR: tam başlangıç anı ve
// tam bitiş anı susturur.

import (
	"context"
	"errors"
	"os/exec"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2/lib/driver"
	"github.com/ClickHouse/clickhouse-go/v2/lib/proto"

	"github.com/cilcenk/coremetry/internal/config"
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
	cols := uint64(0)
	st := &Store{conn: episodeFakeConn{stored: [][]any{maintenanceStored("w-old", created)}, queries: &qs, appended: &app, colCount: &cols}}
	w, err := st.DeleteMaintenanceWindow(context.Background(), "w-old")
	if err != nil {
		t.Fatal(err)
	}
	if !w.Disabled || w.Service != "svc-a" {
		t.Errorf("dönen satır %+v", w)
	}
	if read := maintenanceQueries(qs)[0]; !strings.Contains(read, "WHERE id = ?") || strings.Contains(read, "INTERVAL") {
		t.Errorf("silme kimlikle okumuyor: %q", read)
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
	cols := uint64(0)
	st := &Store{conn: episodeFakeConn{queries: &qs, appended: &app, colCount: &cols}}
	if _, err := st.DeleteMaintenanceWindow(context.Background(), "yok"); !errors.Is(err, ErrMaintenanceWindowNotFound) {
		t.Fatalf("err = %v", err)
	}
	if len(app) != 0 {
		t.Errorf("bulunamayan pencere için satır yazıldı: %v", app)
	}
}

// maintenanceQueries: tabloya giden sorgular (system.columns probe'u hariç).
func maintenanceQueries(qs []string) []string {
	return slices.DeleteFunc(slices.Clone(qs), func(q string) bool { return strings.Contains(q, "system.columns") })
}

const maintenanceRecurrenceALTER = "ALTER TABLE maintenance_windows ADD COLUMN IF NOT EXISTS recurrence String DEFAULT ''"

func TestMaintenanceRecurrenceColumnMigration(t *testing.T) {
	if !slices.Contains(migrateDDLSlice(t, "alters"), maintenanceRecurrenceALTER) {
		t.Fatalf("alters diliminde yok: %q", maintenanceRecurrenceALTER)
	}
	if strings.Contains(tableDDLByName(canonicalTables(30, 30, 7), "maintenance_windows"), "recurrence") {
		t.Error("CREATE TABLE recurrence anıyor — ALTER ile eklenmeli (kolon sırası)")
	}
	if !strings.Contains(mustReadSource(t, "store.go"), "s.hasMaintenanceRecurrenceCol.Store(mwOK)") {
		t.Error("boot probe'u migrate()'te yok")
	}
	if d := mustReadSource(t, "ddl_defer.go"); !strings.Contains(d, "maintRecurDone := s.reprobeMaintenanceRecurrenceCol(ctx)") || !strings.Contains(d, "&& maintRecurDone") {
		t.Error("reprobePromotedAttrs kolonu yeniden denemiyor")
	}
	for _, c := range []struct {
		name string
		cfg  config.CHConfig
		want string
	}{
		{"tek düğüm", config.CHConfig{}, maintenanceRecurrenceALTER},
		{"küme", config.CHConfig{ClusterName: "c", ReplicaPath: "/p"}, "maintenance_windows ON CLUSTER `c`"},
	} {
		got := (&Store{cfg: c.cfg}).adaptDDL(maintenanceRecurrenceALTER)
		if len(got) != 1 || !strings.Contains(got[0], c.want) || strings.Contains(got[0], "_local") {
			t.Errorf("%s: %v", c.name, got)
		}
	}
}

func recurringWindow(t *testing.T) MaintenanceWindow {
	rule := mustRule(t, `{"freq":"weekly","days":[1],"from":"23:00","to":"02:00","tz":"UTC","since":"2027-01-04"}`)
	return MaintenanceWindow{ID: "r", Service: "svc*", Severity: "warning",
		StartAt: utc("2027-01-04T23:00:00Z").UnixNano(), EndAt: utc("2027-01-05T02:00:00Z").UnixNano(), Recurrence: &rule}
}

// Tekrarlayan pencere açılışlarda susturur, arada susturmaz; servis, şiddet ve
// kapatma aynen geçerli. Kuralı okunamayan pencere İLK açılışında bile susturmaz.
func TestIsMaintenanceActiveRecurring(t *testing.T) {
	w := recurringWindow(t)
	broken := w
	broken.Recurrence, broken.RecurrenceError = nil, "bozuk"
	closed := w
	closed.Disabled = true
	for _, c := range []struct {
		name              string
		w                 MaintenanceWindow
		service, severity string
		at                string
		want              bool
	}{
		{"ilk açılış", w, "svc-a", "warning", "2027-01-05T01:00:00Z", true},
		{"sonraki açılış", w, "svc-a", "warning", "2027-01-12T01:59:00Z", true},
		{"arada", w, "svc-a", "warning", "2027-01-08T12:00:00Z", false},
		{"başka servis", w, "other", "warning", "2027-01-12T01:00:00Z", false},
		{"başka şiddet", w, "svc-a", "critical", "2027-01-12T01:00:00Z", false},
		{"kapalı", closed, "svc-a", "warning", "2027-01-12T01:00:00Z", false},
		{"okunamayan kural", broken, "svc-a", "warning", "2027-01-05T01:00:00Z", false},
	} {
		if got := IsMaintenanceActive([]MaintenanceWindow{c.w}, c.service, c.severity, utc(c.at)); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

// Kolon yokken bütün sorgular eski biçimde, tek seferlik kayıt çalışır,
// tekrarlayan kayıt satır yazmadan reddedilir. Kolon inince (restart olmadan)
// kural yazılır.
func TestMaintenanceRecurrenceColumnMissing(t *testing.T) {
	ctx := context.Background()
	var qs []string
	var app [][]any
	cols := uint64(0)
	st := &Store{conn: episodeFakeConn{stored: [][]any{maintenanceStored("w", time.Now())}, queries: &qs, appended: &app, colCount: &cols}}
	for _, all := range []bool{false, true} {
		if rows, err := st.ListMaintenanceWindows(ctx, all); err != nil || len(rows) != 1 {
			t.Fatalf("all=%v: %v %v", all, rows, err)
		}
	}
	if err := st.UpsertMaintenanceWindow(ctx, MaintenanceWindow{ID: "tek", StartAt: 1, EndAt: 2}); err != nil {
		t.Fatal(err)
	}
	for _, q := range maintenanceQueries(qs) {
		if strings.Contains(q, "recurrence") {
			t.Errorf("kolon yokken sorgu onu anıyor: %q", q)
		}
	}
	if !strings.Contains(maintenanceQueries(qs)[0], "WHERE disabled = 0 AND end_at >= now()\n\t\tORDER BY end_at ASC\n\t\tLIMIT 500") {
		t.Errorf("eski liste sorgusu değişti: %q", maintenanceQueries(qs)[0])
	}
	if err := st.UpsertMaintenanceWindow(ctx, recurringWindow(t)); !errors.Is(err, ErrMaintenanceRecurrenceUnavailable) {
		t.Fatalf("err = %v", err)
	}
	if len(app) != 1 || len(app[0]) != 9 {
		t.Fatalf("yazılan satırlar: %v", app)
	}

	cols = 1
	if err := st.UpsertMaintenanceWindow(ctx, recurringWindow(t)); err != nil {
		t.Fatal(err)
	}
	if got := app[1][9]; got != `{"freq":"weekly","days":[1],"from":"23:00","to":"02:00","tz":"UTC","since":"2027-01-04"}` {
		t.Errorf("yazılan kural %v", got)
	}
	if err := st.UpsertMaintenanceWindow(ctx, MaintenanceWindow{ID: "tek", StartAt: 1, EndAt: 2}); err != nil || app[2][9] != "" {
		t.Errorf("tek seferlik pencerenin kuralı boş değil: %v %v", app[2], err)
	}
}

// Okuma: süren kural ve okunamayan kural listelenir, açılışı kalmamış kural
// yalnız all=1'de; kapatma okunamayan metni olduğu gibi taşır.
func TestMaintenanceRecurrenceRead(t *testing.T) {
	ctx := context.Background()
	row := func(id, rule string) []any { return append(maintenanceStored(id, time.Now()), rule) }
	const broken = `{"freq":"hourly"}`
	stored := [][]any{
		row("bozuk", broken),
		row("biten", `{"freq":"daily","from":"01:00","to":"02:00","tz":"UTC","since":"2020-01-01","until":"2020-01-05"}`),
		row("süren", `{"freq":"daily","from":"01:00","to":"02:00","tz":"UTC","since":"2020-01-01"}`),
		row("tek", ""),
	}
	var qs []string
	var app [][]any
	st := &Store{conn: episodeFakeConn{stored: stored, queries: &qs, appended: &app}}
	st.hasMaintenanceRecurrenceCol.Store(true)
	for _, c := range []struct {
		all  bool
		want string
	}{{false, "bozuk süren tek"}, {true, "bozuk biten süren tek"}} {
		rows, err := st.ListMaintenanceWindows(ctx, c.all)
		if err != nil {
			t.Fatal(err)
		}
		var ids []string
		for _, w := range rows {
			ids = append(ids, w.ID)
			if (w.RecurrenceError != "") != (w.ID == "bozuk") || (w.Recurrence != nil) != (w.ID == "süren" || w.ID == "biten") {
				t.Errorf("%s: kural=%v hata=%q", w.ID, w.Recurrence, w.RecurrenceError)
			}
		}
		if got := strings.Join(ids, " "); got != c.want {
			t.Errorf("all=%v: %q, want %q", c.all, got, c.want)
		}
	}
	if !strings.Contains(qs[0], "disabled = 0 AND (end_at >= now() OR "+maintenanceLiveRule+")") || !strings.Contains(qs[0], "ORDER BY "+maintenanceLiveRule+" DESC, end_at ASC") {
		t.Errorf("liste sorgusu: %q", qs[0])
	}
	if _, err := st.DeleteMaintenanceWindow(ctx, "bozuk"); err != nil {
		t.Fatal(err)
	}
	if app[0][8] != uint8(1) || app[0][9] != broken {
		t.Errorf("kapatma kuralı taşımadı: %v", app[0])
	}
}

// unknownColConn: recurrence anan her tablo sorgusunu CH 47 ile reddeder (ALTER
// bu sunucuya henüz inmemiş).
type unknownColConn struct{ episodeFakeConn }

func (c unknownColConn) Query(ctx context.Context, q string, args ...any) (driver.Rows, error) {
	if strings.Contains(q, "recurrence") {
		return nil, &proto.Exception{Code: 47, Message: "Unknown expression identifier `recurrence`"}
	}
	return c.episodeFakeConn.Query(ctx, q, args...)
}

// INSERT aynı sunucuda 16 ile reddedilir.
func (c unknownColConn) PrepareBatch(ctx context.Context, q string, opts ...driver.PrepareBatchOption) (driver.Batch, error) {
	if strings.Contains(q, "recurrence") {
		return nil, &proto.Exception{Code: 16, Message: "No such column recurrence in table"}
	}
	return c.episodeFakeConn.PrepareBatch(ctx, q, opts...)
}

func TestListMaintenanceWindowsFallsBackWhenColumnUnknown(t *testing.T) {
	var qs []string
	st := &Store{conn: unknownColConn{episodeFakeConn{stored: [][]any{maintenanceStored("w", time.Now())}, queries: &qs}}}
	st.hasMaintenanceRecurrenceCol.Store(true)
	rows, err := st.ListMaintenanceWindows(context.Background(), false)
	if err != nil || len(rows) != 1 {
		t.Fatalf("tek seferlik pencereler kayboldu: %v %v", rows, err)
	}
}

// Aynı ara hâlde yazma: tek seferlik oluşturma ve kapatma çalışır; kural
// sessizce düşürülmez, açık hata döner ve satır yazılmaz.
func TestMaintenanceWritesWhenColumnUnknown(t *testing.T) {
	ctx := context.Background()
	open := maintenanceStored("w", time.Now())
	open[4] = time.Now().Add(time.Hour).UnixNano()
	past := maintenanceStored("w", time.Now()) // bitişi geçmiş açık satır: tekrarlayan olabilir
	del := func(st *Store) error { _, err := st.DeleteMaintenanceWindow(ctx, "w"); return err }
	for _, c := range []struct {
		name   string
		stored []any
		do     func(*Store) error
		want   error
	}{
		{"tek seferlik oluşturma", open, func(st *Store) error {
			return st.UpsertMaintenanceWindow(ctx, MaintenanceWindow{ID: "w", StartAt: 1, EndAt: 2})
		}, nil},
		{"tekrarlayan oluşturma", open, func(st *Store) error {
			return st.UpsertMaintenanceWindow(ctx, recurringWindow(t))
		}, ErrMaintenanceRecurrenceUnavailable},
		{"açık pencereyi kapatma", open, del, nil},
		{"kuralı olabilecek satırı kapatma", past, del, ErrMaintenanceRecurrenceUnavailable},
	} {
		var qs []string
		var app [][]any
		st := &Store{conn: unknownColConn{episodeFakeConn{stored: [][]any{c.stored}, queries: &qs, appended: &app}}}
		st.hasMaintenanceRecurrenceCol.Store(true)
		if err := c.do(st); !errors.Is(err, c.want) {
			t.Errorf("%s: err = %v, want %v", c.name, err, c.want)
		}
		if c.want != nil && len(app) != 0 {
			t.Errorf("%s: satır yazıldı: %v", c.name, app)
		}
		if c.want == nil && (len(app) != 1 || len(app[0]) != 9) {
			t.Errorf("%s: yazılan %v, want 9 değerli tek satır", c.name, app)
		}
	}
}

// Süresi dolmuş 500 kural LIMIT'i doldurup canlı pencereleri düşüremez.
func TestMaintenanceListExpiredRulesDoNotFillLimitLiveEngine(t *testing.T) {
	bin, err := exec.LookPath("clickhouse")
	if err != nil {
		t.Skip("clickhouse ikilisi yok")
	}
	const fixture = `CREATE TABLE maintenance_windows (id String, end_at DateTime64(9), created_at DateTime64(9), disabled UInt8, version UInt64, recurrence String) ENGINE = Memory;
		INSERT INTO maintenance_windows SELECT concat('eski', toString(number)), now() - INTERVAL 300 DAY, now(), 0, 1, '{"freq":"daily","until":"2020-01-05"}' FROM numbers(500);
		INSERT INTO maintenance_windows VALUES ('tek', now() + INTERVAL 1 HOUR, now(), 0, 1, ''),
			('biten-tek', now() - INTERVAL 1 HOUR, now(), 0, 1, ''),
			('kapalı', now() - INTERVAL 1 DAY, now(), 1, 1, '{"freq":"daily"}'),
			('süresiz', now() - INTERVAL 1 DAY, now(), 0, 1, '{"freq":"daily"}'),
			('uzak', now() - INTERVAL 1 DAY, now(), 0, 1, '{"freq":"daily","until":"2199-12-31"}'),
			('dün', now() - INTERVAL 1 DAY, now(), 0, 1, concat('{"until":"', toString(toDate(now('UTC')) - 1), '"}')),
			('bozuk-until', now() - INTERVAL 1 DAY, now(), 0, 1, '{"until":"yarın"}'),
			('bozuk', now() - INTERVAL 1 DAY, now(), 0, 1, '{');
	`
	out, err := exec.Command(bin, "local", "--multiquery", "--query",
		fixture+"SELECT id FROM maintenance_windows "+maintenanceListTail(false, true)).CombinedOutput()
	if err != nil {
		t.Fatalf("clickhouse local: %v\n%s", err, out)
	}
	got := strings.Fields(string(out))
	slices.Sort(got)
	want := []string{"bozuk", "bozuk-until", "dün", "süresiz", "tek", "uzak"}
	if !slices.Equal(got, want) {
		t.Errorf("%d satır %.200v, want %v", len(got), got, want)
	}
}
