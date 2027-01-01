package chstore

// alert_target_series.go — endpoint ve DB ifadesi kurallarının ölçüsü zaman
// içinde: 7 günlük önizleme ve "o saatin normali" bunu okur. Her nokta kuralın
// penceresidir (kayan çerçeve), hesap pencere okumasıyla aynıdır (RouteWindowStats,
// StatementWindowStats). Kaynak 1 ve 5 dakikalık özetlerdir, ham span okunmaz.

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2"
)

// targetSeriesMaxSec — tek okumanın süre tavanı.
const targetSeriesMaxSec = 15

type targetSeriesPlan struct {
	table, where, bucket string
	count, inner, value  string
	step, frame, rows    int
}

// targetSeriesSQL — SAF. Bağlar: süzgeçler, okuma başı, son, dolgu başı, dolgu
// sonu, dizi başı (unix sn).
func targetSeriesSQL(p targetSeriesPlan) string {
	return fmt.Sprintf(`
		SELECT b, n, v FROM (
			SELECT b, toFloat64(sum(c) OVER w) AS n, toFloat64(%s) AS v FROM (
				SELECT %s AS b, %s AS c, %s
				FROM %s
				WHERE %s AND time_bucket >= toDateTime(?) AND time_bucket < toDateTime(?)
				GROUP BY b
				ORDER BY b WITH FILL FROM toDateTime(?) TO toDateTime(?) STEP %d
				LIMIT %d
			)
			WINDOW w AS (ORDER BY toUInt32(b) RANGE BETWEEN %d PRECEDING AND CURRENT ROW)
		)
		WHERE b >= toDateTime(?)
		ORDER BY b
		LIMIT %d
		SETTINGS max_execution_time = %d`,
		p.value, p.bucket, p.count, p.inner, p.table, p.where, p.step, p.rows, p.frame, p.rows, targetSeriesMaxSec)
}

// routeSeriesPlan — SAF. Pencere tam dakikalardır: çerçeve, biten kovayla birlikte
// kuralın penceresini doldurur.
func routeSeriesPlan(metric string, windowSec, step int) targetSeriesPlan {
	p := targetSeriesPlan{table: "spanmetrics_1m", step: step,
		where:  `service_name = ? AND http_route = ? AND kind NOT IN ('client', 'producer')`,
		bucket: smBucket(step), count: `countMerge(calls_state)`,
		frame: ceilDivInt(windowSec, step)*step - step}
	switch metric {
	case "http_route_error_rate":
		p.inner, p.value = `countMerge(error_state) AS e`, seriesRatioValue
	case "http_route_rate":
		p.inner, p.value = `countMerge(error_state) AS e`, fmt.Sprintf(`sum(c) OVER w / %d`, p.frame+step)
	default: // http_route_p95_ms, http_route_p99_ms
		idx := 3
		if metric == "http_route_p99_ms" {
			idx = 4
		}
		p.inner = `quantilesTDigestMergeState(0.5,0.9,0.95,0.99)(duration_q_state) AS q`
		p.value = fmt.Sprintf(`arrayElement(quantilesTDigestMerge(0.5,0.9,0.95,0.99)(q) OVER w, %d) / 1e6`, idx)
	}
	return p
}

// statementSeriesPlan — SAF. Özet 5 dakikalıktır; çerçeve StatementWindowStats'ın
// kapsadığı kovalardır (time_bucket >= floor5(şimdi − pencere)).
func statementSeriesPlan(metric string, windowSec int, withSystem, withName bool) targetSeriesPlan {
	p := targetSeriesPlan{table: "db_statement_summary_5m", step: 300, where: `stmt_hash = ?`,
		bucket: "time_bucket", count: `countMerge(span_count_state)`, frame: ceilDivInt(max(windowSec, 300), 300) * 300}
	if withSystem {
		p.where += ` AND db_system = ?`
	}
	if withName {
		p.where += ` AND db_name = ?`
	}
	switch metric {
	case "db_stmt_max_ms":
		p.inner, p.value = `maxMerge(duration_max_state) AS m`, `max(m) OVER w / 1e6`
	case "db_stmt_avg_ms":
		p.inner, p.value = `sumMerge(duration_sum_state) AS d`, seriesAvgValue
	default: // db_stmt_p95_ms, db_stmt_p99_ms
		idx := 2
		if metric == "db_stmt_p99_ms" {
			idx = 3
		}
		p.inner = `quantilesTDigestMergeState(0.5,0.95,0.99)(duration_q_state) AS q`
		p.value = fmt.Sprintf(`arrayElement(quantilesTDigestMerge(0.5,0.95,0.99)(q) OVER w, %d) / 1e6`, idx)
	}
	return p
}

// RouteMetricSeries — [from, to) kovaları, step'e hizalı; T = kova sonu.
func (s *Store) RouteMetricSeries(ctx context.Context, t RuleTarget, metric string, windowSec, stepSec int, from, to time.Time) ([]AlertMetricPoint, error) {
	return s.targetSeries(ctx, routeSeriesPlan(metric, windowSec, stepSec), []any{strings.TrimSpace(t.Service), strings.TrimSpace(t.Route)}, from, to)
}

// StatementMetricSeries — 5 dakikalık kovalar.
func (s *Store) StatementMetricSeries(ctx context.Context, t RuleTarget, metric string, windowSec int, from, to time.Time) ([]AlertMetricPoint, error) {
	if !s.hasDBStmtHashCol {
		return nil, errors.New("db_stmt_hash column missing — db_statement_summary_5m unavailable")
	}
	hash, err := strconv.ParseUint(strings.TrimSpace(t.StmtHash), 10, 64)
	if err != nil {
		return nil, fmt.Errorf("bad stmtHash %q", t.StmtHash)
	}
	args := []any{hash}
	if t.DBSystem != "" {
		args = append(args, t.DBSystem)
	}
	if t.DBName != "" {
		args = append(args, t.DBName)
	}
	return s.targetSeries(ctx, statementSeriesPlan(metric, windowSec, t.DBSystem != "", t.DBName != ""), args, from, to)
}

func (s *Store) targetSeries(ctx context.Context, p targetSeriesPlan, args []any, from, to time.Time) ([]AlertMetricPoint, error) {
	readFrom := from.Unix() - int64(p.frame)
	p.rows = int(to.Unix()-readFrom)/p.step + 2
	args = append(args, readFrom, to.Unix(), readFrom, to.Unix(), from.Unix())
	rows, err := s.telemetryReadConn().Query(ctx, s.weighSQL(targetSeriesSQL(p), time.Unix(readFrom, 0), p.table), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]AlertMetricPoint, 0, p.rows)
	now := time.Now().Unix()
	for rows.Next() {
		var b time.Time
		var n, v float64
		if err := rows.Scan(&b, &n, &v); err != nil {
			return nil, err
		}
		pt := AlertMetricPoint{T: min(b.Unix()+int64(p.step), now) * int64(time.Second), N: &n}
		if n > 0 && !math.IsNaN(v) && !math.IsInf(v, 0) {
			pt.V = &v
		}
		out = append(out, pt)
	}
	return out, rows.Err()
}

// ReadLimitHit — SAF: okuma süre, satır ya da bellek tavanına takıldı; daha kısa
// aralık sığabilir.
func ReadLimitHit(err error) bool {
	var ex *clickhouse.Exception
	if errors.As(err, &ex) {
		switch ex.Code {
		case 158, 159, 191, 241, 307:
			return true
		}
	}
	return errors.Is(err, context.DeadlineExceeded)
}

// IngestBuckets — [from, to) içinde herhangi bir servisten veri gelen 5 dakikalık
// kovalar (unix sn). Olmayan kovada "veri gelmedi" kimsenin suçu değildir: alım
// durmuştur.
func (s *Store) IngestBuckets(ctx context.Context, from, to time.Time) (map[int64]bool, error) {
	rows, err := s.telemetryReadConn().Query(ctx, `
		SELECT DISTINCT toInt64(toUnixTimestamp(time_bucket))
		FROM service_summary_5m
		WHERE time_bucket >= toDateTime(?) AND time_bucket < toDateTime(?)
		LIMIT 20000
		SETTINGS max_execution_time = 10`, from.Unix(), to.Unix())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]bool{}
	for rows.Next() {
		var b int64
		if err := rows.Scan(&b); err != nil {
			return nil, err
		}
		out[b] = true
	}
	return out, rows.Err()
}
