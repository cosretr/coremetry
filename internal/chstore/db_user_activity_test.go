package chstore

import (
	"strings"
	"testing"
	"time"
)

func TestDBUserCallsWindow(t *testing.T) {
	to := time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		name  string
		win   time.Duration
		calls uint64
		want  time.Duration
	}{
		{"az çağrı: pencere aynen", 3 * time.Hour, 200_000, 3 * time.Hour},
		{"çok çağrı: orantılı küçülür", 4 * time.Hour, 4 * dbUserCallsBudget, time.Hour},
		{"taban 5 dakika", time.Hour, 1000 * dbUserCallsBudget, 5 * time.Minute},
		{"pencere zaten kısa", 2 * time.Minute, 1000 * dbUserCallsBudget, 2 * time.Minute},
	} {
		if got := to.Sub(dbUserCallsFrom(to.Add(-c.win), to, c.calls)); got != c.want {
			t.Errorf("%s: %v, beklenen %v", c.name, got, c.want)
		}
	}
}

func TestDBUserErrorsWindow(t *testing.T) {
	to := time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)
	if got := to.Sub(dbUserErrorsFrom(to.Add(-24*time.Hour), to, 10)); got != 24*time.Hour {
		t.Errorf("az servis 24 saat okunur: %v", got)
	}
	if got := to.Sub(dbUserErrorsFrom(to.Add(-24*time.Hour), to, 11)); got != 3*time.Hour {
		t.Errorf("çok servis 3 saat okunur: %v", got)
	}
	if got := to.Sub(dbUserErrorsFrom(to.Add(-7*24*time.Hour), to, 1)); got != 24*time.Hour {
		t.Errorf("tavan 24 saat: %v", got)
	}
}

// Her ham okuma servis, zaman, LIMIT ve süre ile sınırlıdır; bağ sayısı
// yer tutucu sayısına eşittir.
func TestDBUserSQLIsBounded(t *testing.T) {
	to := time.Now()
	for _, q := range []DBUserQuery{
		{System: "oracle", Instance: "db-1", DBName: "SHOPDB"},
		{User: "APP_USER"},
		{System: "oracle", Instance: "db-1", DBName: "SHOPDB", User: "APP_USER", Service: "orders-api"},
	} {
		where, args := dbUserWhere(q, []string{"orders-api"}, to.Add(-time.Hour), to)
		for name, sql := range map[string]string{"çağrı": dbUserCallsSQL(where, false), "hata": dbUserErrorsSQL(where, true)} {
			for _, must := range []string{"FROM spans", "service_name IN (?)", "time >= ?", "time < ?", "LIMIT ", "max_execution_time"} {
				if !strings.Contains(sql, must) {
					t.Errorf("%s: %q yok\n%s", name, must, sql)
				}
			}
			if n := strings.Count(sql, "?"); n != len(args) {
				t.Errorf("%s: %d yer tutucu, %d değer (%+v)", name, n, len(args), q)
			}
		}
		if sql := dbUserCallsSQL(where, true); strings.Count(sql, "?") != len(args)+1 || strings.Index(sql, "lower(usr) = lower(?) DESC") < strings.Index(sql, "GROUP BY") {
			t.Errorf("sorulan kullanıcı LIMIT'ten önce sıralanır\n%s", sql)
		}
		msql, margs := dbUserServicesSQL(q, to.Add(-time.Hour), to)
		if strings.Count(msql, "?") != len(margs) || !strings.Contains(msql, "db_caller_summary_5m") || !strings.Contains(msql, "max_execution_time") {
			t.Errorf("ön özet okuması: %d değer\n%s", len(margs), msql)
		}
	}
	if !strings.Contains(dbUserErrorsSQL("x", true), "status_code = 'error'") {
		t.Error("hata okuması yalnız hatalı span'leri okur")
	}
}
