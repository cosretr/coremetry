//go:build chsmoke

package chstore

import (
	"context"
	"fmt"
	"testing"
	"time"
)

// Olmayan tablo okuması GERÇEK ClickHouse'ta: ad sorgudan, istek düşüşü giriş
// span'inden; başka ORA hatası sayılmaz.
func TestCHSmokeDBMissing(t *testing.T) {
	st := smokeStore(t)
	ctx := context.Background()
	now := time.Now().UTC()
	svc := fmt.Sprintf("orders-%d", now.UnixNano())
	insert := func(trace, span, kind, stmt, typ, msg string) {
		t.Helper()
		ev := fmt.Sprintf(`[{"name":"exception","attributes":{"exception.type":%q,"exception.message":%q,"exception.stacktrace":"at A.b"}}]`, typ, msg)
		if err := st.conn.Exec(ctx, `INSERT INTO spans (trace_id, span_id, service_name, kind, status_code, name, time, duration, db_statement, events)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, trace, span, svc, kind, "error", "x", now.Add(-time.Minute), int64(1000), stmt, ev); err != nil {
			t.Fatal(err)
		}
	}
	const typ, ora = "java.sql.SQLSyntaxErrorException", "ORA-00942: table or view does not exist"
	for _, tr := range []string{"a", "b"} {
		insert(tr, "c", "client", "SELECT * FROM orders", typ, ora)
		insert(tr, "s", "server", "", "org.springframework.jdbc.BadSqlGrammarException", "nested exception is "+typ+": "+ora)
	}
	insert("c", "c", "client", "INSERT INTO orders", "java.sql.SQLException", "ORA-00001: unique constraint violated")
	if _, _, err := st.RefreshExceptionGroups(ctx, now.Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	got, err := st.FindDBMissing(ctx, now, nil)
	if err != nil {
		t.Fatalf("GERÇEK ClickHouse'ta hata: %v", err)
	}
	if f, _ := SummarizeAppOOM(svc, got[svc], 0); f.Requests != 2 || f.Object != "ORDERS" || f.EntryRequests != 2 || f.Kind != "table ORA-00942" {
		t.Errorf("%+v", f)
	}
	if _, err := st.FindFatalExceptions(ctx, time.Hour); err != nil {
		t.Errorf("tip süzgeci: %v", err)
	}

	// Yoğun servis: ham satırlar sıralansaydı bellek sınırı bütün okumayı düşürürdü.
	busy := svc + "-busy"
	ev := `[{"name":"exception","attributes":{"exception.type":"` + typ + `","exception.message":"` + ora + `","exception.stacktrace":"`
	if err := st.conn.Exec(ctx, `INSERT INTO spans (trace_id, span_id, service_name, kind, status_code, name, time, duration, db_statement, events)
		SELECT toString(number), 's', ?, 'client', 'error', 'x', toDateTime64(?, 9, 'UTC'), 1000, 'SELECT * FROM orders WHERE id = ' || toString(number),
		       ? || repeat(hex(cityHash64(number)) || '\\n at com.acme.A.b(A.java:1)', 150) || '"}}]'
		FROM numbers(60000)`, busy, chDateTime64Arg(now.Add(-time.Minute)), ev); err != nil {
		t.Fatal(err)
	}
	got, err = st.FindDBMissing(ctx, now, []string{busy})
	if err != nil {
		t.Fatalf("yoğun servis okunamadı: %v", err)
	}
	if f, _ := SummarizeAppOOM(busy, got[busy], 0); f.Requests < 58000 || f.Requests > 62000 || f.Object != "ORDERS" || len(got[busy]) != 1 || f.EntryRequests != 0 {
		t.Errorf("yoğun servis: %d grup, %+v", len(got[busy]), f)
	}
}
