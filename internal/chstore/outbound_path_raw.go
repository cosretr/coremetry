package chstore

// outbound_path_raw.go — 2026-12-20 (operatör: "path seçince grafikler
// dakikalığa dönüyor, 10 saniye olsun"). outbound_summary_10s'te yol yok
// (tablo host düzeyinde, v0.10.2673); tabloya yol eklemek kardinaliteyi yol
// sayısıyla çarpardı. Bunun yerine YALNIZ odaklanan yolun serisi, ≤ 1 sa ve
// son 24 sa içindeki pencerede ham span'lerden 10 sn kovayla okunur.
//
// Sınırlar: çağıran servisler 1m MV'den (ucuz) okunur ve ham okumanın
// birincil anahtar ön eki olur (service_name IN ?); çağıran yoksa ham okuma
// hiç koşmaz. Zaman sınırlı WHERE, LIMIT, max_execution_time. Ağırlık
// (sample_weight) ham okuma ağırlıklıysa uygulanır (rawSpansWeighted).
// Hata / zaman aşımı → çağıran 1m serisine düşer (outboundPathFocusTrend).

import (
	"context"
	"fmt"
	"time"
)

const (
	outboundPathRawMaxWindow = time.Hour
	outboundPathRawSafeAge   = 24 * time.Hour
	outboundPathRawStepSec   = 10
	outboundPathRawCallers   = 50
	outboundPathRawLimit     = 400
)

// outboundPathRawEligible — SAF: odak yolu ham 10 sn okumasına uygun mu.
func outboundPathRawEligible(from, to, now time.Time) bool {
	w := to.Sub(from)
	return w > 0 && w <= outboundPathRawMaxWindow && now.Sub(from) <= outboundPathRawSafeAge
}

// outboundPathCallersSQL — SAF: yolun çağıranları (1m MV, ucuz).
func outboundPathCallersSQL(hasMethod, hasEnv bool) string {
	return `
		SELECT DISTINCT service_name FROM ` + outboundTableFine + outboundHostWhere(true, hasMethod, hasEnv, false) + `
		LIMIT ` + fmt.Sprint(outboundPathRawCallers) + `
		` + outboundSettings()
}

// outboundPathRawSQL — SAF: odak yolun 10 sn ham serisi. Bind sırası:
// servisler, from, to, host, yol, [metot], [ortam].
func outboundPathRawSQL(hasMethod, hasEnv, weighted bool) string {
	cnt, errs, avg, q := "count()", "countIf(status_code = 'error')", "avg(duration)", "quantilesTDigest(0.5, 0.95, 0.99)(duration)"
	if weighted {
		cnt = "toUInt64(round(sum(toFloat64(sample_weight))))"
		errs = "toUInt64(round(sumIf(toFloat64(sample_weight), status_code = 'error')))"
		avg = "sum(duration * toFloat64(sample_weight)) / sum(toFloat64(sample_weight))"
		q = "quantilesTDigestWeighted(0.5, 0.95, 0.99)(duration, toUInt64(round(sample_weight)))"
	}
	extra := ""
	if hasMethod {
		extra += " AND " + outboundMethodSQL + " = ?"
	}
	if hasEnv {
		extra += " AND deploy_env = ?"
	}
	return fmt.Sprintf(`
		SELECT toInt64(toUnixTimestamp(toStartOfInterval(time, INTERVAL %d SECOND))) AS bucket,
		       %s AS calls, %s AS errors, (%s) / 1e6 AS avg_ms,
		       %s AS qs
		FROM spans
		PREWHERE service_name IN ?
		WHERE time >= ? AND time < ? AND %s
		  AND %s = ? AND %s = ?%s
		GROUP BY bucket ORDER BY bucket ASC
		LIMIT %d
		SETTINGS max_execution_time = 8`,
		outboundPathRawStepSec, cnt, errs, avg, q, outboundSourceWhereSQL,
		outboundHostSQL(), outboundPathSQL(), extra, outboundPathRawLimit)
}

// outboundPathRawTrend — odak yolun ham 10 sn serisi; çağıran yoksa (nil, nil).
func (s *Store) outboundPathRawTrend(ctx context.Context, host, path, method, env string, from, to time.Time) ([]ExternalTrendPoint, error) {
	conn := s.telemetryReadConn()
	cargs := outboundArgs(host, &path, method, from.Truncate(time.Minute), to, env, "")
	rows, err := conn.Query(ctx, outboundPathCallersSQL(method != "", env != ""), cargs...)
	if err != nil {
		return nil, err
	}
	var svcs []string
	for rows.Next() {
		var sv string
		if err := rows.Scan(&sv); err != nil {
			rows.Close()
			return nil, err
		}
		svcs = append(svcs, sv)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(svcs) == 0 {
		return nil, nil
	}
	start := from.Truncate(outboundPathRawStepSec * time.Second)
	args := []any{svcs, start, to, host, path}
	if method != "" {
		args = append(args, method)
	}
	if env != "" {
		args = append(args, env)
	}
	rctx, cancel := context.WithTimeout(ctx, 9*time.Second)
	defer cancel()
	r, err := conn.Query(rctx, outboundPathRawSQL(method != "", env != "", s.rawSpansWeighted()), args...)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	out := []ExternalTrendPoint{}
	for r.Next() {
		var p ExternalTrendPoint
		var avg float64
		var qs []float64
		if err := r.Scan(&p.Bucket, &p.Calls, &p.Errors, &avg, &qs); err != nil {
			return nil, err
		}
		p.AvgMs = avg
		if len(qs) == 3 {
			p.P50Ms, p.P95Ms, p.P99Ms = qs[0]/1e6, qs[1]/1e6, qs[2]/1e6
		}
		trendPointOf(&p, outboundPathRawStepSec)
		out = append(out, p)
	}
	return out, r.Err()
}
