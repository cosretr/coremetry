package api

// chat_state_carry.go — bir sonraki tura taşınan anlamlı olgular: istisna
// örneklerinin servisi ve trace'leri, trace'in kritik adımı. Defter önceden
// yalnız sayaç taşıyordu ("count=3"); "o trace'i aç" ya da "neden yavaştı"
// takibi bu yüzden baştan okuyordu.

import (
	"encoding/json"
	"strings"
)

// exceptionSampleRows — SAF: get_exception_samples gövdesinden servis + trace
// satırları (başka araç ya da örneksiz gövde → "").
func exceptionSampleRows(tool, content string) (string, []chatRow) {
	if tool != "get_exception_samples" {
		return "", nil
	}
	var b struct {
		Service string `json:"service"`
		Samples []struct {
			TraceID  string `json:"trace_id"`
			SpanName string `json:"span_name"`
		} `json:"samples"`
	}
	if json.Unmarshal([]byte(content), &b) != nil || strings.TrimSpace(b.Service) == "" {
		return "", nil
	}
	var rows []chatRow
	seen := map[string]bool{}
	for _, s := range b.Samples {
		id := strings.ToLower(s.TraceID)
		if !traceIDRe.MatchString(id) || seen[id] || len(rows) >= chatRowsMax {
			continue
		}
		seen[id] = true
		rows = append(rows, chatRow{Kind: rowKindTrace, Name: clipRunes(strings.TrimSpace(b.Service+" "+s.SpanName), chatRowNameRunes), ID: id, Service: b.Service})
	}
	return b.Service, rows
}

func numArg(m map[string]any, k string) float64 { v, _ := m[k].(float64); return v }

// priorExceptionRead — önceki turda istisna aracı başarıyla koştu mu (nil-güvenli).
func (t *chatStateTurn) priorExceptionRead() bool {
	if t == nil || t.st == nil {
		return false
	}
	tools := okStepTools(t.st.ctx.Steps)
	return containsString(tools, "list_exception_groups") || containsString(tools, "get_exception_samples")
}

// criticalStepFact — SAF: explain_trace gövdesindeki en büyük paylı adım.
func criticalStepFact(root map[string]any, tool, window string) (chatFact, bool) {
	steps, _ := root["critical_path"].([]any)
	for _, raw := range steps {
		st, _ := raw.(map[string]any)
		if top, _ := st["top"].(bool); !top {
			continue
		}
		ms, _ := st["self_on_path_ms"].(float64)
		if ms <= 0 {
			return chatFact{}, false
		}
		if kind, self := strings.ToLower(argStr(st, "kind")), numArg(st, "self_ms"); kind != "client" && kind != "producer" && self > 0 {
			ms = min(ms, self) // payın hesaplandığı süre (mcptools criticalOwnMs)
		}
		name := "kritik adım: " + clipRunes(strings.TrimSpace(argStr(st, "service")+" "+argStr(st, "name")), 80)
		return chatFact{Tool: tool, Name: name, Value: ms, Unit: "ms", Window: window}, true
	}
	return chatFact{}, false
}
