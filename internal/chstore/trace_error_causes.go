package chstore

// trace_error_causes.go — hatalı trace'lerin NEDENİ, nedene göre sayılı.
// Endpoint kartı en yavaş iki örneği açıyordu; ikisi de "insufficient funds"
// çıkınca bütün hatalar iş reddi sanıldı, oysa %43'ü "cassette jam" idi. Giriş
// span'inin mesajı çoğu zaman boştur: neden, hatalı çocuğu olmayan en derin
// hatalı span'dir.

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"
)

const traceErrorCauseMaxRows = 2000

// TraceErrorCause — aynı nedenle düşen trace'ler.
type TraceErrorCause struct {
	Service string `json:"service"`
	Name    string `json:"name"`
	Message string `json:"message,omitempty"`
	Traces  int    `json:"traces"`
	TraceID string `json:"traceId"` // örnek
}

type traceErrorSpan struct {
	TraceID, SpanID, ParentID, Service, Name, Message string
	StartNs                                           int64
}

// TraceErrorCauses — ids ≤50; idx_trace bloom + zaman sınırı + LIMIT. read:
// hatalı span'i bulunan trace sayısı.
func (s *Store) TraceErrorCauses(ctx context.Context, ids []string, from, to time.Time) (causes []TraceErrorCause, read int, err error) {
	if len(ids) == 0 {
		return nil, 0, nil
	}
	ids = ids[:min(len(ids), spansByTraceMaxIDs)]
	args := []any{from, to}
	for _, id := range ids {
		args = append(args, id)
	}
	rows, err := s.telemetryReadConn().Query(ctx, traceErrorCausesSQL(len(ids)), args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var all []traceErrorSpan
	for rows.Next() {
		var r traceErrorSpan
		if err := rows.Scan(&r.TraceID, &r.SpanID, &r.ParentID, &r.Service, &r.Name, &r.Message, &r.StartNs); err != nil {
			return nil, 0, err
		}
		all = append(all, r)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	causes, read = foldTraceErrorCauses(all)
	return causes, read, nil
}

func traceErrorCausesSQL(n int) string {
	return fmt.Sprintf(`
		SELECT trace_id, span_id, parent_id, service_name, name, substring(status_msg, 1, 300), toUnixTimestamp64Nano(time)
		FROM spans
		WHERE time >= ? AND time <= ?
		  AND trace_id IN (%s)
		  AND status_code = 'error'
		ORDER BY trace_id, time
		LIMIT %d
		SETTINGS max_execution_time = 5`, strings.TrimSuffix(strings.Repeat("?,", n), ","), traceErrorCauseMaxRows)
}

// foldTraceErrorCauses — SAF: trace başına tek neden. Hatalı çocuğu olmayan
// hatalı span'lerden mesajı dolu ve en geç başlayan; çok trace'li neden önce.
func foldTraceErrorCauses(rows []traceErrorSpan) ([]TraceErrorCause, int) {
	hasErrChild := map[string]bool{}
	for _, r := range rows {
		hasErrChild[r.TraceID+"/"+r.ParentID] = true
	}
	pick := map[string]traceErrorSpan{}
	better := func(a, b traceErrorSpan) bool { // a, b'den iyi neden mi
		if la, lb := !hasErrChild[a.TraceID+"/"+a.SpanID], !hasErrChild[b.TraceID+"/"+b.SpanID]; la != lb {
			return la
		}
		if ma, mb := a.Message != "", b.Message != ""; ma != mb {
			return ma
		}
		return a.StartNs > b.StartNs
	}
	for _, r := range rows {
		if cur, ok := pick[r.TraceID]; !ok || better(r, cur) {
			pick[r.TraceID] = r
		}
	}
	agg := map[string]*TraceErrorCause{}
	for _, r := range pick {
		k := r.Service + "\x00" + r.Name + "\x00" + r.Message
		c := agg[k]
		if c == nil {
			c = &TraceErrorCause{Service: r.Service, Name: r.Name, Message: r.Message, TraceID: r.TraceID}
			agg[k] = c
		}
		c.Traces++
		c.TraceID = min(c.TraceID, r.TraceID)
	}
	out := make([]TraceErrorCause, 0, len(agg))
	for _, c := range agg {
		out = append(out, *c)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Traces != out[j].Traces {
			return out[i].Traces > out[j].Traces
		}
		return out[i].Service+out[i].Name+out[i].Message < out[j].Service+out[j].Name+out[j].Message
	})
	return out, len(pick)
}
