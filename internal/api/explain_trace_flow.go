package api

// explain_trace_flow.go — v0.10.2511 (zincir biçimi, operatör onaylı düzen
// 2026-11-30): kartın "NE OLDU" bölümü. Satırları KOD üretir — sunucunun
// zaten hesapladığı hata zinciri (tracechain.Of) ya da kritik yol
// (tracechain.CriticalPath) span'lerinden; model satır yazmaz.
//
// Kural: en çok traceFlowMax satır, çağrı sırasıyla (kök önce). Her satır
// "çağıran → çağrılan", işlem / uç, sonuç (HTTP / gRPC kodu ya da durum) ve
// süre. Bir CLIENT span'i ile onun çağrılan taraftaki SERVER span'i tek satır
// olur. Hatanın kaynağı (zincirin ilk halkası) işaretlenir. Hata yoksa satırlar
// kritik yolun kökten en büyük paylı adıma kadarki span'leridir. En büyük paylı
// adım ayrıca Slowest'ta; UI onu yalnız yavaşlık / zaman aşımında ya da pay
// ≥%50 iken gösterir.

import (
	"fmt"
	"strings"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/tracechain"
)

const (
	traceFlowMax      = 5
	traceFlowOpRunes  = 80
	traceFlowSvcRunes = 48
)

// traceEvFlow — NE OLDU satırı (FE TraceEvidenceFlow).
type traceEvFlow struct {
	SpanID    string  `json:"spanId"`
	From      string  `json:"from,omitempty"` // çağıran servis ("" = dış istemci)
	To        string  `json:"to,omitempty"`   // çağrılan servis / host ("" = aynı servisin iç adımı)
	Op        string  `json:"op"`             // işlem / uç
	Result    string  `json:"result"`         // "HTTP 500" | "gRPC 14" | "hata" | "OK"
	Failed    bool    `json:"failed"`
	DurMs     float64 `json:"durMs"`
	ErrOrigin bool    `json:"errOrigin,omitempty"` // hatanın kaynağı
	Skip      int     `json:"skip,omitempty"`      // bu satırdan önce atlanan ara satır
}

// traceEvSlowest — en büyük paylı adım.
type traceEvSlowest struct {
	traceEvFlow
	SharePct int `json:"sharePct"`
}

// traceFlowResult — SAF: span'in sonucu.
func traceFlowResult(sp chstore.SpanRow) (string, bool) {
	f := tracechain.SpanFailure(sp)
	failed := sp.StatusCode == "error"
	switch {
	case f.HTTPCode > 0:
		return fmt.Sprintf("HTTP %d", f.HTTPCode), failed || f.HTTPCode >= 500
	}
	if g := tracechain.SpanAttr(sp, "rpc.grpc.status_code"); g != "" {
		return "gRPC " + g, failed || g != "0"
	}
	if failed {
		return "hata", true
	}
	return "OK", false
}

// traceFlowRows — SAF: çağrı sırasındaki span'lerden satırlar. sourceID =
// hatanın kaynağı span'i ("" = yok).
func traceFlowRows(path []chstore.SpanRow, byID map[string]chstore.SpanRow, sourceID string) []traceEvFlow {
	var rows []traceEvFlow
	for i := 0; i < len(path); i++ {
		sp := path[i]
		kind := strings.ToLower(sp.Kind)
		row := traceEvFlow{SpanID: sp.SpanID, DurMs: float64(tracechain.SpanDurNs(sp)) / 1e6}
		target := sp
		switch kind {
		case "client", "producer":
			row.From = sp.ServiceName
			if i+1 < len(path) && path[i+1].ParentSpanID == sp.SpanID && isEntrySpanKind(path[i+1].Kind) {
				// çağrılan tarafın giriş span'i aynı satıra katılır
				callee := path[i+1]
				row.To, row.Op = callee.ServiceName, tracechain.HopLabel(tracechain.Hop{Span: callee})
				res, failed := traceFlowResult(callee)
				cres, cfailed := traceFlowResult(sp)
				if !failed && cfailed { // çağrılan cevap vermeden düştü (timeout, bağlantı)
					res, failed = cres, cfailed
				}
				row.Result, row.Failed = res, failed
				row.ErrOrigin = callee.SpanID == sourceID || sp.SpanID == sourceID
				if callee.SpanID == sourceID {
					row.SpanID = callee.SpanID
				}
				i++
				rows = append(rows, row)
				continue
			}
			p := tracechain.PeerOf(sp)
			row.To = p.Target
			row.Op = tracechain.HopLabel(tracechain.Hop{Span: sp, Peer: p})
		case "server", "consumer":
			if par, ok := byID[sp.ParentSpanID]; ok && par.ServiceName != sp.ServiceName {
				row.From = par.ServiceName
			}
			row.To = sp.ServiceName
			row.Op = tracechain.HopLabel(tracechain.Hop{Span: sp})
		default:
			row.From = sp.ServiceName
			row.Op = tracechain.OneLine(sp.Name, traceFlowOpRunes)
		}
		row.Result, row.Failed = traceFlowResult(target)
		row.ErrOrigin = sp.SpanID == sourceID
		rows = append(rows, row)
	}
	for i := range rows {
		rows[i].From = tracechain.OneLine(rows[i].From, traceFlowSvcRunes)
		rows[i].To = tracechain.OneLine(rows[i].To, traceFlowSvcRunes)
		rows[i].Op = tracechain.OneLine(rows[i].Op, traceFlowOpRunes)
	}
	return rows
}

// traceFlowCap — SAF: en çok traceFlowMax satır; fazlasında kök satırı ve
// kaynağa en yakın son satırlar kalır, atlanan sayı ikinci satırda.
func traceFlowCap(rows []traceEvFlow) []traceEvFlow {
	if len(rows) <= traceFlowMax {
		return rows
	}
	tail := rows[len(rows)-(traceFlowMax-1):]
	out := append([]traceEvFlow{rows[0]}, tail...)
	out[1].Skip = len(rows) - traceFlowMax
	return out
}

// buildTraceFlow — SAF: NE OLDU satırları + en büyük paylı adım.
func buildTraceFlow(spans []chstore.SpanRow, chain tracechain.Chain, crit tracechain.CriticalPath) ([]traceEvFlow, *traceEvSlowest) {
	if len(spans) == 0 {
		return nil, nil
	}
	byID := make(map[string]chstore.SpanRow, len(spans))
	for _, sp := range spans {
		byID[sp.SpanID] = sp
	}
	var path []chstore.SpanRow
	sourceID := ""
	if chain.OK && len(chain.Hops) > 0 {
		for i := len(chain.Hops) - 1; i >= 0; i-- { // kök → kaynak
			path = append(path, chain.Hops[i].Span)
		}
		sourceID = chain.Origin.Span.SpanID
	} else if crit.OK && len(crit.Steps) > 0 {
		last := len(crit.Steps) - 1
		if crit.Top >= 0 && crit.Top < len(crit.Steps) {
			last = crit.Top
		}
		for i := 0; i <= last; i++ {
			if sp, ok := byID[crit.Steps[i].SpanID]; ok {
				path = append(path, sp)
			}
		}
	} else {
		path = []chstore.SpanRow{traceRootSpan(spans)}
	}
	rows := traceFlowCap(traceFlowRows(path, byID, sourceID))
	var slow *traceEvSlowest
	if top, ok := crit.TopStep(); ok && len(crit.Steps) >= traceCritMinSteps {
		if sp, ok := byID[top.SpanID]; ok {
			r := traceFlowRows([]chstore.SpanRow{sp}, byID, sourceID)
			if len(r) == 1 {
				r[0].Op = tracechain.OneLine(top.TargetLabel(), traceFlowOpRunes)
				slow = &traceEvSlowest{traceEvFlow: r[0], SharePct: int(top.Share*100 + 0.5)}
			}
		}
	}
	return rows, slow
}
