package logstore

// log_exception_groups_ch.go — v0.10.2666: LogExceptionGroups'un CH
// uygulaması. `logs` tablosu ORDER BY (service_name, severity_num, time):
// servis kapsamlı + zaman sınırlı okuma birincil anahtarla budanır, ucuz.
// Öznitelikler paralel dizilerde (attr_keys / attr_values — clickhouse.go
// "logs-table attribute lookups"); işaret: `exception.stacktrace`,
// `throwable` ya da `exception.type` (+ `exception.message`, OTel log
// semconv). Takım kapsamı CH logs tablosunda bir rol değil (team_logs.go
// ile aynı karar) → ErrLogExceptionsUnsupported, sorgu YOK.
// Bekçiler: zaman sınırlı WHERE, LIMIT 50, max_execution_time 10.

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// chQuoteRegex — SAF: Go regex metni → CH dize sabiti (ters bölü ve tek tırnak kaçışlı).
func chQuoteRegex(s string) string {
	return "'" + strings.NewReplacer(`\`, `\\`, `'`, `\'`).Replace(s) + "'"
}

// chLogExcSQL — SAF: sorgu + bağlar (servis kapsamı zorunlu; çağıran doğrular).
func chLogExcSQL(q LogExceptionQuery) (string, []any) {
	args := []any{q.From, q.To}
	wc := "time >= ? AND time <= ?"
	if q.Service != "" {
		wc += " AND service_name = ?"
		args = append(args, q.Service)
	} else {
		wc += " AND service_name IN (" + strings.TrimSuffix(strings.Repeat("?,", len(q.Services)), ",") + ")"
		for _, sv := range q.Services {
			args = append(args, sv)
		}
	}
	if q.Env != "" {
		wc += " AND " + chLogsEnvExpr + " = ?"
		args = append(args, q.Env)
	}
	wc += " AND (has(attr_keys, 'exception.stacktrace') OR has(attr_keys, 'throwable') OR has(attr_keys, 'exception.type'))"
	sql := fmt.Sprintf(`
		SELECT cls, msg, count() AS n, countIf(code != '') AS coded,
		       uniqExact(service_name) AS svc_n, groupUniqArray(%d)(service_name) AS svcs,
		       min(time) AS first_seen, max(time) AS last_seen, any(line) AS sample
		FROM (
		  SELECT service_name, time,
		         attr_values[indexOf(attr_keys, '%s')] AS code,
		         extract(substringUTF8(coalesce(
		             nullIf(attr_values[indexOf(attr_keys, 'exception.stacktrace')], ''),
		             nullIf(attr_values[indexOf(attr_keys, 'throwable')], ''),
		             nullIf(concat(attr_values[indexOf(attr_keys, 'exception.type')], ': ',
		                           attr_values[indexOf(attr_keys, 'exception.message')]), ': '),
		             ''), 1, %d), '^[^\\r\\n]*') AS line,
		         extract(line, %s) AS cls,
		         substringUTF8(replaceRegexpAll(replaceRegexpAll(replaceRegexpAll(
		             replaceRegexpOne(line, %s, ''),
		             %s, '<uuid>'), %s, '<hex>'), %s, '<n>'), 1, %d) AS msg
		  FROM logs
		  WHERE %s
		)
		WHERE line != ''
		GROUP BY cls, msg
		ORDER BY n DESC
		LIMIT %d
		SETTINGS max_execution_time = %d`,
		logExcServicesMax, logExcErrorCodeField, logExcHeadLen,
		chQuoteRegex(`^\s*([^:\s]+)`), chQuoteRegex(logExcRestPattern),
		chQuoteRegex(logExcUUIDPattern), chQuoteRegex(logExcHexPattern), chQuoteRegex(logExcDigitPattern), logExcMsgLen,
		wc, LogExceptionsMaxGroups, int(LogExceptionsTimeout/time.Second))
	return sql, args
}

// LogExceptionGroups — CH uygulaması (dosya başlığı).
func (s *CHStore) LogExceptionGroups(ctx context.Context, q LogExceptionQuery) (*LogExceptionResult, error) {
	q, err := normalizeLogExcQuery(q, time.Now())
	if err != nil {
		return nil, err
	}
	if q.Service == "" && len(q.Services) == 0 {
		return nil, ErrLogExceptionsUnsupported // yalnız takım kapsamı: CH'de rol değil
	}
	ctx, cancel := context.WithTimeout(ctx, LogExceptionsTimeout)
	defer cancel()
	sql, args := chLogExcSQL(q)
	rows, err := s.store.Conn().Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var raw []logExcRow
	for rows.Next() {
		var (
			r           logExcRow
			n, c, svcN  uint64
			first, last time.Time
		)
		if err := rows.Scan(&r.Class, &r.Message, &n, &c, &svcN, &r.Services, &first, &last, &r.Sample); err != nil {
			return nil, err
		}
		r.Count, r.Coded, r.SvcN = int64(n), int64(c), int64(svcN)
		r.First, r.Last = first.UnixNano(), last.UnixNano()
		raw = append(raw, r)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	groups, total := mergeLogExcRows(raw, LogExceptionsMaxGroups)
	return &LogExceptionResult{Groups: groups, Total: total, FromNs: q.From.UnixNano(), ToNs: q.To.UnixNano(),
		Backend: "clickhouse", Masked: true}, nil
}
