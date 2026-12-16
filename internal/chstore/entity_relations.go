package chstore

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/entity"
)

// entity_relations.go — v0.10.2232 (Entity S2): kalıcı köprü okuması
// (serves, same_as). entity_relations ORDER BY (rel_type, cluster_id,
// parent_id, …): rel_type öneki; child yönü idx_child bloom süzgecinden.
// Sınırlı: uç sayısı ≤ entityRelationsMaxIDs, LIMIT, max_execution_time,
// last_seen alt sınırı (açık satır günde bir tazelenir — entityOpenLookback).

const entityRelationsMaxIDs = 500

// entityRelationsSQL — SAF; byChild: uçlar child_id'de mi.
func entityRelationsSQL(byChild bool, at time.Time, limit int) (string, []any) {
	col := "parent_id"
	if byChild {
		col = "child_id"
	}
	v, vargs := entityValidAtSQL(at)
	return `
		SELECT rel_type, cluster_id, parent_id, child_id, source
		FROM entity_relations FINAL
		WHERE rel_type = ? AND ` + col + ` IN (?) AND ` + v + ` AND last_seen >= ?
		ORDER BY parent_id, child_id
		LIMIT ` + strconv.Itoa(limit) + `
		SETTINGS max_execution_time = 10`, vargs
}

// EntityRelationsFor — rel tipindeki geçerli kenarlar (at sıfır = açık);
// ids parent (byChild=false) ya da child uçları. limit 1..5000.
func (s *Store) EntityRelationsFor(ctx context.Context, rel string, ids []string, byChild bool, at time.Time, limit int) ([]entity.Relation, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	if len(ids) > entityRelationsMaxIDs {
		ids = ids[:entityRelationsMaxIDs]
	}
	if limit <= 0 || limit > 5000 {
		limit = 5000
	}
	sql, vargs := entityRelationsSQL(byChild, at, limit)
	floor := time.Now()
	if !at.IsZero() {
		floor = at
	}
	args := append([]any{rel, ids}, vargs...)
	args = append(args, floor.Add(-entityOpenLookback))
	rows, err := s.conn.Query(ctx, sql, args...)
	if err != nil {
		return nil, fmt.Errorf("entity relations %s: %w", rel, err)
	}
	defer rows.Close()
	var out []entity.Relation
	for rows.Next() {
		var r entity.Relation
		if err := rows.Scan(&r.Type, &r.ClusterID, &r.ParentID, &r.ChildID, &r.Source); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// entityOpenServesMax — kapsama dilim 1: açık serves satırı ≈ iş yükü sayısı
// (birkaç bin); tavan fleet başına.
const entityOpenServesMax = 50_000

// entityOpenServesSQL — SAF. Kapsama haritası dilim 1 (docs/specs/
// coverage-map-spec.md): cluster'ların AÇIK wl→svc kenarları + son görülme.
// rel_type + cluster_id ORDER BY öneki (tarama dar); last_seen alt sınırı
// zaman sınırı (entityOpenLookback); LIMIT + max_execution_time.
func entityOpenServesSQL(limit int) string {
	return `
		SELECT parent_id, child_id, source, last_seen
		FROM entity_relations FINAL
		WHERE rel_type = ? AND cluster_id IN (?) AND valid_to = toDateTime(0) AND last_seen >= ?
		ORDER BY parent_id, child_id
		LIMIT ` + strconv.Itoa(limit) + `
		SETTINGS max_execution_time = 5`
}

// EntityOpenServes — cids cluster'larının açık serves kenarları (wl→svc).
// limit 1..entityOpenServesMax.
func (s *Store) EntityOpenServes(ctx context.Context, cids []string, limit int) ([]entity.ServeEdge, error) {
	if len(cids) == 0 {
		return nil, nil
	}
	if limit <= 0 || limit > entityOpenServesMax {
		limit = entityOpenServesMax
	}
	rows, err := s.conn.Query(ctx, entityOpenServesSQL(limit), entity.RelServes, cids, time.Now().Add(-entityOpenLookback))
	if err != nil {
		return nil, fmt.Errorf("entity open serves: %w", err)
	}
	defer rows.Close()
	var out []entity.ServeEdge
	for rows.Next() {
		var e entity.ServeEdge
		if err := rows.Scan(&e.Workload, &e.Service, &e.Source, &e.LastSeen); err != nil {
			return nil, err
		}
		e.Service = strings.TrimPrefix(e.Service, "svc:")
		out = append(out, e)
	}
	return out, rows.Err()
}
