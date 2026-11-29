package chstore

// entity_trio.go — v0.10.2498: servis / endpoint / pod yeni görünümü (frontend
// features/entityTrio). Pod sayfasının üst şeridi (istek · hata · süre) için
// pod başına 5 dakikalık seri.
//
// Kaynak: entity_seen_5m (entity_schema.go) — (service_name, cluster,
// k8s_namespace, k8s_pod, time_bucket) × count / countIf(error) / sum(duration).
// Boyut tabloda zaten var; yeni MV / şema YOK, ham spans YOK.
//
// Neden iki adım değil tek sorgu: çağıran (api/entity_trio.go) önce
// EntitySeenForPods ile pod'un servislerini alır, sonra bu okuma
// `service_name IN (?)` ile ORDER BY önekine oturur (servis × cluster × ns ×
// pod budanır); öneksiz pod-yönlü tarama yapılmaz.
//
// Sınırlar (bilinçli, ⓘ panelinde söylenir): sayım span sayısıdır — giriş
// span'i ayrımı yok (pod'un TÜM span'leri), collector örneklemesi
// (hatalar + başarılıların bir kısmı) oranı yukarı çeker; süre ORTALAMA'dır
// (MV yüzdelik taşımaz).

import (
	"context"
	"fmt"
	"time"
)

// PodSeenBucket — pod'un bir 5 dk kovası (servisler toplanmış).
type PodSeenBucket struct {
	Time   time.Time `json:"t"`
	Spans  int64     `json:"spans"`
	Errors int64     `json:"errors"`
	AvgMs  float64   `json:"avgMs"`
}

// podSeenBucketsSQL — SAF: zaman sınırı + LIMIT + max_execution_time.
func podSeenBucketsSQL(withNamespace bool) string {
	where := "service_name IN (?) AND cluster IN (?) AND k8s_pod = ? AND time_bucket >= toStartOfFiveMinute(?) AND time_bucket <= ?"
	if withNamespace {
		// entitySeenForPodsSQL ile aynı kural: namespace basmayan collector satırı da eşleşir.
		where += " AND k8s_namespace IN (?, '')"
	}
	return `SELECT time_bucket,
	       toInt64(countMerge(span_count_state)) AS spans,
	       toInt64(countIfMerge(error_count_state)) AS errors,
	       sumMerge(duration_sum_state) / greatest(countMerge(span_count_state), 1) / 1e6 AS avg_ms
	FROM entity_seen_5m
	WHERE ` + where + `
	GROUP BY time_bucket
	ORDER BY time_bucket
	LIMIT 2000
	SETTINGS max_execution_time = 10`
}

// PodSeenBuckets — pod'un 5 dk serisi; services boşsa boş döner (öneksiz tarama yok).
// clusterValues: cluster'ın span değerleri (varlık cluster kaydından; çağıran çözer).
func (s *Store) PodSeenBuckets(ctx context.Context, services, clusterValues []string, namespace, pod string, from, to time.Time) ([]PodSeenBucket, error) {
	out := []PodSeenBucket{}
	if len(services) == 0 || len(clusterValues) == 0 || pod == "" {
		return out, nil
	}
	if len(services) > 50 {
		services = services[:50]
	}
	args := []any{services, clusterValues, pod, from, to}
	if namespace != "" {
		args = append(args, namespace)
	}
	rows, err := s.conn.Query(ctx, podSeenBucketsSQL(namespace != ""), args...)
	if err != nil {
		return nil, fmt.Errorf("pod seen buckets: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var b PodSeenBucket
		if err := rows.Scan(&b.Time, &b.Spans, &b.Errors, &b.AvgMs); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}
