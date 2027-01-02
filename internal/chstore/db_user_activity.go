package chstore

// db_user_activity.go — bir veritabanına HANGİ KULLANICIYLA bağlanılıyor ve o
// kullanıcı hangi hatayı ne zaman aldı (top_errors breakdown=db_users).
//
// Kullanıcı adı (db.user) hiçbir ön özette yok; ham spans'tan okunur. Okumayı
// üç şey sınırlar:
//  1. db_caller_summary_5m — önce veritabanını çağıran servisler ve çağrı
//     sayısı; ham okuma yalnız bu servislere (spans ORDER BY service_name) gider.
//  2. Hatalar: yalnız status_code='error', en çok 24 saat (10'dan çok serviste
//     3 saat). İlk / son hata zamanı ve metni buradan.
//  3. Çağrı sayısı: pencere, okunacak çağrı dbUserCallsBudget'ı aşmayacak kadar
//     kısaltılır (en az 5 dk). Her parçanın penceresi sonuçta ayrı döner.
//
// Parçalar ayrı düşer: çağrı okuması zaman aşımına uğrarsa hata listesi kalır.

import (
	"context"
	"fmt"
	"time"
)

const (
	dbUserServiceCap   = 50
	dbUserRowCap       = 50
	dbUserErrorRowCap  = 300
	dbUserCallsBudget  = 5_000_000
	dbUserCallsMinWin  = 5 * time.Minute
	dbUserErrorsMax    = 24 * time.Hour
	dbUserErrorsWide   = 3 * time.Hour
	dbUserErrorsFewSvc = 10
)

// dbUserExpr — bağlanılan kullanıcı adı ("" = uygulama göndermiyor).
var dbUserExpr = promotedAttrExpr([]string{"db.user", "db.user.name", "db_user"})

// DBUserQuery — System boşsa bütün veritabanları (yalnız User ya da Service ile).
type DBUserQuery struct {
	System, Instance, DBName string
	User, Service            string
	From, To                 time.Time
}

// DBUserRow — bir kullanıcının çağrıları. User "" = ad gönderilmemiş çağrılar.
type DBUserRow struct {
	User     string
	Calls    uint64
	Errors   uint64
	Services []string
}

// DBUserError — (kullanıcı, servis, mesaj) hata grubu. UserErrors / UserFirst /
// UserLast kullanıcının bütün grupları üzerindendir (LIMIT'ten önce).
type DBUserError struct {
	User, Service, Database, Message string
	Count                            uint64
	FirstSeen, LastSeen              int64 // ns
	SampleTraceID                    string
	UserErrors                       uint64
	UserFirst, UserLast              int64
}

type DBUserActivity struct {
	// Calls / Errors / Services — ön özetten: pencerenin tamamı, bütün kullanıcılar.
	Calls, Errors uint64
	Services      []string
	ServicesCut   bool // dbUserServiceCap doldu
	// Users — [CallsFrom, To) içindeki çağrılar; sorulan kullanıcı varsa listede
	// ilk sıradadır (LIMIT onu düşüremez).
	Users     []DBUserRow
	UsersCut  bool // dbUserRowCap doldu
	CallsFrom time.Time
	CallsErr  error
	// Groups — [ErrorsFrom, To) içindeki hatalar.
	Groups     []DBUserError
	GroupsCut  bool // dbUserErrorRowCap doldu: listede olmayan kullanıcı hatasız değildir
	ErrorsFrom time.Time
	ErrorsErr  error
	To         time.Time
}

// dbUserCallsFrom — SAF: çağrı okumasının başlangıcı; okunacak çağrı bütçeyi
// aşmayacak kadar geç.
func dbUserCallsFrom(from, to time.Time, calls uint64) time.Time {
	win := to.Sub(from)
	if calls <= dbUserCallsBudget || win <= dbUserCallsMinWin {
		return from
	}
	w := time.Duration(float64(win) * dbUserCallsBudget / float64(calls)).Round(time.Minute)
	return to.Add(-max(w, dbUserCallsMinWin))
}

// dbUserErrorsFrom — SAF: hata okumasının başlangıcı.
func dbUserErrorsFrom(from, to time.Time, services int) time.Time {
	lim := dbUserErrorsMax
	if services > dbUserErrorsFewSvc {
		lim = dbUserErrorsWide
	}
	if to.Sub(from) > lim {
		return to.Add(-lim)
	}
	return from
}

func dbUserServicesSQL(q DBUserQuery, from, to time.Time) (string, []any) {
	where, args := "time_bucket >= ? AND time_bucket < ? AND service_name != ''", []any{alignBucketStart(from), to}
	if q.System != "" {
		where += " AND db_system = ? AND instance = ?"
		args = append(args, q.System, q.Instance)
		if q.DBName != "" {
			where += " AND db_name = ?"
			args = append(args, q.DBName)
		}
	}
	if q.Service != "" {
		where += " AND service_name = ?"
		args = append(args, q.Service)
	}
	return `
		SELECT service_name AS svc,
		       countMerge(span_count_state)    AS calls,
		       countIfMerge(error_count_state) AS errs,
		       sum(countMerge(span_count_state)) OVER ()    AS all_calls,
		       sum(countIfMerge(error_count_state)) OVER () AS all_errs
		FROM db_caller_summary_5m
		WHERE ` + where + `
		GROUP BY svc
		ORDER BY errs DESC, calls DESC, svc ASC
		LIMIT ` + itoa(dbUserServiceCap+1) + `
		SETTINGS max_execution_time = 8`, args
}

// dbUserWhere — SAF: ham okumaların ortak yüklemi.
func dbUserWhere(q DBUserQuery, services []string, from, to time.Time) (string, []any) {
	where, args := "service_name IN (?) AND time >= ? AND time < ? AND db_system != ''", []any{services, from, to}
	if q.System != "" {
		inst := dbInstanceExpr + " = ?"
		where += " AND db_system = ? AND " + inst
		args = append(append(args, q.System), argIfNeeded(inst, q.Instance)...)
		name, nameArgs := dbDetailNameFilter(dbNameExpr, q.DBName)
		where, args = where+name, append(args, nameArgs...)
	}
	if q.User != "" {
		where += " AND lower(" + dbUserExpr + ") = lower(?)"
		args = append(args, q.User)
	}
	return where, args
}

// dbUserCallsSQL — SAF. asked: sorulan kullanıcı önce gelir (son yer tutucu).
func dbUserCallsSQL(where string, asked bool) string {
	order := "calls DESC"
	if asked {
		order = "lower(usr) = lower(?) DESC, " + order
	}
	return `
		SELECT ` + dbUserExpr + ` AS usr,
		       count() AS calls,
		       countIf(status_code = 'error') AS errs,
		       groupUniqArray(20)(service_name) AS svcs
		FROM spans
		WHERE ` + where + `
		GROUP BY usr
		ORDER BY ` + order + `
		LIMIT ` + itoa(dbUserRowCap) + `
		SETTINGS max_execution_time = 12`
}

func dbUserErrorsSQL(where string, hasExCols bool) string {
	msg := `status_msg`
	if hasExCols {
		msg = `if(status_msg != '', status_msg, if(ex_match = 1, concat(ex_type, ': ', ex_msg), ''))`
	}
	return `
		SELECT usr, svc, dbn, msg, count() AS cnt,
		       toUnixTimestamp64Nano(min(ts)) AS first_ns,
		       toUnixTimestamp64Nano(max(ts)) AS last_ns,
		       argMax(tid, ts) AS sample,
		       sum(count()) OVER (PARTITION BY usr) AS user_cnt,
		       min(toUnixTimestamp64Nano(min(ts))) OVER (PARTITION BY usr) AS user_first,
		       max(toUnixTimestamp64Nano(max(ts))) OVER (PARTITION BY usr) AS user_last
		FROM (
		  SELECT ` + dbUserExpr + ` AS usr, service_name AS svc, ` + dbNameExpr + ` AS dbn,
		         substring(` + msg + `, 1, 200) AS msg, time AS ts, trace_id AS tid
		  FROM spans
		  PREWHERE status_code = 'error'
		  WHERE ` + where + `
		)
		GROUP BY usr, svc, dbn, msg
		ORDER BY cnt DESC
		LIMIT ` + itoa(dbUserErrorRowCap) + `
		SETTINGS max_execution_time = 12`
}

// DBUserActivity — veritabanı kullanıcılarının çağrı ve hata dökümü. Servis
// okuması düşerse hata döner; ham okumalar kendi hatasını sonuçta taşır.
func (s *Store) DBUserActivity(ctx context.Context, q DBUserQuery) (DBUserActivity, error) {
	out := DBUserActivity{}
	if q.System == "" && q.User == "" && q.Service == "" {
		return out, fmt.Errorf("database, user or service required")
	}
	from, to := boundWindow(q.From, q.To, time.Hour)
	out.To, out.CallsFrom, out.ErrorsFrom = to, from, from
	sql, args := dbUserServicesSQL(q, from, to)
	rows, err := s.telemetryReadConn().Query(ctx, sql, args...)
	if err != nil {
		return out, fmt.Errorf("db callers: %w", err)
	}
	var withErrs []string
	for rows.Next() {
		var svc string
		var calls, errs uint64
		if err := rows.Scan(&svc, &calls, &errs, &out.Calls, &out.Errors); err != nil {
			rows.Close()
			return out, err
		}
		if len(out.Services) == dbUserServiceCap {
			out.ServicesCut = true
			continue
		}
		out.Services = append(out.Services, svc)
		if errs > 0 {
			withErrs = append(withErrs, svc)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return out, err
	}
	if len(out.Services) == 0 {
		return out, nil
	}
	if len(withErrs) > 0 {
		out.ErrorsFrom = dbUserErrorsFrom(from, to, len(withErrs))
		where, eargs := dbUserWhere(q, withErrs, out.ErrorsFrom, to)
		out.Groups, out.ErrorsErr = s.dbUserErrorGroups(ctx, dbUserErrorsSQL(where, s.hasExCols), eargs)
		out.GroupsCut = len(out.Groups) >= dbUserErrorRowCap
	}
	out.CallsFrom = dbUserCallsFrom(from, to, out.Calls)
	all := q // kullanıcıya süzülmez: adsız çağrıların payı ve öteki adlar da görünsün
	all.User = ""
	where, cargs := dbUserWhere(all, out.Services, out.CallsFrom, to)
	if q.User != "" {
		cargs = append(cargs, q.User)
	}
	out.Users, out.CallsErr = s.dbUserCallRows(ctx, dbUserCallsSQL(where, q.User != ""), cargs)
	out.UsersCut = len(out.Users) >= dbUserRowCap
	return out, nil
}

func (s *Store) dbUserErrorGroups(ctx context.Context, sql string, args []any) ([]DBUserError, error) {
	rows, err := s.telemetryReadConn().Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []DBUserError
	for rows.Next() {
		var g DBUserError
		if err := rows.Scan(&g.User, &g.Service, &g.Database, &g.Message, &g.Count, &g.FirstSeen, &g.LastSeen, &g.SampleTraceID,
			&g.UserErrors, &g.UserFirst, &g.UserLast); err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

func (s *Store) dbUserCallRows(ctx context.Context, sql string, args []any) ([]DBUserRow, error) {
	rows, err := s.telemetryReadConn().Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []DBUserRow
	for rows.Next() {
		var u DBUserRow
		if err := rows.Scan(&u.User, &u.Calls, &u.Errors, &u.Services); err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}
