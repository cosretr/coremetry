package chstore

// problem_engine_export.go — Problem motorunun dışa aktarma okumaları
// (docs/anomaly/problem-motoru-v2.md §7.5). Salt okuma, hepsi tavanlı.

import (
	"context"
	"fmt"
	"time"
)

// EngineSendRecord — "gönderilirdi" ya da gönderim kaydı; alıcı ve kanal adı yok.
type EngineSendRecord struct {
	At        int64  `json:"at"` // unix ns
	ProblemID string `json:"problemId"`
	Kind      string `json:"kind"` // would_send | would_raise | sent | failed
	Channel   string `json:"channel,omitempty"`
}

// engineExportEventsSQL — SAF: dönemle kesişen ml_events satırları, yeniden
// eskiye.
func engineExportEventsSQL(from, to time.Time, limit int) (string, []any) {
	return `
		SELECT id, detector, signal, stage, service, pod, code, started_at, last_seen,
		       window_sec, baseline, observed, direction, evidence
		FROM ml_events FINAL
		WHERE last_seen >= toDateTime64(?, 9, 'UTC') AND started_at < toDateTime64(?, 9, 'UTC')
		ORDER BY last_seen DESC, id
		LIMIT ?
		SETTINGS max_execution_time = 20`,
		[]any{chDateTime64Arg(from), chDateTime64Arg(to), limit + 1}
}

// EngineExportEvents — motorun olay aldığı ml_events satırları; cut: tavan
// doldu, en eskiler yok.
func (s *Store) EngineExportEvents(ctx context.Context, from, to time.Time, limit int) (out []MLEvent, cut bool, err error) {
	q, args := engineExportEventsSQL(from, to, limit)
	rows, err := s.conn.Query(ctx, q, args...)
	if err != nil {
		return nil, false, fmt.Errorf("ml_events: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var e MLEvent
		var st, ls time.Time
		if err := rows.Scan(&e.ID, &e.Detector, &e.Signal, &e.Stage, &e.Service, &e.Pod, &e.Code, &st, &ls,
			&e.WindowSec, &e.Baseline, &e.Observed, &e.Direction, &e.Evidence); err != nil {
			return nil, false, err
		}
		e.StartedAt, e.LastSeen = st.UnixNano(), ls.UnixNano()
		out = append(out, e)
	}
	if len(out) > limit {
		out, cut = out[:limit], true
	}
	return out, cut, rows.Err()
}

// engineExportSendsSQL — SAF: motorun "gönderilirdi" kayıtları ve Problem
// bildirimleri. Alıcı, konu ve metin okunmaz.
func engineExportSendsSQL(from, to time.Time, limit int) (string, []any) {
	return `
		SELECT sent_at, related_id, channel_kind,
		       multiIf(channel_kind = 'policy' AND error = ?, 'would_send',
		               channel_kind = 'policy', 'would_raise',
		               ok = 1, 'sent', 'failed') AS what
		FROM notification_log
		WHERE sent_at >= toDateTime64(?, 9, 'UTC') AND sent_at < toDateTime64(?, 9, 'UTC')
		  AND ((channel_kind = 'policy' AND error IN (?, ?))
		       OR (related_kind = 'problem' AND channel_kind NOT IN ('none', 'unread', 'ignore', 'policy')))
		ORDER BY sent_at DESC
		LIMIT ?
		SETTINGS max_execution_time = 20`,
		[]any{EngineWouldSend, chDateTime64Arg(from), chDateTime64Arg(to), EngineWouldSend, EngineWouldRaise, limit + 1}
}

// EngineExportSends — bildirim kayıtları, yeniden eskiye.
func (s *Store) EngineExportSends(ctx context.Context, from, to time.Time, limit int) (out []EngineSendRecord, cut bool, err error) {
	q, args := engineExportSendsSQL(from, to, limit)
	rows, err := s.conn.Query(ctx, q, args...)
	if err != nil {
		return nil, false, fmt.Errorf("notification_log: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var at time.Time
		var r EngineSendRecord
		if err := rows.Scan(&at, &r.ProblemID, &r.Channel, &r.Kind); err != nil {
			return nil, false, err
		}
		if r.At = at.UnixNano(); r.Channel == "policy" {
			r.Channel = ""
		}
		out = append(out, r)
	}
	if len(out) > limit {
		out, cut = out[:limit], true
	}
	return out, cut, rows.Err()
}
