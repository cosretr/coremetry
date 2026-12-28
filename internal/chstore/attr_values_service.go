package chstore

// attr_values_service.go — seçili servisin öznitelik değerleri (Explore süzgeç
// önerileri; operatör 2026-12-27: "önerileri servise bağla").
//
// Süzgeç ve bölmeyle aynı çözücü (groupKeyExpr): önerilen değer, seçilince
// koşacak ifadeden okunur. Servis spans'in birincil anahtarının ilk kolonu,
// yani okuma o servisin satırlarında kalır. İki sınır: süzgeçten geçen en çok
// 200.000 span örneklenir ve en çok 20 milyon satır okunur; tavan dolunca
// hata değil, o ana kadar görülen değerler döner.

import (
	"context"
	"fmt"
	"time"
)

const (
	attrValuesServiceSample  = 200_000
	attrValuesServiceMaxRead = 20_000_000
)

// AttrValueCount — bir öznitelik değeri ve örneklemdeki sayısı.
type AttrValueCount struct {
	Value string `json:"value"`
	Count uint64 `json:"count"`
}

// AttrWindow — mutlak pencere (From/To) ya da From sıfırsa "son Since".
type AttrWindow struct {
	From, To time.Time
	Since    time.Duration
}

// serviceAttrValuesSQL — SAF. like boşsa arama yok; doluysa ILIKE örneklemden
// ÖNCE süzer, uzun kuyruktaki değer de bulunur.
func serviceAttrValuesSQL(service, key, like string, w AttrWindow, limit int, hasOpGroup bool) (string, []any) {
	expr, exprArgs := groupKeyExpr(key, hasOpGroup)
	args := append([]any{}, exprArgs...)
	args = append(args, service)
	when := "time >= now() - toIntervalSecond(?)"
	if !w.From.IsZero() && !w.To.IsZero() {
		when = "time >= ? AND time <= ?"
		args = append(args, w.From, w.To)
	} else {
		args = append(args, int64(w.Since.Seconds()))
	}
	search := ""
	if like != "" {
		search = " AND v ILIKE ?"
		args = append(args, like)
	}
	return fmt.Sprintf(`
		SELECT v, count() AS c FROM (
		    SELECT %s AS v
		    FROM spans
		    WHERE service_name = ? AND %s AND v != ''%s
		    LIMIT %d
		)
		GROUP BY v
		ORDER BY c DESC, v
		LIMIT ?
		SETTINGS max_execution_time = 10, max_rows_to_read = %d, read_overflow_mode = 'break'`,
		expr, when, search, attrValuesServiceSample, attrValuesServiceMaxRead), append(args, limit)
}

// ServiceAttrValues — servisin bu pencerede taşıdığı değerler, sık olan önce.
func (s *Store) ServiceAttrValues(ctx context.Context, service, key, like string, w AttrWindow, limit int) ([]AttrValueCount, error) {
	sql, args := serviceAttrValuesSQL(service, key, like, w, limit, s.hasOpGroupCol)
	rows, err := s.telemetryReadConn().Query(ctx, sql, args...)
	if err != nil {
		return nil, fmt.Errorf("service attr values: %w", err)
	}
	defer rows.Close()
	out := []AttrValueCount{}
	for rows.Next() {
		var r AttrValueCount
		if err := rows.Scan(&r.Value, &r.Count); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
