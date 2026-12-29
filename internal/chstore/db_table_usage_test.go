package chstore

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"testing"
	"time"
)

func TestDBTablePattern(t *testing.T) {
	for _, c := range []struct {
		table, stmt string
		want        bool
	}{
		{"orders", "SELECT * FROM ORDERS WHERE id = ?", true},
		{"ORDERS", "select * from orders", true},
		{"ORDERS", "SELECT * FROM a JOIN app.orders o ON o.id = a.id", true},
		{"ORDERS", `INSERT INTO "ORDERS"(id) VALUES (?)`, true},
		{"ORDERS", "SELECT * FROM ORDERS_ARCHIVE", false},
		{"ORDERS", "SELECT * FROM ORDERS$ARC", false},
		{"ORDERS", "SELECT * FROM MY_ORDERS", false},
		{"APP.ORDERS", `SELECT * FROM "APP"."ORDERS"`, true},
		{`"APP"."ORDERS"`, "SELECT * FROM app.orders", true},
		{"APP.ORDERS", "SELECT * FROM OTHER.ORDERS", false},
		{"SYS$LOG", "SELECT * FROM SYS$LOG", true},
		{"A.*", "SELECT * FROM ABC", false}, // desen karakteri düz metindir
	} {
		if got := regexp.MustCompile(dbTablePattern(c.table)).MatchString(c.stmt); got != c.want {
			t.Errorf("%q in %q = %v, beklenen %v", c.table, c.stmt, got, c.want)
		}
	}
}

func TestDBTableUsageSQLBounded(t *testing.T) {
	from := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)
	wc := slowQueriesMVWhere(from, from.Add(time.Hour), "oracle", "", "billing-api")
	sql := dbTableUsageSQL(wc.sql(), "argMaxMerge(slow_exemplar_state)")
	if n := strings.Count(sql, "?"); n != len(wc.args)+2 {
		t.Errorf("yer tutucu %d, bağ %d", n, len(wc.args)+2)
	}
	conn := dbTableConnSQL("optimize_skip_unused_shards = 0")
	if n := strings.Count(conn, "?"); n != 6 {
		t.Errorf("bağlantı sorgusu yer tutucusu %d, 6 bekleniyordu", n)
	}
	for _, need := range []string{"service_name IN (?)", "time >= ?", "trace_id IN (?)", "LIMIT ?", "max_execution_time = 6, optimize"} {
		if !strings.Contains(conn, need) {
			t.Errorf("ham okuma sınırı kayıp: %s", need)
		}
	}
}

func TestJoinDBServer(t *testing.T) {
	for _, c := range [][3]string{
		{"db1", "1521", "db1:1521"}, {"db1:1521", "1521", "db1:1521"}, {"db1", "", "db1"}, {"", "1521", ""},
	} {
		if got := joinDBServer(c[0], c[1]); got != c[2] {
			t.Errorf("%q + %q = %q, beklenen %q", c[0], c[1], got, c[2])
		}
	}
}

func TestFoldDBTableRows(t *testing.T) {
	rows := []dbTableRow{
		{sys: "oracle", dbn: "db1", svc: "svc-a", hash: 1, stmt: "SELECT * FROM ORDERS WHERE ID = 7", ex: "t1", calls: 100, errs: 1, totalMs: 200},
		{sys: "oracle", dbn: "db1", svc: "svc-b", hash: 1, stmt: "SELECT * FROM ORDERS WHERE ID = 9", ex: "t1", calls: 500, totalMs: 500},
		{sys: "oracle", dbn: "db1", svc: "svc-a", hash: 2, stmt: "DELETE FROM ORDERS", calls: 50, totalMs: 10},
	}
	u, traces, services, hashes := foldDBTableRows(rows)
	if len(u.Apps) != 2 || u.Apps[0].Service != "svc-b" || u.Apps[1].Calls != 150 || u.Apps[1].Statements != 2 || u.Apps[1].Errors != 1 {
		t.Fatalf("uygulamalar: %+v", u.Apps)
	}
	if len(u.Statements) != 2 || u.Statements[0].Calls != 600 || len(u.Statements[0].Services) != 2 || strings.Contains(u.Statements[0].Statement, "7") {
		t.Fatalf("sorgular: %+v", u.Statements)
	}
	if len(traces) != 1 || len(services) != 2 || len(hashes) != 1 {
		t.Fatalf("örnekler: %v %v %v", traces, services, hashes)
	}
}

// Kesilen sorgu "bu tabloyu kimse kullanmıyor" gibi görünmemeli.
func TestDBTableUsageSurfacesCutQuery(t *testing.T) {
	cut := errors.New("timeout exceeded")
	for _, want := range []error{cut, nil} {
		s := &Store{conn: svcMapCutConn{err: want}, hasDBStmtHashCol: true}
		if _, err := s.DBTableUsage(context.Background(), DBTableUsageQuery{Table: "ORDERS", From: time.Now().Add(-time.Hour), To: time.Now()}); !errors.Is(err, want) {
			t.Fatalf("err = %v, beklenen %v", err, want)
		}
	}
	if _, err := (&Store{}).DBTableUsage(context.Background(), DBTableUsageQuery{Table: "ORDERS"}); !errors.Is(err, ErrDBTableUsageUnavailable) {
		t.Fatalf("özet yokken err = %v", err)
	}
}
