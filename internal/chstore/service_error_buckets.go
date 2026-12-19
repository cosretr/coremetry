package chstore

// service_error_buckets.go — 2026-12-19 (CoSRE hata oranı grafiği): TEK
// servisin 5 dk kova başına span + hatalı span sayısı. Kaynak MV
// (service_summary_5m; ortam verilirse service_env_summary_5m), zaman sınırı
// ServiceWindowRED ile AYNI sözleşme (alt sınır kova başına hizalı, üst `<`),
// LIMIT + max_execution_time. Sayımlar döner (yüzde değil): çağıran pencere
// oranını ServiceWindowRED'in bölmesiyle aynı biçimde (Σhata / Σspan) kurar
// ve kova çizgisini buradan çizer.

import (
	"context"
	"fmt"
	"time"
)

// ErrorBucket — bir 5 dk kova (T = kova başı, unix saniye).
type ErrorBucket struct {
	T      int64  `json:"t"`
	Spans  uint64 `json:"spans"`
	Errors uint64 `json:"errors"`
}

// ErrorBucketsLimit — bir okumada dönen en çok kova (24 saatlik pencere = 288).
const ErrorBucketsLimit = 300

// serviceErrorBucketsSQL — SAF (şekil testi). env=true → service_env_summary_5m
// (bind sırası service, env, from, to); aksi hâlde service_summary_5m.
func serviceErrorBucketsSQL(env bool) string {
	from, where := "service_summary_5m", "service_name = ?"
	if env {
		from, where = "service_env_summary_5m", "service_name = ? AND deploy_env = ?"
	}
	return fmt.Sprintf(`
		SELECT toUnixTimestamp(time_bucket) AS t,
		       countMerge(span_count_state)     AS spans,
		       countIfMerge(error_count_state)  AS errs
		FROM %s
		WHERE %s AND time_bucket >= ? AND time_bucket < ?
		GROUP BY t
		ORDER BY t
		LIMIT %d
		SETTINGS max_execution_time = 10`, from, where, ErrorBucketsLimit)
}

// ServiceErrorBuckets5m — [from, to) penceresinin kovaları (boş kova yok:
// MV satırı olmayan kova dönmez; çağıran "veri yok"u sıfır saymaz). env ""
// → tüm ortamlar.
func (s *Store) ServiceErrorBuckets5m(ctx context.Context, service, env string, from, to time.Time) ([]ErrorBucket, error) {
	mv := "service_summary_5m"
	args := []any{service}
	if env != "" {
		mv = "service_env_summary_5m"
		args = append(args, env)
	}
	args = append(args, alignBucketStart(from), to)
	rows, err := s.telemetryReadConn().Query(ctx, s.weighSQL(serviceErrorBucketsSQL(env != ""), from, mv), args...)
	if err != nil {
		return nil, fmt.Errorf("service error buckets: %w", err)
	}
	defer rows.Close()
	out := make([]ErrorBucket, 0, 64)
	for rows.Next() {
		var t uint32
		var b ErrorBucket
		if err := rows.Scan(&t, &b.Spans, &b.Errors); err != nil {
			return nil, err
		}
		b.T = int64(t)
		out = append(out, b)
	}
	return out, rows.Err()
}
