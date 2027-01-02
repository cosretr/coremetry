package chstore

// trace_error_causes.go — hatalı trace'lerin NEDENİ, nedene göre sayılı.
// Endpoint kartı en yavaş iki örneği açıyordu; ikisi de "insufficient funds"
// çıkınca bütün hatalar iş reddi sanıldı, oysa %43'ü "cassette jam" idi. Giriş
// span'inin mesajı çoğu zaman boştur: neden, sorulan operasyonun hatalı
// span'inden aşağı inen hata zincirinin dibidir. Zincirin dışındaki hata
// (yutulan önbellek hatası, başka kol) neden sayılmaz.

import (
	"context"
	"fmt"
	"slices"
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
	Route                                             string
}

// TraceErrorOp — nedeni sorulan operasyon; boş alan süzmez.
type TraceErrorOp struct {
	Services    []string
	Name, Route string
}

func (o TraceErrorOp) matches(r traceErrorSpan) bool {
	if len(o.Services) > 0 && !slices.Contains(o.Services, r.Service) {
		return false
	}
	return o.Name == "" && o.Route == "" || o.Name != "" && r.Name == o.Name || o.Route != "" && r.Route == o.Route
}

// TraceErrorCauseSet — Read: nedeni okunan trace; Elsewhere: hatası sorulan
// operasyonda değil, başka bir çağrıda olan trace.
type TraceErrorCauseSet struct {
	Causes          []TraceErrorCause
	Read, Elsewhere int
}

// TraceErrorCauses — ids ≤50; idx_trace bloom + zaman sınırı + LIMIT.
func (s *Store) TraceErrorCauses(ctx context.Context, op TraceErrorOp, ids []string, from, to time.Time) (TraceErrorCauseSet, error) {
	if len(ids) == 0 {
		return TraceErrorCauseSet{}, nil
	}
	ids = ids[:min(len(ids), spansByTraceMaxIDs)]
	args := []any{from, to}
	for _, id := range ids {
		args = append(args, id)
	}
	rows, err := s.telemetryReadConn().Query(ctx, traceErrorCausesSQL(len(ids)), args...)
	if err != nil {
		return TraceErrorCauseSet{}, err
	}
	defer rows.Close()
	var all []traceErrorSpan
	for rows.Next() {
		var r traceErrorSpan
		if err := rows.Scan(&r.TraceID, &r.SpanID, &r.ParentID, &r.Service, &r.Name, &r.Message, &r.StartNs, &r.Route); err != nil {
			return TraceErrorCauseSet{}, err
		}
		all = append(all, r)
	}
	if err := rows.Err(); err != nil {
		return TraceErrorCauseSet{}, err
	}
	return foldTraceErrorCauses(all, op), nil
}

func traceErrorCausesSQL(n int) string {
	return fmt.Sprintf(`
		SELECT trace_id, span_id, parent_id, service_name, name, substring(status_msg, 1, 300), toUnixTimestamp64Nano(time), http_route
		FROM spans
		WHERE time >= ? AND time <= ?
		  AND trace_id IN (%s)
		  AND status_code = 'error'
		ORDER BY trace_id, time
		LIMIT %d
		SETTINGS max_execution_time = 5`, strings.TrimSuffix(strings.Repeat("?,", n), ","), traceErrorCauseMaxRows)
}

// foldTraceErrorCauses — SAF: trace başına tek neden; çok trace'li neden önce.
// Zincirin dibinde birden çok ayrı hata varsa hepsi yazılır: hangisinin asıl
// neden olduğu buradan bilinemez (hata sonrası bildirim de düşmüş olabilir).
func foldTraceErrorCauses(rows []traceErrorSpan, op TraceErrorOp) (out TraceErrorCauseSet) {
	byTrace := map[string][]traceErrorSpan{}
	for _, r := range rows {
		byTrace[r.TraceID] = append(byTrace[r.TraceID], r)
	}
	agg := map[string]*TraceErrorCause{}
	for id, spans := range byTrace {
		ends := errorChainEnds(spans, op)
		if len(ends) == 0 {
			out.Elsewhere++
			continue
		}
		out.Read++
		c := TraceErrorCause{Service: ends[0].Service, Name: ends[0].Name, Message: ends[0].Message, TraceID: id}
		for _, e := range ends[1:min(len(ends), 3)] {
			c.Message += fmt.Sprintf("; aynı istekte ayrı hata: %s · %s: %s", e.Service, e.Name, e.Message)
		}
		k := c.Service + "\x00" + c.Name + "\x00" + c.Message
		if agg[k] == nil {
			agg[k] = &c
		}
		agg[k].Traces++
		agg[k].TraceID = min(agg[k].TraceID, id)
	}
	for _, c := range agg {
		out.Causes = append(out.Causes, *c)
	}
	sort.Slice(out.Causes, func(i, j int) bool {
		a, b := out.Causes[i], out.Causes[j]
		if a.Traces != b.Traces {
			return a.Traces > b.Traces
		}
		return a.Service+a.Name+a.Message < b.Service+b.Name+b.Message
	})
	return out
}

// errorChainEnds — SAF: operasyonun hatalı span'inden yalnız hatalı çocuklarla
// inilen uçlar, başlama sırasıyla; aynı hata bir kez. Mesajlı uç varken
// mesajsız uç yazılmaz. Boş = operasyonun kendisi hatalı değil.
func errorChainEnds(spans []traceErrorSpan, op TraceErrorOp) []traceErrorSpan {
	kids := map[string][]traceErrorSpan{}
	for _, r := range spans {
		if r.ParentID != r.SpanID {
			kids[r.ParentID] = append(kids[r.ParentID], r)
		}
	}
	seen := map[string]bool{}
	var ends []traceErrorSpan
	var walk func(r traceErrorSpan)
	walk = func(r traceErrorSpan) {
		if seen[r.SpanID] {
			return
		}
		seen[r.SpanID] = true
		if len(kids[r.SpanID]) == 0 {
			ends = append(ends, r)
		}
		for _, k := range kids[r.SpanID] {
			walk(k)
		}
	}
	for _, r := range spans {
		if op.matches(r) {
			walk(r)
		}
	}
	sort.SliceStable(ends, func(i, j int) bool { return ends[i].StartNs < ends[j].StartNs })
	said := slices.ContainsFunc(ends, func(r traceErrorSpan) bool { return r.Message != "" })
	same := map[string]bool{}
	return slices.DeleteFunc(ends, func(r traceErrorSpan) bool {
		k := r.Service + "\x00" + r.Name + "\x00" + r.Message
		drop := same[k] || said && r.Message == ""
		same[k] = true
		return drop
	})
}
