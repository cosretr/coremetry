package chstore

// service_places.go — cluster × namespace başına trafik gönderen servis sayısı
// (entity_seen_5m; maliyet: service_namespace_membership.go). Gün partition'ı
// budar; ham spans okunmaz.

import (
	"context"
	"fmt"
	"time"
)

// servicePlacesLimit — satır = farklı (cluster, namespace).
const servicePlacesLimit = 200

// ServicePlace — bir cluster'ın bir namespace'i. Names: en çok 5 örnek ad.
type ServicePlace struct {
	Cluster, Namespace string
	Services           uint64
	Names              []string
}

func servicePlacesSQL(from, to time.Time) (string, []any) {
	return fmt.Sprintf(`SELECT cluster, k8s_namespace, uniqExact(service_name) AS n,
		       arraySort(groupUniqArray(5)(service_name)) AS names
		FROM entity_seen_5m
		WHERE time_bucket >= toStartOfFiveMinute(?) AND time_bucket <= ?
		GROUP BY cluster, k8s_namespace
		ORDER BY n DESC, cluster, k8s_namespace
		LIMIT %d
		SETTINGS max_execution_time = 10`, servicePlacesLimit+1), []any{from, to}
}

// ServicePlaces — pencerede servislerin çalıştığı yerler; truncated: tavan doldu.
func (s *Store) ServicePlaces(ctx context.Context, from, to time.Time) (out []ServicePlace, truncated bool, err error) {
	sql, args := servicePlacesSQL(from, to)
	rows, err := s.conn.Query(ctx, sql, args...)
	if err != nil {
		return nil, false, fmt.Errorf("service places: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var p ServicePlace
		if err := rows.Scan(&p.Cluster, &p.Namespace, &p.Services, &p.Names); err != nil {
			return nil, false, err
		}
		out = append(out, p)
	}
	if len(out) > servicePlacesLimit {
		out, truncated = out[:servicePlacesLimit], true
	}
	return out, truncated, rows.Err()
}
