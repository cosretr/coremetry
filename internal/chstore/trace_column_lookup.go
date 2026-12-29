package chstore

// trace_column_lookup.go — v1.0.2 — Operator-reported: servis seçiliyken
// FUNCTION_CODE sütununda değer görünüyor, başlık süzgeci "aramaya uyan değer
// yok" diyor. Hücre değeri trace'in HERHANGİ bir span'inden okunur
// (TraceExtras); süzgeç listesi yalnız seçili servisin süzgeçten geçen
// span'lerine bakıyordu, kodu ise başka servisin span'i taşıyor.
//
// Burada değer hücreyle AYNI okuyucudan gelir: kapsama uyan en yeni
// traceColLookupTraces trace'in kimliği, sonra TraceExtras. Okunan zaman
// aralığı o trace'lerin kendi aralığıdır; yoğun serviste dar kalır. Tavan
// dolarsa kapsamın kendi sayımı da eklenir ve satırlar Sampled işaretlenir.

import (
	"context"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	traceColLookupTraces = 500
	// traceColLookupSlack — servisin ilk span'inden önce başlayan üst span'ler.
	traceColLookupSlack = 5 * time.Minute
)

// traceColumnNeedsLookup — SAF: listenin "servis + özel attribute çipi" kuralı
// (splitServiceChips) bu sütuna çip olarak uygulanır mı? Aynı kapı: gösterilen
// değer seçilince listenin de bulacağı değerdir.
func traceColumnNeedsLookup(f TraceColumnValuesFilter) bool {
	if f.Column != "attr" || !traceScopedChipKey(f.Key) {
		return false
	}
	sc := f.Scope
	if sc.FilterRoot != nil && !sc.FilterRoot.isFlatAnd() {
		return false
	}
	_, _, ok := splitServiceChips(TraceFilter{Service: sc.Service, From: sc.From, To: sc.To,
		Filters: []FilterExpr{{Key: f.Key, Op: "=", Values: []string{"x"}}}})
	return ok
}

// traceColumnLookupIDsSQL — SAF: kapsama uyan en yeni trace'ler.
func traceColumnLookupIDsSQL(f TraceColumnValuesFilter, clusterExpr string) (string, []any) {
	wc, having, innerArgs := aggregateInnerWhere(f.Scope, clusterExpr)
	if f.Scope.MinMs > 0 {
		wc.add("duration >= ?", int64(f.Scope.MinMs*1e6))
	}
	if f.Scope.MaxMs > 0 {
		wc.add("duration <= ?", int64(f.Scope.MaxMs*1e6))
	}
	sql := `
		SELECT trace_id, min(time) AS trace_start, max(time) AS trace_last
		FROM spans ` + wc.sql() + `
		GROUP BY trace_id
		HAVING trace_id != ''` + having + `
		ORDER BY trace_start DESC
		LIMIT ` + strconv.Itoa(traceColLookupTraces) + `
		SETTINGS max_execution_time = 15, max_threads = 8`
	return sql, append(append([]any{}, wc.args...), innerArgs...)
}

// likeMatcher — SAF: traceColLike deseninin (ILIKE) Go karşılığı; boş = hepsi.
func likeMatcher(like string) func(string) bool {
	if like == "" {
		return func(string) bool { return true }
	}
	var b strings.Builder
	b.WriteString(`(?is)^`)
	for _, r := range like {
		switch r {
		case '%':
			b.WriteString(`.*`)
		case '_':
			b.WriteString(`.`)
		default:
			b.WriteString(regexp.QuoteMeta(string(r)))
		}
	}
	return regexp.MustCompile(b.String() + `$`).MatchString
}

// mergeTraceColumnValues — SAF: iki sayım aynı trace'leri sayabilir, toplanmaz;
// değer başına büyük olan kalır. Sonuç örneklemdir.
func mergeTraceColumnValues(a, b []TraceColumnValue) []TraceColumnValue {
	best := map[string]uint64{}
	for _, l := range [][]TraceColumnValue{a, b} {
		for _, v := range l {
			best[v.Value] = max(best[v.Value], v.Count)
		}
	}
	out := make([]TraceColumnValue, 0, len(best))
	for v, c := range best {
		out = append(out, TraceColumnValue{Value: v, Count: c, Sampled: true})
	}
	return out
}

// topTraceColumnValues — SAF: SQL yolunun sırası (sayı azalan, değer artan) + tavan.
func topTraceColumnValues(rows []TraceColumnValue, limit int) []TraceColumnValue {
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].Count != rows[j].Count {
			return rows[i].Count > rows[j].Count
		}
		return rows[i].Value < rows[j].Value
	})
	if n := ClampTraceColValuesLimit(limit); len(rows) > n {
		rows = rows[:n]
	}
	return rows
}

// traceColumnValuesLookup — değer → trace sayısı, hücrenin okuyucusuyla.
// capped: kapsamda tavandan çok trace var, sayım yalnız en yenilerden.
func (s *Store) traceColumnValuesLookup(ctx context.Context, f TraceColumnValuesFilter) ([]TraceColumnValue, bool, error) {
	sql, args := traceColumnLookupIDsSQL(f, s.clusterExpr())
	rows, err := s.telemetryReadConn().Query(ctx, sql, args...)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	var ids []string
	var from, to time.Time
	for rows.Next() {
		var id string
		var first, last time.Time
		if err := rows.Scan(&id, &first, &last); err != nil {
			return nil, false, err
		}
		if len(ids) == 0 || first.Before(from) {
			from = first
		}
		if last.After(to) {
			to = last
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, false, err
	}
	out := []TraceColumnValue{}
	if len(ids) == 0 {
		return out, false, nil
	}
	extras, err := s.TraceExtras(ctx, ids, []string{f.Key}, f.Scope.Service, from.Add(-traceColLookupSlack), to)
	if err != nil {
		return nil, false, err
	}
	match, counts := likeMatcher(traceColLike(f.Q)), map[string]uint64{}
	for _, m := range extras {
		if v := m[f.Key]; v != "" && match(v) {
			counts[v]++
		}
	}
	for v, c := range counts {
		out = append(out, TraceColumnValue{Value: v, Count: c})
	}
	return out, len(ids) >= traceColLookupTraces, nil
}
