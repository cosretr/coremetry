package chstore

// server_logs_read.go — tek sunucunun son logları (GET /api/hosts/logs).
//
// Host zorunlu ve eşitlikle süzülür: ORDER BY (host_name, time) olduğundan
// `ORDER BY time DESC LIMIT N` anahtar sırasıyla erken durur. Tablo adı
// niteliksiz; telemetri okuma havuzu (state tablosu YOK).

import (
	"context"
	"strings"
	"time"
)

// ServerLogsMaxLimit — tek okumada en çok satır.
const ServerLogsMaxLimit = 500

// ServerLogQuery — From/To uçları dahildir.
type ServerLogQuery struct {
	Host        string
	Service     string // boş = süzgeç yok
	From, To    time.Time
	SeverityMin uint8
	Limit       int
}

// serverLogsWhere — SAF: host + zaman her zaman bağlı.
func serverLogsWhere(host string, from, to time.Time) (string, []any) {
	return "WHERE host_name = ? AND time >= toDateTime64(?, 9, 'UTC') AND time <= toDateTime64(?, 9, 'UTC')",
		[]any{host, chDateTime64Arg(from), chDateTime64Arg(to)}
}

// serverLogsSQL — SAF.
func serverLogsSQL(q ServerLogQuery, skipShards string) (string, []any) {
	where, args := serverLogsWhere(q.Host, q.From, q.To)
	var b strings.Builder
	b.WriteString(`SELECT time, severity_num, severity_text, body,
		       service_name, trace_id, span_id,
		       attr_keys, attr_values, res_keys, res_values
		FROM server_logs ` + where)
	if q.Service != "" {
		b.WriteString(" AND service_name = ?")
		args = append(args, q.Service)
	}
	if q.SeverityMin > 0 {
		b.WriteString(" AND severity_num >= ?")
		args = append(args, q.SeverityMin)
	}
	limit := q.Limit
	if limit <= 0 || limit > ServerLogsMaxLimit {
		limit = ServerLogsMaxLimit
	}
	b.WriteString(`
		ORDER BY time DESC
		LIMIT ?
		SETTINGS max_execution_time = 5, ` + skipShards)
	return b.String(), append(args, limit)
}

// ServerLogs — en yeni önce, en çok Limit satır.
func (s *Store) ServerLogs(ctx context.Context, q ServerLogQuery) ([]LogRow, error) {
	sql, args := serverLogsSQL(q, s.shardSkipSetting())
	rows, err := s.telemetryReadConn().Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []LogRow{}
	for rows.Next() {
		var lr LogRow
		var t time.Time
		var attrK, attrV, resK, resV []string
		if err := rows.Scan(
			&t, &lr.SeverityNumber, &lr.SeverityText, &lr.Body,
			&lr.ServiceName, &lr.TraceID, &lr.SpanID,
			&attrK, &attrV, &resK, &resV,
		); err != nil {
			return nil, err
		}
		lr.Timestamp = t.UnixNano()
		lr.ID = uint64(len(out) + 1) // sayfa içi satır kimliği (tablo kimlik taşımaz)
		lr.Attributes = arraysToMap(attrK, attrV)
		lr.ResourceAttributes = arraysToMap(resK, resV)
		out = append(out, lr)
	}
	return out, rows.Err()
}

// serverLogsFirstSQL — SAF: aralıkta host'un EN ESKİ satırı. (host_name, time)
// anahtar sırası: LIMIT 1 ilk granülde durur.
func serverLogsFirstSQL(host string, from, to time.Time, skipShards string) (string, []any) {
	where, args := serverLogsWhere(host, from, to)
	return "SELECT count(), max(toUnixTimestamp64Nano(time)) FROM (SELECT time FROM server_logs " + where +
		" ORDER BY time LIMIT 1) SETTINGS max_execution_time = 5, " + skipShards, args
}

// ServerLogsHostFirst — host'un aralıktaki en eski satırının zamanı; ok=false:
// sunucu bu aralıkta tabloya hiç yazmamış.
func (s *Store) ServerLogsHostFirst(ctx context.Context, host string, from, to time.Time) (first time.Time, ok bool, err error) {
	sql, args := serverLogsFirstSQL(host, from, to, s.shardSkipSetting())
	var n uint64
	var ns int64
	if err := s.telemetryReadConn().QueryRow(ctx, sql, args...).Scan(&n, &ns); err != nil || n == 0 {
		return time.Time{}, false, err
	}
	return time.Unix(0, ns).UTC(), true, nil
}

// IsServerLogsTableMissing — okuma, tablo (bir shard'da) kurulu olmadığı için
// düştü.
func IsServerLogsTableMissing(err error) bool { return isServerLogsTableAbsent(err) }
