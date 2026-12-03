package chstore

// cosre_loop_health.go — v0.10.2532 (chat-improvement audit dilim 1): döngü
// sağlığı panelinin İKİ okuması (api ai_loop_health.go). Yeni tablo / kolon
// YOK: loop_stop künyesi cosre_signals'ta (ORDER BY (created_at, kind) —
// zaman aralığı + tür süzgeci birincil anahtarı kullanır), doğrulayıcı
// sayaçları cosre_interactions.verify kolonunda (≤ ~200 B; blocks gibi büyük
// kolonlar seçilmez). Tur başına bir satır: prod'da haftada binler
// mertebesi; yine de zaman sınırlı + LIMIT + max_execution_time, en yeni
// satırlar önce (LIMIT taşarsa son günler kalır, çağıran truncated der).
// Ayrıştırma Go'da, SAF (cosrelearn.AggregateLoopHealth) — künye biçimi tek
// yerde kalsın, CH'de regex kopyası olmasın.

import (
	"context"
	"time"
)

// cosreLoopStopDetailsSQL — bind: from, to (DateTime64(3)), limit.
const cosreLoopStopDetailsSQL = `SELECT created_at, detail
		FROM cosre_signals
		WHERE created_at >= toDateTime64(?, 3, 'UTC')
		  AND created_at <  toDateTime64(?, 3, 'UTC')
		  AND kind = 'loop_stop'
		ORDER BY created_at DESC
		LIMIT ?
		SETTINGS max_execution_time = 15`

// CosreLoopStopDetails — penceredeki loop_stop satırları (en yeni önce).
func (s *Store) CosreLoopStopDetails(ctx context.Context, from, to time.Time, limit int) ([]CosreSignal, error) {
	rows, err := s.conn.Query(ctx, cosreLoopStopDetailsSQL, chDateTime64Arg(from), chDateTime64Arg(to), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []CosreSignal
	for rows.Next() {
		var g CosreSignal
		if err := rows.Scan(&g.CreatedAt, &g.Detail); err != nil {
			return nil, err
		}
		g.Kind = "loop_stop"
		out = append(out, g)
	}
	return out, rows.Err()
}

// cosreScopeCheckDetailsSQL — v0.10.2533: tur başına kapsam sayacı
// (scope_check; cosrelearn/scope_check.go). bind: from, to, limit.
const cosreScopeCheckDetailsSQL = `SELECT created_at, detail
		FROM cosre_signals
		WHERE created_at >= toDateTime64(?, 3, 'UTC')
		  AND created_at <  toDateTime64(?, 3, 'UTC')
		  AND kind = 'scope_check'
		ORDER BY created_at DESC
		LIMIT ?
		SETTINGS max_execution_time = 15`

// CosreScopeCheckDetails — penceredeki scope_check satırları (en yeni önce).
func (s *Store) CosreScopeCheckDetails(ctx context.Context, from, to time.Time, limit int) ([]CosreSignal, error) {
	rows, err := s.conn.Query(ctx, cosreScopeCheckDetailsSQL, chDateTime64Arg(from), chDateTime64Arg(to), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []CosreSignal
	for rows.Next() {
		var g CosreSignal
		if err := rows.Scan(&g.CreatedAt, &g.Detail); err != nil {
			return nil, err
		}
		g.Kind = "scope_check"
		out = append(out, g)
	}
	return out, rows.Err()
}

// cosreVerifyCountsSQL — pencerenin tur sayısı ve doğrulayıcının koştuğu tur.
const cosreVerifyCountsSQL = `SELECT count(), countIf(verify != '')
		FROM cosre_interactions
		WHERE created_at >= toDateTime64(?, 3, 'UTC')
		  AND created_at <  toDateTime64(?, 3, 'UTC')
		LIMIT 1
		SETTINGS max_execution_time = 10`

// cosreVerifyCompactsSQL — bind: from, to, limit. Yalnız dolu verify.
const cosreVerifyCompactsSQL = `SELECT verify
		FROM cosre_interactions
		WHERE created_at >= toDateTime64(?, 3, 'UTC')
		  AND created_at <  toDateTime64(?, 3, 'UTC')
		  AND verify != ''
		ORDER BY created_at DESC
		LIMIT ?
		SETTINGS max_execution_time = 15`

// CosreVerifyCompacts — penceredeki tur sayısı, verify dolu tur sayısı ve
// (en yeni önce, en çok limit) verify değerleri. ok=false: kolon yok
// (iki-boot sözleşmesi; probe CosreInteractionsVerifyCol).
func (s *Store) CosreVerifyCompacts(ctx context.Context, from, to time.Time, limit int) (turns, verified uint64, compacts []string, ok bool, err error) {
	if !CosreInteractionsVerifyCol() {
		return 0, 0, nil, false, nil
	}
	if err = s.conn.QueryRow(ctx, cosreVerifyCountsSQL, chDateTime64Arg(from), chDateTime64Arg(to)).Scan(&turns, &verified); err != nil {
		return 0, 0, nil, false, err
	}
	rows, err := s.conn.Query(ctx, cosreVerifyCompactsSQL, chDateTime64Arg(from), chDateTime64Arg(to), limit)
	if err != nil {
		return 0, 0, nil, false, err
	}
	defer rows.Close()
	for rows.Next() {
		var v string
		if err = rows.Scan(&v); err != nil {
			return 0, 0, nil, false, err
		}
		compacts = append(compacts, v)
	}
	return turns, verified, compacts, true, rows.Err()
}
