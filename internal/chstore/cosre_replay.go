package chstore

// cosre_replay.go — replay dilim 1 (operatör onayı 2026-12-05): başarısız
// turun yeniden koşusu (api cosre_replay.go) için iki okuma.
//
//   - CosreReplayTurns: seçilen turların TAM kaydı — soru, kapsam alanları,
//     araç çağrıları (ad, köken, argüman, sonuç, hata, gerçek boy). Kayıtlı
//     sonuçlar replay'de canlı arka uç yerine döner.
//   - CosreReplayConversations: aynı konuşmaların hafif satırları — önceki
//     turların soru + cevabı (geçmiş) ve dedektörün (cosrelearn.DetectFailedTurns)
//     turun kayıtlı gerekçelerini yeniden çıkarması için gereken alanlar.
//
// Neden ListCosreInteractionsForScoring değil: o okuma pencerenin TÜM
// turlarını metin ve araç çıktısı olmadan çeker; replay ≤ 50 tur için çıktıyı
// ister. Literal IN (?) (≤ 50 kimlik / konuşma), alt sorgu yok (küme kipinde
// GLOBAL derdi yok). Zaman sınırları açık UTC sarmalı (v0.10.2547 ratchet).

import (
	"context"
	"time"
)

const cosreReplayToolCols = `tool_name, tool_origin, tool_args, tool_ok, tool_error, tool_bytes, tool_output`

// cosreReplayTurnsSQL — SAF: tur okuması; kapsam kolonları yalnız bayrakla
// (iki-boot: kolon yoksa okuma onları anmaz). Bind: from, to, ids, limit.
func cosreReplayTurnsSQL(scope bool) string {
	cols := `exchange_id, conversation_id, turn, created_at, user_email, tier, page, service,
		       problem_id, trace_id, exception_id, question, answer, status, error_msg, empty_answer, total_ms, attempt,
		       ` + cosreReplayToolCols
	if scope {
		cols += `, env, range_s, range_to_ms`
	}
	return `SELECT ` + cols + `
		FROM cosre_interactions
		WHERE created_at >= toDateTime64(?, 3, 'UTC')
		  AND created_at <  toDateTime64(?, 3, 'UTC')
		  AND exchange_id IN (?)
		ORDER BY created_at
		LIMIT ?
		SETTINGS max_execution_time = 10`
}

// cosreReplayConvSQL — konuşmaların hafif satırları (çıktı yok). Bind: from,
// to, conversation ids, limit.
const cosreReplayConvSQL = `SELECT exchange_id, conversation_id, turn, created_at, user_email, tier,
		       question, answer, status, error_msg, empty_answer, total_ms, attempt,
		       tool_name, tool_ok, tool_error
		FROM cosre_interactions
		WHERE created_at >= toDateTime64(?, 3, 'UTC')
		  AND created_at <  toDateTime64(?, 3, 'UTC')
		  AND conversation_id IN (?)
		ORDER BY created_at
		LIMIT ?
		SETTINGS max_execution_time = 10`

// cosreReplayConvRowsMax — konuşma okumasının satır tavanı (50 konuşma × uzun sohbet).
const cosreReplayConvRowsMax = 5000

// cosreReplayToolsOf — SAF: paralel tool dizileri → CosreTool (kısa dizi
// eksik alanı sıfır bırakır).
func cosreReplayToolsOf(names, origins, args []string, oks []uint8, errs []string, bytes []uint32, outs []string) []CosreTool {
	out := make([]CosreTool, len(names))
	for i, n := range names {
		t := CosreTool{Name: n}
		if i < len(origins) {
			t.Origin = origins[i]
		}
		if i < len(args) {
			t.Args = args[i]
		}
		if i < len(oks) {
			t.OK = oks[i] == 1
		}
		if i < len(errs) {
			t.Error = errs[i]
		}
		if i < len(bytes) {
			t.Bytes = bytes[i]
		}
		if i < len(outs) {
			t.Output = outs[i]
		}
		out[i] = t
	}
	return out
}

// CosreReplayTurns — seçilen turların tam kaydı (aynı kimlikte birden çok
// satır varsa hepsi; çağıran ilkini alır).
func (s *Store) CosreReplayTurns(ctx context.Context, ids []string, from, to time.Time) ([]CosreInteraction, error) {
	if s == nil || len(ids) == 0 || !to.After(from) {
		return nil, nil
	}
	scope := CosreInteractionsScopeCol()
	rows, err := s.conn.Query(ctx, cosreReplayTurnsSQL(scope), chDateTime64Arg(from), chDateTime64Arg(to), ids, len(ids)*2)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []CosreInteraction
	for rows.Next() {
		var r CosreInteraction
		var names, origins, args, errs, outs []string
		var oks []uint8
		var bytes []uint32
		var empty uint8
		dest := []any{&r.ExchangeID, &r.ConversationID, &r.Turn, &r.CreatedAt, &r.UserEmail, &r.Tier, &r.Page, &r.Service,
			&r.ProblemID, &r.TraceID, &r.ExceptionID, &r.Question, &r.Answer, &r.Status, &r.ErrorMsg, &empty, &r.TotalMs, &r.Attempt,
			&names, &origins, &args, &oks, &errs, &bytes, &outs}
		if scope {
			dest = append(dest, &r.Env, &r.RangeS, &r.RangeToMs)
		}
		if err := rows.Scan(dest...); err != nil {
			return nil, err
		}
		r.EmptyAnswer = empty == 1
		r.Tools = cosreReplayToolsOf(names, origins, args, oks, errs, bytes, outs)
		out = append(out, r)
	}
	return out, rows.Err()
}

// CosreReplayConversations — konuşmaların hafif satırları (zaman sırasıyla).
func (s *Store) CosreReplayConversations(ctx context.Context, convIDs []string, from, to time.Time) ([]CosreInteraction, error) {
	if s == nil || len(convIDs) == 0 || !to.After(from) {
		return nil, nil
	}
	rows, err := s.conn.Query(ctx, cosreReplayConvSQL, chDateTime64Arg(from), chDateTime64Arg(to), convIDs, cosreReplayConvRowsMax)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []CosreInteraction
	for rows.Next() {
		var r CosreInteraction
		var names, errs []string
		var oks []uint8
		var empty uint8
		if err := rows.Scan(&r.ExchangeID, &r.ConversationID, &r.Turn, &r.CreatedAt, &r.UserEmail, &r.Tier,
			&r.Question, &r.Answer, &r.Status, &r.ErrorMsg, &empty, &r.TotalMs, &r.Attempt,
			&names, &oks, &errs); err != nil {
			return nil, err
		}
		r.EmptyAnswer = empty == 1
		r.Tools = cosreReplayToolsOf(names, nil, nil, oks, errs, nil, nil)
		out = append(out, r)
	}
	return out, rows.Err()
}

// cosreReplayNoisePoolSQL — replay dilim 2 (v0.10.2581): gürültü havuzu —
// penceredeki araç çağrılı turların kayıtlı sonuçları (yalnız ad, durum,
// çıktı). Sıra toplam (created_at, exchange_id): aynı pencere aynı havuzu
// verir, sabit tohumla seçim tekrarlanabilir. Bind: from, to, limit.
const cosreReplayNoisePoolSQL = `SELECT exchange_id, conversation_id, created_at, tool_name, tool_ok, tool_error, tool_output
		FROM cosre_interactions
		WHERE created_at >= toDateTime64(?, 3, 'UTC')
		  AND created_at <  toDateTime64(?, 3, 'UTC')
		  AND notEmpty(tool_name)
		ORDER BY created_at DESC, exchange_id
		LIMIT ?
		SETTINGS max_execution_time = 10`

// CosreReplayNoisePool — gürültü havuzunun satırları (en yeni önce, ≤ limit).
func (s *Store) CosreReplayNoisePool(ctx context.Context, from, to time.Time, limit int) ([]CosreInteraction, error) {
	if s == nil || limit <= 0 || !to.After(from) {
		return nil, nil
	}
	rows, err := s.conn.Query(ctx, cosreReplayNoisePoolSQL, chDateTime64Arg(from), chDateTime64Arg(to), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []CosreInteraction
	for rows.Next() {
		var r CosreInteraction
		var names, errs, outs []string
		var oks []uint8
		if err := rows.Scan(&r.ExchangeID, &r.ConversationID, &r.CreatedAt, &names, &oks, &errs, &outs); err != nil {
			return nil, err
		}
		r.Tools = cosreReplayToolsOf(names, nil, nil, oks, errs, nil, outs)
		out = append(out, r)
	}
	return out, rows.Err()
}
