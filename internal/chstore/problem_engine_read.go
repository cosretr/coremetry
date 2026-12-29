package chstore

// problem_engine_read.go — Problem motoru v2'nin ml_events okumaları
// (docs/anomaly/problem-motoru-v2.md §4.2, §8 D4). Salt okuma.

import (
	"context"
	"fmt"
	"time"
)

const (
	problemEngineMLMax   = 5000
	problemEngineOpenFor = 3 * time.Hour
	problemEngineClosed  = 15 * time.Minute
)

// problemEngineMLSQL — SAF: açık olaylar + yeni kapananlar.
//
// Kapananlar YAZIM anıyla (version) süzülür, last_seen ile değil: kayıtçı
// kapanış satırında last_seen'i olayın son görüldüğü ana bırakır (3 kaçırılan
// tik sonra yazılır), yani last_seen'e bakan 15 dakikalık pencere kapanışların
// neredeyse hepsini kaçırırdı. window_sec, sahibi susmuş açık satırı
// (MLEventOpen) ayırmak için okunur.
func problemEngineMLSQL(now time.Time, limit int) (string, []any) {
	return `
		SELECT id, detector, signal, stage, service, pod, code, started_at, last_seen,
		       window_sec, baseline, observed, direction, evidence
		FROM ml_events FINAL
		WHERE last_seen >= toDateTime64(?, 9, 'UTC')
		  AND (stage != 'closed' OR version >= ?)
		ORDER BY id
		LIMIT ?
		SETTINGS max_execution_time = 5`,
		[]any{chDateTime64Arg(now.Add(-problemEngineOpenFor)), uint64(now.Add(-problemEngineClosed).UnixNano()), limit + 1}
}

// ProblemEngineMLEvents — açık olaylar ve son 15 dakikada kapananlar.
// truncated: limit doldu, dönen küme eksik.
func (s *Store) ProblemEngineMLEvents(ctx context.Context, now time.Time, limit int) (rows []MLEvent, truncated bool, err error) {
	if limit <= 0 || limit > problemEngineMLMax {
		limit = problemEngineMLMax
	}
	sql, args := problemEngineMLSQL(now, limit)
	rs, err := s.conn.Query(ctx, sql, args...)
	if err != nil {
		return nil, false, fmt.Errorf("problem motoru ml_events: %w", err)
	}
	defer rs.Close()
	for rs.Next() {
		var e MLEvent
		var st, ls time.Time
		if err := rs.Scan(&e.ID, &e.Detector, &e.Signal, &e.Stage, &e.Service, &e.Pod, &e.Code, &st, &ls,
			&e.WindowSec, &e.Baseline, &e.Observed, &e.Direction, &e.Evidence); err != nil {
			return nil, false, err
		}
		e.StartedAt, e.LastSeen = st.UnixNano(), ls.UnixNano()
		rows = append(rows, e)
	}
	if err := rs.Err(); err != nil {
		return nil, false, err
	}
	if len(rows) > limit {
		return rows[:limit], true, nil
	}
	return rows, false, nil
}

// problemEngineCountsSQL — SAF: dayStart'tan beri başlayan olay sayısı,
// dedektör başına (günlük tavan da başlayan olayı sayar).
func problemEngineCountsSQL() string {
	return `
		SELECT detector, count() AS n
		FROM ml_events FINAL
		WHERE started_at >= toDateTime64(?, 9, 'UTC')
		GROUP BY detector
		ORDER BY detector
		LIMIT 200
		SETTINGS max_execution_time = 5`
}

// ProblemEngineDetectorCounts — dedektör → o gün başlayan olay sayısı.
func (s *Store) ProblemEngineDetectorCounts(ctx context.Context, dayStart time.Time) (map[string]int, error) {
	rs, err := s.conn.Query(ctx, problemEngineCountsSQL(), chDateTime64Arg(dayStart))
	if err != nil {
		return nil, fmt.Errorf("problem motoru dedektör sayımı: %w", err)
	}
	defer rs.Close()
	out := map[string]int{}
	for rs.Next() {
		var d string
		var n uint64
		if err := rs.Scan(&d, &n); err != nil {
			return nil, err
		}
		out[d] = int(n)
	}
	return out, rs.Err()
}
