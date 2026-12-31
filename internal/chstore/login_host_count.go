package chstore

import (
	"context"
	"time"

	"github.com/cilcenk/coremetry/internal/entity"
)

// login_host_count.go — giriş sayfasının alt satırındaki host sayısı
// (operatör 2026-12-31: "Hosts sayısı da yazabilir"). Yalnız ADET; ad okunmaz.

// loginHostCountSQL — şu an geçerli node'lar + K8s dışı host'lar, varlık
// modelinden (/hosts listesi pod'ları da satır yapar, burada sayılmaz). İki
// türde de kayıtlı makine bir kez; aynı adlı node iki kümede iki makinedir.
func loginHostCountSQL(valid string) string {
	return `
		SELECT toUInt64(sum(greatest(nodes, 1)))
		FROM (
			SELECT lower(name) AS n, countIf(entity_type = '` + entity.TypeNode + `') AS nodes
			FROM entities FINAL
			WHERE entity_type IN ('` + entity.TypeNode + `', '` + entity.TypeHost + `') AND name != '' AND ` + valid + `
			GROUP BY n
		)
		LIMIT 1
		SETTINGS max_execution_time = 5`
}

// CountLoginHosts — bilinen sunucu sayısı; varlık katmanı boşsa 0.
func (s *Store) CountLoginHosts(ctx context.Context) (uint64, error) {
	valid, args := entityValidAtSQL(time.Now())
	var n uint64
	if err := s.conn.QueryRow(ctx, loginHostCountSQL(valid), args...).Scan(&n); err != nil {
		return 0, err
	}
	return n, nil
}
