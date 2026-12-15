package chstore

import (
	"context"
	"fmt"
	"time"

	"github.com/cilcenk/coremetry/internal/entity"
)

// entity_system_hosts.go — Windows ajanı Faz 1 (entity/host_system.go):
// yalnız host metriği basan host'ların aday ve terfi kanıtı okumaları.
// Tek varlık metriği system.memory.usage (hostmetrics memory scraper'ının
// varsayılan açık metriği; durum başına seri). Her iki okuma da zaman
// sınırlı + LIMIT + max_execution_time; kanıt okuması ORDER BY öneki
// (service_name, metric) ile daraltılır, ad listesi ≤ entity.MaxHostProofNames.

// entitySystemHostsLimit — aday okuması satır tavanı ((host, servis) çifti).
const entitySystemHostsLimit = 20_000

// entitySystemHostsSQL — SAF; testte pinli.
var entitySystemHostsSQL = `
		SELECT host_name, service_name, min(time) AS first_seen, max(time) AS last_seen
		FROM metric_points
		WHERE metric = '` + HostSysMemUse + `'
		  AND time >= ? AND time <= ?
		  AND host_name != ''
		GROUP BY host_name, service_name
		LIMIT ` + fmt.Sprint(entitySystemHostsLimit) + `
		SETTINGS max_execution_time = 10`

// EntitySystemHosts — pencerede system.memory.usage basan (host, servis) çiftleri.
func (s *Store) EntitySystemHosts(ctx context.Context, since, until time.Time) ([]entity.SystemHostRow, error) {
	rows, err := s.conn.Query(ctx, entitySystemHostsSQL, since, until)
	if err != nil {
		return nil, fmt.Errorf("entity system hosts: %w", err)
	}
	defer rows.Close()
	var out []entity.SystemHostRow
	for rows.Next() {
		var r entity.SystemHostRow
		if err := rows.Scan(&r.Name, &r.Service, &r.First, &r.Last); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// entitySystemHostProofSQL — SAF; testte pinli. entityHostProofSQL'in
// metric_points karşılığı: since'ten (24 sa + 1 sa) beri ilk / son görülme
// ve hoursFrom'dan sonraki dolu saatlik dilim sayısı.
var entitySystemHostProofSQL = `
		SELECT host_name, min(time) AS first_seen, max(time) AS last_seen,
		       toInt64(uniqExactIf(toStartOfHour(time), time >= ?)) AS hours
		FROM metric_points
		WHERE service_name IN (?) AND metric = '` + HostSysMemUse + `' AND host_name IN (?)
		  AND time >= ? AND time <= now()
		GROUP BY host_name
		LIMIT 1000
		SETTINGS max_execution_time = 10`

// EntitySystemHostProof — metrik kolu adaylarının terfi kanıtı.
func (s *Store) EntitySystemHostProof(ctx context.Context, keys []entity.HostKey, since, hoursFrom time.Time) ([]entity.HostProof, error) {
	names, svcs := hostProofArgs(keys)
	if len(names) == 0 || len(svcs) == 0 {
		return nil, nil
	}
	rows, err := s.conn.Query(ctx, entitySystemHostProofSQL, hoursFrom, svcs, names, since)
	if err != nil {
		return nil, fmt.Errorf("entity system host proof: %w", err)
	}
	defer rows.Close()
	var out []entity.HostProof
	for rows.Next() {
		var p entity.HostProof
		var hours int64
		if err := rows.Scan(&p.Name, &p.FirstSeen, &p.LastSeen, &hours); err != nil {
			return nil, err
		}
		p.Hours = int(hours)
		out = append(out, p)
	}
	return out, rows.Err()
}
