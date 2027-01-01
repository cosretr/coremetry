package chstore

import (
	"fmt"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// Operatör 2027-01-01 — tek veritabanının hata özeti: söylenen aralık gerçekten
// okunan aralıktır (araç kovaya yuvarlıyor, cevap istenen saatleri yazıyordu).

func TestDBErrorReadWindow(t *testing.T) {
	at := func(h, m, s int) time.Time { return time.Date(2026, 12, 31, h, m, s, 0, time.UTC) }
	for _, c := range []struct {
		name                         string
		from, to, now, wantF, wantTo time.Time
	}{
		{"canlı pencere: baş kovaya iner, son şimdide biter", at(13, 23, 10), at(13, 38, 10), at(13, 38, 12), at(13, 20, 0), at(13, 38, 12)},
		{"geçmiş pencere: son kova bütün okunur", at(13, 23, 0), at(13, 38, 0), at(15, 0, 0), at(13, 20, 0), at(13, 40, 0)},
		{"hizalı geçmiş pencere aynen", at(13, 20, 0), at(13, 40, 0), at(15, 0, 0), at(13, 20, 0), at(13, 40, 0)},
	} {
		if f, to := dbReadWindow(c.from, c.to, c.now); !f.Equal(c.wantF) || !to.Equal(c.wantTo) {
			t.Errorf("%s: %s–%s, beklenen %s–%s", c.name, f, to, c.wantF, c.wantTo)
		}
	}
}

func TestDBErrorBreakdownAndBaselineWindows(t *testing.T) {
	to := time.Date(2026, 12, 31, 13, 38, 0, 0, time.UTC)
	short, long := to.Add(-18*time.Minute), to.Add(-24*time.Hour)
	if got := dbErrorBreakdownFrom(short, to); !got.Equal(short) {
		t.Errorf("kısa pencerede kırılım okunan aralığın başından: %s", got)
	}
	if got := dbErrorBreakdownFrom(long, to); !got.Equal(time.Date(2026, 12, 31, 12, 35, 0, 0, time.UTC)) {
		t.Errorf("uzun pencerede ham okuma son 1 saate (kovaya hizalı) iner: %s", got)
	}
	if f, e, ok := dbErrorDayAgoWindow(short, to); !ok || !f.Equal(short.Add(-24*time.Hour)) || !e.Equal(to.Add(-24*time.Hour)) {
		t.Errorf("24 saat önce: %s–%s ok=%v", f, e, ok)
	}
	if _, _, ok := dbErrorDayAgoWindow(long, to); ok {
		t.Error("24 saatlik pencerede 24 saat önce = önceki eşit pencere; ikinci kez okunmamalı")
	}
}

// Sayaç (MV) ile kırılım (ham spans) aynı veritabanını sayar: canlı motorda
// 1.400 hatanın toplamı, çağıran dağılımı ve ORA kodları birbirini tutar; başka
// veritabanı, pencere dışı ve hatasız span'ler karışmaz.
func TestDBErrorSummarySQLLiveEngine(t *testing.T) {
	bin, err := exec.LookPath("clickhouse")
	if err != nil {
		t.Skip("clickhouse ikilisi yok — canlı motor denetimi atlandı (şekil TestDBErrorSQLShapes'te)")
	}
	to := time.Date(2026, 12, 31, 13, 38, 0, 0, time.UTC)
	from := to.Add(-18 * time.Minute)
	span := func(n int, svc, db, status, msg, events string, at time.Time) string {
		return fmt.Sprintf(`INSERT INTO spans SELECT toString(number), %s, toDateTime64('%s', 9, 'UTC'), 1000000, 'oracle', '',
			['server.address', 'db.name'], ['ora-1', %s], %s, %s, %s, '' FROM numbers(%d);`,
			chQuote(svc), at.Format("2006-01-02 15:04:05"), chQuote(db), chQuote(status), chQuote(msg), chQuote(events), n)
	}
	in := to.Add(-5 * time.Minute)
	oraEvent := `[{"name":"exception","attributes":{"exception.type":"java.sql.SQLException","exception.message":"ORA-00001: unique constraint violated"}}]`
	fixture := `CREATE TABLE spans (trace_id String, service_name LowCardinality(String), time DateTime64(9, 'UTC'), duration Int64,
			db_system LowCardinality(String), peer_service String, attr_keys Array(String), attr_values Array(String),
			status_code LowCardinality(String), status_msg String, events String, host_name String
		) ENGINE = MergeTree ORDER BY (service_name, time);` +
		span(900, "sepet", "SEPET", "error", "", oraEvent, in) +
		span(200, "sepet", "SEPET", "error", "Read timed out", "[]", in) +
		span(300, "odeme", "SEPET", "error", "ORA-12170: connect timeout", "[]", in) +
		span(5000, "sepet", "SEPET", "ok", "", "[]", in) + // hatasız
		span(70, "sepet", "ODEME", "error", "ORA-00060: deadlock", "[]", in) + // başka veritabanı
		span(40, "sepet", "SEPET", "error", "ORA-00060: deadlock", "[]", from.Add(-time.Hour)) + // pencere dışı
		`CREATE TABLE db_caller_summary_5m ENGINE = Memory AS SELECT db_system, ` + dbInstanceExpr + ` AS instance, ` + dbNameExpr + ` AS db_name,
			service_name, toStartOfInterval(time, INTERVAL 5 MINUTE) AS time_bucket, countIfState(status_code = 'error') AS error_count_state
			FROM spans GROUP BY db_system, instance, db_name, service_name, time_bucket;`
	run := func(q string) string {
		t.Helper()
		q = strings.Replace(q, "SETTINGS max_execution_time", "FORMAT TSVRaw SETTINGS max_execution_time", 1)
		out, err := exec.Command(bin, "local", "--multiquery", "--query", fixture+q).CombinedOutput()
		if err != nil {
			t.Fatalf("clickhouse local: %v\n%s", err, out)
		}
		return strings.TrimSpace(string(out))
	}
	nameSQL, nameArgs := dbDetailNameFilter("db_name", "SEPET")
	callers := run(inlineDBHealthArgs(t, dbErrorCallersSQL(nameSQL), append([]any{from, to, "oracle", "ora-1"}, nameArgs...)))
	if callers != "sepet\t1100\nodeme\t300" {
		t.Errorf("çağıranlar: %q", callers)
	}
	where, args := dbErrorGroupsWhere(&DBErrors{System: "oracle", Instance: "ora-1", DBName: "SEPET"},
		[]DBErrorCaller{{Service: "sepet"}, {Service: "odeme"}}, from, to)
	got := run(dbErrorGroupsSQL(inlineDBHealthArgs(t, where, args)))
	var sigs []string
	for _, ln := range strings.Split(got, "\n") {
		f := strings.Split(ln, "\t")
		sigs = append(sigs, strings.Join(f[:5], "|"))
	}
	if want := "ORA-00001|code|900|1|sepet,ORA-12170|code|300|1|odeme,Read timed out|message|200|1|sepet"; strings.Join(sigs, ",") != want {
		t.Errorf("kırılım: %v", sigs)
	}
}
