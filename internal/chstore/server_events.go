package chstore

// server_events.go — server_logs'taki önemli Windows olaylarının okuması
// (GET /api/hosts/events ve evaluator/iis_pool.go). Yeni tablo ya da kolon yok:
// olay gövdenin içindedir, SQL kaba süzer, anlamı internal/winevents verir.
//
// Süzgeç iki aramadır: sağlayıcı adı VE kimlik. Kimlik şarttır: `logs: on`
// sunucuda Service Control Manager her servis başlangıcını yazar, yalnız
// sağlayıcıyla süzülen LIMIT bu satırlarla dolardı. Yanlış geçen satırı (kimlik
// başka bir alanda) çözümleyici eler.

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// ServerEventsMaxLimit — tek okumada en çok satır.
const ServerEventsMaxLimit = 1000

// ServerEventQuery — Hosts boş = bütün sunucular (yalnız dedektör, kısa
// pencere). Zaman uçları dahildir.
type ServerEventQuery struct {
	Hosts     []string
	Providers []string
	IDs       []int
	From, To  time.Time
	Limit     int
}

// ServerEventRow — bir kayıt; Body winevents.Parse'a gider.
type ServerEventRow struct {
	Time                time.Time
	Host, Service, Body string
}

// eventIDNeedles — kimliğin gövdedeki iki yazımı: OTLP haritası (protobuf'un Go
// yapısı) ve düz JSON.
func eventIDNeedles(ids []int) []string {
	out := make([]string, 0, 2*len(ids))
	for _, id := range ids {
		out = append(out, fmt.Sprintf(`"IntValue":%d}`, id), fmt.Sprintf(`"id":%d`, id))
	}
	return out
}

// serverEventsSQL — SAF: zaman her zaman bağlı.
func serverEventsSQL(q ServerEventQuery, skipShards string) (string, []any) {
	var b strings.Builder
	b.WriteString(`SELECT time, host_name, service_name, body
		FROM server_logs
		PREWHERE time >= toDateTime64(?, 9, 'UTC') AND time <= toDateTime64(?, 9, 'UTC')`)
	args := []any{chDateTime64Arg(q.From), chDateTime64Arg(q.To)}
	if len(q.Hosts) > 0 {
		b.WriteString(" AND host_name IN (?)")
		args = append(args, q.Hosts)
	}
	limit := q.Limit
	if limit <= 0 || limit > ServerEventsMaxLimit {
		limit = ServerEventsMaxLimit
	}
	b.WriteString(`
		WHERE multiSearchAny(body, ?) AND multiSearchAny(body, ?)
		ORDER BY time DESC
		LIMIT ?
		SETTINGS max_execution_time = 5, ` + skipShards)
	return b.String(), append(args, q.Providers, eventIDNeedles(q.IDs), limit)
}

// ServerEvents — en yeni önce, en çok Limit satır.
func (s *Store) ServerEvents(ctx context.Context, q ServerEventQuery) ([]ServerEventRow, error) {
	sql, args := serverEventsSQL(q, s.shardSkipSetting())
	rows, err := s.telemetryReadConn().Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ServerEventRow
	for rows.Next() {
		var r ServerEventRow
		if err := rows.Scan(&r.Time, &r.Host, &r.Service, &r.Body); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
